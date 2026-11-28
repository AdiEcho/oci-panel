package middleware

import (
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// sensitiveQueryParams 列出日志中必须脱敏的查询参数名。
// WebSocket 票据（ticket）尤其不能落盘：它本身就是一次性的登录凭证。
var sensitiveQueryParams = []string{"ticket", "token", "password", "secret"}

// RequestLogger 记录方法、脱敏后的路径、状态码、耗时和客户端 IP。
// 不记录请求头和请求体，避免把 Cookie / 密码写进日志。
func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Printf("%s %s %d %s %s",
			c.Request.Method,
			redactedRequestURI(c.Request.URL),
			c.Writer.Status(),
			time.Since(start),
			c.ClientIP(),
		)
	}
}

// redactedRequestURI 复制 URL 并把敏感查询参数的值替换为 [REDACTED]，
// 再通过 url.Values.Encode 重建查询串，保证转义仍然正确。
func redactedRequestURI(u *url.URL) string {
	if u == nil {
		return ""
	}
	clone := *u
	query := clone.Query()
	for key := range query {
		for _, sensitive := range sensitiveQueryParams {
			if strings.EqualFold(key, sensitive) {
				query.Set(key, "[REDACTED]")
				break
			}
		}
	}
	clone.RawQuery = query.Encode()
	return clone.RequestURI()
}
