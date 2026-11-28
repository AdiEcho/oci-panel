package controllers

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/adiecho/oci-panel/internal/services"
	"github.com/gin-gonic/gin"
)

// startFakeEgressProxy 返回固定出口 IP 的最小 HTTP 代理。
func startFakeEgressProxy(t *testing.T, egress string) (string, int) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(egress))
	}))
	t.Cleanup(server.Close)

	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portText, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

// 新建代理（未保存、无 ID）点「测试连接」曾因 nil 客户端 panic 返回 500。
func TestProxyTestUnsavedFormReturnsResult(t *testing.T) {
	setupProxyTestDB(t)
	host, port := startFakeEgressProxy(t, "203.0.113.42")

	ctrl := NewProxyController(services.NewOCIService(nil))
	r := gin.New()
	r.POST("/proxy/test", ctrl.TestProxy)

	body := `{"protocol":"http","host":"` + host + `","port":` + strconv.Itoa(port) + `,"target":"http://origin.invalid/ip"}`
	payload := proxyRequest(t, r, http.MethodPost, "/proxy/test", body)
	data := payload["data"].(map[string]any)
	if data["reachable"] != true || data["egressIp"] != "203.0.113.42" {
		t.Fatalf("expected reachable result, got %+v", data)
	}
}
