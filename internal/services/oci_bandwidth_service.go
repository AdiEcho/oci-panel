package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/google/uuid"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/core"
	"github.com/oracle/oci-go-sdk/v65/networkloadbalancer"
)

const (
	tagManagedKey  = "oci-panel-managed"
	tagManagedVal  = "true"
	tagFeatureKey  = "oci-panel-feature"
	tagFeatureVal  = "bandwidth-500"
	tagSchemaKey   = "oci-panel-schema"
	tagSchemaVal   = "2"
	tagPoolKey     = "oci-panel-pool"
	tagModeKey     = "oci-panel-mode"
	tagInstanceKey = "oci-panel-instance"

	ModeDedicated   = "dedicated"
	ModeSharedPorts = "shared-ports"

	OriginCreated  = "created"
	OriginAdopted  = "adopted"
	OriginBorrowed = "borrowed"

	StatusEnabled        = "enabled"
	StatusDisabled       = "disabled"
	StatusEnabling       = "enabling"
	StatusDisabling      = "disabling"
	StatusMigrating      = "migrating"
	StatusRepairRequired = "repair-required"
	StatusUnknown        = "unknown"

	OpStatusQueued         = "queued"
	OpStatusRunning        = "running"
	OpStatusSucceeded      = "succeeded"
	OpStatusFailed         = "failed"
	OpStatusRolledBack     = "rolled-back"
	OpStatusRepairRequired = "repair-required"
)

// bandwidth500StaleAfter 是 enabling/disabling/migrating 中间状态的租约上限。
// 超过该时间未完成的操作视为进程中断留下的残留状态，允许重新开启或重置，
// 避免绑定永久卡在「进行中」而 UI 没有任何可用操作。
const bandwidth500StaleAfter = 15 * time.Minute

func isBandwidth500InProgress(status string) bool {
	return status == StatusEnabling || status == StatusDisabling || status == StatusMigrating
}

// isBandwidth500BindingStale 判断中间状态是否已超过租约。
// UpdatedAt 缺失（迁移前旧记录）按 stale 处理，避免旧数据永久锁死实例。
func isBandwidth500BindingStale(binding *models.Bandwidth500Binding, now time.Time) bool {
	if binding == nil || !isBandwidth500InProgress(binding.Status) {
		return false
	}
	if binding.UpdatedAt.IsZero() {
		return true
	}
	return now.Sub(binding.UpdatedAt) > bandwidth500StaleAfter
}

// normalizeBandwidth500SSHPort 与开启流程的默认值保持一致：
// 旧绑定迁移后 ssh_port 可能为 0，比较配置前必须归一为 22。
func normalizeBandwidth500SSHPort(port int) int {
	if port <= 0 || port > 65535 {
		return 22
	}
	return port
}

// Bandwidth500Service 提供 500Mbps 共享 NAT/NLB 生命周期、状态识别与迁移管理
type Bandwidth500Service struct {
	ociService *OCIService
	lockMap    sync.Map // key: tenantId:region:vcnId, value: *sync.Mutex
}

var (
	bandwidthServiceInstance *Bandwidth500Service
	bandwidthServiceOnce     sync.Once
)

// GetBandwidth500Service 获取单例服务
func GetBandwidth500Service(ociService *OCIService) *Bandwidth500Service {
	bandwidthServiceOnce.Do(func() {
		bandwidthServiceInstance = &Bandwidth500Service{
			ociService: ociService,
		}
	})
	return bandwidthServiceInstance
}

// getVcnLock 获取指定物理作用域的互斥锁
func (s *Bandwidth500Service) getVcnLock(tenantID, region, vcnID string) *sync.Mutex {
	key := fmt.Sprintf("%s:%s:%s", tenantID, region, vcnID)
	val, _ := s.lockMap.LoadOrStore(key, &sync.Mutex{})
	return val.(*sync.Mutex)
}

// ClassifyOCIError 识别 OCI 错误并将配额超限错误分类
func ClassifyOCIError(err error) error {
	if err == nil {
		return nil
	}
	var svcErr common.ServiceError
	if errors.As(err, &svcErr) {
		code := svcErr.GetCode()
		msg := svcErr.GetMessage()
		reqID := svcErr.GetOpcRequestID()
		lowMsg := strings.ToLower(msg)
		if code == "LimitExceeded" || strings.Contains(lowMsg, "max-nlb-flexible-count") || (strings.Contains(lowMsg, "nlb") && strings.Contains(lowMsg, "limit")) {
			return fmt.Errorf("NLB_QUOTA_EXCEEDED: 网络负载均衡器(NLB)配额超限 (max-nlb-flexible-count)。建议复用同VCN现有NLB开启共享端口模式，或在OCI控制台核查/申请配额。RequestID: %s, 详情: %s", reqID, msg)
		}
		return fmt.Errorf("OCI API 错误 [%s]: %s (RequestID: %s)", code, msg, reqID)
	}
	return err
}

// shortInstanceHash 生成 8 位确定性短哈希，用于监听器与后端集合命名
func shortInstanceHash(instanceID string) string {
	h := sha256.Sum256([]byte(instanceID))
	return hex.EncodeToString(h[:])[:8]
}

// desiredEndpoints 按模式推导开启后的端点集合：共享模式为空时使用默认 SSH 映射，独享模式为全端口。
func desiredEndpoints(mode string, sshPort int, mappings []models.Bandwidth500Endpoint) []models.Bandwidth500Endpoint {
	if mode == ModeSharedPorts {
		if len(mappings) == 0 {
			return []models.Bandwidth500Endpoint{
				{
					ID:          "ssh",
					Protocol:    "TCP",
					ListenPort:  2202,
					BackendPort: sshPort,
				},
			}
		}
		return mappings
	}
	return []models.Bandwidth500Endpoint{
		{
			ID:          "all-ports",
			Protocol:    "TCP_AND_UDP",
			ListenPort:  0,
			BackendPort: 0,
		},
	}
}

// normalizedEndpoints 归一化端口映射：忽略展示用 ID、协议统一大写，并按协议/端口稳定排序。
func normalizedEndpoints(endpoints []models.Bandwidth500Endpoint) []models.Bandwidth500Endpoint {
	normalized := make([]models.Bandwidth500Endpoint, 0, len(endpoints))
	for _, ep := range endpoints {
		normalized = append(normalized, models.Bandwidth500Endpoint{
			Protocol:    strings.ToUpper(strings.TrimSpace(ep.Protocol)),
			ListenPort:  ep.ListenPort,
			BackendPort: ep.BackendPort,
		})
	}
	sort.SliceStable(normalized, func(i, j int) bool {
		if normalized[i].Protocol != normalized[j].Protocol {
			return normalized[i].Protocol < normalized[j].Protocol
		}
		if normalized[i].ListenPort != normalized[j].ListenPort {
			return normalized[i].ListenPort < normalized[j].ListenPort
		}
		return normalized[i].BackendPort < normalized[j].BackendPort
	})
	return normalized
}

// endpointMappingsDigest 生成端口映射集合的规范化摘要，用于判断重复开启是否同配置。
func endpointMappingsDigest(endpoints []models.Bandwidth500Endpoint) string {
	payload, _ := json.Marshal(normalizedEndpoints(endpoints))
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// GetPrimaryVnicAndIP 获取实例的主 VNIC 及主私有 IP（确定性选择，避免随机取第0项）
func (s *Bandwidth500Service) GetPrimaryVnicAndIP(ctx context.Context, user *models.OciUser, instanceID string) (*core.Vnic, string, error) {
	computeClient, err := s.ociService.GetComputeClient(user)
	if err != nil {
		return nil, "", fmt.Errorf("failed to get compute client: %w", err)
	}

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, "", fmt.Errorf("failed to get virtual network client: %w", err)
	}

	instResp, err := computeClient.GetInstance(ctx, core.GetInstanceRequest{InstanceId: &instanceID})
	if err != nil {
		return nil, "", fmt.Errorf("failed to get instance: %w", err)
	}

	vnicAttachResp, err := computeClient.ListVnicAttachments(ctx, core.ListVnicAttachmentsRequest{
		CompartmentId: instResp.CompartmentId,
		InstanceId:    &instanceID,
	})
	if err != nil {
		return nil, "", fmt.Errorf("failed to list VNIC attachments: %w", err)
	}
	if len(vnicAttachResp.Items) == 0 {
		return nil, "", fmt.Errorf("no VNIC attachment found for instance %s", instanceID)
	}

	var primaryVnic *core.Vnic
	for _, att := range vnicAttachResp.Items {
		if att.VnicId == nil {
			continue
		}
		vnicResp, err := vnClient.GetVnic(ctx, core.GetVnicRequest{VnicId: att.VnicId})
		if err != nil {
			continue
		}
		if vnicResp.IsPrimary != nil && *vnicResp.IsPrimary {
			primaryVnic = &vnicResp.Vnic
			break
		}
		if primaryVnic == nil {
			primaryVnic = &vnicResp.Vnic
		}
	}

	if primaryVnic == nil {
		return nil, "", fmt.Errorf("no valid VNIC found for instance %s", instanceID)
	}

	privateIP := ""
	if primaryVnic.PrivateIp != nil && *primaryVnic.PrivateIp != "" {
		privateIP = *primaryVnic.PrivateIp
	} else {
		// 查私有 IP 列表获取主私有 IP
		pipResp, err := vnClient.ListPrivateIps(ctx, core.ListPrivateIpsRequest{VnicId: primaryVnic.Id})
		if err == nil {
			for _, pip := range pipResp.Items {
				if pip.IsPrimary != nil && *pip.IsPrimary && pip.IpAddress != nil {
					privateIP = *pip.IpAddress
					break
				}
				if privateIP == "" && pip.IpAddress != nil {
					privateIP = *pip.IpAddress
				}
			}
		}
	}

	if privateIP == "" {
		return nil, "", fmt.Errorf("no valid private IP found on primary VNIC %s", *primaryVnic.Id)
	}

	return primaryVnic, privateIP, nil
}

