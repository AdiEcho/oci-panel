package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/adiecho/oci-panel/internal/config"
	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/adiecho/oci-panel/internal/util"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/core"
	"github.com/oracle/oci-go-sdk/v65/identity"
	"github.com/oracle/oci-go-sdk/v65/identitydomains"
	"github.com/oracle/oci-go-sdk/v65/monitoring"
	"github.com/oracle/oci-go-sdk/v65/mysql"
	"github.com/oracle/oci-go-sdk/v65/networkloadbalancer"
	"github.com/oracle/oci-go-sdk/v65/objectstorage"
)

type OCIService struct {
	cfg          *config.Config
	proxyService *ProxyService
	clientCache  sync.Map
}

// Include the credential revision so an in-flight request holding an old user
// snapshot cannot repopulate the cache entry used by updated credentials.
type clientCacheKey struct {
	userID      string
	region      string
	tenantID    string
	ociUserID   string
	fingerprint string
	keyPath     string
	proxyID     string
}

type cachedClients struct {
	configProvider common.ConfigurationProvider
	compute        *core.ComputeClient
	network        *core.VirtualNetworkClient
	blockstorage   *core.BlockstorageClient
	identity       *identity.IdentityClient
	monitoring     *monitoring.MonitoringClient
	nlb            *networkloadbalancer.NetworkLoadBalancerClient
	objectStorage  *objectstorage.ObjectStorageClient
	mysql          *mysql.DbSystemClient
	mysqlAAS       *mysql.MysqlaasClient
	httpClient     *http.Client
	mu             sync.Mutex
}

func NewOCIService(cfg *config.Config) *OCIService {
	return &OCIService{cfg: cfg, proxyService: NewProxyService()}
}

// ProxyService 暴露代理传输层，供代理管理与缓存失效使用。
func (s *OCIService) ProxyService() *ProxyService {
	return s.proxyService
}

// applyHTTPClient 把配置绑定的代理注入 SDK 客户端；未绑定代理或代理禁用时保持 SDK 默认传输。
func (cc *cachedClients) applyHTTPClient(base *common.BaseClient) {
	if cc.httpClient != nil {
		base.HTTPClient = cc.httpClient
	}
}

// loadProxy 读取配置绑定的代理记录；代理不存在时回退直连，避免残留引用导致配置不可用。
func (s *OCIService) loadProxy(proxyID string) (*models.ProxyConfig, error) {
	if strings.TrimSpace(proxyID) == "" || database.DB == nil {
		return nil, nil
	}
	var proxy models.ProxyConfig
	if err := database.DB.Where("id = ?", proxyID).First(&proxy).Error; err != nil {
		return nil, nil
	}
	return &proxy, nil
}

func stringPtr(s string) *string {
	return &s
}

func boolPtr(b bool) *bool {
	return &b
}

// paginate 反复调用 listPage 聚合所有分页结果，消除「只取首页、忽略 OpcNextPage」导致的结果截断。
// listPage 接收上一页返回的下一页 token（首次为 nil），返回当前页条目与下一页 token（无更多页时为 nil）。
func paginate[T any](listPage func(page *string) (items []T, nextPage *string, err error)) ([]T, error) {
	var all []T
	var page *string
	for {
		items, next, err := listPage(page)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if next == nil {
			return all, nil
		}
		page = next
	}
}

// waitForState 在重试间隔内也响应取消；最后一次失败后不再额外等待。
func waitForState[T any](ctx context.Context, maxAttempts int, interval time.Duration, getState func() (T, error), isReady func(T) bool) (T, bool) {
	var last T
	for i := 0; i < maxAttempts; i++ {
		if ctx.Err() != nil {
			return last, false
		}
		if v, err := getState(); err == nil {
			last = v
			if isReady(v) {
				return last, true
			}
		}
		if i+1 < maxAttempts {
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return last, false
			case <-timer.C:
			}
		}
	}
	return last, false
}

