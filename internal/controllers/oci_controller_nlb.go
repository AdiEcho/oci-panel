package controllers

import (
	"context"
	"net/http"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/adiecho/oci-panel/internal/services"
	"github.com/gin-gonic/gin"
)

// oci_controller_nlb.go — 500Mbps 所用 NLB（OCI 网络负载均衡器）的独立池管理。
// 支持在配置详情里先创建 NLB、之后再分配给实例，避免只能随「开启500Mbps」顺带创建。

// ListNlbPools 列出当前配置纳管的 NLB 池
func (oc *OciController) ListNlbPools(c *gin.Context) {
	var req GetConfigDetailsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	bwService := services.GetBandwidth500Service(oc.ociService)
	pools, err := bwService.ListNlbPools(context.Background(), &user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(pools, "Success"))
}

type CreateNlbPoolRequest struct {
	ConfigID string `json:"configId" binding:"required"`
	VcnId    string `json:"vcnId" binding:"required"`
	SubnetId string `json:"subnetId"`
	NlbName  string `json:"nlbName"`
}

// CreateNlbPool 预建一个受管共享 NLB（不绑定实例）
func (oc *OciController) CreateNlbPool(c *gin.Context) {
	var req CreateNlbPoolRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	bwService := services.GetBandwidth500Service(oc.ociService)
	pool, err := bwService.CreateNlbPool(context.Background(), &user, services.CreatePoolRequest{
		VcnID:    req.VcnId,
		SubnetID: req.SubnetId,
		NlbName:  req.NlbName,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(pool, "NLB 创建成功"))
}

type DeleteNlbPoolRequest struct {
	ConfigID string `json:"configId" binding:"required"`
	NlbId    string `json:"nlbId" binding:"required"`
}

// DeleteNlbPool 删除未被任何实例占用的 NLB
func (oc *OciController) DeleteNlbPool(c *gin.Context) {
	var req DeleteNlbPoolRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	bwService := services.GetBandwidth500Service(oc.ociService)
	if err := bwService.DeleteNlbPool(context.Background(), &user, req.NlbId); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(nil, "NLB 已删除"))
}

type ReclaimNlbPoolRequest struct {
	ConfigID string `json:"configId" binding:"required"`
	NlbId    string `json:"nlbId" binding:"required"`
}

// ReclaimNlbPool 回收归属实例已删除的 NLB：清理残留绑定与监听器，回到待分配状态
func (oc *OciController) ReclaimNlbPool(c *gin.Context) {
	var req ReclaimNlbPoolRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}

	bwService := services.GetBandwidth500Service(oc.ociService)
	if err := bwService.ReclaimNlbPool(context.Background(), &user, req.NlbId); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(nil, "NLB 已回收，可重新分配"))
}