// waitForWorkRequest 等待 NLB 异步工作请求完成；失败时拉取 work request errors 以便 UI 展示真实原因。
func (s *Bandwidth500Service) waitForWorkRequest(ctx context.Context, nlbClient networkloadbalancer.NetworkLoadBalancerClient, workRequestID *string) error {
	if workRequestID == nil || *workRequestID == "" {
		return nil
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	for {
		select {
		case <-timeoutCtx.Done():
			return fmt.Errorf("timeout waiting for NLB work request %s", *workRequestID)
		default:
		}

		wrResp, err := nlbClient.GetWorkRequest(timeoutCtx, networkloadbalancer.GetWorkRequestRequest{
			WorkRequestId: workRequestID,
		})
		if err != nil {
			// 短暂网络波动等待重试
			time.Sleep(2 * time.Second)
			continue
		}

		switch wrResp.Status {
		case networkloadbalancer.OperationStatusSucceeded:
			return nil
		case networkloadbalancer.OperationStatusFailed:
			if detail := s.fetchWorkRequestErrorDetails(timeoutCtx, nlbClient, *workRequestID, wrResp.CompartmentId); detail != "" {
				return fmt.Errorf("NLB work request %s failed: %s", *workRequestID, detail)
			}
			return fmt.Errorf("NLB work request %s failed", *workRequestID)
		case networkloadbalancer.OperationStatusCanceled:
			return fmt.Errorf("NLB work request %s was canceled", *workRequestID)
		}

		time.Sleep(2 * time.Second)
	}
}

// fetchWorkRequestErrorDetails 读取失败 work request 的前几条错误（code: message）。
// 查询失败或结果为空时返回空字符串，不影响主流程；分页最多读取 3 页且只取前 3 条。
func (s *Bandwidth500Service) fetchWorkRequestErrorDetails(ctx context.Context, nlbClient networkloadbalancer.NetworkLoadBalancerClient, workRequestID string, compartmentID *string) string {
	if compartmentID == nil || *compartmentID == "" {
		return ""
	}
	limit := 20
	var page *string
	items := make([]networkloadbalancer.WorkRequestError, 0, 3)
	for pageNum := 0; pageNum < 3 && len(items) < 3; pageNum++ {
		resp, err := nlbClient.ListWorkRequestErrors(ctx, networkloadbalancer.ListWorkRequestErrorsRequest{
			WorkRequestId: &workRequestID,
			CompartmentId: compartmentID,
			Page:          page,
			Limit:         &limit,
		})
		if err != nil {
			break
		}
		items = append(items, resp.Items...)
		if resp.OpcNextPage == nil || *resp.OpcNextPage == "" {
			break
		}
		page = resp.OpcNextPage
	}
	return formatWorkRequestErrorDetails(items, 3)
}

// formatWorkRequestErrorDetails 把 work request errors 拼成单行摘要；跳过空条目。
func formatWorkRequestErrorDetails(items []networkloadbalancer.WorkRequestError, max int) string {
	parts := make([]string, 0, max)
	for _, item := range items {
		if len(parts) >= max {
			break
		}
		code := ""
		if item.Code != nil {
			code = strings.TrimSpace(*item.Code)
		}
		message := ""
		if item.Message != nil {
			message = strings.TrimSpace(*item.Message)
		}
		switch {
		case code != "" && message != "":
			parts = append(parts, code+": "+message)
		case code != "":
			parts = append(parts, code)
		case message != "":
			parts = append(parts, message)
		}
	}
	return strings.Join(parts, "; ")
}

// GetInstance500MbpsStatus 获取指定实例的 500Mbps 状态（包含持久化绑定核验与历史旧配置只读识别）
func (s *Bandwidth500Service) GetInstance500MbpsStatus(ctx context.Context, user *models.OciUser, instanceID string) (*models.Bandwidth500Summary, error) {
	falseVal := false
	trueVal := true

	decorateSummaryWithOp := func(sum *models.Bandwidth500Summary) *models.Bandwidth500Summary {
		if sum == nil {
			return nil
		}
		var lastOp models.Bandwidth500Operation
		if err := database.GetDB().Where("instance_id = ?", instanceID).Order("created_at desc").First(&lastOp).Error; err == nil {
			sum.OperationID = lastOp.ID
			sum.OperationStatus = lastOp.Status
			sum.OperationMessage = lastOp.Message
			if sum.LastError == "" && lastOp.Error != "" {
				sum.LastError = lastOp.Error
			}
			if sum.ActionBlockedReason == "" && lastOp.Error != "" && sum.Status != StatusEnabled {
				sum.ActionBlockedReason = lastOp.Error
			}
		}
		return sum
	}

	// 1. 检查机型
	instance, err := s.ociService.GetInstanceById(user, instanceID)
	if err != nil {
		return nil, fmt.Errorf("failed to get instance: %w", err)
	}

	shape := ""
	if instance.Shape != nil {
		shape = *instance.Shape
	}
	isAMD := strings.Contains(shape, "E2.1.Micro")
	if !isAMD {
		return decorateSummaryWithOp(&models.Bandwidth500Summary{
			Status:              StatusDisabled,
			Enabled:             &falseVal,
			CanEnable:           false,
			CanDisable:          false,
			ActionBlockedReason: "仅支持 VM.Standard.E2.1.Micro 实例",
			Health:              "unknown",
			Connectivity:        "unverified",
			Freshness:           "fresh",
			ObservedAt:          time.Now().UTC().Format(time.RFC3339),
		}), nil
	}

	// 2. 先查数据库是否有活跃/中间状态绑定
	var binding models.Bandwidth500Binding
	dbErr := database.GetDB().Where("instance_id = ?", instanceID).First(&binding).Error
	if dbErr == nil {
		// 数据库中存在记录
		if isBandwidth500InProgress(binding.Status) {
			if isBandwidth500BindingStale(&binding, time.Now()) {
				reason := binding.LastError
				if reason == "" {
					reason = fmt.Sprintf("上一次操作 (%s) 已超过 %s 未完成，可重新开启或重置状态", binding.Status, bandwidth500StaleAfter)
				}
				return decorateSummaryWithOp(&models.Bandwidth500Summary{
					Status:              StatusRepairRequired,
					Enabled:             &falseVal,
					Mode:                binding.Mode,
					Source:              "binding",
					NlbID:               binding.NlbID,
					AccessIP:            binding.ObservedIP,
					CanEnable:           true,
					CanDisable:          binding.RouteTableID != "",
					ActionBlockedReason: reason,
					LastError:           reason,
					Health:              "unhealthy",
					Connectivity:        "unverified",
					Freshness:           "fresh",
					ObservedAt:          time.Now().UTC().Format(time.RFC3339),
				}), nil
			}
			return decorateSummaryWithOp(&models.Bandwidth500Summary{
				Status:              binding.Status,
				Enabled:             nil, // 未完成状态不为 true 也不为 false
				Mode:                binding.Mode,
				Source:              "binding",
				NlbID:               binding.NlbID,
				AccessIP:            binding.ObservedIP,
				CanEnable:           false,
				CanDisable:          false,
				ActionBlockedReason: fmt.Sprintf("当前正在执行操作: %s", binding.Status),
				Health:              "unknown",
				Connectivity:        "unverified",
				Freshness:           "fresh",
				ObservedAt:          time.Now().UTC().Format(time.RFC3339),
			}), nil
		}

		if binding.Status == StatusRepairRequired || binding.Status == "failed" {
			reason := binding.LastError
			if reason == "" {
				reason = "500Mbps 配置未完成或已中断，需要重新配置或检查配额"
			}
			return decorateSummaryWithOp(&models.Bandwidth500Summary{
				Status:              binding.Status,
				Enabled:             &falseVal,
				Mode:                binding.Mode,
				Source:              "binding",
				NlbID:               binding.NlbID,
				AccessIP:            binding.ObservedIP,
				CanEnable:           true,
				CanDisable:          binding.RouteTableID != "",
				ActionBlockedReason: reason,
				LastError:           binding.LastError,
				Health:              "unhealthy",
				Connectivity:        "unverified",
				Freshness:           "fresh",
				ObservedAt:          time.Now().UTC().Format(time.RFC3339),
			}), nil
		}

		if binding.Status == StatusEnabled {
			// 校验云端 NLB 是否存在并可用
			nlbClient, err := s.ociService.GetNetworkLoadBalancerClient(user)
			if err == nil && binding.NlbID != "" {
				nlbResp, err := nlbClient.GetNetworkLoadBalancer(ctx, networkloadbalancer.GetNetworkLoadBalancerRequest{
					NetworkLoadBalancerId: &binding.NlbID,
				})
				if err == nil {
					var publicIP string
					for _, ip := range nlbResp.IpAddresses {
						if ip.IpAddress != nil && !isPrivateIP(*ip.IpAddress) {
							publicIP = *ip.IpAddress
							break
						}
					}
					var endpoints []models.Bandwidth500Endpoint
					_ = json.Unmarshal([]byte(binding.TargetEndpoints), &endpoints)

					// 统计共享成员数
					var memberCount int64
					database.GetDB().Model(&models.Bandwidth500Binding{}).Where("nlb_id = ? AND status = ?", binding.NlbID, StatusEnabled).Count(&memberCount)

					return decorateSummaryWithOp(&models.Bandwidth500Summary{
						Status:             StatusEnabled,
						Enabled:            &trueVal,
						Mode:               binding.Mode,
						Source:             "binding",
						NlbID:              binding.NlbID,
						AccessIP:           publicIP,
						Endpoints:          endpoints,
						Health:             "healthy",
						Connectivity:       "unverified",
						CanEnable:          false,
						CanDisable:         true,
						Freshness:          "fresh",
						ObservedAt:         time.Now().UTC().Format(time.RFC3339),
						SharedMemberCount:  int(memberCount),
						CanMigrateToShared: binding.Mode == ModeDedicated,
					}), nil
				}
			}

			// 云端 NLB 无法获取或已丢失
			return decorateSummaryWithOp(&models.Bandwidth500Summary{
				Status:              StatusRepairRequired,
				Enabled:             &trueVal,
				Mode:                binding.Mode,
				Source:              "binding",
				NlbID:               binding.NlbID,
				AccessIP:            binding.ObservedIP,
				CanEnable:           false,
				CanDisable:          true,
				ActionBlockedReason: "NLB 资源不可达或已被外部删除，需要修复或重新配置",
				Health:              "unhealthy",
				Connectivity:        "unverified",
				Freshness:           "fresh",
				ObservedAt:          time.Now().UTC().Format(time.RFC3339),
			}), nil
		}
	}

	// 3. 数据库无活跃记录，进行历史旧配置只读识别 (legacy-verified)
	summary, err := s.detectLegacyConfig(ctx, user, instanceID)
	if err == nil && summary != nil {
		return decorateSummaryWithOp(summary), nil
	}

	// 4. 确认未启用
	return decorateSummaryWithOp(&models.Bandwidth500Summary{
		Status:       StatusDisabled,
		Enabled:      &falseVal,
		CanEnable:    true,
		CanDisable:   false,
		Health:       "unknown",
		Connectivity: "unverified",
		Freshness:    "fresh",
		ObservedAt:   time.Now().UTC().Format(time.RFC3339),
	}), nil
}

// detectLegacyConfig 只读识别升级前由旧版 oci-panel 开启的 500Mbps 实例
func (s *Bandwidth500Service) detectLegacyConfig(ctx context.Context, user *models.OciUser, instanceID string) (*models.Bandwidth500Summary, error) {
	vnic, privateIP, err := s.GetPrimaryVnicAndIP(ctx, user, instanceID)
	if err != nil {
		return nil, err
	}

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, err
	}

	nlbClient, err := s.ociService.GetNetworkLoadBalancerClient(user)
	if err != nil {
		return nil, err
	}

	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: vnic.SubnetId})
	if err != nil {
		return nil, err
	}

	// 获取 compartment 内的 NLB 列表
	nlbListResp, err := nlbClient.ListNetworkLoadBalancers(ctx, networkloadbalancer.ListNetworkLoadBalancersRequest{
		CompartmentId:  subnetResp.CompartmentId,
		LifecycleState: networkloadbalancer.ListNetworkLoadBalancersLifecycleStateActive,
	})
	if err != nil || nlbListResp.NetworkLoadBalancerCollection.Items == nil {
		return nil, err
	}

	var matchedNlb *networkloadbalancer.NetworkLoadBalancerSummary
	for _, item := range nlbListResp.NetworkLoadBalancerCollection.Items {
		// 校验带旧受管标签
		if isManagedNlbForInstance(item.FreeformTags, instanceID) {
			matchedNlb = &item
			break
		}
	}

	if matchedNlb == nil {
		return nil, nil
	}

	// 获取该 NLB 的详细配置，确认后端指向该实例主私有 IP
	nlbDetail, err := nlbClient.GetNetworkLoadBalancer(ctx, networkloadbalancer.GetNetworkLoadBalancerRequest{
		NetworkLoadBalancerId: matchedNlb.Id,
	})
	if err != nil {
		return nil, err
	}

	backendMatched := false
	for _, bs := range nlbDetail.BackendSets {
		for _, b := range bs.Backends {
			if b.IpAddress != nil && *b.IpAddress == privateIP {
				backendMatched = true
				break
			}
		}
		if backendMatched {
			break
		}
	}

	if !backendMatched {
		return nil, nil
	}

	// 检查 VNIC 路由表是否配置了指向 NAT 的默认路由
	if vnic.RouteTableId == nil || *vnic.RouteTableId == "" {
		return nil, nil
	}

	rtResp, err := vnClient.GetRouteTable(ctx, core.GetRouteTableRequest{RtId: vnic.RouteTableId})
	if err != nil {
		return nil, nil
	}

	hasNatRoute := false
	for _, rule := range rtResp.RouteRules {
		if rule.Destination != nil && *rule.Destination == "0.0.0.0/0" && rule.NetworkEntityId != nil {
			// 校验网络实体是 NAT 网关
			natResp, err := vnClient.GetNatGateway(ctx, core.GetNatGatewayRequest{NatGatewayId: rule.NetworkEntityId})
			if err == nil && natResp.LifecycleState == core.NatGatewayLifecycleStateAvailable {
				hasNatRoute = true
				break
			}
		}
	}

	if !hasNatRoute {
		return nil, nil
	}

	// 匹配成功：确认属于已启用的旧受管实例
	var publicIP string
	for _, ip := range nlbDetail.IpAddresses {
		if ip.IpAddress != nil && !isPrivateIP(*ip.IpAddress) {
			publicIP = *ip.IpAddress
			break
		}
	}

	trueVal := true
	endpoints := []models.Bandwidth500Endpoint{
		{
			ID:          "all-ports",
			Protocol:    "TCP_AND_UDP",
			ListenPort:  0,
			BackendPort: 0,
		},
	}

	return &models.Bandwidth500Summary{
		Status:              StatusEnabled,
		Enabled:             &trueVal,
		Mode:                ModeDedicated,
		Source:              "legacy-verified",
		NlbID:               *matchedNlb.Id,
		AccessIP:            publicIP,
		Endpoints:           endpoints,
		Health:              "healthy",
		Connectivity:        "unverified",
		CanEnable:           false,
		CanDisable:          false, // 缺原始快照时置灰关闭按钮，提示需先确认恢复目标
		ActionBlockedReason: "已识别升级前受管 500Mbps 配置，但无初始路由快照。为防止误伤网络，请先在迁移计划中确认恢复目标。",
		Freshness:           "fresh",
		ObservedAt:          time.Now().UTC().Format(time.RFC3339),
		SharedMemberCount:   1,
		CanMigrateToShared:  true, // 支持原地迁移为共享池
	}, nil
}