// waitForStateDetailed 与 waitForState 相同，但额外返回最后一次轮询错误。
// 调用方可在超时后区分「状态未到达」与「查询本身持续失败」，避免把权限/网络错误
// 伪装成单纯的 context deadline exceeded。成功就绪时错误一定为 nil。
func waitForStateDetailed[T any](ctx context.Context, maxAttempts int, interval time.Duration, getState func() (T, error), isReady func(T) bool) (last T, ready bool, lastErr error) {
	for i := 0; i < maxAttempts; i++ {
		if ctx.Err() != nil {
			return last, false, lastErr
		}
		v, err := getState()
		if err != nil {
			lastErr = err
		} else {
			last = v
			lastErr = nil
			if isReady(v) {
				return last, true, nil
			}
		}
		if i+1 < maxAttempts {
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return last, false, lastErr
			case <-timer.C:
			}
		}
	}
	return last, false, lastErr
}

// waitForDeleted 轮询直到资源不存在或进入终态；404 视为删除完成。
func waitForDeleted[T any](ctx context.Context, maxAttempts int, interval time.Duration, getState func() (T, error), isTerminated func(T) bool) bool {
	for i := 0; i < maxAttempts; i++ {
		if ctx.Err() != nil {
			return false
		}
		v, err := getState()
		if err == nil {
			if isTerminated(v) {
				return true
			}
		} else if isNotFoundError(err) {
			return true
		}
		if i+1 < maxAttempts {
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return false
			case <-timer.C:
			}
		}
	}
	return false
}

// isConflictError 判断 OCI 错误是否为资源冲突（409，通常表示仍被占用）。
func isConflictError(err error) bool {
	var svcErr common.ServiceError
	if !errors.As(err, &svcErr) {
		return false
	}
	return svcErr.GetHTTPStatusCode() == http.StatusConflict
}

// IsProxyTransportError reports whether err is a transport-layer failure on a
// request routed through the config's enabled proxy, rather than an OCI API
// response. For example a proxy rejecting CONNECT yields `Get "...": Forbidden`.
func (s *OCIService) IsProxyTransportError(user *models.OciUser, err error) bool {
	if user == nil || err == nil {
		return false
	}
	var svcErr common.ServiceError
	if errors.As(err, &svcErr) {
		return false
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return false
	}
	proxy, perr := s.loadProxy(user.ProxyID)
	return perr == nil && proxy != nil && proxy.Enabled
}

// DescribeOCIError returns a user-facing error message. Transport failures on
// a proxied request name the proxy so they are not misread as bad OCI
// credentials.
func (s *OCIService) DescribeOCIError(user *models.OciUser, err error) string {
	if err == nil {
		return ""
	}
	if s.IsProxyTransportError(user, err) {
		name := "已绑定代理"
		if proxy, _ := s.loadProxy(user.ProxyID); proxy != nil && proxy.Name != "" {
			name = "代理 " + proxy.Name
		}
		return fmt.Sprintf("代理连接失败（%s）: %v；请检查代理是否可用、是否需要认证，或改为直连后重试", name, err)
	}
	return err.Error()
}

func (s *OCIService) GetConfigProvider(user *models.OciUser) (common.ConfigurationProvider, error) {
	keyPath, err := util.KeyFilePath(user.OciKeyPath)
	if err != nil {
		return nil, fmt.Errorf("invalid private key path: %w", err)
	}
	privateKey, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read private key: %w", err)
	}

	return common.NewRawConfigurationProvider(
		user.OciTenantID,
		user.OciUserID,
		user.OciRegion,
		user.OciFingerprint,
		string(privateKey),
		nil,
	), nil
}

func (s *OCIService) getCachedClients(user *models.OciUser) (*cachedClients, error) {
	return s.getCachedClientsForRegion(user, user.OciRegion)
}

// getCachedClientsForRegion 返回 (user, region) 维度缓存的客户端集合。同一 user+region
// 复用同一组 OCI 客户端与 configProvider，避免每次重新读取磁盘私钥并重建客户端。
// 当 region == user.OciRegion 时，与 getCachedClients 命中同一缓存条目。
func (s *OCIService) getCachedClientsForRegion(user *models.OciUser, region string) (*cachedClients, error) {
	cacheKey := clientCacheKey{
		userID: user.ID, region: region, tenantID: user.OciTenantID,
		ociUserID: user.OciUserID, fingerprint: user.OciFingerprint, keyPath: user.OciKeyPath,
		proxyID: user.ProxyID,
	}
	if cached, ok := s.clientCache.Load(cacheKey); ok {
		return cached.(*cachedClients), nil
	}

	configProvider, err := s.GetConfigProviderForRegion(user, region)
	if err != nil {
		return nil, err
	}

	cc := &cachedClients{configProvider: configProvider}
	// 代理记录在缓存未命中时才查询；代理变更时由控制器主动失效相关缓存。
	proxyConfig, err := s.loadProxy(user.ProxyID)
	if err != nil {
		return nil, err
	}
	if proxyConfig != nil {
		httpClient, err := s.proxyService.HTTPClient(proxyConfig)
		if err != nil {
			return nil, err
		}
		cc.httpClient = httpClient
	}
	actual, _ := s.clientCache.LoadOrStore(cacheKey, cc)
	return actual.(*cachedClients), nil
}

