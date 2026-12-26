package services

import (
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/models"
)

type fakeServiceError struct{}

func (fakeServiceError) Error() string           { return "Status Code: 401" }
func (fakeServiceError) GetHTTPStatusCode() int  { return 401 }
func (fakeServiceError) GetMessage() string      { return "NotAuthenticated" }
func (fakeServiceError) GetCode() string         { return "NotAuthenticated" }
func (fakeServiceError) GetOpcRequestID() string { return "req-1" }

func TestProxyTransportErrorClassification(t *testing.T) {
	if err := database.InitDB(filepath.Join(t.TempDir(), "err.db")); err != nil {
		t.Fatal(err)
	}
	db := database.GetDB()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })

	proxy := models.ProxyConfig{ID: "p1", Name: "东京代理", Protocol: "http", Host: "127.0.0.1", Port: 8080, Enabled: true}
	if err := db.Create(&proxy).Error; err != nil {
		t.Fatal(err)
	}
	s := NewOCIService(nil)
	proxied := &models.OciUser{ProxyID: "p1"}
	transportErr := &url.Error{Op: "Get", URL: "https://identity.ap-tokyo-1.oci.oraclecloud.com/20160918/tenancies/x", Err: errors.New("Forbidden")}

	if !s.IsProxyTransportError(proxied, transportErr) {
		t.Fatal("expected transport error through bound proxy to be classified as proxy failure")
	}
	msg := s.DescribeOCIError(proxied, transportErr)
	if !strings.Contains(msg, "代理连接失败") || !strings.Contains(msg, "东京代理") {
		t.Fatalf("proxy error message should name the proxy, got %q", msg)
	}

	if s.IsProxyTransportError(&models.OciUser{}, transportErr) {
		t.Fatal("direct connection transport error must not be blamed on a proxy")
	}
	if s.IsProxyTransportError(proxied, fakeServiceError{}) {
		t.Fatal("OCI service error must not be classified as proxy failure")
	}
	if got := s.DescribeOCIError(proxied, fakeServiceError{}); strings.Contains(got, "代理连接失败") {
		t.Fatalf("service error should pass through unchanged, got %q", got)
	}

	if err := db.Model(&models.ProxyConfig{}).Where("id = ?", "p1").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if s.IsProxyTransportError(proxied, transportErr) {
		t.Fatal("disabled proxy falls back to direct and must not be blamed")
	}
}