// DecorateInstances 为实例列表批量附加 500Mbps 状态摘要
func (s *Bandwidth500Service) DecorateInstances(ctx context.Context, user *models.OciUser, instances []models.InstanceInfo) []models.InstanceInfo {
	if len(instances) == 0 {
		return instances
	}

	// 并发查询各实例状态
	var wg sync.WaitGroup
	result := make([]models.InstanceInfo, len(instances))
	copy(result, instances)

	// 控制并发量
	sem := make(chan struct{}, 5)

	for i := range result {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			inst := &result[idx]
			// 如果不是 AMD E2.1.Micro，直接标记不支持，避免不必要的 OCI API 请求
			if !strings.Contains(inst.Shape, "E2.1.Micro") {
				falseVal := false
				inst.Bandwidth500 = &models.Bandwidth500Summary{
					Status:              StatusDisabled,
					Enabled:             &falseVal,
					CanEnable:           false,
					CanDisable:          false,
					ActionBlockedReason: "仅支持 VM.Standard.E2.1.Micro (AMD) 实例",
					Health:              "unknown",
					Connectivity:        "unverified",
					Freshness:           "fresh",
					ObservedAt:          time.Now().UTC().Format(time.RFC3339),
				}
				return
			}

			summary, err := s.GetInstance500MbpsStatus(ctx, user, inst.ID)
			if err != nil {
				inst.Bandwidth500 = &models.Bandwidth500Summary{
					Status:              StatusUnknown,
					Enabled:             nil,
					CanEnable:           false,
					CanDisable:          false,
					ActionBlockedReason: fmt.Sprintf("获取状态失败: %v", err),
					Health:              "unknown",
					Connectivity:        "unverified",
					Freshness:           "stale",
					ObservedAt:          time.Now().UTC().Format(time.RFC3339),
				}
				return
			}
			inst.Bandwidth500 = summary
		}(i)
	}

	wg.Wait()
	return result
}

// PlanRequest 预检与生成开启计划请求
type PlanRequest struct {
	InstanceID string                        `json:"instanceId"`
	Mode       string                        `json:"mode"`     // dedicated, shared-ports
	SSHPort    int                           `json:"sshPort"`  // 实例健康检查端口，默认 22
	Mappings   []models.Bandwidth500Endpoint `json:"mappings"` // 共享模式映射端口
	NLBID      string                        `json:"nlbId"`    // 指定复用 NLB
}

// PlanResponse 计划响应
type PlanResponse struct {
	PlanID              string                        `json:"planId"`
	InstanceID          string                        `json:"instanceId"`
	Mode                string                        `json:"mode"`
	CurrentStatus       string                        `json:"currentStatus"`
	VcnID               string                        `json:"vcnId"`
	SubnetID            string                        `json:"subnetId"`
	CanReuseNat         bool                          `json:"canReuseNat"`
	NatGatewayID        string                        `json:"natGatewayId"`
	CanReuseNlb         bool                          `json:"canReuseNlb"`
	NlbID               string                        `json:"nlbId"`
	NlbAccessIP         string                        `json:"nlbAccessIp"`
	EffectiveMappings   []models.Bandwidth500Endpoint `json:"effectiveMappings"`
	PortConflicts       []string                      `json:"portConflicts,omitempty"`
	RequiresMigration   bool                          `json:"requiresMigration"`
	MigrationInstanceID string                        `json:"migrationInstanceId,omitempty"`
	ExistingNlbCount    int                           `json:"existingNlbCount"`
	QuotaRisk           bool                          `json:"quotaRisk"`
	Warnings            []string                      `json:"warnings"`
	Supported           bool                          `json:"supported"`
	Reason              string                        `json:"reason"`
}

// Plan500Mbps 执行只读预检并生成执行计划（不创建资源、不修改云端）
func (s *Bandwidth500Service) Plan500Mbps(ctx context.Context, user *models.OciUser, req PlanRequest) (*PlanResponse, error) {
	req.SSHPort = normalizeBandwidth500SSHPort(req.SSHPort)
	if req.Mode == "" {
		req.Mode = ModeDedicated
	}

	// 1. 检查机型
	instance, err := s.ociService.GetInstanceById(user, req.InstanceID)
	if err != nil {
		return nil, fmt.Errorf("failed to get instance: %w", err)
	}
	if instance.Shape == nil || !strings.Contains(*instance.Shape, "E2.1.Micro") {
		return &PlanResponse{
			Supported: false,
			Reason:    "当前实例机型不支持 500Mbps 功能，仅 VM.Standard.E2.1.Micro 实例支持",
		}, nil
	}

	// 2. 获取网络拓扑
	vnic, _, err := s.GetPrimaryVnicAndIP(ctx, user, req.InstanceID)
	if err != nil {
		return nil, fmt.Errorf("failed to get primary VNIC: %w", err)
	}

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return nil, err
	}
	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: vnic.SubnetId})
	if err != nil {
		return nil, fmt.Errorf("failed to get subnet: %w", err)
	}
	vcnID := *subnetResp.VcnId
	compartmentID := *instance.CompartmentId

	resp := &PlanResponse{
		PlanID:            uuid.New().String(),
		InstanceID:        req.InstanceID,
		Mode:              req.Mode,
		VcnID:             vcnID,
		SubnetID:          *vnic.SubnetId,
		Supported:         true,
		EffectiveMappings: req.Mappings,
	}

	// 3. 检查是否有可用 NAT 网关
	natResp, err := vnClient.ListNatGateways(ctx, core.ListNatGatewaysRequest{
		CompartmentId:  &compartmentID,
		VcnId:          &vcnID,
		LifecycleState: core.NatGatewayLifecycleStateAvailable,
	})
	if err == nil && len(natResp.Items) > 0 {
		resp.CanReuseNat = true
		resp.NatGatewayID = *natResp.Items[0].Id
	} else {
		resp.Warnings = append(resp.Warnings, "同 VCN 未发现可用 NAT 网关，执行时将创建新 NAT 网关")
	}

	// 4. 检查 NLB 共享与复用
	nlbClient, err := s.ociService.GetNetworkLoadBalancerClient(user)
	if err != nil {
		return nil, err
	}

	nlbListResp, err := nlbClient.ListNetworkLoadBalancers(ctx, networkloadbalancer.ListNetworkLoadBalancersRequest{
		CompartmentId:  &compartmentID,
		LifecycleState: networkloadbalancer.ListNetworkLoadBalancersLifecycleStateActive,
	})

	if err == nil && nlbListResp.NetworkLoadBalancerCollection.Items != nil {
		activeItems := nlbListResp.NetworkLoadBalancerCollection.Items
		resp.ExistingNlbCount = len(activeItems)

		var otherManagedDedicatedNlb *networkloadbalancer.NetworkLoadBalancerSummary
		var otherInstanceID string
		// 实例存活缓存：用来识别「标签还指着已删除实例」的独享 ELB
		live := newInstanceLiveness(s, user)

		// 独享模式指定了 ELB：校验是否确实无存活归属，可则直接占用
		if req.Mode == ModeDedicated && req.NLBID != "" {
			detail, dErr := s.fetchNlbSameVcn(ctx, vnClient, nlbClient, req.NLBID, vcnID)
			switch {
			case dErr != nil:
				resp.Warnings = append(resp.Warnings, fmt.Sprintf("指定的 ELB 不可用: %v", dErr))
			case detail.FreeformTags == nil || detail.FreeformTags[tagManagedKey] != tagManagedVal || detail.FreeformTags[tagFeatureKey] != tagFeatureVal:
				resp.Warnings = append(resp.Warnings, "指定的 ELB 不是由面板创建或纳管的负载均衡器")
			case detail.FreeformTags[tagModeKey] == ModeSharedPorts:
				resp.Warnings = append(resp.Warnings, "指定的 ELB 属于共享端口池，请切换到「共享端口」模式")
			default:
				owner := detail.FreeformTags[tagInstanceKey]
				aliveCount, _ := s.memberBreakdown(req.NLBID, live)
				if aliveCount > 0 || (owner != "" && owner != req.InstanceID && live.alive(owner)) {
					resp.Warnings = append(resp.Warnings, "指定的 ELB 仍被其它存活实例占用")
				} else {
					resp.CanReuseNlb = true
					resp.NlbID = req.NLBID
					resp.NlbAccessIP = getPublicIPFromNlbAddresses(detail.IpAddresses)
					if owner == "" || !live.alive(owner) {
						resp.Warnings = append(resp.Warnings, "该 ELB 的原归属实例已不存在，开启时将直接重新分配")
					}
				}
			}
		}

		// 若已预建/指定了 ELB 池，优先按它生成计划
		if req.Mode == ModeSharedPorts {
			candidate := req.NLBID
			if candidate == "" {
				candidate = s.findAvailablePool(user.ID, vcnID)
			}
			if candidate != "" {
				if _, pubIP, rErr := s.resolvePoolNlb(ctx, user, nlbClient, vcnID, candidate); rErr == nil {
					resp.CanReuseNlb = true
					resp.NlbID = candidate
					resp.NlbAccessIP = pubIP
				} else if req.NLBID != "" {
					resp.Warnings = append(resp.Warnings, fmt.Sprintf("指定的 ELB 不可用: %v", rErr))
				}
			}
		}

		// 寻找同 VCN 的受管共享 NLB
		for _, nlb := range activeItems {
			if resp.CanReuseNlb {
				break // 已由 ELB 池确定，不再覆盖
			}
			tags := nlb.FreeformTags
			if tags != nil && tags[tagManagedKey] == tagManagedVal && tags[tagFeatureKey] == tagFeatureVal {
				if tags[tagModeKey] == ModeSharedPorts {
					if nlb.Id == nil {
						continue
					}
					// 计划阶段也校验 VCN，避免预检承诺复用而执行时被拒
					if _, vcnErr := s.fetchNlbSameVcn(ctx, vnClient, nlbClient, *nlb.Id, vcnID); vcnErr != nil {
						log.Printf("Plan500Mbps: 跳过候选共享 NLB %s: %v", *nlb.Id, vcnErr)
						continue
					}
					resp.CanReuseNlb = true
					resp.NlbID = *nlb.Id
					for _, ip := range nlb.IpAddresses {
						if ip.IpAddress != nil && !isPrivateIP(*ip.IpAddress) {
							resp.NlbAccessIP = *ip.IpAddress
							break
						}
					}
					break
				} else if owner := tags[tagInstanceKey]; owner != "" && owner != req.InstanceID {
					if req.Mode == ModeSharedPorts && !live.alive(owner) {
						// 原归属实例已删：直接当作可回收的共享候选，而不是要求迁移
						if nlb.Id != nil {
							if aliveCount, _ := s.memberBreakdown(*nlb.Id, live); aliveCount == 0 {
								resp.CanReuseNlb = true
								resp.NlbID = *nlb.Id
								resp.NlbAccessIP = getPublicIPFromNlbAddresses(nlb.IpAddresses)
								resp.Warnings = append(resp.Warnings, fmt.Sprintf("ELB %s 的原归属实例已被删除，开启时将自动回收并转为共享池。", *nlb.Id))
								break
							}
						}
					} else {
						nlbCopy := nlb
						otherManagedDedicatedNlb = &nlbCopy
						otherInstanceID = owner
					}
				}
			}
		}

		if req.Mode == ModeDedicated {
			if !resp.CanReuseNlb && resp.ExistingNlbCount >= 1 {
				resp.QuotaRisk = true
				resp.Warnings = append(resp.Warnings, "检测到当前区域/区间已存在运行中的 NLB。OCI 免费账户通常限制每个区域最多 1 个 NLB (max-nlb-flexible-count)，再次创建独享 NLB 将导致配额超限失败。强烈建议使用「共享端口」模式以复用现有 NLB。")
			}
		} else { // ModeSharedPorts
			if !resp.CanReuseNlb && otherManagedDedicatedNlb != nil {
				resp.RequiresMigration = true
				resp.MigrationInstanceID = otherInstanceID
				resp.Warnings = append(resp.Warnings, fmt.Sprintf("发现同 VCN 下已有实例占用的独享 NLB (%s)。系统支持将其升级为共享池，使两台实例共享同一 NLB 公网 IP，规避配额限制。", *otherManagedDedicatedNlb.Id))
			} else if !resp.CanReuseNlb && resp.ExistingNlbCount >= 1 {
				resp.QuotaRisk = true
				resp.Warnings = append(resp.Warnings, "检测到当前区域已有运行中的 NLB，但未发现受管共享池。若需开启新 NLB 可能触碰免费配额限制。")
			}
		}
	}

	// 5. 校验共享端口映射
	if req.Mode == ModeSharedPorts {
		if len(req.Mappings) == 0 {
			// 提供默认映射
			resp.EffectiveMappings = []models.Bandwidth500Endpoint{
				{
					ID:          "ssh",
					Protocol:    "TCP",
					ListenPort:  2202,
					BackendPort: req.SSHPort,
				},
			}
		}

		// 检查端口冲突
		if resp.CanReuseNlb && resp.NlbID != "" {
			nlbDetail, err := nlbClient.GetNetworkLoadBalancer(ctx, networkloadbalancer.GetNetworkLoadBalancerRequest{
				NetworkLoadBalancerId: &resp.NlbID,
			})
			if err == nil {
				for _, m := range resp.EffectiveMappings {
					for _, l := range nlbDetail.Listeners {
						if l.Port != nil && *l.Port == m.ListenPort {
							resp.PortConflicts = append(resp.PortConflicts, fmt.Sprintf("监听端口 %d 与已有监听器 %s 冲突", m.ListenPort, *l.Name))
						}
					}
				}
			}
		}
	}

	if len(resp.PortConflicts) > 0 {
		resp.Warnings = append(resp.Warnings, fmt.Sprintf("检测到 %d 个监听端口冲突，请修改监听端口", len(resp.PortConflicts)))
	}

	return resp, nil
}