func (s *OCIService) GetComputeClient(user *models.OciUser) (core.ComputeClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return core.ComputeClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.compute != nil {
		return *cc.compute, nil
	}

	client, err := core.NewComputeClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return core.ComputeClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.compute = &client
	return client, nil
}

func (s *OCIService) GetVirtualNetworkClient(user *models.OciUser) (core.VirtualNetworkClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return core.VirtualNetworkClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.network != nil {
		return *cc.network, nil
	}

	client, err := core.NewVirtualNetworkClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return core.VirtualNetworkClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.network = &client
	return client, nil
}

func (s *OCIService) GetBlockstorageClient(user *models.OciUser) (core.BlockstorageClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return core.BlockstorageClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.blockstorage != nil {
		return *cc.blockstorage, nil
	}

	client, err := core.NewBlockstorageClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return core.BlockstorageClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.blockstorage = &client
	return client, nil
}

func (s *OCIService) GetIdentityClient(user *models.OciUser) (identity.IdentityClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return identity.IdentityClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.identity != nil {
		return *cc.identity, nil
	}

	client, err := identity.NewIdentityClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return identity.IdentityClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.identity = &client
	return client, nil
}

func (s *OCIService) GetIdentityDomainsClient(user *models.OciUser, endpoint string) (identitydomains.IdentityDomainsClient, error) {
	configProvider, err := s.GetConfigProvider(user)
	if err != nil {
		return identitydomains.IdentityDomainsClient{}, err
	}

	client, err := identitydomains.NewIdentityDomainsClientWithConfigurationProvider(configProvider, endpoint)
	if err != nil {
		return identitydomains.IdentityDomainsClient{}, err
	}

	// 该客户端不参与 user+region 缓存，需单独注入代理。
	if proxyConfig, proxyErr := s.loadProxy(user.ProxyID); proxyErr == nil && proxyConfig != nil {
		if httpClient, proxyErr := s.proxyService.HTTPClient(proxyConfig); proxyErr == nil && httpClient != nil {
			client.HTTPClient = httpClient
		}
	}

	return client, nil
}

func (s *OCIService) GetMonitoringClient(user *models.OciUser) (monitoring.MonitoringClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return monitoring.MonitoringClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.monitoring != nil {
		return *cc.monitoring, nil
	}

	client, err := monitoring.NewMonitoringClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return monitoring.MonitoringClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.monitoring = &client
	return client, nil
}

func (s *OCIService) GetNetworkLoadBalancerClient(user *models.OciUser) (networkloadbalancer.NetworkLoadBalancerClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return networkloadbalancer.NetworkLoadBalancerClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.nlb != nil {
		return *cc.nlb, nil
	}

	client, err := networkloadbalancer.NewNetworkLoadBalancerClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return networkloadbalancer.NetworkLoadBalancerClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.nlb = &client
	return client, nil
}

func (s *OCIService) GetObjectStorageClient(user *models.OciUser) (objectstorage.ObjectStorageClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return objectstorage.ObjectStorageClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.objectStorage != nil {
		return *cc.objectStorage, nil
	}

	client, err := objectstorage.NewObjectStorageClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return objectstorage.ObjectStorageClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.objectStorage = &client
	return client, nil
}

func (s *OCIService) GetMysqlClient(user *models.OciUser) (mysql.DbSystemClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return mysql.DbSystemClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.mysql != nil {
		return *cc.mysql, nil
	}

	client, err := mysql.NewDbSystemClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return mysql.DbSystemClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.mysql = &client
	return client, nil
}

