package middleware

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/pkg/metrics"
)

// Metrics instruments HTTP requests with Prometheus counters and latency histograms.
// Uses Gin's matched route template (c.FullPath()) rather than raw request paths to avoid high-cardinality label explosion.
func Metrics(m *metrics.Metrics) gin.HandlerFunc {
	return func(c *gin.Context) {
		if m == nil || c.Request.URL.Path == "/metrics" {
			c.Next()
			return
		}

		start := time.Now()
		c.Next()

		routePath := c.FullPath()
		if routePath == "" {
			routePath = "unmatched"
		}
		m.ObserveHTTPRequest(c.Request.Method, routePath, c.Writer.Status(), time.Since(start))
	}
}