// EnableRequest 开启请求
type EnableRequest struct {
	InstanceID  string                        `json:"instanceId"`
	Mode        string                        `json:"mode"`     // dedicated, shared-ports
	SSHPort     int                           `json:"sshPort"`  // 内部健康检查端口
	Mappings    []models.Bandwidth500Endpoint `json:"mappings"` // 端口映射
	NLBID       string                        `json:"nlbId"`    // 指定 NLB
	RetainNatGw *bool                         `json:"retainNatGw"`
	RetainNlb   *bool                         `json:"retainNlb"`
}

// Enable500MbpsOrchestrated 经过编排与安全加固的 500Mbps 开启入口
func (s *Bandwidth500Service) Enable500MbpsOrchestrated(ctx context.Context, user *models.OciUser, req EnableRequest) (string, error) {
	req.SSHPort = normalizeBandwidth500SSHPort(req.SSHPort)
	if req.Mode == "" {
		req.Mode = ModeDedicated
	}

	// 1. 基础校验
	instance, err := s.ociService.GetInstanceById(user, req.InstanceID)
	if err != nil {
		return "", fmt.Errorf("failed to get instance: %w", err)
	}
	if instance.Shape == nil || !strings.Contains(*instance.Shape, "E2.1.Micro") {
		return "", fmt.Errorf("only AMD VM.Standard.E2.1.Micro instances support 500Mbps")
	}

	vnic, privateIP, err := s.GetPrimaryVnicAndIP(ctx, user, req.InstanceID)
	if err != nil {
		return "", fmt.Errorf("failed to get primary VNIC and IP: %w", err)
	}

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return "", fmt.Errorf("failed to get virtual network client: %w", err)
	}
	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: vnic.SubnetId})
	if err != nil {
		return "", fmt.Errorf("failed to get subnet: %w", err)
	}
	vcnID := *subnetResp.VcnId
	compartmentID := *instance.CompartmentId

	// 2. 获取物理作用域锁 (tenantId:region:vcnId)
	lock := s.getVcnLock(user.OciTenantID, user.OciRegion, vcnID)
	lock.Lock()
	defer lock.Unlock()

	// 3. 检查是否有正在运行的操作或已开启绑定
	var existingBinding models.Bandwidth500Binding
	if err := database.GetDB().Where("instance_id = ?", req.InstanceID).First(&existingBinding).Error; err == nil {
		if existingBinding.Status == StatusEnabled && existingBinding.ObservedIP != "" {
			// 仅当模式、SSH 端口、端口映射完全一致时才幂等返回旧 IP，避免静默沿用旧配置
			var storedEndpoints []models.Bandwidth500Endpoint
			_ = json.Unmarshal([]byte(existingBinding.TargetEndpoints), &storedEndpoints)
			wanted := desiredEndpoints(req.Mode, req.SSHPort, req.Mappings)
			sameConfig := existingBinding.Mode == req.Mode &&
				normalizeBandwidth500SSHPort(existingBinding.SSHPort) == req.SSHPort &&
				endpointMappingsDigest(storedEndpoints) == endpointMappingsDigest(wanted)
			if sameConfig {
				return existingBinding.ObservedIP, nil
			}
			return "", fmt.Errorf("500Mbps 配置已变更，请先关闭 500Mbps 再重新开启")
		}
		if isBandwidth500InProgress(existingBinding.Status) {
			if !isBandwidth500BindingStale(&existingBinding, time.Now()) {
				return "", fmt.Errorf("该实例当前正在执行操作 (%s)，请稍候再试", existingBinding.Status)
			}
			log.Printf("Enable500MbpsOrchestrated: 实例 %s 的 %s 状态已超过 %s，视为中断残留，允许重新开启", req.InstanceID, existingBinding.Status, bandwidth500StaleAfter)
		}
	}

	// 4. 保存原始快照：已有快照必须复用，不能对已改造的 VNIC 重新采样。
	originalSnapshot := existingBinding.OriginalSnapshot
	if originalSnapshot == "" {
		snapshot := models.Bandwidth500OriginalSnapshot{
			RouteTableID:        vnic.RouteTableId,
			SkipSourceDestCheck: vnic.SkipSourceDestCheck,
			NsgIDs:              vnic.NsgIds,
			HadExplicitRoute:    vnic.RouteTableId != nil && *vnic.RouteTableId != "",
		}
		snapshotBytes, err := json.Marshal(snapshot)
		if err != nil {
			return "", fmt.Errorf("保存 VNIC 原始快照失败: %w", err)
		}
		originalSnapshot = string(snapshotBytes)
	}

	// 创建/更新数据库绑定记录为 enabling
	bindingID := uuid.New().String()
	if existingBinding.ID != "" {
		bindingID = existingBinding.ID
	}
	binding := models.Bandwidth500Binding{
		ID:               bindingID,
		InstanceID:       req.InstanceID,
		UserID:           user.ID,
		TenantID:         user.OciTenantID,
		Region:           user.OciRegion,
		VcnID:            vcnID,
		Mode:             req.Mode,
		SSHPort:          req.SSHPort,
		VnicID:           *vnic.Id,
		PrivateIP:        privateIP,
		OriginalSnapshot: originalSnapshot,
		Status:           StatusEnabling,
		LastError:        "",
	}
	// 快照必须先落库：写库失败时绝不能继续修改 VNIC，否则之后无法恢复原始路由。
	if err := database.GetDB().Save(&binding).Error; err != nil {
		return "", fmt.Errorf("保存 500Mbps 绑定状态失败，未修改 VNIC: %w", err)
	}

	op := models.Bandwidth500Operation{
		ID:         uuid.New().String(),
		InstanceID: req.InstanceID,
		Action:     "enable",
		Status:     "running",
		Progress:   10,
		Message:    "正在准备 500Mbps 网络配置...",
	}
	_ = database.GetDB().Create(&op).Error

	recordFailure := func(err error, stage string) error {
		classifiedErr := ClassifyOCIError(err)
		errMsg := fmt.Sprintf("%s: %v", stage, classifiedErr)
		binding.Status = StatusRepairRequired
		binding.LastError = classifiedErr.Error()
		_ = database.GetDB().Save(&binding).Error

		op.Status = "failed"
		op.Progress = 100
		op.Error = classifiedErr.Error()
		op.Message = errMsg
		_ = database.GetDB().Save(&op).Error

		return fmt.Errorf("%s: %w", stage, classifiedErr)
	}

	// 5. 发现或创建 NAT 网关
	natGatewayID, isBorrowedNat, err := s.ensureNatGateway(ctx, vnClient, compartmentID, vcnID)
	if err != nil {
		return "", recordFailure(err, "failed to ensure NAT gateway")
	}
	binding.NatGatewayID = natGatewayID
	op.Progress = 30
	op.Message = "NAT 网关已就绪，正在准备网络负载均衡器 (NLB)..."
	_ = database.GetDB().Save(&op).Error

	// 登记 NAT 资源
	natOrigin := OriginCreated
	canDeleteNat := true
	if isBorrowedNat {
		natOrigin = OriginBorrowed
		canDeleteNat = false // 借用的 NAT 绝不删除
	}
	s.registerResource("nat_gateway", natGatewayID, user.OciTenantID, user.OciRegion, compartmentID, vcnID, "", natOrigin, canDeleteNat)

	// 6. 发现或创建 NLB
	nlbClient, err := s.ociService.GetNetworkLoadBalancerClient(user)
	if err != nil {
		return "", recordFailure(err, "failed to get NLB client")
	}

	var nlbID string
	var publicIP string
	var endpoints []models.Bandwidth500Endpoint

	if req.Mode == ModeSharedPorts {
		// 共享模式：优先使用预建/指定的 ELB 池，其次复用同 VCN 既有共享池，否则新建；绝不改动其它实例资源
		nlbID, publicIP, err = s.acquireSharedNlb(ctx, user, nlbClient, compartmentID, *vnic.SubnetId, vcnID, req.NLBID)
		if err != nil {
			return "", recordFailure(err, "failed to ensure shared NLB")
		}

		endpoints = desiredEndpoints(req.Mode, req.SSHPort, req.Mappings)

		// 为该实例创建监听器与后端集合
		err = s.ensureInstanceEndpoints(ctx, nlbClient, nlbID, req.InstanceID, privateIP, endpoints)
		if err != nil {
			return "", recordFailure(err, "failed to ensure instance endpoints")
		}
	} else {
		// 独享全端口模式：可指定一台归属已失效的 ELB 直接占用，否则自动新建
		nlbID, publicIP, err = s.ensureDedicatedNlb(ctx, user, vnClient, nlbClient, compartmentID, *vnic.SubnetId, vcnID, req.InstanceID, privateIP, req.NLBID, req.SSHPort)
		if err != nil {
			return "", recordFailure(err, "failed to ensure dedicated NLB")
		}
		endpoints = desiredEndpoints(req.Mode, req.SSHPort, req.Mappings)
	}

	binding.NlbID = nlbID
	binding.ObservedIP = publicIP
	epBytes, _ := json.Marshal(endpoints)
	binding.TargetEndpoints = string(epBytes)
	op.Progress = 70
	op.Message = "NLB 已就绪，正在配置受管路由表与网卡..."
	_ = database.GetDB().Save(&op).Error

	// 7. 创建或复用包含 NAT 默认路由的受管路由表
	routeTableID, err := s.ensureNatRouteTable(ctx, vnClient, compartmentID, vcnID, natGatewayID)
	if err != nil {
		return "", recordFailure(err, "failed to ensure NAT route table")
	}
	binding.RouteTableID = routeTableID
	s.registerResource("route_table", routeTableID, user.OciTenantID, user.OciRegion, compartmentID, vcnID, "", OriginCreated, true)

	// 8. 最后一步：更新 VNIC 路由表与 SkipSourceDestCheck（确保外部网络就绪后才切换路由）
	skipSourceDestCheck := true
	_, err = vnClient.UpdateVnic(ctx, core.UpdateVnicRequest{
		VnicId: vnic.Id,
		UpdateVnicDetails: core.UpdateVnicDetails{
			SkipSourceDestCheck: &skipSourceDestCheck,
			RouteTableId:        &routeTableID,
		},
	})
	if err != nil {
		return "", recordFailure(err, "failed to update VNIC route table")
	}

	// 9. 更新持久化状态为 enabled
	binding.Status = StatusEnabled
	binding.LastError = ""
	binding.ObservedHealth = "healthy"
	_ = database.GetDB().Save(&binding).Error

	// 共享模式下同步 ELB 池归属，避免该 ELB 被其他实例重复认领
	if req.Mode == ModeSharedPorts {
		s.markPoolAssigned(user, nlbID, req.InstanceID, vcnID)
	}

	op.Status = "succeeded"
	op.Progress = 100
	op.Message = fmt.Sprintf("500Mbps 开启成功，NLB 访问 IP: %s", publicIP)
	_ = database.GetDB().Save(&op).Error

	return publicIP, nil
}

// ensureNatGateway 确保同 VCN 存在可用 NAT 网关（优先复用既有可用 NAT 并标记 borrowed）
func (s *Bandwidth500Service) ensureNatGateway(ctx context.Context, vnClient core.VirtualNetworkClient, compartmentID, vcnID string) (string, bool, error) {
	natResp, err := vnClient.ListNatGateways(ctx, core.ListNatGatewaysRequest{
		CompartmentId:  &compartmentID,
		VcnId:          &vcnID,
		LifecycleState: core.NatGatewayLifecycleStateAvailable,
	})
	if err == nil && len(natResp.Items) > 0 {
		return *natResp.Items[0].Id, true, nil // 借用既有 NAT
	}

	// 创建受管 NAT 网关
	natName := "oci-panel-nat-gw"
	createResp, err := vnClient.CreateNatGateway(ctx, core.CreateNatGatewayRequest{
		CreateNatGatewayDetails: core.CreateNatGatewayDetails{
			CompartmentId: &compartmentID,
			VcnId:         &vcnID,
			DisplayName:   &natName,
			FreeformTags: map[string]string{
				tagManagedKey: tagManagedVal,
				tagFeatureKey: tagFeatureVal,
			},
		},
	})
	if err != nil {
		return "", false, err
	}

	// 等待可用
	natID := *createResp.Id
	timeoutCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	for {
		select {
		case <-timeoutCtx.Done():
			return "", false, fmt.Errorf("timeout waiting for NAT gateway to become available")
		default:
		}
		gResp, err := vnClient.GetNatGateway(timeoutCtx, core.GetNatGatewayRequest{NatGatewayId: &natID})
		if err == nil && gResp.LifecycleState == core.NatGatewayLifecycleStateAvailable {
			break
		}
		time.Sleep(2 * time.Second)
	}

	return natID, false, nil
}

