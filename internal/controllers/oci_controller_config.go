package controllers

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/adiecho/oci-panel/internal/util"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// oci_controller_config.go — OCI 配置（账号凭据）的列表/增删改与 API 私钥上传。

type UserPageRequest struct {
	Page     int     `json:"page" binding:"required,min=1"`
	PageSize int     `json:"pageSize" binding:"required,min=1,max=100"`
	Username string  `json:"username"`
	GroupID  *string `json:"groupId"` // nil=全部分组，""=未分组，其余=指定分组
}

type UserPageResponse struct {
	List     []models.OciUserListResponse `json:"list"`
	Total    int64                        `json:"total"`
	Page     int                          `json:"page"`
	PageSize int                          `json:"pageSize"`
}

func (oc *OciController) UserPage(c *gin.Context) {
	var req UserPageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	db := database.GetDB()
	var users []models.OciUser
	var total int64

	query := db.Model(&models.OciUser{})
	if req.Username != "" {
		query = query.Where("username LIKE ?", "%"+req.Username+"%")
	}
	// groupId 显式传入时按分组筛选；空字符串表示未分组（含历史 NULL 行）。
	if req.GroupID != nil {
		if *req.GroupID == "" {
			query = query.Where("(group_id = '' OR group_id IS NULL)")
		} else {
			query = query.Where("group_id = ?", *req.GroupID)
		}
	}

	query.Count(&total)
	offset := (req.Page - 1) * req.PageSize
	query.Order("create_time DESC").Limit(req.PageSize).Offset(offset).Find(&users)

	responseList := make([]models.OciUserListResponse, len(users))

	// 列表页统一从 DB 缓存读取实例数，不发起实时 OCI 调用，确保分页响应始终是毫秒级。
	// 实例数由后台 scheduler 周期刷新；未启用缓存或尚无缓存时显示 0，
	// 用户可通过「详情」页或手动刷新缓存获取最新数据。
	for i, user := range users {
		tenantCreateTime := ""
		if user.TenantCreateTime != nil {
			tenantCreateTime = user.TenantCreateTime.Format("2006-01-02 15:04:05")
		}
		responseList[i] = models.OciUserListResponse{
			ID:               user.ID,
			Username:         user.Username,
			TenantName:       user.TenantName,
			TenantCreateTime: tenantCreateTime,
			OciTenantID:      user.OciTenantID,
			OciRegion:        user.OciRegion,
			Enabled:          user.Enabled,
			CreateTime:       user.CreateTime.Format("2006-01-02 15:04:05"),
			InstanceCount:    0,
			RunningInstances: 0,
		}
		if cache, err := oc.schedulerService.GetConfigCache(user.ID); err == nil {
			responseList[i].InstanceCount = cache.InstanceCount
			responseList[i].RunningInstances = cache.RunningInstances
		}
	}

	// 回填代理绑定信息，列表页直接展示每个配置使用的代理名称。
	proxyIDs := make([]string, 0, len(users))
	groupIDs := make([]string, 0, len(users))
	for i, user := range users {
		responseList[i].ProxyID = user.ProxyID
		if user.ProxyID != "" {
			proxyIDs = append(proxyIDs, user.ProxyID)
		}
		responseList[i].GroupID = user.GroupID
		if user.GroupID != "" {
			groupIDs = append(groupIDs, user.GroupID)
		}
	}
	if len(proxyIDs) > 0 {
		var proxies []models.ProxyConfig
		database.GetDB().Select("id", "name").Where("id IN ?", proxyIDs).Find(&proxies)
		names := make(map[string]string, len(proxies))
		for _, p := range proxies {
			names[p.ID] = p.Name
		}
		for i := range responseList {
			responseList[i].ProxyName = names[responseList[i].ProxyID]
		}
	}
	if len(groupIDs) > 0 {
		var groups []models.OciConfigGroup
		database.GetDB().Select("id", "name").Where("id IN ?", groupIDs).Find(&groups)
		names := make(map[string]string, len(groups))
		for _, g := range groups {
			names[g.ID] = g.Name
		}
		for i := range responseList {
			responseList[i].GroupName = names[responseList[i].GroupID]
		}
	}

	c.JSON(http.StatusOK, models.SuccessResponse(UserPageResponse{
		List:     responseList,
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
	}, "success"))
}

