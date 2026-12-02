package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type stubDBPinger struct {
	err error
}

func (s stubDBPinger) PingContext(_ context.Context) error {
	return s.err
}

func TestHealthHandler_LivenessAndReadiness(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("GET /healthz returns 200 ok", func(t *testing.T) {
		r := gin.New()
		h := NewHealthHandler(stubDBPinger{})
		r.GET("/healthz", h.Liveness)

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if body["status"] != "ok" || body["service"] != "multifinance-service" {
			t.Errorf("unexpected body: %+v", body)
		}
	})

	t.Run("GET /readyz returns 200 when MySQL is up", func(t *testing.T) {
		r := gin.New()
		h := NewHealthHandler(stubDBPinger{err: nil})
		r.GET("/readyz", h.Readiness)

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"mysql":"up"`) {
			t.Errorf("unexpected body: %s", rec.Body.String())
		}
	})

	t.Run("GET /readyz returns sanitized 503 when MySQL is down", func(t *testing.T) {
		r := gin.New()
		h := NewHealthHandler(stubDBPinger{err: errors.New("dial tcp 10.0.0.5:3306: secret password rejected")})
		r.GET("/readyz", h.Readiness)

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "10.0.0.5") {
			t.Fatalf("readiness response leaked internal DB error: %s", rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"mysql":"down"`) {
			t.Errorf("unexpected body: %s", rec.Body.String())
		}
	})

	t.Run("GET /readyz returns 503 when pinger is nil", func(t *testing.T) {
		r := gin.New()
		h := NewHealthHandler(nil)
		r.GET("/readyz", h.Readiness)

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})
}