// ensureDedicatedNlb 确保独享全端口 NLB（幂等支持，若已存在且正常则复用）。
// preferredNlbID 非空时优先尝试占用指定的、已无存活归属的独享 ELB。
func (s *Bandwidth500Service) ensureDedicatedNlb(ctx context.Context, user *models.OciUser, vnClient core.VirtualNetworkClient, nlbClient networkloadbalancer.NetworkLoadBalancerClient, compartmentID, subnetID, vcnID, instanceID, privateIP, preferredNlbID string, sshPort int) (string, string, error) {
	if preferredNlbID != "" {
		return s.claimDedicatedNlb(ctx, user, vnClient, nlbClient, preferredNlbID, vcnID, instanceID, privateIP, sshPort)
	}

	// 查找是否已存在为该实例创建的受管 NLB。列表失败必须返回，
	// 否则瞬时错误会被误判为「不存在」并重复创建第二个 NLB。
	listResp, err := nlbClient.ListNetworkLoadBalancers(ctx, networkloadbalancer.ListNetworkLoadBalancersRequest{
		CompartmentId:  &compartmentID,
		LifecycleState: networkloadbalancer.ListNetworkLoadBalancersLifecycleStateActive,
	})
	if err != nil {
		return "", "", fmt.Errorf("获取网络负载均衡器列表失败: %w", ClassifyOCIError(err))
	}
	if listResp.NetworkLoadBalancerCollection.Items != nil {
		for _, nlb := range listResp.NetworkLoadBalancerCollection.Items {
			if nlb.Id == nil || !isManagedNlbForInstance(nlb.FreeformTags, instanceID) {
				continue
			}
			nlbID := *nlb.Id
			pubIP := getPublicIPFromNlbAddresses(nlb.IpAddresses)
			if pubIP == "" {
				// 已存在的实例 NLB 暂无公网 IP：等待其分配完成；仍无则报错，不得新建第二个。
				pubIP, err = s.waitForNlbActiveAndPublicIP(ctx, nlbClient, nlbID)
				if err != nil {
					return "", "", fmt.Errorf("实例专属 NLB %s 已存在但未获得公网 IP: %w", nlbID, err)
				}
			}
			return nlbID, pubIP, nil
		}
	}

	// 创建新独享 NLB
	nlbName := fmt.Sprintf("%s%s", nlbManagedNamePrefix, time.Now().Format("20060102150405"))
	isPrivate := false
	port := 0
	weight := 1
	isPreserveSource := true
	isFailOpen := true

	tags := managedNlbFreeformTags(instanceID)
	tags[tagFeatureKey] = tagFeatureVal
	tags[tagModeKey] = ModeDedicated

	createResp, err := nlbClient.CreateNetworkLoadBalancer(ctx, networkloadbalancer.CreateNetworkLoadBalancerRequest{
		CreateNetworkLoadBalancerDetails: networkloadbalancer.CreateNetworkLoadBalancerDetails{
			CompartmentId: &compartmentID,
			DisplayName:   &nlbName,
			SubnetId:      &subnetID,
			IsPrivate:     &isPrivate,
			FreeformTags:  tags,
			Listeners: map[string]networkloadbalancer.ListenerDetails{
				"listener1": {
					Name:                  stringPtr("listener1"),
					DefaultBackendSetName: stringPtr("backend1"),
					Protocol:              networkloadbalancer.ListenerProtocolsTcpAndUdp,
					Port:                  &port,
				},
			},
			BackendSets: map[string]networkloadbalancer.BackendSetDetails{
				"backend1": {
					Policy:           networkloadbalancer.NetworkLoadBalancingPolicyTwoTuple,
					IsPreserveSource: &isPreserveSource,
					IsFailOpen:       &isFailOpen,
					HealthChecker: &networkloadbalancer.HealthChecker{
						Protocol: networkloadbalancer.HealthCheckProtocolsTcp,
						Port:     &sshPort,
					},
					Backends: []networkloadbalancer.Backend{
						{
							IpAddress: &privateIP,
							TargetId:  &instanceID,
							Port:      &port,
							Weight:    &weight,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return "", "", err
	}

	nlbID := *createResp.Id
	pubIP, err := s.waitForNlbActiveAndPublicIP(ctx, nlbClient, nlbID)
	if err != nil {
		return "", "", err
	}

	return nlbID, pubIP, nil
}

// fetchNlbSameVcn 读取 NLB 详情并校验其子网属于指定 VCN。
// 无法确认所属 VCN（子网缺失 / GetSubnet 失败 / VCN 不一致）时返回错误，调用方必须跳过该 NLB。
func (s *Bandwidth500Service) fetchNlbSameVcn(ctx context.Context, vnClient core.VirtualNetworkClient, nlbClient networkloadbalancer.NetworkLoadBalancerClient, nlbID, vcnID string) (*networkloadbalancer.NetworkLoadBalancer, error) {
	detail, err := nlbClient.GetNetworkLoadBalancer(ctx, networkloadbalancer.GetNetworkLoadBalancerRequest{
		NetworkLoadBalancerId: &nlbID,
	})
	if err != nil {
		return nil, fmt.Errorf("获取 NLB %s 详情失败: %w", nlbID, ClassifyOCIError(err))
	}
	if detail.LifecycleState != networkloadbalancer.LifecycleStateActive {
		return nil, fmt.Errorf("NLB %s 当前状态为 %s，暂不可复用", nlbID, detail.LifecycleState)
	}
	nlb := detail.NetworkLoadBalancer
	if strings.TrimSpace(vcnID) == "" {
		return nil, fmt.Errorf("缺少目标 VCN，无法校验 NLB %s 所属 VCN", nlbID)
	}
	if detail.SubnetId == nil || *detail.SubnetId == "" {
		return nil, fmt.Errorf("NLB %s 未关联子网，无法确认所属 VCN", nlbID)
	}
	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: detail.SubnetId})
	if err != nil {
		return nil, fmt.Errorf("查询 NLB %s 子网 %s 失败: %w", nlbID, *detail.SubnetId, ClassifyOCIError(err))
	}
	if subnetResp.VcnId == nil || *subnetResp.VcnId != vcnID {
		actual := ""
		if subnetResp.VcnId != nil {
			actual = *subnetResp.VcnId
		}
		return nil, fmt.Errorf("NLB %s 属于 VCN %s，与目标 VCN %s 不一致", nlbID, actual, vcnID)
	}
	return &nlb, nil
}

// ensureSharedNlb 确保同 VCN 存在受管共享 NLB：
// 仅复用 VCN 一致、状态可用且有公网 IP 的既有共享池；找不到就新建池 NLB，不修改其它实例的资源。
func (s *Bandwidth500Service) ensureSharedNlb(ctx context.Context, user *models.OciUser, nlbClient networkloadbalancer.NetworkLoadBalancerClient, compartmentID, subnetID, vcnID string) (string, string, error) {
	poolID := s.poolIDForVcn(vcnID)

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return "", "", fmt.Errorf("failed to get virtual network client: %w", err)
	}

	// 查找已有共享 NLB。列表失败必须直接返回：静默跳过会误判为「没有共享池」而创建第二个 NLB。
	listResp, err := nlbClient.ListNetworkLoadBalancers(ctx, networkloadbalancer.ListNetworkLoadBalancersRequest{
		CompartmentId:  &compartmentID,
		LifecycleState: networkloadbalancer.ListNetworkLoadBalancersLifecycleStateActive,
	})
	if err != nil {
		return "", "", fmt.Errorf("获取网络负载均衡器列表失败: %w", ClassifyOCIError(err))
	}
	if listResp.NetworkLoadBalancerCollection.Items != nil {
		for _, nlb := range listResp.NetworkLoadBalancerCollection.Items {
			if nlb.Id == nil {
				continue
			}
			tags := nlb.FreeformTags
			if tags == nil || tags[tagManagedKey] != tagManagedVal || tags[tagFeatureKey] != tagFeatureVal || tags[tagModeKey] != ModeSharedPorts {
				continue
			}
			nlbID := *nlb.Id
			// 复用前必须校验 VCN，避免把其它 VCN 的 NLB 后端指向当前实例私有 IP
			detail, verifyErr := s.fetchNlbSameVcn(ctx, vnClient, nlbClient, nlbID, vcnID)
			if verifyErr != nil {
				log.Printf("ensureSharedNlb: 跳过候选共享 NLB %s: %v", nlbID, verifyErr)
				continue
			}
			publicIP := getPublicIPFromNlbAddresses(detail.IpAddresses)
			if publicIP == "" {
				// 已存在的同 VCN 受管 NLB 暂时没有公网 IP：等待它完成配置；
				// 若仍拿不到则返回错误，绝不能 fallthrough 再建一个 NLB。
				log.Printf("ensureSharedNlb: 共享 NLB %s 暂无公网 IP，等待其分配", nlbID)
				publicIP, verifyErr = s.waitForNlbActiveAndPublicIP(ctx, nlbClient, nlbID)
				if verifyErr != nil {
					return "", "", fmt.Errorf("共享 NLB %s 已存在但未获得公网 IP: %w", nlbID, verifyErr)
				}
			}
			return nlbID, publicIP, nil
		}
	}

	// 创建新受管共享 NLB
	nlbName := fmt.Sprintf("oci-panel-shared-nlb-%s", time.Now().Format("20060102150405"))
	isPrivate := false

	tags := map[string]string{
		tagManagedKey: tagManagedVal,
		tagFeatureKey: tagFeatureVal,
		tagSchemaKey:  tagSchemaVal,
		tagModeKey:    ModeSharedPorts,
		tagPoolKey:    poolID,
	}

	createResp, err := nlbClient.CreateNetworkLoadBalancer(ctx, networkloadbalancer.CreateNetworkLoadBalancerRequest{
		CreateNetworkLoadBalancerDetails: networkloadbalancer.CreateNetworkLoadBalancerDetails{
			CompartmentId: &compartmentID,
			DisplayName:   &nlbName,
			SubnetId:      &subnetID,
			IsPrivate:     &isPrivate,
			FreeformTags:  tags,
		},
	})
	if err != nil {
		return "", "", err
	}

	nlbID := *createResp.Id
	pubIP, err := s.waitForNlbActiveAndPublicIP(ctx, nlbClient, nlbID)
	if err != nil {
		return "", "", err
	}

	return nlbID, pubIP, nil
}

// claimDedicatedNlb 把一台已无存活归属的独享 ELB 重新指向目标实例。
// 只校验并修改这台 NLB 自身：VCN 必须一致、必须有公网 IP、不能有存活成员，
// 否则共享池/其他实例的流量会被截断。
func (s *Bandwidth500Service) claimDedicatedNlb(ctx context.Context, user *models.OciUser, vnClient core.VirtualNetworkClient, nlbClient networkloadbalancer.NetworkLoadBalancerClient, nlbID, vcnID, instanceID, privateIP string, sshPort int) (string, string, error) {
	detail, err := s.fetchNlbSameVcn(ctx, vnClient, nlbClient, nlbID, vcnID)
	if err != nil {
		return "", "", err
	}
	tags := detail.FreeformTags
	if tags == nil || tags[tagManagedKey] != tagManagedVal || tags[tagFeatureKey] != tagFeatureVal {
		return "", "", fmt.Errorf("ELB %s 不是由面板创建或纳管的负载均衡器", nlbID)
	}
	if tags[tagModeKey] == ModeSharedPorts {
		return "", "", fmt.Errorf("ELB %s 属于共享端口池，请在「共享端口」模式中选择", nlbID)
	}

	live := newInstanceLiveness(s, user)
	aliveCount, dead := s.memberBreakdown(nlbID, live)
	owner := tags[tagInstanceKey]
	if aliveCount > 0 || (owner != "" && owner != instanceID && live.alive(owner)) {
		return "", "", fmt.Errorf("ELB %s 仍被其它存活实例占用，不能直接占用", nlbID)
	}

	publicIP := getPublicIPFromNlbAddresses(detail.IpAddresses)
	if publicIP == "" {
		publicIP, err = s.waitForNlbActiveAndPublicIP(ctx, nlbClient, nlbID)
		if err != nil {
			return "", "", fmt.Errorf("ELB %s 暂无公网 IP，无法作为独享入口: %w", nlbID, err)
		}
	}

	port := 0
	weight := 1
	isPreserveSource := true
	isFailOpen := true
	policy := string(networkloadbalancer.NetworkLoadBalancingPolicyTwoTuple)
	checker := &networkloadbalancer.HealthCheckerDetails{
		Protocol: networkloadbalancer.HealthCheckProtocolsTcp,
		Port:     &sshPort,
	}
	backend := networkloadbalancer.BackendDetails{
		IpAddress: &privateIP,
		TargetId:  &instanceID,
		Port:      &port,
		Weight:    &weight,
	}

	updResp, err := nlbClient.UpdateBackendSet(ctx, networkloadbalancer.UpdateBackendSetRequest{
		NetworkLoadBalancerId: &nlbID,
		BackendSetName:        stringPtr("backend1"),
		UpdateBackendSetDetails: networkloadbalancer.UpdateBackendSetDetails{
			Policy:           &policy,
			IsPreserveSource: &isPreserveSource,
			IsFailOpen:       &isFailOpen,
			HealthChecker:    checker,
			Backends:         []networkloadbalancer.BackendDetails{backend},
		},
	})
	if err != nil && !isNotFoundError(err) {
		return "", "", ClassifyOCIError(err)
	}
	if err == nil {
		if waitErr := s.waitForWorkRequest(ctx, nlbClient, updResp.OpcWorkRequestId); waitErr != nil {
			return "", "", fmt.Errorf("更新独享后端失败: %w", waitErr)
		}
	} else {
		// 历史 NLB 缺少 backend1/listener1 时补齐，保证全端口转发可用
		bsResp, bsErr := nlbClient.CreateBackendSet(ctx, networkloadbalancer.CreateBackendSetRequest{
			NetworkLoadBalancerId: &nlbID,
			CreateBackendSetDetails: networkloadbalancer.CreateBackendSetDetails{
				Name:             stringPtr("backend1"),
				Policy:           networkloadbalancer.NetworkLoadBalancingPolicyTwoTuple,
				IsPreserveSource: &isPreserveSource,
				IsFailOpen:       &isFailOpen,
				HealthChecker:    checker,
				Backends:         []networkloadbalancer.BackendDetails{backend},
			},
		})
		if bsErr != nil {
			return "", "", fmt.Errorf("重建独享后端集失败: %w", ClassifyOCIError(bsErr))
		}
		if waitErr := s.waitForWorkRequest(ctx, nlbClient, bsResp.OpcWorkRequestId); waitErr != nil {
			return "", "", fmt.Errorf("重建独享后端集未完成: %w", waitErr)
		}

		lsResp, lsErr := nlbClient.CreateListener(ctx, networkloadbalancer.CreateListenerRequest{
			NetworkLoadBalancerId: &nlbID,
			CreateListenerDetails: networkloadbalancer.CreateListenerDetails{
				Name:                  stringPtr("listener1"),
				DefaultBackendSetName: stringPtr("backend1"),
				Protocol:              networkloadbalancer.ListenerProtocolsTcpAndUdp,
				Port:                  &port,
			},
		})
		if lsErr != nil && !isNotFoundError(lsErr) {
			return "", "", fmt.Errorf("重建独享监听器失败: %w", ClassifyOCIError(lsErr))
		}
		if lsErr == nil {
			if waitErr := s.waitForWorkRequest(ctx, nlbClient, lsResp.OpcWorkRequestId); waitErr != nil {
				return "", "", fmt.Errorf("重建独享监听器未完成: %w", waitErr)
			}
		}
	}

	newTags := managedNlbFreeformTags(instanceID)
	newTags[tagFeatureKey] = tagFeatureVal
	newTags[tagModeKey] = ModeDedicated
	for _, b := range dead {
		if err := s.removeInstanceEndpoints(ctx, nlbClient, nlbID, b.InstanceID); err != nil {
			log.Printf("claimDedicatedNlb: 清理实例 %s 残留端点失败（继续）: %v", b.InstanceID, err)
		}
		_ = database.GetDB().Where("id = ?", b.ID).Delete(&models.Bandwidth500Binding{}).Error
	}
	tagResp, err := nlbClient.UpdateNetworkLoadBalancer(ctx, networkloadbalancer.UpdateNetworkLoadBalancerRequest{
		NetworkLoadBalancerId: &nlbID,
		UpdateNetworkLoadBalancerDetails: networkloadbalancer.UpdateNetworkLoadBalancerDetails{
			FreeformTags: newTags,
		},
	})
	if err != nil {
		return "", "", fmt.Errorf("写入 ELB 归属标签失败: %w", ClassifyOCIError(err))
	}
	if err := s.waitForWorkRequest(ctx, nlbClient, tagResp.OpcWorkRequestId); err != nil {
		return "", "", fmt.Errorf("写入 ELB 归属标签未完成: %w", err)
	}

	// 已被实例独占，旧的池记录不再适用
	s.deletePoolRecord(nlbID)
	return nlbID, publicIP, nil
}

// ensureInstanceEndpoints 为共享 NLB 创建指定实例的 BackendSet 与 Listener
func (s *Bandwidth500Service) ensureInstanceEndpoints(ctx context.Context, nlbClient networkloadbalancer.NetworkLoadBalancerClient, nlbID, instanceID, privateIP string, endpoints []models.Bandwidth500Endpoint) error {
	instHash := shortInstanceHash(instanceID)
	isPreserveSource := true
	isFailOpen := true
	weight := 1

	for _, ep := range endpoints {
		bsName := fmt.Sprintf("bs_%s_%s_%d", instHash, strings.ToLower(ep.Protocol), ep.ListenPort)
		lsName := fmt.Sprintf("ls_%s_%s_%d", instHash, strings.ToLower(ep.Protocol), ep.ListenPort)

		// 确定协议与端口
		protocol := networkloadbalancer.ListenerProtocolsTcp
		healthProto := networkloadbalancer.HealthCheckProtocolsTcp
		if strings.EqualFold(ep.Protocol, "UDP") {
			protocol = networkloadbalancer.ListenerProtocolsUdp
			healthProto = networkloadbalancer.HealthCheckProtocolsUdp
		}

		backendPort := ep.BackendPort
		listenPort := ep.ListenPort

		// 1. 创建 BackendSet
		bsResp, err := nlbClient.CreateBackendSet(ctx, networkloadbalancer.CreateBackendSetRequest{
			NetworkLoadBalancerId: &nlbID,
			CreateBackendSetDetails: networkloadbalancer.CreateBackendSetDetails{
				Name:             &bsName,
				Policy:           networkloadbalancer.NetworkLoadBalancingPolicyTwoTuple,
				IsPreserveSource: &isPreserveSource,
				IsFailOpen:       &isFailOpen,
				HealthChecker: &networkloadbalancer.HealthCheckerDetails{
					Protocol: healthProto,
					Port:     &backendPort,
				},
				Backends: []networkloadbalancer.BackendDetails{
					{
						IpAddress: &privateIP,
						TargetId:  &instanceID,
						Port:      &backendPort,
						Weight:    &weight,
					},
				},
			},
		})
		if err != nil && !strings.Contains(err.Error(), "already exists") {
			return fmt.Errorf("failed to create backend set %s: %w", bsName, err)
		}
		if err == nil {
			// 创建请求已受理不代表生效：work request 失败必须上抛，不能把 binding 置为 enabled
			if waitErr := s.waitForWorkRequest(ctx, nlbClient, bsResp.OpcWorkRequestId); waitErr != nil {
				return fmt.Errorf("backend set %s 创建未成功: %w", bsName, waitErr)
			}
		}

		// 2. 创建 Listener
		lsResp, err := nlbClient.CreateListener(ctx, networkloadbalancer.CreateListenerRequest{
			NetworkLoadBalancerId: &nlbID,
			CreateListenerDetails: networkloadbalancer.CreateListenerDetails{
				Name:                  &lsName,
				DefaultBackendSetName: &bsName,
				Protocol:              protocol,
				Port:                  &listenPort,
			},
		})
		if err != nil && !strings.Contains(err.Error(), "already exists") {
			return fmt.Errorf("failed to create listener %s: %w", lsName, err)
		}
		if err == nil {
			if waitErr := s.waitForWorkRequest(ctx, nlbClient, lsResp.OpcWorkRequestId); waitErr != nil {
				return fmt.Errorf("listener %s 创建未成功: %w", lsName, waitErr)
			}
		}
	}

	return nil
}

// removeInstanceEndpoints 删除某实例在共享 NLB 上的 Listener 与 BackendSet（按实例短哈希匹配名称）。
// 必须先删 Listener 再删 BackendSet；删除请求的 work request 失败会作为错误返回，不做静默忽略。
func (s *Bandwidth500Service) removeInstanceEndpoints(ctx context.Context, nlbClient networkloadbalancer.NetworkLoadBalancerClient, nlbID, instanceID string) error {
	detail, err := nlbClient.GetNetworkLoadBalancer(ctx, networkloadbalancer.GetNetworkLoadBalancerRequest{
		NetworkLoadBalancerId: &nlbID,
	})
	if err != nil {
		if isNotFoundError(err) {
			return nil // NLB 已不存在，无需清理
		}
		return fmt.Errorf("failed to get NLB %s: %w", nlbID, ClassifyOCIError(err))
	}

	instHash := shortInstanceHash(instanceID)
	var errs []error

	listenerNames := make([]string, 0, len(detail.Listeners))
	for name := range detail.Listeners {
		if strings.Contains(name, instHash) {
			listenerNames = append(listenerNames, name)
		}
	}
	sort.Strings(listenerNames)
	for _, name := range listenerNames {
		listenerName := name
		resp, delErr := nlbClient.DeleteListener(ctx, networkloadbalancer.DeleteListenerRequest{
			NetworkLoadBalancerId: &nlbID,
			ListenerName:          &listenerName,
		})
		if delErr != nil {
			if isNotFoundError(delErr) {
				continue
			}
			errs = append(errs, fmt.Errorf("failed to delete listener %s: %w", name, delErr))
			continue
		}
		if waitErr := s.waitForWorkRequest(ctx, nlbClient, resp.OpcWorkRequestId); waitErr != nil {
			errs = append(errs, fmt.Errorf("listener %s 删除未成功: %w", name, waitErr))
		}
	}

	backendSetNames := make([]string, 0, len(detail.BackendSets))
	for name := range detail.BackendSets {
		if strings.Contains(name, instHash) {
			backendSetNames = append(backendSetNames, name)
		}
	}
	sort.Strings(backendSetNames)
	for _, name := range backendSetNames {
		backendSetName := name
		resp, delErr := nlbClient.DeleteBackendSet(ctx, networkloadbalancer.DeleteBackendSetRequest{
			NetworkLoadBalancerId: &nlbID,
			BackendSetName:        &backendSetName,
		})
		if delErr != nil {
			if isNotFoundError(delErr) {
				continue
			}
			errs = append(errs, fmt.Errorf("failed to delete backend set %s: %w", name, delErr))
			continue
		}
		if waitErr := s.waitForWorkRequest(ctx, nlbClient, resp.OpcWorkRequestId); waitErr != nil {
			errs = append(errs, fmt.Errorf("backend set %s 删除未成功: %w", name, waitErr))
		}
	}

	return errors.Join(errs...)
}

// deleteNlbIfUnused 删除已无其它 enabled 成员的受管 NLB。
// allowShared 为 false 时不删共享池 NLB（池由池生命周期管理，实例终止只释放成员）。
func (s *Bandwidth500Service) deleteNlbIfUnused(ctx context.Context, nlbClient networkloadbalancer.NetworkLoadBalancerClient, nlbID, instanceID string, allowShared bool) error {
	var otherMembers int64
	database.GetDB().Model(&models.Bandwidth500Binding{}).
		Where("nlb_id = ? AND instance_id != ? AND status = ?", nlbID, instanceID, StatusEnabled).
		Count(&otherMembers)
	if otherMembers > 0 {
		return nil
	}

	detail, err := nlbClient.GetNetworkLoadBalancer(ctx, networkloadbalancer.GetNetworkLoadBalancerRequest{
		NetworkLoadBalancerId: &nlbID,
	})
	if err != nil {
		if isNotFoundError(err) {
			s.deletePoolRecord(nlbID)
			return nil
		}
		return fmt.Errorf("failed to get NLB %s: %w", nlbID, ClassifyOCIError(err))
	}

	tags := detail.FreeformTags
	if tags == nil || tags[tagManagedKey] != tagManagedVal || tags[tagFeatureKey] != tagFeatureVal {
		return nil // 非面板受管资源，绝不删除
	}
	if !allowShared && tags[tagModeKey] == ModeSharedPorts {
		return nil
	}
	if tags[tagInstanceKey] != "" {
		if tags[tagInstanceKey] != instanceID {
			return nil // 属于其它实例
		}
	} else {
		// 无实例标签的受管 NLB：只有确认所有监听器都属于该实例时才删除
		instHash := shortInstanceHash(instanceID)
		for name := range detail.Listeners {
			if !strings.Contains(name, instHash) {
				return nil
			}
		}
	}

	if _, err := nlbClient.DeleteNetworkLoadBalancer(ctx, networkloadbalancer.DeleteNetworkLoadBalancerRequest{
		NetworkLoadBalancerId: &nlbID,
	}); err != nil && !isNotFoundError(err) {
		return fmt.Errorf("failed to delete NLB %s: %w", nlbID, ClassifyOCIError(err))
	}
	s.deletePoolRecord(nlbID)
	return nil
}

// ensureNatRouteTable 创建或复用带 NAT 默认出口的受管路由表（保留原有效规则）
func (s *Bandwidth500Service) ensureNatRouteTable(ctx context.Context, vnClient core.VirtualNetworkClient, compartmentID, vcnID, natGatewayID string) (string, error) {
	// 查询是否已有指向该 NAT 的受管路由表
	rtResp, err := vnClient.ListRouteTables(ctx, core.ListRouteTablesRequest{
		CompartmentId:  &compartmentID,
		VcnId:          &vcnID,
		LifecycleState: core.RouteTableLifecycleStateAvailable,
	})
	if err == nil {
		for _, rt := range rtResp.Items {
			for _, rule := range rt.RouteRules {
				if rule.NetworkEntityId != nil && *rule.NetworkEntityId == natGatewayID &&
					rule.Destination != nil && *rule.Destination == "0.0.0.0/0" {
					return *rt.Id, nil
				}
			}
		}
	}

	// 创建新路由表
	rtName := "oci-panel-nat-route"
	destination := "0.0.0.0/0"
	createRtResp, err := vnClient.CreateRouteTable(ctx, core.CreateRouteTableRequest{
		CreateRouteTableDetails: core.CreateRouteTableDetails{
			CompartmentId: &compartmentID,
			VcnId:         &vcnID,
			DisplayName:   &rtName,
			FreeformTags: map[string]string{
				tagManagedKey: tagManagedVal,
				tagFeatureKey: tagFeatureVal,
			},
			RouteRules: []core.RouteRule{
				{
					Destination:     &destination,
					NetworkEntityId: &natGatewayID,
					DestinationType: core.RouteRuleDestinationTypeCidrBlock,
				},
			},
		},
	})
	if err != nil {
		return "", err
	}

	rtID := *createRtResp.Id
	timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	for {
		select {
		case <-timeoutCtx.Done():
			return "", fmt.Errorf("timeout waiting for route table to become available")
		default:
		}
		rResp, err := vnClient.GetRouteTable(timeoutCtx, core.GetRouteTableRequest{RtId: &rtID})
		if err == nil && rResp.LifecycleState == core.RouteTableLifecycleStateAvailable {
			break
		}
		time.Sleep(2 * time.Second)
	}

	return rtID, nil
}

// DisableRequest 关闭请求
type DisableRequest struct {
	InstanceID  string `json:"instanceId"`
	RetainNatGw *bool  `json:"retainNatGw"` // 默认 true
	RetainNlb   *bool  `json:"retainNlb"`   // 默认 true
}

// Disable500MbpsOrchestrated 安全解绑单台实例，绝不高危清空全 VCN 路由或删除共享资源
func (s *Bandwidth500Service) Disable500MbpsOrchestrated(ctx context.Context, user *models.OciUser, req DisableRequest) error {
	// 默认保留资源，防止误删共享 NAT / NLB
	retainNatGw := true
	if req.RetainNatGw != nil {
		retainNatGw = *req.RetainNatGw
	}
	retainNlb := true
	if req.RetainNlb != nil {
		retainNlb = *req.RetainNlb
	}

	instance, err := s.ociService.GetInstanceById(user, req.InstanceID)
	if err != nil {
		return fmt.Errorf("failed to get instance: %w", err)
	}

	vnic, _, err := s.GetPrimaryVnicAndIP(ctx, user, req.InstanceID)
	if err != nil {
		return fmt.Errorf("failed to get primary VNIC: %w", err)
	}

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return fmt.Errorf("failed to get virtual network client: %w", err)
	}
	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: vnic.SubnetId})
	if err != nil {
		return fmt.Errorf("failed to get subnet: %w", err)
	}
	vcnID := *subnetResp.VcnId

	// 取得物理作用域锁
	lock := s.getVcnLock(user.OciTenantID, user.OciRegion, vcnID)
	lock.Lock()
	defer lock.Unlock()

	// 查询 DB 绑定
	var binding models.Bandwidth500Binding
	hasBinding := database.GetDB().Where("instance_id = ?", req.InstanceID).First(&binding).Error == nil

	// 1. 恢复 VNIC 路由表与 SkipSourceDestCheck
	var targetRtID *string
	skipCheck := false

	if hasBinding && binding.OriginalSnapshot != "" {
		var snapshot models.Bandwidth500OriginalSnapshot
		if err := json.Unmarshal([]byte(binding.OriginalSnapshot), &snapshot); err == nil {
			targetRtID = snapshot.RouteTableID
			if snapshot.SkipSourceDestCheck != nil {
				skipCheck = *snapshot.SkipSourceDestCheck
			}
		}
	}

	// 如果没有原始快照（如历史遗留实例），先读 VNIC 再读子网，取子网路由表恢复，禁止用空字符串覆盖
	restoreRtID, err := s.resolveRestoreRouteTableID(ctx, vnClient, vnic, targetRtID)
	if err != nil {
		return s.markBindingRepairRequired(&binding, hasBinding, fmt.Errorf("failed to resolve restore route table: %w", err))
	}

	// 更新 VNIC：一并恢复路由表与 SkipSourceDestCheck；失败不得把 binding 置为 disabled
	if _, err := vnClient.UpdateVnic(ctx, core.UpdateVnicRequest{
		VnicId: vnic.Id,
		UpdateVnicDetails: core.UpdateVnicDetails{
			SkipSourceDestCheck: &skipCheck,
			RouteTableId:        &restoreRtID,
		},
	}); err != nil {
		return s.markBindingRepairRequired(&binding, hasBinding, fmt.Errorf("failed to restore VNIC route table: %w", err))
	}

	// 2. 解除 NLB 上的本实例端口映射与后端
	nlbClient, err := s.ociService.GetNetworkLoadBalancerClient(user)
	if err != nil {
		return s.markBindingRepairRequired(&binding, hasBinding, fmt.Errorf("failed to get NLB client: %w", err))
	}

	nlbID := ""
	if hasBinding && binding.NlbID != "" {
		nlbID = binding.NlbID
	} else {
		// 查找该实例的旧受管 NLB
		listResp, listErr := nlbClient.ListNetworkLoadBalancers(ctx, networkloadbalancer.ListNetworkLoadBalancersRequest{
			CompartmentId:  instance.CompartmentId,
			LifecycleState: networkloadbalancer.ListNetworkLoadBalancersLifecycleStateActive,
		})
		if listErr == nil && listResp.NetworkLoadBalancerCollection.Items != nil {
			for _, n := range listResp.NetworkLoadBalancerCollection.Items {
				if isManagedNlbForInstance(n.FreeformTags, req.InstanceID) {
					nlbID = *n.Id
					break
				}
			}
		}
	}

	if nlbID != "" {
		// 删除本实例专属的 Listener 与 BackendSet；work request 失败必须保留 repair-required
		if err := s.removeInstanceEndpoints(ctx, nlbClient, nlbID, req.InstanceID); err != nil {
			return s.markBindingRepairRequired(&binding, hasBinding, fmt.Errorf("failed to remove NLB endpoints: %w", err))
		}

		// 如果允许清理 NLB (!retainNlb)，仅在无其它实例引用且无外部监听器时删除
		if !retainNlb {
			if err := s.deleteNlbIfUnused(ctx, nlbClient, nlbID, req.InstanceID, true); err != nil {
				log.Printf("Warning: failed to delete unused NLB %s for instance %s: %v", nlbID, req.InstanceID, err)
			}
		}
	}

	// 3. 安全清理 NAT 网关（仅当 !retainNatGw 且该 NAT 为 created 且无任何其他绑定使用时）
	if !retainNatGw && hasBinding && binding.NatGatewayID != "" {
		var activeBindings int64
		database.GetDB().Model(&models.Bandwidth500Binding{}).
			Where("nat_gateway_id = ? AND instance_id != ? AND status = ?", binding.NatGatewayID, req.InstanceID, StatusEnabled).
			Count(&activeBindings)

		if activeBindings == 0 {
			var res models.Bandwidth500Resource
			if err := database.GetDB().Where("ocid = ?", binding.NatGatewayID).First(&res).Error; err == nil {
				if res.CanDelete && res.Origin == OriginCreated {
					_, _ = vnClient.DeleteNatGateway(ctx, core.DeleteNatGatewayRequest{
						NatGatewayId: &binding.NatGatewayID,
					})
				}
			}
		}
	}

	// 4. 更新数据库状态为 disabled
	if hasBinding {
		binding.Status = StatusDisabled
		binding.LastError = ""
		binding.ObservedHealth = "unknown"
		_ = database.GetDB().Save(&binding).Error

		// ELB 已无任何成员时回池，供下台实例直接分配
		s.releasePoolNlb(binding.NlbID)
	}

	return nil
}

