package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 全局 body 限制必须对对象上传路径放行，其余路径保持 2MB 级限制。
func TestRequestBodyLimitExceptExemptsUploadPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestBodyLimitExcept(4, "/api/oci/objectStorage/object/upload"))
	readAll := func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			c.String(http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		c.Status(http.StatusOK)
	}
	r.POST("/api/oci/objectStorage/object/upload", readAll)
	r.POST("/api/oci/json", readAll)

	post := func(path, body string) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}

	if code := post("/api/oci/objectStorage/object/upload", "0123456789"); code != http.StatusOK {
		t.Fatalf("upload path status = %d, want %d", code, http.StatusOK)
	}
	if code := post("/api/oci/json", "0123456789"); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("limited path status = %d, want %d", code, http.StatusRequestEntityTooLarge)
	}
}