func (s *OCIService) GetMysqlAASClient(user *models.OciUser) (mysql.MysqlaasClient, error) {
	cc, err := s.getCachedClients(user)
	if err != nil {
		return mysql.MysqlaasClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.mysqlAAS != nil {
		return *cc.mysqlAAS, nil
	}

	client, err := mysql.NewMysqlaasClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return mysql.MysqlaasClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.mysqlAAS = &client
	return client, nil
}

func (s *OCIService) GetConfigProviderForRegion(user *models.OciUser, region string) (common.ConfigurationProvider, error) {
	keyPath, err := util.KeyFilePath(user.OciKeyPath)
	if err != nil {
		return nil, fmt.Errorf("invalid private key path: %w", err)
	}
	privateKey, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read private key: %w", err)
	}

	return common.NewRawConfigurationProvider(
		user.OciTenantID,
		user.OciUserID,
		region,
		user.OciFingerprint,
		string(privateKey),
		nil,
	), nil
}

func (s *OCIService) GetComputeClientForRegion(user *models.OciUser, region string) (core.ComputeClient, error) {
	cc, err := s.getCachedClientsForRegion(user, region)
	if err != nil {
		return core.ComputeClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.compute != nil {
		return *cc.compute, nil
	}

	client, err := core.NewComputeClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return core.ComputeClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.compute = &client
	return client, nil
}

func (s *OCIService) GetVirtualNetworkClientForRegion(user *models.OciUser, region string) (core.VirtualNetworkClient, error) {
	cc, err := s.getCachedClientsForRegion(user, region)
	if err != nil {
		return core.VirtualNetworkClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.network != nil {
		return *cc.network, nil
	}

	client, err := core.NewVirtualNetworkClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return core.VirtualNetworkClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.network = &client
	return client, nil
}

func (s *OCIService) GetIdentityClientForRegion(user *models.OciUser, region string) (identity.IdentityClient, error) {
	cc, err := s.getCachedClientsForRegion(user, region)
	if err != nil {
		return identity.IdentityClient{}, err
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	if cc.identity != nil {
		return *cc.identity, nil
	}

	client, err := identity.NewIdentityClientWithConfigurationProvider(cc.configProvider)
	if err != nil {
		return identity.IdentityClient{}, err
	}
	cc.applyHTTPClient(&client.BaseClient)
	cc.identity = &client
	return client, nil
}

// InvalidateClientCache removes cached clients for a user (call when credentials change)
func (s *OCIService) InvalidateClientCache(userID string) {
	s.clientCache.Range(func(key, value any) bool {
		if k, ok := key.(clientCacheKey); ok && k.userID == userID {
			s.clientCache.Delete(key)
		}
		return true
	})
}

// InvalidateClientsByProxy 清除所有绑定指定代理的配置客户端缓存（代理参数或启用状态变化时调用）。
func (s *OCIService) InvalidateClientsByProxy(proxyID string) {
	s.clientCache.Range(func(key, value any) bool {
		if k, ok := key.(clientCacheKey); ok && k.proxyID == proxyID {
			s.clientCache.Delete(key)
		}
		return true
	})
}

// InvalidateAllClientCache 清空全部客户端缓存（批量变更代理绑定时调用）。
func (s *OCIService) InvalidateAllClientCache() {
	s.clientCache.Range(func(key, value any) bool {
		s.clientCache.Delete(key)
		return true
	})
}

// isPrivateIP checks if an IP address is private
func isPrivateIP(ip string) bool {
	return strings.HasPrefix(ip, "10.") ||
		strings.HasPrefix(ip, "172.16.") ||
		strings.HasPrefix(ip, "172.17.") ||
		strings.HasPrefix(ip, "172.18.") ||
		strings.HasPrefix(ip, "172.19.") ||
		strings.HasPrefix(ip, "172.20.") ||
		strings.HasPrefix(ip, "172.21.") ||
		strings.HasPrefix(ip, "172.22.") ||
		strings.HasPrefix(ip, "172.23.") ||
		strings.HasPrefix(ip, "172.24.") ||
		strings.HasPrefix(ip, "172.25.") ||
		strings.HasPrefix(ip, "172.26.") ||
		strings.HasPrefix(ip, "172.27.") ||
		strings.HasPrefix(ip, "172.28.") ||
		strings.HasPrefix(ip, "172.29.") ||
		strings.HasPrefix(ip, "172.30.") ||
		strings.HasPrefix(ip, "172.31.") ||
		strings.HasPrefix(ip, "192.168.")
}