// resolveRestoreRouteTableID 计算关闭时应恢复的 VNIC 路由表 ID：
// 优先使用开启前的快照；快照缺失（历史绑定）时重新读 VNIC 再读子网，回落到子网路由表。
// 绝不允许返回空字符串——向 OCI 传空 routeTableId 会清空 VNIC 级路由。
func (s *Bandwidth500Service) resolveRestoreRouteTableID(ctx context.Context, vnClient core.VirtualNetworkClient, vnic *core.Vnic, snapshotRtID *string) (string, error) {
	if snapshotRtID != nil && strings.TrimSpace(*snapshotRtID) != "" {
		return *snapshotRtID, nil
	}
	if vnic == nil || vnic.Id == nil || *vnic.Id == "" {
		return "", fmt.Errorf("缺少 VNIC 信息，无法确定可恢复的路由表")
	}

	freshVnic := vnic
	if vnicResp, err := vnClient.GetVnic(ctx, core.GetVnicRequest{VnicId: vnic.Id}); err == nil {
		freshVnic = &vnicResp.Vnic
	} else {
		log.Printf("resolveRestoreRouteTableID: 读取 VNIC %s 失败，使用已有信息: %v", *vnic.Id, err)
	}
	if freshVnic.SubnetId == nil || *freshVnic.SubnetId == "" {
		return "", fmt.Errorf("VNIC %s 未关联子网，无法确定可恢复的路由表", derefString(freshVnic.Id))
	}

	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: freshVnic.SubnetId})
	if err != nil {
		return "", fmt.Errorf("failed to get subnet %s: %w", *freshVnic.SubnetId, ClassifyOCIError(err))
	}
	if subnetResp.RouteTableId == nil || *subnetResp.RouteTableId == "" {
		return "", fmt.Errorf("子网 %s 未返回路由表，禁止用空值覆盖 VNIC 路由", *freshVnic.SubnetId)
	}
	return *subnetResp.RouteTableId, nil
}

