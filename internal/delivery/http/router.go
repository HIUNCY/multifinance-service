package http

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "github.com/hiuncy/multifinance-service/docs/swagger"
	"github.com/hiuncy/multifinance-service/internal/config"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/handler"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/middleware"
	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/metrics"
)

// RouterDeps holds dependencies wired into the HTTP router.
// Additional handlers and middlewares will be added in subsequent feature branches.
type RouterDeps struct {
	Config             *config.Config
	Logger             *slog.Logger
	Metrics            *metrics.Metrics
	TokenVerifier      middleware.TokenVerifier
	HealthHandler      *handler.HealthHandler
	AuthHandler        *handler.AuthHandler
	CustomerHandler    *handler.CustomerHandler
	TransactionHandler *handler.TransactionHandler
	InstallmentHandler *handler.InstallmentHandler
}

// NewRouter constructs the Gin HTTP engine with hardened OWASP middlewares and API routes.
func NewRouter(deps RouterDeps) *gin.Engine {
	isProd := false
	swaggerEnabled := false
	var allowedOrigins []string
	var rateRPS float64 = 20
	var rateBurst int = 40
	var maxJSONBytes int64 = 1048576
	var maxUploadBytes int64 = 5 * 1024 * 1024

	if deps.Config != nil {
		isProd = deps.Config.App.IsProduction()
		swaggerEnabled = deps.Config.App.SwaggerEnabled
		if isProd || deps.Config.App.Env == "test" {
			gin.SetMode(gin.ReleaseMode)
		}
		allowedOrigins = deps.Config.Security.CORSAllowedOrigins
		if deps.Config.Security.RateLimitRPS > 0 {
			rateRPS = deps.Config.Security.RateLimitRPS
		}
		if deps.Config.Security.RateLimitBurst > 0 {
			rateBurst = deps.Config.Security.RateLimitBurst
		}
		if deps.Config.Security.MaxJSONBodyBytes > 0 {
			maxJSONBytes = deps.Config.Security.MaxJSONBodyBytes
		}
		if deps.Config.Storage.MaxUploadSizeBytes() > 0 {
			maxUploadBytes = deps.Config.Storage.MaxUploadSizeBytes()
		}
	}

	engine := gin.New()
	engine.HandleMethodNotAllowed = true

	// Global observability, security & sanitized recovery middlewares (OWASP A05 & A09).
	engine.Use(middleware.RequestID())
	engine.Use(middleware.Recovery(deps.Logger))
	engine.Use(middleware.AuditLog(deps.Logger))
	if deps.Metrics != nil {
		engine.Use(middleware.Metrics(deps.Metrics))
	}
	engine.Use(middleware.SecurityHeaders(isProd))
	engine.Use(middleware.CORS(allowedOrigins))

	engine.NoRoute(func(c *gin.Context) {
		dto.Error(c, http.StatusNotFound, "endpoint not found")
	})

	engine.NoMethod(func(c *gin.Context) {
		dto.Error(c, http.StatusMethodNotAllowed, "method not allowed")
	})

	// Infrastructure probes & Prometheus metrics (exempt from JWT auth and strict API rate limiting).
	if deps.HealthHandler != nil {
		engine.GET("/healthz", deps.HealthHandler.Liveness)
		engine.GET("/readyz", deps.HealthHandler.Readiness)
	}
	if deps.Metrics != nil {
		engine.GET("/metrics", gin.WrapH(deps.Metrics.Handler()))
	}
	if swaggerEnabled {
		engine.GET("/swagger", func(c *gin.Context) {
			c.Redirect(http.StatusFound, "/swagger/index.html")
		})
		engine.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	rateLimiter := middleware.NewIPRateLimiter(rateRPS, rateBurst, 5*time.Minute)

	v1 := engine.Group("/api/v1")
	v1.Use(rateLimiter.Middleware())
	v1.Use(middleware.AdaptiveBodySizeLimit(maxJSONBytes, maxUploadBytes))

	if deps.AuthHandler != nil {
		authGroup := v1.Group("/auth")
		authGroup.POST("/register", deps.AuthHandler.Register)
		authGroup.POST("/login", deps.AuthHandler.Login)
	}

	if deps.TokenVerifier != nil && deps.CustomerHandler != nil {
		customers := v1.Group("/customers", middleware.AuthRequired(deps.TokenVerifier))
		customers.GET("/:id",
			middleware.RequireCustomerAccess("id", domain.RoleAdmin, domain.RolePartner),
			deps.CustomerHandler.GetProfile,
		)
		customers.PUT("/:id",
			middleware.RequireCustomerAccess("id", domain.RoleAdmin),
			deps.CustomerHandler.UpdateProfile,
		)
		customers.POST("/:id/documents",
			middleware.RequireCustomerAccess("id", domain.RoleAdmin),
			deps.CustomerHandler.UploadDocument,
		)
		customers.GET("/:id/limits",
			middleware.RequireCustomerAccess("id", domain.RoleAdmin, domain.RolePartner),
			deps.CustomerHandler.GetLimits,
		)
		customers.PUT("/:id/limits",
			middleware.RequireRoles(domain.RoleAdmin),
			deps.CustomerHandler.SetLimits,
		)
	}

	if deps.TokenVerifier != nil && (deps.TransactionHandler != nil || deps.InstallmentHandler != nil) {
		transactions := v1.Group("/transactions",
			middleware.AuthRequired(deps.TokenVerifier),
			middleware.RequireRoles(domain.RoleCustomer, domain.RolePartner, domain.RoleAdmin),
		)
		if deps.TransactionHandler != nil {
			transactions.POST("", deps.TransactionHandler.Create)
			transactions.GET("", deps.TransactionHandler.List)
			transactions.GET("/:contract_number", deps.TransactionHandler.GetByContractNumber)
		}
		if deps.InstallmentHandler != nil {
			transactions.POST("/:contract_number/installments", deps.InstallmentHandler.Pay)
			transactions.GET("/:contract_number/installments", deps.InstallmentHandler.GetSummary)
		}
	}

	return engine
}
