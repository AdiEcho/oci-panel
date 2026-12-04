package controllers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/gin-gonic/gin"
)

// config_group_test 覆盖配置分组：创建、重名拒绝、批量归组、按组/未分组筛选、改名与删除解绑。
func TestConfigGroupLifecycle(t *testing.T) {
	setupProxyTestDB(t)
	db := database.GetDB()
	gin.SetMode(gin.TestMode)

	for _, id := range []string{"cfg-a", "cfg-b"} {
		if err := db.Create(&models.OciUser{ID: id, Username: id}).Error; err != nil {
			t.Fatal(err)
		}
	}

	ctrl := NewOciController(nil, nil)
	r := gin.New()
	r.POST("/group/create", ctrl.CreateConfigGroup)
	r.POST("/group/update", ctrl.UpdateConfigGroup)
	r.POST("/group/delete", ctrl.DeleteConfigGroup)
	r.POST("/group/bind", ctrl.BatchBindConfigGroup)
	r.GET("/group/list", ctrl.ListConfigGroups)
	r.POST("/userPage", ctrl.UserPage)

	created := proxyRequest(t, r, http.MethodPost, "/group/create", `{"name":"  新加坡  "}`)
	groupID := created["data"].(map[string]any)["id"].(string)
	var group models.OciConfigGroup
	if err := db.Where("id = ?", groupID).First(&group).Error; err != nil {
		t.Fatal(err)
	}
	if group.Name != "新加坡" {
		t.Fatalf("expected trimmed group name, got %q", group.Name)
	}

	// 重名分组应被拒绝。
	dupReq := httptest.NewRequest(http.MethodPost, "/group/create", strings.NewReader(`{"name":"新加坡"}`))
	dupReq.Header.Set("Content-Type", "application/json")
	dupRec := httptest.NewRecorder()
	r.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate group name should fail, got %d: %s", dupRec.Code, dupRec.Body.String())
	}

	bound := proxyRequest(t, r, http.MethodPost, "/group/bind",
		`{"ids":["cfg-a"],"groupId":"`+groupID+`"}`)
	if bound["data"].(map[string]any)["updated"].(float64) != 1 {
		t.Fatalf("expected 1 updated config, got %+v", bound)
	}

	// 按分组筛选只返回组内配置；未分组只返回 cfg-b；不传 groupId 返回全部。
	filtered := proxyRequest(t, r, http.MethodPost, "/userPage",
		`{"page":1,"pageSize":10,"groupId":"`+groupID+`"}`)
	list := filtered["data"].(map[string]any)["list"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != "cfg-a" {
		t.Fatalf("expected cfg-a in group filter, got %+v", list)
	}
	if list[0].(map[string]any)["groupName"] != "新加坡" {
		t.Fatalf("expected group name backfilled, got %+v", list[0])
	}

	ungrouped := proxyRequest(t, r, http.MethodPost, "/userPage", `{"page":1,"pageSize":10,"groupId":""}`)
	ulist := ungrouped["data"].(map[string]any)["list"].([]any)
	if len(ulist) != 1 || ulist[0].(map[string]any)["id"] != "cfg-b" {
		t.Fatalf("expected cfg-b ungrouped, got %+v", ulist)
	}

	all := proxyRequest(t, r, http.MethodPost, "/userPage", `{"page":1,"pageSize":10}`)
	if len(all["data"].(map[string]any)["list"].([]any)) != 2 {
		t.Fatalf("expected all configs without group filter, got %+v", all)
	}

	proxyRequest(t, r, http.MethodPost, "/group/update", `{"id":"`+groupID+`","name":"雅加达"}`)
	groups := proxyRequest(t, r, http.MethodGet, "/group/list", "")
	glist := groups["data"].([]any)
	if len(glist) != 1 {
		t.Fatalf("expected 1 group, got %+v", glist)
	}
	item := glist[0].(map[string]any)
	if item["name"] != "雅加达" || item["configCount"].(float64) != 1 {
		t.Fatalf("unexpected group item after rename: %+v", item)
	}

	// 删除分组后组内配置回到未分组，配置本身不删除。
	proxyRequest(t, r, http.MethodPost, "/group/delete", `{"id":"`+groupID+`"}`)
	var reloaded models.OciUser
	if err := db.Where("id = ?", "cfg-a").First(&reloaded).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.GroupID != "" {
		t.Fatalf("expected cfg-a moved to ungrouped, got %q", reloaded.GroupID)
	}
	var groupCount int64
	db.Model(&models.OciConfigGroup{}).Count(&groupCount)
	if groupCount != 0 {
		t.Fatalf("expected group deleted, got %d groups", groupCount)
	}
}