// markBindingRepairRequired 记录失败原因并保留绑定（不置 disabled），让状态页可见并允许重试。
func (s *Bandwidth500Service) markBindingRepairRequired(binding *models.Bandwidth500Binding, hasBinding bool, cause error) error {
	if cause == nil {
		return nil
	}
	classified := ClassifyOCIError(cause)
	if hasBinding && binding != nil && binding.ID != "" {
		binding.Status = StatusRepairRequired
		binding.LastError = classified.Error()
		binding.ObservedHealth = "unhealthy"
		_ = database.GetDB().Save(binding).Error
	}
	return cause
}

// MigrateLegacyRequest 原地迁移旧独享 NLB 为共享模式请求
type MigrateLegacyRequest struct {
	InstanceID string                        `json:"instanceId"`
	SSHPort    int                           `json:"sshPort"`
	Mappings   []models.Bandwidth500Endpoint `json:"mappings"`
}

// MigrateLegacyNlbToShared 将第一台历史单实例全端口 NLB 原地改造为受管共享池（保留 NLB OCID 与公网 IP）
func (s *Bandwidth500Service) MigrateLegacyNlbToShared(ctx context.Context, user *models.OciUser, req MigrateLegacyRequest) error {
	vnic, _, err := s.GetPrimaryVnicAndIP(ctx, user, req.InstanceID)
	if err != nil {
		return fmt.Errorf("failed to get primary VNIC: %w", err)
	}

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return err
	}
	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: vnic.SubnetId})
	if err != nil {
		return err
	}
	vcnID := *subnetResp.VcnId

	lock := s.getVcnLock(user.OciTenantID, user.OciRegion, vcnID)
	lock.Lock()
	defer lock.Unlock()

	return s.migrateLegacyNlbToSharedLocked(ctx, user, req)
}

