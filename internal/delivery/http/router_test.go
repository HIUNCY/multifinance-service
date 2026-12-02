package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/config"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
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