// InlineProxyRequest 添加/编辑配置时手动输入的代理参数。
type InlineProxyRequest struct {
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type AddCfgRequest struct {
	Username       string              `json:"username" binding:"required"`
	TenantName     string              `json:"tenantName" binding:"required"`
	OciTenantID    string              `json:"ociTenantId" binding:"required"`
	OciUserID      string              `json:"ociUserId" binding:"required"`
	OciFingerprint string              `json:"ociFingerprint" binding:"required"`
	OciRegion      string              `json:"ociRegion" binding:"required"`
	OciKeyPath     string              `json:"ociKeyPath" binding:"required"`
	ProxyID        string              `json:"proxyId"`
	Proxy          *InlineProxyRequest `json:"proxy"` // 手动输入代理：验证通过后自动保存并绑定
	GroupID        string              `json:"groupId"`
	Enabled        *bool               `json:"enabled"` // 缺省视为启用，兼容旧版前端
}

// createInlineProxy validates and connectivity-tests a manually entered proxy,
// then persists it as a normal ProxyConfig so the config can bind its ID.
func (oc *OciController) createInlineProxy(ctx context.Context, req *InlineProxyRequest) (*models.ProxyConfig, error) {
	protocol := strings.ToLower(strings.TrimSpace(req.Protocol))
	switch protocol {
	case "http", "https", "socks5", "socks5h":
	case "":
		protocol = "http"
	default:
		return nil, fmt.Errorf("代理协议仅支持 HTTP/HTTPS/SOCKS5")
	}
	if protocol == "socks5h" {
		protocol = "socks5"
	}
	host := strings.TrimSpace(req.Host)
	if host == "" {
		return nil, fmt.Errorf("代理地址不能为空")
	}
	if req.Port < 1 || req.Port > 65535 {
		return nil, fmt.Errorf("代理端口需在 1-65535 之间")
	}

	proxy := &models.ProxyConfig{
		ID:       uuid.New().String(),
		Protocol: protocol,
		Host:     host,
		Port:     req.Port,
		Username: strings.TrimSpace(req.Username),
		Password: req.Password,
		Enabled:  true,
	}
	// 未落库的新代理没有 ID，Test 会按表单参数构建一次性传输层探测。
	probe := *proxy
	probe.ID = ""
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if result := oc.ociService.ProxyService().Test(ctx, &probe, ""); !result.Reachable {
		return nil, fmt.Errorf("代理验证失败: %s", result.Message)
	}

	base := fmt.Sprintf("%s %s:%d", strings.ToUpper(protocol), host, req.Port)
	proxy.Name = base
	for i := 2; ; i++ {
		var count int64
		if err := database.GetDB().Model(&models.ProxyConfig{}).Where("name = ?", proxy.Name).Count(&count).Error; err != nil {
			return nil, fmt.Errorf("保存手动代理失败: %w", err)
		}
		if count == 0 {
			break
		}
		proxy.Name = fmt.Sprintf("%s (%d)", base, i)
	}
	proxy.CreateTime = time.Now()
	proxy.UpdateTime = time.Now()
	if err := database.GetDB().Create(proxy).Error; err != nil {
		return nil, fmt.Errorf("保存手动代理失败: %w", err)
	}
	return proxy, nil
}

func (oc *OciController) AddCfg(c *gin.Context) {
	var req AddCfgRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	keyFilePath, err := util.KeyFilePath(req.OciKeyPath)
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "Invalid private key filename"))
		return
	}

	req.OciTenantID = strings.TrimSpace(req.OciTenantID)
	req.OciUserID = strings.TrimSpace(req.OciUserID)
	req.OciFingerprint = strings.TrimSpace(req.OciFingerprint)
	req.OciRegion = strings.TrimSpace(req.OciRegion)

	// 本地先比对私钥指纹，避免把“指纹与密钥不匹配”误报成远端 401。
	keyBytes, err := os.ReadFile(keyFilePath)
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "凭据校验失败: 无法读取私钥文件"))
		return
	}
	computedFingerprint, err := util.FingerprintFromPrivateKeyPEM(keyBytes)
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "凭据校验失败: "+err.Error()))
		return
	}
	if !util.SameFingerprint(computedFingerprint, req.OciFingerprint) {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, fmt.Sprintf("凭据校验失败: 指纹与私钥不匹配，该私钥的指纹为 %s", computedFingerprint)))
		return
	}

	// 添加配置时可直接指定代理，后续拉取租户信息即经该代理发出。
	// 也支持手动输入代理：先验证连通性，验证通过后保存为代理记录再绑定。
	proxyID := strings.TrimSpace(req.ProxyID)
	if req.Proxy != nil && proxyID != "" {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "请选择已有代理或手动输入代理，二者只能选一"))
		return
	}
	var createdProxy *models.ProxyConfig
	proxySaved := false
	defer func() {
		if createdProxy != nil && !proxySaved {
			database.GetDB().Where("id = ?", createdProxy.ID).Delete(&models.ProxyConfig{})
		}
	}()
	if req.Proxy != nil {
		proxy, err := oc.createInlineProxy(context.Background(), req.Proxy)
		if err != nil {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
			return
		}
		createdProxy = proxy
		proxyID = proxy.ID
	} else if proxyID != "" {
		var proxy models.ProxyConfig
		if err := database.GetDB().Where("id = ?", proxyID).First(&proxy).Error; err != nil {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "代理不存在"))
			return
		}
		if !proxy.Enabled {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "代理已禁用，无法使用"))
			return
		}
	}

	user := models.OciUser{
		ID:             uuid.New().String(),
		Username:       req.Username,
		TenantName:     req.TenantName,
		OciTenantID:    req.OciTenantID,
		OciUserID:      req.OciUserID,
		OciFingerprint: req.OciFingerprint,
		OciRegion:      req.OciRegion,
		OciKeyPath:     req.OciKeyPath,
		ProxyID:        proxyID,
		GroupID:        strings.TrimSpace(req.GroupID),
		Enabled:        true,
		CreateTime:     time.Now(),
	}
	if req.Enabled != nil {
		user.Enabled = *req.Enabled
	}
	if !configGroupExists(user.GroupID) {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "分组不存在"))
		return
	}

	// 先用一次真实请求校验凭据、区域与代理是否可用，避免保存后所有操作才报错。
	ctx := context.Background()
	tenantInfo, err := oc.ociService.GetTenantInfo(ctx, &user)
	if err != nil {
		// 走代理时的传输层失败（如代理返回 Forbidden/超时）单独指出代理，避免误判为凭据错误。
		if oc.ociService.IsProxyTransportError(&user, err) {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(400, oc.ociService.DescribeOCIError(&user, err)))
			return
		}
		msg := "凭据校验失败: " + err.Error()
		if strings.Contains(err.Error(), "Status Code: 401") {
			msg += "（指纹已与私钥匹配，请确认该公钥仍绑定在此用户上，且服务器时间偏差不超过 5 分钟）"
		}
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, msg))
		return
	}
	if tenantInfo == nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "凭据校验失败: 租户信息为空"))
		return
	}
	if tenantInfo.Name != "" {
		user.TenantName = tenantInfo.Name
	}
	if tenantInfo.CreateTime != "" {
		if parsedTime, err := time.Parse("2006-01-02 15:04:05", tenantInfo.CreateTime); err == nil {
			user.TenantCreateTime = &parsedTime
		}
	}

	if err := database.GetDB().Create(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to create user"))
		return
	}
	proxySaved = true
	// GORM 对有 default 标签的零值字段会走数据库默认值，停用状态需显式落库。
	if !user.Enabled {
		if err := database.GetDB().Model(&models.OciUser{}).Where("id = ?", user.ID).Update("enabled", false).Error; err != nil {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to save enabled state"))
			return
		}
	}

	c.JSON(http.StatusOK, models.SuccessResponse(nil, "Configuration added successfully"))
}

