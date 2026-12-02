package middleware

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	RequestIDHeader  = "X-Request-ID"
	requestIDGinKey  = "request_id"
	maxRequestIDLen  = 64
)

type requestIDContextKey struct{}

// RequestID propagates a validated X-Request-ID header or generates a fresh UUID v4.
// Rejects invalid/control characters (such as CR/LF) to prevent log injection (OWASP A09).
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqID := strings.TrimSpace(c.GetHeader(RequestIDHeader))
		if !isValidRequestID(reqID) {
			reqID = generateRequestUUID()
		}

		c.Set(requestIDGinKey, reqID)
		c.Header(RequestIDHeader, reqID)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), requestIDContextKey{}, reqID))
		c.Next()
	}
}

// GetRequestID retrieves the request ID from Gin context.
func GetRequestID(c *gin.Context) string {
	if raw, ok := c.Get(requestIDGinKey); ok {
		if id, ok := raw.(string); ok {
			return id
		}
	}
	return ""
}

// RequestIDFromContext retrieves the request ID from a standard context.Context.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(requestIDContextKey{}).(string); ok {
		return id
	}
	return ""
}

func isValidRequestID(id string) bool {
	if len(id) == 0 || len(id) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		isAlphaNum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		isAllowedPunct := ch == '-' || ch == '_' || ch == '.'
		if !isAlphaNum && !isAllowedPunct {
			return false
		}
	}
	return true
}

func generateRequestUUID() string {
	var b [16]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return "req-fallback-id"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