func (s *Bandwidth500Service) migrateLegacyNlbToSharedLocked(ctx context.Context, user *models.OciUser, req MigrateLegacyRequest) error {
	req.SSHPort = normalizeBandwidth500SSHPort(req.SSHPort)

	instance, err := s.ociService.GetInstanceById(user, req.InstanceID)
	if err != nil {
		return fmt.Errorf("failed to get instance: %w", err)
	}

	vnic, privateIP, err := s.GetPrimaryVnicAndIP(ctx, user, req.InstanceID)
	if err != nil {
		return fmt.Errorf("failed to get primary VNIC: %w", err)
	}

	vnClient, err := s.ociService.GetVirtualNetworkClient(user)
	if err != nil {
		return err
	}
	subnetResp, err := vnClient.GetSubnet(ctx, core.GetSubnetRequest{SubnetId: vnic.SubnetId})
	if err != nil {
		return err
	}
	vcnID := *subnetResp.VcnId
	compartmentID := *instance.CompartmentId

	nlbClient, err := s.ociService.GetNetworkLoadBalancerClient(user)
	if err != nil {
		return err
	}

	// 寻找带旧受管标签的 NLB
	listResp, err := nlbClient.ListNetworkLoadBalancers(ctx, networkloadbalancer.ListNetworkLoadBalancersRequest{
		CompartmentId:  &compartmentID,
		LifecycleState: networkloadbalancer.ListNetworkLoadBalancersLifecycleStateActive,
	})
	if err != nil || listResp.NetworkLoadBalancerCollection.Items == nil {
		return fmt.Errorf("failed to list network load balancers: %w", err)
	}

	var targetNlb *networkloadbalancer.NetworkLoadBalancerSummary
	for _, n := range listResp.NetworkLoadBalancerCollection.Items {
		if isManagedNlbForInstance(n.FreeformTags, req.InstanceID) {
			targetNlb = &n
			break
		}
	}

	if targetNlb == nil {
		return fmt.Errorf("未找到实例 %s 对应的旧受管网络负载均衡器", req.InstanceID)
	}

	nlbID := *targetNlb.Id
	// 迁移前必须校验目标 NLB 的 VCN 与请求实例 VCN 一致，避免跨 VCN 后端指向不可达
	if _, err := s.fetchNlbSameVcn(ctx, vnClient, nlbClient, nlbID, vcnID); err != nil {
		return fmt.Errorf("迁移目标 NLB 校验失败: %w", err)
	}
	if len(req.Mappings) == 0 {
		req.Mappings = []models.Bandwidth500Endpoint{
			{
				ID:          "ssh",
				Protocol:    "TCP",
				ListenPort:  22,
				BackendPort: req.SSHPort,
			},
		}
	}

	// 1. 为第一台创建显式端口 BackendSet 与 Listener
	err = s.ensureInstanceEndpoints(ctx, nlbClient, nlbID, req.InstanceID, privateIP, req.Mappings)
	if err != nil {
		return fmt.Errorf("failed to add shared endpoints: %w", err)
	}

	// 2. 移除旧的通配 listener1 与 backend1（若存在）；work request 失败必须中止，否则共享池端口会被通配监听器抢占
	delLsResp, err := nlbClient.DeleteListener(ctx, networkloadbalancer.DeleteListenerRequest{
		NetworkLoadBalancerId: &nlbID,
		ListenerName:          stringPtr("listener1"),
	})
	if err != nil && !isNotFoundError(err) {
		return fmt.Errorf("failed to delete legacy listener listener1: %w", err)
	}
	if err == nil {
		if waitErr := s.waitForWorkRequest(ctx, nlbClient, delLsResp.OpcWorkRequestId); waitErr != nil {
			return fmt.Errorf("legacy listener listener1 删除未成功: %w", waitErr)
		}
	}

	delBsResp, err := nlbClient.DeleteBackendSet(ctx, networkloadbalancer.DeleteBackendSetRequest{
		NetworkLoadBalancerId: &nlbID,
		BackendSetName:        stringPtr("backend1"),
	})
	if err != nil && !isNotFoundError(err) {
		return fmt.Errorf("failed to delete legacy backend set backend1: %w", err)
	}
	if err == nil {
		if waitErr := s.waitForWorkRequest(ctx, nlbClient, delBsResp.OpcWorkRequestId); waitErr != nil {
			return fmt.Errorf("legacy backend set backend1 删除未成功: %w", waitErr)
		}
	}

	// 3. 更新 NLB 标签为共享池受管标签
	poolID := s.poolIDForVcn(vcnID)
	sharedTags := map[string]string{
		tagManagedKey: tagManagedVal,
		tagFeatureKey: tagFeatureVal,
		tagSchemaKey:  tagSchemaVal,
		tagModeKey:    ModeSharedPorts,
		tagPoolKey:    poolID,
	}

	_, err = nlbClient.UpdateNetworkLoadBalancer(ctx, networkloadbalancer.UpdateNetworkLoadBalancerRequest{
		NetworkLoadBalancerId: &nlbID,
		UpdateNetworkLoadBalancerDetails: networkloadbalancer.UpdateNetworkLoadBalancerDetails{
			FreeformTags: sharedTags,
		},
	})
	if err != nil {
		log.Printf("Warning: failed to update NLB freeform tags to shared pool: %v", err)
	}

	// 4. 持久化第一台的 binding 为 shared-ports
	pubIP := getPublicIPFromNlbAddresses(targetNlb.IpAddresses)
	epBytes, _ := json.Marshal(req.Mappings)

	var binding models.Bandwidth500Binding
	database.GetDB().Where("instance_id = ?", req.InstanceID).First(&binding)
	binding.InstanceID = req.InstanceID
	binding.UserID = user.ID
	binding.TenantID = user.OciTenantID
	binding.Region = user.OciRegion
	binding.VcnID = vcnID
	binding.Mode = ModeSharedPorts
	binding.SSHPort = req.SSHPort
	binding.VnicID = *vnic.Id
	binding.PrivateIP = privateIP
	binding.NlbID = nlbID
	binding.ObservedIP = pubIP
	binding.TargetEndpoints = string(epBytes)
	binding.Status = StatusEnabled
	binding.LastError = ""
	binding.ObservedHealth = "healthy"
	_ = database.GetDB().Save(&binding).Error

	// 登记该 NLB 为共享资源
	s.registerResource("network_load_balancer", nlbID, user.OciTenantID, user.OciRegion, compartmentID, vcnID, poolID, OriginAdopted, true)

	return nil
}

// Reset500MbpsStatus 清除实例的 500Mbps 异常状态或失败记录。
// 实例已不存在（已终止/404）时允许直接释放，避免绑定永远卡在 enabled/enabling。
func (s *Bandwidth500Service) Reset500MbpsStatus(ctx context.Context, user *models.OciUser, instanceID string) error {
	var binding models.Bandwidth500Binding
	if err := database.GetDB().Where("instance_id = ?", instanceID).First(&binding).Error; err != nil {
		return nil // 无记录，无需重置
	}

	// 仅当实例仍存在时才做状态约束；实例已消失时任何残留绑定都应可释放
	if s.instanceGone(user, instanceID) {
		// 实例已不存在：走统一清理（删监听器/后端、独享 NLB 无成员时删除、释放绑定），失败仅记录，不阻断释放
		if cleanupErr := s.CleanupForInstance(ctx, user, instanceID); cleanupErr != nil {
			log.Printf("Reset500MbpsStatus: 实例 %s 已不存在，云上资源清理未完成: %v", instanceID, cleanupErr)
		}
		return nil
	}

	// 如果正在开启或迁移中，允许在同一租约窗口内拒绝重复操作；
	// 超过租约的中间状态视为进程中断残留，允许继续重置，避免永久卡死。
	if isBandwidth500InProgress(binding.Status) {
		if !isBandwidth500BindingStale(&binding, time.Now()) {
			return fmt.Errorf("当前操作正在进行中 (%s)，请稍后再试", binding.Status)
		}
		log.Printf("Reset500MbpsStatus: 实例 %s 的 %s 状态已超过 %s，视为中断残留，继续重置", instanceID, binding.Status, bandwidth500StaleAfter)
	}

	// 如果处于已正常启用状态，提示通过关闭流程处理
	if binding.Status == StatusEnabled {
		return fmt.Errorf("当前 500Mbps 已正常启用，若要停止请使用「关闭 500Mbps」功能")
	}

	// 删除异常或失败的绑定记录，恢复干净状态
	if err := database.GetDB().Delete(&binding).Error; err != nil {
		return fmt.Errorf("failed to reset binding: %w", err)
	}
	s.releasePoolNlb(binding.NlbID)

	return nil
}

// instanceGone 判断实例是否已不存在（404）。无法判定时返回 false，保持保守行为。
func (s *Bandwidth500Service) instanceGone(user *models.OciUser, instanceID string) bool {
	if s.ociService == nil || user == nil || instanceID == "" {
		return false
	}
	if _, err := s.ociService.GetInstanceById(user, instanceID); err != nil {
		return isNotFoundError(err)
	}
	return false
}

// CleanupForInstance 实例终止后的 500Mbps 绑定清理：
// 删除实例专属 Listener/BackendSet，独享 NLB 在无其它成员时删除，云端清理成功后才移除本地绑定并释放池成员。
// 实例已不存在（404）也能执行；云上清理失败会保留绑定并标记 repair-required，返回错误供调用方记录/重试。
func (s *Bandwidth500Service) CleanupForInstance(ctx context.Context, user *models.OciUser, instanceID string) error {
	if user == nil || instanceID == "" {
		return nil
	}

	var binding models.Bandwidth500Binding
	if err := database.GetDB().Where("instance_id = ?", instanceID).First(&binding).Error; err != nil {
		return nil // 没有 500Mbps 绑定，无需清理
	}

	var errs []error
	nlbID := binding.NlbID

	if nlbID != "" {
		if s.ociService == nil {
			errs = append(errs, fmt.Errorf("OCI service 未初始化，跳过 NLB 清理"))
		} else if nlbClient, err := s.ociService.GetNetworkLoadBalancerClient(user); err != nil {
			errs = append(errs, fmt.Errorf("failed to get NLB client: %w", err))
		} else {
			if err := s.removeInstanceEndpoints(ctx, nlbClient, nlbID, instanceID); err != nil {
				errs = append(errs, err)
			}
			// 共享池 NLB 不随实例终止删除，仅释放成员
			if binding.Mode != ModeSharedPorts {
				if err := s.deleteNlbIfUnused(ctx, nlbClient, nlbID, instanceID, false); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}

	// 云端清理未全部成功时保留本地绑定并标记 repair-required：
	// 共享 NLB 上可能仍残留 listener/backendset，删除记录会让后续无法自动清理。
	// 实例已不存在（404）的错误已由 removeInstanceEndpoints/deleteNlbIfUnused 容忍。
	if len(errs) > 0 {
		return s.markBindingRepairRequired(&binding, true, errors.Join(errs...))
	}

	// 只有云端清理成功后才删除本地绑定并释放池成员。
	if err := database.GetDB().Delete(&binding).Error; err != nil {
		return fmt.Errorf("failed to delete binding: %w", err)
	}
	s.releasePoolNlb(nlbID)

	return nil
}

// CleanupBandwidth500ForUser 供控制器在实例终止成功后调用：按用户加载并清理该实例的 500Mbps 绑定。
// 定义在此文件是为了把 500Mbps 清理逻辑收拢在带宽模块内（实例服务无需感知 NLB/池细节）。
func (s *InstanceService) CleanupBandwidth500ForUser(ctx context.Context, userID, instanceID string) error {
	var user models.OciUser
	if err := database.GetDB().Where("id = ?", userID).First(&user).Error; err != nil {
		return fmt.Errorf("user not found: %w", err)
	}
	if s.ociService == nil {
		return nil
	}
	return GetBandwidth500Service(s.ociService).CleanupForInstance(ctx, &user, instanceID)
}

// 辅助方法
func (s *Bandwidth500Service) waitForNlbActiveAndPublicIP(ctx context.Context, nlbClient networkloadbalancer.NetworkLoadBalancerClient, nlbID string) (string, error) {
	timeoutCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	for {
		select {
		case <-timeoutCtx.Done():
			return "", fmt.Errorf("timeout waiting for NLB %s to become active", nlbID)
		default:
		}

		nlbResp, err := nlbClient.GetNetworkLoadBalancer(timeoutCtx, networkloadbalancer.GetNetworkLoadBalancerRequest{
			NetworkLoadBalancerId: &nlbID,
		})
		if err == nil && nlbResp.LifecycleState == networkloadbalancer.LifecycleStateActive {
			pubIP := getPublicIPFromNlbAddresses(nlbResp.IpAddresses)
			if pubIP != "" {
				return pubIP, nil
			}
		}

		time.Sleep(3 * time.Second)
	}
}

func (s *Bandwidth500Service) registerResource(resType, ocid, tenantID, region, compartmentID, vcnID, poolID, origin string, canDelete bool) {
	var res models.Bandwidth500Resource
	database.GetDB().Where("ocid = ?", ocid).First(&res)
	if res.ID == "" {
		res.ID = uuid.New().String()
	}
	res.ResourceType = resType
	res.Ocid = ocid
	res.TenantID = tenantID
	res.Region = region
	res.ResourceCompartmentID = compartmentID
	res.VcnID = vcnID
	res.PoolID = poolID
	res.Origin = origin
	res.CanDelete = canDelete
	res.State = "active"
	res.Version = 2
	_ = database.GetDB().Save(&res).Error
}

func getPublicIPFromNlbAddresses(addresses []networkloadbalancer.IpAddress) string {
	for _, ip := range addresses {
		if ip.IpAddress != nil && !isPrivateIP(*ip.IpAddress) {
			return *ip.IpAddress
		}
	}
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
