package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// AuditLog emits structured JSON access and security audit logs via slog (OWASP A09).
// Escalates 401/403/429 responses to WARN ("security_alert") and 5xx responses to ERROR ("server_error").
// Never logs Authorization headers, passwords, query strings, or raw PII.
func AuditLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if log == nil {
			c.Next()
			return
		}

		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		rawPath := c.Request.URL.Path

		// Suppress healthy scrape/liveness noise while still logging failures.
		if status == http.StatusOK && (rawPath == "/healthz" || rawPath == "/metrics") {
			return
		}

		routePath := c.FullPath()
		if routePath == "" {
			routePath = "unmatched"
		}

		attrs := []any{
			slog.String("request_id", GetRequestID(c)),
			slog.String("method", c.Request.Method),
			slog.String("path", routePath),
			slog.Int("status", status),
			slog.Int64("latency_ms", time.Since(start).Milliseconds()),
			slog.String("client_ip", c.ClientIP()),
		}

		if auth, ok := GetAuthContext(c); ok {
			attrs = append(attrs,
				slog.Uint64("user_id", auth.UserID),
				slog.String("role", string(auth.Role)),
			)
		}

		switch {
		case status >= http.StatusInternalServerError:
			attrs = append(attrs, slog.String("event", "server_error"))
			log.Error("http server error", attrs...)
		case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests:
			attrs = append(attrs, slog.String("event", "security_alert"))
			log.Warn("security access alert", attrs...)
		default:
			attrs = append(attrs, slog.String("event", "http_access"))
			log.Info("http request completed", attrs...)
		}
	}
}