type UpdateCfgNameRequest struct {
	ID         string              `json:"id" binding:"required"`
	Username   string              `json:"username" binding:"required"`
	OciKeyPath string              `json:"ociKeyPath"`
	ProxyID    *string             `json:"proxyId"`
	Proxy      *InlineProxyRequest `json:"proxy"` // 手动输入代理：验证通过后自动保存并绑定
	GroupID    *string             `json:"groupId"`
	Enabled    *bool               `json:"enabled"`
}

func (oc *OciController) UpdateCfgName(c *gin.Context) {
	var req UpdateCfgNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	updates := map[string]interface{}{
		"username": req.Username,
	}

	if req.OciKeyPath != "" {
		if _, err := util.KeyFilePath(req.OciKeyPath); err != nil {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "Invalid private key filename"))
			return
		}
		updates["oci_key_path"] = req.OciKeyPath
	}

	// 指针为空表示未提交该字段，保持不变；空字符串表示改为直连。
	var createdProxy *models.ProxyConfig
	proxySaved := false
	defer func() {
		if createdProxy != nil && !proxySaved {
			database.GetDB().Where("id = ?", createdProxy.ID).Delete(&models.ProxyConfig{})
		}
	}()
	if req.Proxy != nil && req.ProxyID != nil && strings.TrimSpace(*req.ProxyID) != "" {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "请选择已有代理或手动输入代理，二者只能选一"))
		return
	}
	if req.Proxy != nil {
		proxy, err := oc.createInlineProxy(c.Request.Context(), req.Proxy)
		if err != nil {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
			return
		}
		createdProxy = proxy
		updates["proxy_id"] = proxy.ID
	} else if req.ProxyID != nil {
		proxyID := strings.TrimSpace(*req.ProxyID)
		if proxyID != "" {
			var proxy models.ProxyConfig
			if err := database.GetDB().Where("id = ?", proxyID).First(&proxy).Error; err != nil {
				c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "代理不存在"))
				return
			}
			// 允许保留已绑定的禁用代理（此时按直连处理），但不允许新绑定禁用代理。
			var current models.OciUser
			database.GetDB().Select("proxy_id").Where("id = ?", req.ID).First(&current)
			if !proxy.Enabled && proxy.ID != current.ProxyID {
				c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "代理已禁用，无法使用"))
				return
			}
		}
		updates["proxy_id"] = proxyID
	}

	// 指针为空表示未提交该字段；空字符串表示移出分组。
	if req.GroupID != nil {
		groupID := strings.TrimSpace(*req.GroupID)
		if !configGroupExists(groupID) {
			c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "分组不存在"))
			return
		}
		updates["group_id"] = groupID
	}

	if req.Enabled != nil {
		updates["enabled"] = *req.Enabled
	}

	if err := database.GetDB().Model(&models.OciUser{}).Where("id = ?", req.ID).Updates(updates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to update"))
		return
	}
	proxySaved = true
	oc.ociService.InvalidateClientCache(req.ID)

	c.JSON(http.StatusOK, models.SuccessResponse(nil, "Updated successfully"))
}

