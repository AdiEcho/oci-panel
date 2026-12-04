package controllers

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// config_group_controller.go — OCI 配置分组：增删改查、批量归组、按组筛选。
// 分组仅用于分类展示，删除分组时组内配置回到「未分组」，配置本身不受影响。

const maxGroupNameLength = 40

// ConfigGroupItem 分组列表项，附带组内配置数量。
type ConfigGroupItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CreateTime  string `json:"createTime"`
	ConfigCount int64  `json:"configCount"`
}

type GroupNameRequest struct {
	Name string `json:"name" binding:"required"`
}

type GroupIDRequest struct {
	ID string `json:"id" binding:"required"`
}

type UpdateGroupRequest struct {
	ID   string `json:"id" binding:"required"`
	Name string `json:"name" binding:"required"`
}

type BatchBindGroupRequest struct {
	IDs     []string `json:"ids" binding:"required"`
	GroupID string   `json:"groupId"`
}

func normalizeGroupName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > maxGroupNameLength {
		return "", false
	}
	return name, true
}

// configGroupExists 空 ID 表示「未分组」，无需存在；非空 ID 必须对应真实分组。
func configGroupExists(id string) bool {
	if id == "" {
		return true
	}
	var count int64
	if err := database.GetDB().Model(&models.OciConfigGroup{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func groupNameTaken(name, excludeID string) bool {
	query := database.GetDB().Model(&models.OciConfigGroup{}).Where("name = ?", name)
	if excludeID != "" {
		query = query.Where("id <> ?", excludeID)
	}
	var count int64
	query.Count(&count)
	return count > 0
}

func (oc *OciController) ListConfigGroups(c *gin.Context) {
	var groups []models.OciConfigGroup
	if err := database.GetDB().Order("create_time ASC").Find(&groups).Error; err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "加载分组失败"))
		return
	}

	counts := make(map[string]int64, len(groups))
	var rows []struct {
		GroupID string
		Total   int64
	}
	database.GetDB().Model(&models.OciUser{}).
		Select("group_id, COUNT(*) AS total").
		Where("group_id <> ''").
		Group("group_id").
		Scan(&rows)
	for _, row := range rows {
		counts[row.GroupID] = row.Total
	}

	items := make([]ConfigGroupItem, 0, len(groups))
	for _, group := range groups {
		items = append(items, ConfigGroupItem{
			ID:          group.ID,
			Name:        group.Name,
			CreateTime:  group.CreateTime.Format("2006-01-02 15:04:05"),
			ConfigCount: counts[group.ID],
		})
	}

	c.JSON(http.StatusOK, models.SuccessResponse(items, "success"))
}

func (oc *OciController) CreateConfigGroup(c *gin.Context) {
	var req GroupNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	name, ok := normalizeGroupName(req.Name)
	if !ok {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "分组名称不能为空且不超过 40 个字符"))
		return
	}
	if groupNameTaken(name, "") {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "分组名称已存在"))
		return
	}

	group := models.OciConfigGroup{ID: uuid.New().String(), Name: name}
	if err := database.GetDB().Create(&group).Error; err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "创建分组失败"))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(ConfigGroupItem{
		ID:         group.ID,
		Name:       group.Name,
		CreateTime: group.CreateTime.Format("2006-01-02 15:04:05"),
	}, "分组已创建"))
}

func (oc *OciController) UpdateConfigGroup(c *gin.Context) {
	var req UpdateGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	name, ok := normalizeGroupName(req.Name)
	if !ok {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "分组名称不能为空且不超过 40 个字符"))
		return
	}
	if groupNameTaken(name, req.ID) {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "分组名称已存在"))
		return
	}

	res := database.GetDB().Model(&models.OciConfigGroup{}).Where("id = ?", req.ID).Update("name", name)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "更新分组失败"))
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, models.ErrorResponse(404, "分组不存在"))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(nil, "分组已更新"))
}

func (oc *OciController) DeleteConfigGroup(c *gin.Context) {
	var req GroupIDRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}

	// 先解绑组内配置再删组，避免留下悬空 group_id。
	err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.OciUser{}).Where("group_id = ?", req.ID).Update("group_id", "").Error; err != nil {
			return err
		}
		return tx.Where("id = ?", req.ID).Delete(&models.OciConfigGroup{}).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "删除分组失败"))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(nil, "分组已删除，组内配置已移至未分组"))
}

func (oc *OciController) BatchBindConfigGroup(c *gin.Context) {
	var req BatchBindGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, err.Error()))
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "请选择配置"))
		return
	}
	groupID := strings.TrimSpace(req.GroupID)
	if !configGroupExists(groupID) {
		c.JSON(http.StatusBadRequest, models.ErrorResponse(400, "分组不存在"))
		return
	}

	res := database.GetDB().Model(&models.OciUser{}).
		Where("id IN ?", req.IDs).
		Update("group_id", groupID)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse(500, "设置分组失败"))
		return
	}

	c.JSON(http.StatusOK, models.SuccessResponse(gin.H{"updated": res.RowsAffected}, "设置成功"))
}
