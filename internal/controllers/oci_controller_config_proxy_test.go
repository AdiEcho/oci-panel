package controllers

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/adiecho/oci-panel/internal/services"
	"github.com/adiecho/oci-panel/internal/util"
	"github.com/gin-gonic/gin"
)

// closedLocalPort returns a loopback port that is not listening.
func closedLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func writeTestPrivateKey(t *testing.T) (string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.MkdirAll("keys", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("keys/test.pem", pemBytes, 0600); err != nil {
		t.Fatal(err)
	}
	fp, err := util.FingerprintFromPrivateKeyPEM(pemBytes)
	if err != nil {
		t.Fatal(err)
	}
	return "test.pem", fp
}

func addCfgBody(t *testing.T, keyPath, fp string, extra map[string]any) string {
	t.Helper()
	body := map[string]any{
		"username":       "acct",
		"tenantName":     "acct",
		"ociTenantId":    "ocid1.tenancy.oc1..test",
		"ociUserId":      "ocid1.user.oc1..test",
		"ociFingerprint": fp,
		"ociRegion":      "ap-tokyo-1",
		"ociKeyPath":     keyPath,
	}
	for k, v := range extra {
		body[k] = v
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAddCfgRejectsUnreachableInlineProxy(t *testing.T) {
	t.Chdir(t.TempDir())
	setupProxyTestDB(t)
	keyPath, fp := writeTestPrivateKey(t)
	gin.SetMode(gin.TestMode)

	ctrl := NewOciController(services.NewOCIService(nil), nil)
	r := gin.New()
	r.POST("/addCfg", ctrl.AddCfg)

	body := addCfgBody(t, keyPath, fp, map[string]any{
		"proxy": map[string]any{"protocol": "http", "host": "127.0.0.1", "port": closedLocalPort(t)},
	})
	req := httptest.NewRequest(http.MethodPost, "/addCfg", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if msg, _ := payload["message"].(string); !strings.Contains(msg, "代理验证失败") {
		t.Fatalf("expected proxy validation message, got %q", msg)
	}
	var proxyCount, userCount int64
	database.GetDB().Model(&models.ProxyConfig{}).Count(&proxyCount)
	database.GetDB().Model(&models.OciUser{}).Count(&userCount)
	if proxyCount != 0 || userCount != 0 {
		t.Fatalf("failed proxy validation must not persist rows, proxies=%d users=%d", proxyCount, userCount)
	}
}

func TestAddCfgValidatesInlineProxyFieldsAndConflict(t *testing.T) {
	t.Chdir(t.TempDir())
	setupProxyTestDB(t)
	keyPath, fp := writeTestPrivateKey(t)
	gin.SetMode(gin.TestMode)

	ctrl := NewOciController(services.NewOCIService(nil), nil)
	r := gin.New()
	r.POST("/addCfg", ctrl.AddCfg)

	cases := []struct {
		name string
		body string
		want string
	}{
		{"empty host", addCfgBody(t, keyPath, fp, map[string]any{"proxy": map[string]any{"protocol": "http", "host": "", "port": 8080}}), "代理地址不能为空"},
		{"bad port", addCfgBody(t, keyPath, fp, map[string]any{"proxy": map[string]any{"protocol": "http", "host": "127.0.0.1", "port": 70000}}), "1-65535"},
		{"bad protocol", addCfgBody(t, keyPath, fp, map[string]any{"proxy": map[string]any{"protocol": "ftp", "host": "127.0.0.1", "port": 8080}}), "仅支持"},
		{"conflict", addCfgBody(t, keyPath, fp, map[string]any{"proxyId": "existing", "proxy": map[string]any{"protocol": "http", "host": "127.0.0.1", "port": 8080}}), "二者只能选一"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/addCfg", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if msg, _ := payload["message"].(string); !strings.Contains(msg, tc.want) {
			t.Fatalf("%s: expected message containing %q, got %q", tc.name, tc.want, msg)
		}
	}
}

func TestUpdateCfgRejectsUnreachableInlineProxy(t *testing.T) {
	t.Chdir(t.TempDir())
	setupProxyTestDB(t)
	gin.SetMode(gin.TestMode)
	if err := database.GetDB().Create(&models.OciUser{ID: "cfg", Username: "cfg", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	ctrl := NewOciController(services.NewOCIService(nil), nil)
	r := gin.New()
	r.POST("/updateCfgName", ctrl.UpdateCfgName)

	body := `{"id":"cfg","username":"cfg2","proxy":{"protocol":"http","host":"127.0.0.1","port":` +
		jsonInt(closedLocalPort(t)) + `}}`
	req := httptest.NewRequest(http.MethodPost, "/updateCfgName", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "代理验证失败") {
		t.Fatalf("expected proxy validation 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var user models.OciUser
	if err := database.GetDB().Where("id = ?", "cfg").First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.Username != "cfg" || user.ProxyID != "" {
		t.Fatalf("failed proxy validation must not update config: %+v", user)
	}
}

func jsonInt(v int) string {
	b, _ := json.Marshal(v)
	return string(b)
}
