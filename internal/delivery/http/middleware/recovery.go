package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
)

// Recovery catches panics in downstream handlers, logs stack traces internally via slog,
// and returns a sanitized 500 Internal Server Error response (OWASP A05).
func Recovery(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				if log != nil {
					log.Error("panic recovered in http handler",
						slog.String("event", "panic_recovered"),
						slog.Any("panic", r),
						slog.String("method", c.Request.Method),
						slog.String("path", c.Request.URL.Path),
						slog.String("stack", string(debug.Stack())),
					)
				}
				dto.Error(c, http.StatusInternalServerError, "internal server error")
				c.Abort()
			}
		}()
		c.Next()
	}
}
