package http

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/config"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/handler"
)

// RouterDeps holds dependencies wired into the HTTP router.
// Additional handlers and middlewares will be added in subsequent feature branches.
type RouterDeps struct {
	Config      *config.Config
	Logger      *slog.Logger
	AuthHandler *handler.AuthHandler
}

// NewRouter constructs the Gin HTTP engine with clean JSON error responses and API route groups.
func NewRouter(deps RouterDeps) *gin.Engine {
	if deps.Config != nil && (deps.Config.App.IsProduction() || deps.Config.App.Env == "test") {
		gin.SetMode(gin.ReleaseMode)
	}

	engine := gin.New()
	engine.HandleMethodNotAllowed = true

	// Baseline sanitized panic recovery (extended with dedicated security middlewares in Phase 2).
	engine.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, recovered any) {
		if deps.Logger != nil {
			deps.Logger.Error("panic recovered in http handler",
				slog.Any("panic", recovered),
				slog.String("method", c.Request.Method),
				slog.String("path", c.Request.URL.Path),
			)
		}
		dto.Error(c, http.StatusInternalServerError, "internal server error")
		c.Abort()
	}))

	engine.NoRoute(func(c *gin.Context) {
		dto.Error(c, http.StatusNotFound, "endpoint not found")
	})

	engine.NoMethod(func(c *gin.Context) {
		dto.Error(c, http.StatusMethodNotAllowed, "method not allowed")
	})

	v1 := engine.Group("/api/v1")
	if deps.AuthHandler != nil {
		authGroup := v1.Group("/auth")
		authGroup.POST("/register", deps.AuthHandler.Register)
		authGroup.POST("/login", deps.AuthHandler.Login)
	}

	return engine
}
