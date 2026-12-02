package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/metrics"
)

func TestMetricsMiddlewareAndExposition(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := metrics.New()

	r := gin.New()
	r.Use(Metrics(m))
	r.GET("/api/v1/customers/:id", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/metrics", gin.WrapH(m.Handler()))

	// Hit parameterized route with two different IDs -> should aggregate under route template ":id"
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/customers/1", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/customers/2", nil))

	// Hit unmatched 404 route -> should record under "unmatched" (no cardinality explosion)
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/random-scanner-path-999", nil))

	// Record business transaction metrics
	m.RecordTransaction(domain.ChannelEcommerce, "success")
	m.RecordTransaction(domain.ChannelDealer, "rejected_limit")

	// Scrape /metrics
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	expectedSubstrings := []string{
		`http_requests_total{method="GET",path="/api/v1/customers/:id",status="200"} 2`,
		`http_requests_total{method="GET",path="unmatched",status="404"} 1`,
		`http_request_duration_seconds_count{method="GET",path="/api/v1/customers/:id"} 2`,
		`multifinance_transactions_total{channel="ECOMMERCE",status="success"} 1`,
		`multifinance_transactions_total{channel="DEALER",status="rejected_limit"} 1`,
	}
	for _, want := range expectedSubstrings {
		if !strings.Contains(body, want) {
			t.Errorf("metrics output missing %q", want)
		}
	}

	// Ensure raw customer IDs never appear as Prometheus path labels
	if strings.Contains(body, `path="/api/v1/customers/1"`) || strings.Contains(body, `path="/random-scanner-path-999"`) {
		t.Errorf("metrics output leaked raw high-cardinality paths")
	}
}
