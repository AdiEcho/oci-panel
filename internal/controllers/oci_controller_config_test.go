package controllers

import (
	"net/http"
	"testing"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/gin-gonic/gin"
)

func TestUpdateCfgEnabledTogglesAndReflectsInList(t *testing.T) {
	setupProxyTestDB(t)
	db := database.GetDB()
	gin.SetMode(gin.TestMode)

	if err := db.Create(&models.OciUser{ID: "cfg", Username: "cfg"}).Error; err != nil {
		t.Fatal(err)
	}
	var created models.OciUser
	if err := db.First(&created, "id = ?", "cfg").Error; err != nil {
		t.Fatal(err)
	}
	if !created.Enabled {
		t.Fatalf("new config should default to enabled")
	}

	ctrl := NewOciController(nil, nil)
	r := gin.New()
	r.POST("/updateCfgEnabled", ctrl.UpdateCfgEnabled)
	r.POST("/userPage", ctrl.UserPage)

	proxyRequest(t, r, http.MethodPost, "/updateCfgEnabled", `{"id":"cfg","enabled":false}`)
	var disabled models.OciUser
	if err := db.First(&disabled, "id = ?", "cfg").Error; err != nil {
		t.Fatal(err)
	}
	if disabled.Enabled {
		t.Fatalf("expected config disabled")
	}

	page := proxyRequest(t, r, http.MethodPost, "/userPage", `{"page":1,"pageSize":10}`)
	item := page["data"].(map[string]any)["list"].([]any)[0].(map[string]any)
	if item["enabled"] != false {
		t.Fatalf("expected enabled=false in list, got %+v", item)
	}

	proxyRequest(t, r, http.MethodPost, "/updateCfgEnabled", `{"id":"cfg","enabled":true}`)
	if err := db.First(&disabled, "id = ?", "cfg").Error; err != nil {
		t.Fatal(err)
	}
	if !disabled.Enabled {
		t.Fatalf("expected config re-enabled")
	}
}
