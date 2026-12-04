package controllers

import (
	"context"
	"net/http"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/gin-gonic/gin"
)

// oci_controller_mysql.go — MySQL HeatWave 管理接口：DB System 与 HeatWave 集群。

type mysqlListRequest struct {
	ConfigID           string `json:"configId" binding:"required"`
	AvailabilityDomain string `json:"availabilityDomain"`
}

func (oc *OciController) ListMysqlDbSystems(c *gin.Context) {
	var req mysqlListRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	items, err := oc.ociService.ListMysqlDbSystems(context.Background(), &user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(items, "Success"))
}

func (oc *OciController) ListMysqlShapes(c *gin.Context) {
	var req mysqlListRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	items, err := oc.ociService.ListMysqlShapes(context.Background(), &user, req.AvailabilityDomain)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(items, "Success"))
}

func (oc *OciController) ListMysqlAvailabilityDomains(c *gin.Context) {
	var req struct {
		ConfigID string `json:"configId" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	items, err := oc.ociService.ListMysqlAvailabilityDomains(context.Background(), &user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(items, "Success"))
}

type mysqlCreateRequest struct {
	ConfigID             string `json:"configId" binding:"required"`
	DisplayName          string `json:"displayName"`
	Description          string `json:"description"`
	ShapeName            string `json:"shapeName" binding:"required"`
	SubnetID             string `json:"subnetId" binding:"required"`
	AvailabilityDomain   string `json:"availabilityDomain"`
	AdminUsername        string `json:"adminUsername" binding:"required"`
	AdminPassword        string `json:"adminPassword" binding:"required"`
	DataStorageSizeInGBs int    `json:"dataStorageSizeInGBs"`
	IsHighlyAvailable    bool   `json:"isHighlyAvailable"`
	MySQLVersion         string `json:"mysqlVersion"`
}

func (oc *OciController) CreateMysqlDbSystem(c *gin.Context) {
	var req mysqlCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	info, err := oc.ociService.CreateMysqlDbSystem(context.Background(), &user, models.MysqlCreateParams{
		DisplayName:          req.DisplayName,
		Description:          req.Description,
		ShapeName:            req.ShapeName,
		SubnetID:             req.SubnetID,
		AvailabilityDomain:   req.AvailabilityDomain,
		AdminUsername:        req.AdminUsername,
		AdminPassword:        req.AdminPassword,
		DataStorageSizeInGBs: req.DataStorageSizeInGBs,
		IsHighlyAvailable:    req.IsHighlyAvailable,
		MySQLVersion:         req.MySQLVersion,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(info, "DB System 创建任务已提交"))
}

type mysqlActionRequest struct {
	ConfigID   string `json:"configId" binding:"required"`
	DbSystemID string `json:"dbSystemId" binding:"required"`
	Action     string `json:"action" binding:"required"`
}

func (oc *OciController) MysqlDbSystemAction(c *gin.Context) {
	var req mysqlActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.MysqlDbSystemAction(context.Background(), &user, req.DbSystemID, req.Action); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "操作已提交"))
}

func (oc *OciController) DeleteMysqlDbSystem(c *gin.Context) {
	var req mysqlActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.DeleteMysqlDbSystem(context.Background(), &user, req.DbSystemID); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "删除任务已提交"))
}

type mysqlHeatWaveAddRequest struct {
	ConfigID           string `json:"configId" binding:"required"`
	DbSystemID         string `json:"dbSystemId" binding:"required"`
	ShapeName          string `json:"shapeName" binding:"required"`
	ClusterSize        int    `json:"clusterSize"`
	IsLakehouseEnabled bool   `json:"isLakehouseEnabled"`
}

func (oc *OciController) AddMysqlHeatWaveCluster(c *gin.Context) {
	var req mysqlHeatWaveAddRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.AddMysqlHeatWaveCluster(context.Background(), &user, req.DbSystemID, req.ShapeName, req.ClusterSize, req.IsLakehouseEnabled); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "HeatWave 集群创建任务已提交"))
}

func (oc *OciController) DeleteMysqlHeatWaveCluster(c *gin.Context) {
	var req mysqlActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.DeleteMysqlHeatWaveCluster(context.Background(), &user, req.DbSystemID); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "HeatWave 集群删除任务已提交"))
}

func (oc *OciController) MysqlHeatWaveAction(c *gin.Context) {
	var req mysqlActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.MysqlHeatWaveAction(context.Background(), &user, req.DbSystemID, req.Action); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "操作已提交"))
}
