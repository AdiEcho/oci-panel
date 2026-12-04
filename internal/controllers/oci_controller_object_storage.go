package controllers

import (
	"context"
	"net/http"
	"strings"

	"github.com/adiecho/oci-panel/internal/models"
	"github.com/gin-gonic/gin"
)

// oci_controller_object_storage.go — 对象存储管理接口：桶与对象。
// 上传走 multipart 流式转发到 OCI，路由层对本接口放开 2MB 全局限制。

const maxObjectUploadBytes = 512 << 20 // 512 MB

type objectStorageBucketRequest struct {
	ConfigID         string `json:"configId" binding:"required"`
	BucketName       string `json:"bucketName"`
	Name             string `json:"name"`
	StorageTier      string `json:"storageTier"`
	PublicAccessType string `json:"publicAccessType"`
}

func (oc *OciController) ListObjectStorageBuckets(c *gin.Context) {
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
	items, err := oc.ociService.ListObjectStorageBuckets(context.Background(), &user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(items, "Success"))
}

func (oc *OciController) CreateObjectStorageBucket(c *gin.Context) {
	var req objectStorageBucketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	name := req.Name
	if strings.TrimSpace(name) == "" {
		name = req.BucketName
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	info, err := oc.ociService.CreateObjectStorageBucket(context.Background(), &user, name, req.StorageTier, req.PublicAccessType)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(info, "存储桶创建成功"))
}

func (oc *OciController) DeleteObjectStorageBucket(c *gin.Context) {
	var req objectStorageBucketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	name := req.Name
	if strings.TrimSpace(name) == "" {
		name = req.BucketName
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.DeleteObjectStorageBucket(context.Background(), &user, name); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "存储桶已删除"))
}

type objectRequest struct {
	ConfigID   string `json:"configId" binding:"required"`
	BucketName string `json:"bucketName" binding:"required"`
	ObjectName string `json:"objectName"`
	Prefix     string `json:"prefix"`
}

func (oc *OciController) ListObjectStorageObjects(c *gin.Context) {
	var req objectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	items, err := oc.ociService.ListObjectStorageObjects(context.Background(), &user, req.BucketName, req.Prefix)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(items, "Success"))
}

func (oc *OciController) UploadObjectStorageObject(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxObjectUploadBytes+8<<20)
	if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "解析上传请求失败: "+err.Error()))
		return
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	configID := strings.TrimSpace(c.PostForm("configId"))
	bucketName := strings.TrimSpace(c.PostForm("bucketName"))
	objectName := strings.TrimSpace(c.PostForm("objectName"))
	if configID == "" || bucketName == "" {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "configId 与 bucketName 不能为空"))
		return
	}
	user, ok := oc.loadUser(c, configID)
	if !ok {
		return
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "请选择要上传的文件: "+err.Error()))
		return
	}
	defer file.Close()
	if objectName == "" {
		objectName = header.Filename
	}
	if header.Size > maxObjectUploadBytes {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "单个对象不能超过 512 MB"))
		return
	}
	info, err := oc.ociService.UploadObjectStorageObject(context.Background(), &user, bucketName, objectName, header.Size, file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(info, "上传成功"))
}

func (oc *OciController) DeleteObjectStorageObject(c *gin.Context) {
	var req objectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	if err := oc.ociService.DeleteObjectStorageObject(context.Background(), &user, req.BucketName, req.ObjectName); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(nil, "对象已删除"))
}

type objectDownloadRequest struct {
	ConfigID   string `json:"configId" binding:"required"`
	BucketName string `json:"bucketName" binding:"required"`
	ObjectName string `json:"objectName" binding:"required"`
}

func (oc *OciController) CreateObjectStorageDownloadURL(c *gin.Context) {
	var req objectDownloadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	user, ok := oc.loadUser(c, req.ConfigID)
	if !ok {
		return
	}
	url, expires, err := oc.ociService.CreateObjectDownloadURL(context.Background(), &user, req.BucketName, req.ObjectName)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, err.Error()))
		return
	}
	c.JSON(http.StatusOK, models.SuccessResponse(gin.H{
		"url":     url,
		"expires": expires.Format("2006-01-02 15:04:05"),
	}, "Success"))
}