type UpdateCfgEnabledRequest struct {
	ID      string `json:"id" binding:"required"`
	Enabled bool   `json:"enabled"`
}

// UpdateCfgEnabled 切换配置启用状态。停用后后台自动刷新和自动任务不再使用该配置。
func (oc *OciController) UpdateCfgEnabled(c *gin.Context) {
	var req UpdateCfgEnabledRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	result := database.GetDB().Model(&models.OciUser{}).Where("id = ?", req.ID).Update("enabled", req.Enabled)
	if result.Error != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to update enabled state"))
		return
	}
	if result.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, models.ErrorResponse(404, "Configuration not found"))
		return
	}

	msg := "配置已启用"
	if !req.Enabled {
		msg = "配置已停用"
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, msg))
}

type RemoveCfgRequest struct {
	IDs []string `json:"ids" binding:"required"`
}

func (oc *OciController) RemoveCfg(c *gin.Context) {
	var req RemoveCfgRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	var users []models.OciUser
	if err := database.GetDB().Where("id IN ?", req.IDs).Find(&users).Error; err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to query users"))
		return
	}

	keyFailures := 0
	for _, user := range users {
		if user.OciKeyPath == "" {
			continue
		}
		keyPath, err := util.KeyFilePath(user.OciKeyPath)
		if err != nil {
			keyFailures++
			continue
		}
		// 文件不存在视为已清理；其余错误（权限等）要告知用户，不能静默。
		if err := os.Remove(keyPath); err != nil && !os.IsNotExist(err) {
			keyFailures++
			log.Printf("删除密钥文件失败 %s: %v", keyPath, err)
		}
	}

	if err := database.GetDB().Where("id IN ?", req.IDs).Delete(&models.OciUser{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to delete"))
		return
	}
	for _, user := range users {
		oc.ociService.InvalidateClientCache(user.ID)
	}

	msg := "配置已删除"
	if keyFailures > 0 {
		msg = fmt.Sprintf("配置已删除，%d 个密钥文件删除失败", keyFailures)
	}

	c.JSON(http.StatusOK, models.SuccessResponse(nil, msg))
}

func (oc *OciController) UploadKey(c *gin.Context) {
	const maxPrivateKeySize = 1 << 20
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPrivateKeySize)

	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "No file uploaded"))
		return
	}

	if file.Size <= 0 || file.Size > maxPrivateKeySize {
		c.JSON(http.StatusRequestEntityTooLarge, models.ErrorResponse(413, "Private key file is too large"))
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext != ".pem" && ext != ".key" {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "Only .pem or .key files are allowed"))
		return
	}

	keysDir := "./keys"
	if _, err := os.Stat(keysDir); os.IsNotExist(err) {
		if err := os.MkdirAll(keysDir, 0700); err != nil {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to create keys directory"))
			return
		}
	}
	if err := os.Chmod(keysDir, 0700); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to secure keys directory"))
		return
	}

	filename := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	filePath := filepath.Join(keysDir, filename)

	if err := c.SaveUploadedFile(file, filePath); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to save file"))
		return
	}
	if err := os.Chmod(filePath, 0600); err != nil {
		_ = os.Remove(filePath)
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "Failed to secure uploaded file"))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(filename, "File uploaded successfully"))
}
