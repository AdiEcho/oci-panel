package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

func TestOriginAllowed(t *testing.T) {
	tests := []struct {
		name    string
		origin  string
		allowed []string
		want    bool
	}{
		{"empty allowlist denies all", "https://evil.com", nil, false},
		{"exact match", "https://panel.example.com", []string{"https://panel.example.com"}, true},
		{"case-insensitive match", "https://Panel.Example.COM", []string{"https://panel.example.com"}, true},
		{"origin not in list", "https://evil.com", []string{"https://panel.example.com"}, false},
		{"wildcard denied (cookie sessions must not be shared cross-origin)", "https://anything.com", []string{"*"}, false},
		{"surrounding whitespace trimmed", "https://panel.example.com", []string{"  https://panel.example.com  "}, true},
		{"one of several", "https://b.com", []string{"https://a.com", "https://b.com"}, true},
		{"suffix attack denied", "https://panel.example.com.evil.com", []string{"https://panel.example.com"}, false},
		{"prefix attack denied", "https://evil-panel.example.com", []string{"https://panel.example.com"}, false},
		{"scheme mismatch denied", "http://panel.example.com", []string{"https://panel.example.com"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := originAllowed(tt.origin, tt.allowed); got != tt.want {
				t.Errorf("originAllowed(%q, %v) = %v, want %v", tt.origin, tt.allowed, got, tt.want)
			}
		})
	}
}

func TestGenerateRandomSecret(t *testing.T) {
	s1, err := generateRandomSecret(32)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(s1) != 64 { // 32 字节 -> 64 个十六进制字符
		t.Errorf("hex of 32 bytes should be 64 chars, got %d", len(s1))
	}
	s2, _ := generateRandomSecret(32)
	if s1 == s2 {
		t.Error("two generated secrets must differ (not deterministic)")
	}
}

func TestVerifyPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt setup failed: %v", err)
	}
	tests := []struct {
		name     string
		stored   string
		provided string
		want     bool
	}{
		{"plaintext match", "mypw", "mypw", true},
		{"plaintext mismatch", "mypw", "wrong", false},
		{"empty stored denies", "", "anything", false},
		{"bcrypt match", string(hash), "s3cret", true},
		{"bcrypt mismatch", string(hash), "wrong", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := VerifyPassword(tt.stored, tt.provided); got != tt.want {
				t.Errorf("VerifyPassword(stored=%q, provided=%q) = %v, want %v", tt.stored, tt.provided, got, tt.want)
			}
		})
	}
}

func TestIsBcryptHash(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("x"), bcrypt.MinCost)
	if !IsBcryptHash(string(hash)) {
		t.Error("a real bcrypt hash should be detected")
	}
	if IsBcryptHash("plaintextpassword") {
		t.Error("plaintext should not be detected as bcrypt")
	}
}

func TestSecureCompareString(t *testing.T) {
	if !SecureCompareString("abc", "abc") {
		t.Error("equal strings should compare true")
	}
	if SecureCompareString("abc", "abd") {
		t.Error("different strings should compare false")
	}
	if SecureCompareString("abc", "abcd") {
		t.Error("different-length strings should compare false")
	}
}

// setupAuthTest 构造只挂载 AuthMiddleware 的最小路由，并注入固定的测试密钥。
func setupAuthTest() *gin.Engine {
	gin.SetMode(gin.TestMode)
	jwtSecret = []byte("test-only-secret")
	r := gin.New()
	r.Use(AuthMiddleware())
	r.GET("/api/sys/getGlance", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"username": c.GetString("username")})
	})
	r.POST("/api/sys/logout", func(c *gin.Context) {
		ClearSessionCookie(c)
		c.JSON(http.StatusOK, gin.H{"code": 200})
	})
	return r
}

func TestAuthMiddlewareAcceptsSessionCookie(t *testing.T) {
	r := setupAuthTest()
	token, err := GenerateToken("admin")
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/sys/getGlance", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("cookie auth: status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	var body struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Username != "admin" {
		t.Fatalf("username from claims = %q, want admin", body.Username)
	}
}

func TestAuthMiddlewareFallsBackToBearer(t *testing.T) {
	r := setupAuthTest()
	token, err := GenerateToken("admin")
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/sys/getGlance", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("bearer fallback: status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
}

func TestAuthMiddlewareRejectsMissingCredentials(t *testing.T) {
	r := setupAuthTest()
	req := httptest.NewRequest(http.MethodGet, "/api/sys/getGlance", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"code":401`) {
		t.Fatalf("401 envelope shape changed: %s", w.Body.String())
	}
}

func TestLogoutPathIsAllowedWithoutToken(t *testing.T) {
	r := setupAuthTest()
	req := httptest.NewRequest(http.MethodPost, "/api/sys/logout", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("logout without token: status = %d, want 200", w.Code)
	}
}

func TestSetSessionCookieAttributes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/set", func(c *gin.Context) {
		SetSessionCookie(c, "token-value")
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/set", nil))

	cookie := w.Header().Get("Set-Cookie")
	for _, want := range []string{
		SessionCookieName + "=token-value",
		"HttpOnly",
		"SameSite=Strict",
		"Path=/",
	} {
		if !strings.Contains(cookie, want) {
			t.Errorf("Set-Cookie missing %q: %s", want, cookie)
		}
	}
	if strings.Contains(cookie, "Secure") {
		t.Errorf("Secure should not be set for plain HTTP request: %s", cookie)
	}
}

func TestSetSessionCookieSecureBehindProxy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/set", func(c *gin.Context) {
		SetSessionCookie(c, "token-value")
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/set", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if !strings.Contains(w.Header().Get("Set-Cookie"), "Secure") {
		t.Errorf("Secure flag missing for X-Forwarded-Proto=https: %s", w.Header().Get("Set-Cookie"))
	}
}

func TestRedactedRequestURI(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/ws/logs?ticket=abc123&foo=bar&token=t&password=p", nil)
	got := redactedRequestURI(req.URL)
	for _, leaked := range []string{"abc123", "token=t", "password=p"} {
		if strings.Contains(got, leaked) {
			t.Errorf("redacted URI still contains %q: %s", leaked, got)
		}
	}
	if !strings.Contains(got, "foo=bar") {
		t.Errorf("non-sensitive parameter was dropped: %s", got)
	}
	if strings.Count(got, "REDACTED") != 3 {
		t.Errorf("expected 3 redactions, got %s", got)
	}
}
