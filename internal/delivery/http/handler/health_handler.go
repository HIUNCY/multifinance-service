package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const readinessPingTimeout = 2 * time.Second

// DBPinger abstracts database liveness verification (satisfied by *sqlx.DB and *sql.DB).
type DBPinger interface {
	PingContext(ctx context.Context) error
}

// HealthHandler serves Kubernetes/Docker/Load-Balancer liveness and readiness probes.
type HealthHandler struct {
	pinger DBPinger
}

// NewHealthHandler constructs a HealthHandler.
func NewHealthHandler(pinger DBPinger) *HealthHandler {
	return &HealthHandler{pinger: pinger}
}

// Liveness handles GET /healthz.
//
// @Summary      Liveness probe
// @Description  Memeriksa apakah proses HTTP server masih aktif (Kubernetes/Docker/LB liveness probe).
// @Tags         Health
// @Produce      json
// @Success      200  {object}  dto.SwaggerLivenessResponse
// @Router       /healthz [get]
func (h *HealthHandler) Liveness(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"service": "multifinance-service",
	})
}

// Readiness handles GET /readyz by pinging MySQL within a 2-second timeout.
// Never exposes raw SQL or connection errors in the response body (OWASP A05).
//
// @Summary      Readiness probe (MySQL ping)
// @Description  Memverifikasi kesiapan layanan beserta konektivitas MySQL 8.0 dalam batas waktu 2 detik.
// @Tags         Health
// @Produce      json
// @Success      200  {object}  dto.SwaggerReadinessResponse
// @Failure      503  {object}  dto.SwaggerReadinessResponse
// @Router       /readyz [get]
func (h *HealthHandler) Readiness(c *gin.Context) {
	if h.pinger == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status": "not_ready",
			"checks": gin.H{"mysql": "down"},
		})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), readinessPingTimeout)
	defer cancel()

	if err := h.pinger.PingContext(ctx); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status": "not_ready",
			"checks": gin.H{"mysql": "down"},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "ready",
		"checks": gin.H{"mysql": "up"},
	})
}
