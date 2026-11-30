package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"path/filepath"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/adiecho/oci-panel/internal/services"
	"github.com/gin-gonic/gin"
)

// oci_controller_resource.go — 单个配置的资源读取：配置详情、租户信息、实例/卷/VCN 列表、缓存刷新。
// 这些 handler 共享 GetResourceRequest 与「先读数据库缓存、未命中再实时拉取」的统一模式。

type GetConfigDetailsRequest struct {
	ConfigID string `json:"configId" binding:"required"`
}

func (oc *OciController) GetConfigDetails(c *gin.Context) {
	var req GetConfigDetailsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	details := models.OciConfigDetails{
		UserID:     user.ID,
		Username:   user.Username,
		TenantID:   user.OciTenantID,
		TenantName: user.TenantName,
		KeyPath:    filepath.Base(user.OciKeyPath),
		Region:     user.OciRegion,
		CreateTime: user.CreateTime.Format("2006-01-02 15:04:05"),
		Instances:  []models.InstanceInfo{},
		Volumes:    []models.VolumeInfo{},
		VCNs:       []models.VCNInfo{},
	}

	c.JSON(http.StatusOK, models.SuccessResponse(details, "Success"))
}

type GetResourceRequest struct {
	ConfigID   string `json:"configId" binding:"required"`
	ClearCache bool   `json:"clearCache"`
}

// refreshCache 同步重建缓存。只有调用方请求的资源刷新失败时才返回错误，
// 避免某类资源（如 VCN）权限不足拖垮实例列表。
func (oc *OciController) refreshCache(c *gin.Context, configID, resource string) bool {
	err := oc.schedulerService.UpdateConfigCache(configID)
	if err == nil {
		return true
	}
	var ce *services.CacheRefreshError
	if errors.As(err, &ce) {
		if e, ok := ce.Failures[resource]; ok {
			c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "刷新缓存失败: "+e.Error()))
			return false
		}
		log.Printf("缓存刷新部分失败 config=%s: %v", configID, err)
		return true
	}
	c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "刷新缓存失败: "+err.Error()))
	return false
}

// GetConfigInstances 获取配置的实例列表
func (oc *OciController) GetConfigInstances(c *gin.Context) {
	var req GetResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	// 如果需要刷新缓存，先更新
	if req.ClearCache && !oc.refreshCache(c, req.ConfigID, "instances") {
		return
	}

	bwService := services.GetBandwidth500Service(oc.ociService)
	ctx := context.Background()

	// 尝试从数据库缓存获取
	if oc.schedulerService.IsCacheEnabled() {
		cache, err := oc.schedulerService.GetConfigCache(req.ConfigID)
		if err == nil && cache.InstancesData != "" {
			var instances []models.InstanceInfo
			if json.Unmarshal([]byte(cache.InstancesData), &instances) == nil {
				// 附加同源状态摘要，确保旧缓存缺少 bandwidth500 字段时补全
				instances = bwService.DecorateInstances(ctx, &user, instances)
				c.JSON(http.StatusOK, models.SuccessResponse(instances, "Success (cached)"))
				return
			}
		}
	}

	compartmentId := user.OciTenantID

	instances := []models.InstanceInfo{}
	instanceList, err := oc.ociService.ListInstances(ctx, &user, compartmentId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	// 并发获取各实例详情（带并发上限），替代此前逐实例串行的 N×(6~8) 往返。
	instances = oc.ociService.GetInstancesDetailsConcurrent(ctx, &user, instanceList)
	// 实时分支统一附加 500Mbps 状态摘要
	instances = bwService.DecorateInstances(ctx, &user, instances)

	c.JSON(http.StatusOK, models.SuccessResponse(instances, "Success"))
}

// GetConfigVolumes 获取配置的存储卷列表
func (oc *OciController) GetConfigVolumes(c *gin.Context) {
	var req GetResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	if req.ClearCache && !oc.refreshCache(c, req.ConfigID, "volumes") {
		return
	}

	// 尝试从数据库缓存获取
	if oc.schedulerService.IsCacheEnabled() {
		cache, err := oc.schedulerService.GetConfigCache(req.ConfigID)
		if err == nil && cache.VolumesData != "" {
			var volumes []models.VolumeInfo
			if json.Unmarshal([]byte(cache.VolumesData), &volumes) == nil {
				c.JSON(http.StatusOK, models.SuccessResponse(volumes, "Success (cached)"))
				return
			}
		}
	}

	// 实时获取
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	ctx := context.Background()
	compartmentId := user.OciTenantID

	volumes, err := oc.ociService.ListBootVolumes(ctx, &user, compartmentId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(volumes, "Success"))
}

// GetConfigVCNs 获取配置的VCN列表
func (oc *OciController) GetConfigVCNs(c *gin.Context) {
	var req GetResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	if req.ClearCache && !oc.refreshCache(c, req.ConfigID, "vcns") {
		return
	}

	// 尝试从数据库缓存获取
	if oc.schedulerService.IsCacheEnabled() {
		cache, err := oc.schedulerService.GetConfigCache(req.ConfigID)
		if err == nil && cache.VcnsData != "" {
			var vcns []models.VCNInfo
			if json.Unmarshal([]byte(cache.VcnsData), &vcns) == nil {
				c.JSON(http.StatusOK, models.SuccessResponse(vcns, "Success (cached)"))
				return
			}
		}
	}

	// 实时获取
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	ctx := context.Background()
	compartmentId := user.OciTenantID

	vcns, err := oc.ociService.ListVCNs(ctx, &user, compartmentId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(vcns, "Success"))
}

// ClearConfigCache 刷新配置的缓存
func (oc *OciController) ClearConfigCache(c *gin.Context) {
	var req GetConfigDetailsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	// 重新获取并更新缓存
	oc.schedulerService.RefreshCacheAsync(req.ConfigID)

	c.JSON(http.StatusOK, models.SuccessResponse(nil, "Cache refresh started"))
}

// GetTenantInfo 获取租户详情
func (oc *OciController) GetTenantInfo(c *gin.Context) {
	var req GetResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	if req.ClearCache && !oc.refreshCache(c, req.ConfigID, "tenant") {
		return
	}

	// 尝试从数据库缓存获取
	if oc.schedulerService.IsCacheEnabled() {
		cache, err := oc.schedulerService.GetConfigCache(req.ConfigID)
		if err == nil && cache.TenantData != "" {
			var tenantInfo models.TenantInfo
			if json.Unmarshal([]byte(cache.TenantData), &tenantInfo) == nil {
				c.JSON(http.StatusOK, models.SuccessResponse(tenantInfo, "Success (cached)"))
				return
			}
		}
	}

	// 实时获取
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	ctx := context.Background()
	tenantInfo, err := oc.ociService.GetTenantInfo(ctx, &user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(tenantInfo, "Success"))
}
