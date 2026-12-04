package controllers

import (
	"context"
	"net/http"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/gin-gonic/gin"
)

// oci_controller_backup.go — 引导卷备份（Boot Volume Backup）管理接口。

type backupListRequest struct {
	ConfigID     string `json:"configId" binding:"required"`
	BootVolumeID string `json:"bootVolumeId"`
}

func (oc *OciController) ListBootVolumeBackups(c *gin.Context) {
	var req backupListRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	items, err := oc.ociService.ListBootVolumeBackups(context.Background(), &user, req.BootVolumeID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(items, "Success"))
}

type createBackupRequest struct {
	ConfigID     string `json:"configId" binding:"required"`
	BootVolumeID string `json:"bootVolumeId" binding:"required"`
	DisplayName  string `json:"displayName"`
	Type         string `json:"type"`
}

func (oc *OciController) CreateBootVolumeBackup(c *gin.Context) {
	var req createBackupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	info, err := oc.ociService.CreateBootVolumeBackup(context.Background(), &user, req.BootVolumeID, req.DisplayName, req.Type)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(info, "备份创建任务已提交"))
}

type backupIDRequest struct {
	ConfigID string `json:"configId" binding:"required"`
	BackupID string `json:"backupId" binding:"required"`
}

func (oc *OciController) DeleteBootVolumeBackup(c *gin.Context) {
	var req backupIDRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.DeleteBootVolumeBackup(context.Background(), &user, req.BackupID); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "删除任务已提交"))
}

type restoreBackupRequest struct {
	ConfigID           string `json:"configId" binding:"required"`
	BackupID           string `json:"backupId" binding:"required"`
	DisplayName        string `json:"displayName"`
	AvailabilityDomain string `json:"availabilityDomain"`
}

func (oc *OciController) RestoreBootVolumeBackup(c *gin.Context) {
	var req restoreBackupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	info, err := oc.ociService.RestoreBootVolumeBackup(context.Background(), &user, req.BackupID, req.DisplayName, req.AvailabilityDomain)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(info, "引导卷创建任务已提交"))
}
