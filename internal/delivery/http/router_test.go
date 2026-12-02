package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/config"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/handler"
	"github.com/hiuncy/multifinance-service/internal/pkg/logger"
)

func TestNewRouter_NoRouteAndRecovery(t *testing.T) {
	var logBuf bytes.Buffer
	log := logger.NewWithWriter("test", &logBuf)
	cfg := &config.Config{App: config.AppConfig{Env: "test"}}

	router := NewRouter(RouterDeps{Config: cfg, Logger: log})
	router.GET("/panic-test", func(c *gin.Context) {
		panic("unexpected database password leak")
	})

	t.Run("unknown route returns standardized 404 JSON", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
		}
		var body dto.APIResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to parse JSON response: %v", err)
		}
		if body.Success || body.Message != "endpoint not found" {
			t.Errorf("unexpected body: %+v", body)
		}
	})

	t.Run("panic returns sanitized 500 JSON without leaking panic details", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/panic-test", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if bytes.Contains(rec.Body.Bytes(), []byte("password")) {
			t.Fatalf("response leaked internal panic message: %s", rec.Body.String())
		}
		var body dto.APIResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("failed to parse JSON response: %v", err)
		}
		if body.Success || body.Message != "internal server error" {
			t.Errorf("unexpected body: %+v", body)
		}
	})
}

func TestNewRouter_SwaggerUI(t *testing.T) {
	t.Run("enabled serves redirect, UI HTML with scoped CSP, and valid OpenAPI doc.json", func(t *testing.T) {
		var logBuf bytes.Buffer
		log := logger.NewWithWriter("test", &logBuf)
		cfg := &config.Config{
			App: config.AppConfig{
				Env:            "development",
				SwaggerEnabled: true,
			},
		}
		router := NewRouter(RouterDeps{
			Config:        cfg,
			Logger:        log,
			HealthHandler: handler.NewHealthHandler(nil),
		})

		// 1. /swagger redirects to /swagger/index.html
		recRedirect := httptest.NewRecorder()
		router.ServeHTTP(recRedirect, httptest.NewRequest(http.MethodGet, "/swagger", nil))
		if recRedirect.Code != http.StatusFound {
			t.Fatalf("GET /swagger status = %d, want 302", recRedirect.Code)
		}
		if loc := recRedirect.Header().Get("Location"); loc != "/swagger/index.html" {
			t.Errorf("Location = %q, want /swagger/index.html", loc)
		}

		// 2. /swagger/index.html returns 200 HTML with Swagger-compatible CSP
		recUI := httptest.NewRecorder()
		router.ServeHTTP(recUI, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
		if recUI.Code != http.StatusOK {
			t.Fatalf("GET /swagger/index.html status = %d, want 200", recUI.Code)
		}
		if !strings.Contains(recUI.Header().Get("Content-Type"), "text/html") {
			t.Errorf("Content-Type = %q, want text/html", recUI.Header().Get("Content-Type"))
		}
		if csp := recUI.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
			t.Errorf("Swagger UI CSP = %q, expected Swagger-compatible CSP", csp)
		}

		// 3. /swagger/doc.json returns valid OpenAPI JSON with all 14 operations & BearerAuth
		recSpec := httptest.NewRecorder()
		router.ServeHTTP(recSpec, httptest.NewRequest(http.MethodGet, "/swagger/doc.json", nil))
		if recSpec.Code != http.StatusOK {
			t.Fatalf("GET /swagger/doc.json status = %d, want 200", recSpec.Code)
		}
		var spec struct {
			Paths               map[string]map[string]any `json:"paths"`
			SecurityDefinitions map[string]any            `json:"securityDefinitions"`
		}
		if err := json.Unmarshal(recSpec.Body.Bytes(), &spec); err != nil {
			t.Fatalf("unmarshal /swagger/doc.json failed: %v", err)
		}
		opCount := 0
		for _, methods := range spec.Paths {
			opCount += len(methods)
		}
		if opCount != 14 {
			t.Errorf("OpenAPI operation count = %d, want 14", opCount)
		}
		if _, ok := spec.SecurityDefinitions["BearerAuth"]; !ok {
			t.Errorf("expected BearerAuth security definition in /swagger/doc.json")
		}

		// 4. Non-Swagger endpoints keep strict default-src 'none' CSP
		recHealth := httptest.NewRecorder()
		router.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if recHealth.Code != http.StatusOK {
			t.Fatalf("GET /healthz status = %d, want 200", recHealth.Code)
		}
		if csp := recHealth.Header().Get("Content-Security-Policy"); csp != "default-src 'none'; frame-ancestors 'none'" {
			t.Errorf("/healthz CSP = %q, want strict default-src 'none'", csp)
		}
	})

	t.Run("disabled returns 404 on all swagger routes (production OWASP A05)", func(t *testing.T) {
		var logBuf bytes.Buffer
		log := logger.NewWithWriter("test", &logBuf)
		cfg := &config.Config{
			App: config.AppConfig{
				Env:            "production",
				SwaggerEnabled: false,
			},
		}
		router := NewRouter(RouterDeps{Config: cfg, Logger: log})

		for _, path := range []string{"/swagger", "/swagger/index.html", "/swagger/doc.json"} {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s with SwaggerEnabled=false status = %d, want 404", path, rec.Code)
			}
		}
	})
}
