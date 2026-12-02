package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/pkg/logger"
)

func TestSecurityHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("production sets HSTS and all baseline headers", func(t *testing.T) {
		r := gin.New()
		r.Use(SecurityHeaders(true))
		r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusOK) })

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))

		expected := map[string]string{
			"X-Content-Type-Options":    "nosniff",
			"X-Frame-Options":           "DENY",
			"Content-Security-Policy":   "default-src 'none'; frame-ancestors 'none'",
			"Referrer-Policy":           "no-referrer",
			"Permissions-Policy":        "geolocation=(), microphone=(), camera=()",
			"Cache-Control":             "no-store",
			"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
		}
		for k, want := range expected {
			if got := rec.Header().Get(k); got != want {
				t.Errorf("header %s = %q, want %q", k, got, want)
			}
		}
	})

	t.Run("non-production omits HSTS", func(t *testing.T) {
		r := gin.New()
		r.Use(SecurityHeaders(false))
		r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusOK) })

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))

		if got := rec.Header().Get("Strict-Transport-Security"); got != "" {
			t.Errorf("expected empty HSTS in dev, got %q", got)
		}
	})

	t.Run("swagger paths receive scoped CSP while API paths keep strict CSP", func(t *testing.T) {
		r := gin.New()
		r.Use(SecurityHeaders(false))
		r.GET("/swagger", func(c *gin.Context) { c.Status(http.StatusOK) })
		r.GET("/swagger/index.html", func(c *gin.Context) { c.Status(http.StatusOK) })
		r.GET("/swagger-fake", func(c *gin.Context) { c.Status(http.StatusOK) })
		r.GET("/api/v1/transactions", func(c *gin.Context) { c.Status(http.StatusOK) })

		for _, path := range []string{"/swagger", "/swagger/index.html"} {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if got := rec.Header().Get("Content-Security-Policy"); got != swaggerCSP {
				t.Errorf("path %s CSP = %q, want %q", path, got, swaggerCSP)
			}
		}

		for _, path := range []string{"/swagger-fake", "/api/v1/transactions"} {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if got := rec.Header().Get("Content-Security-Policy"); got != strictCSP {
				t.Errorf("path %s CSP = %q, want %q", path, got, strictCSP)
			}
		}
	})
}

func TestCORS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS([]string{"https://xyz.co.id", "*"}))
	r.GET("/data", func(c *gin.Context) { c.Status(http.StatusOK) })

	t.Run("allowed origin receives ACAO header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/data", nil)
		req.Header.Set("Origin", "https://xyz.co.id")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://xyz.co.id" {
			t.Errorf("ACAO = %q, want https://xyz.co.id", got)
		}
	})

	t.Run("disallowed origin omitted on GET and forbidden on preflight OPTIONS", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/data", nil)
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("expected empty ACAO for evil origin, got %q", got)
		}

		optReq := httptest.NewRequest(http.MethodOptions, "/data", nil)
		optReq.Header.Set("Origin", "https://evil.example")
		optRec := httptest.NewRecorder()
		r.ServeHTTP(optRec, optReq)
		if optRec.Code != http.StatusForbidden {
			t.Errorf("OPTIONS evil origin status = %d, want 403", optRec.Code)
		}
	})

	t.Run("allowed preflight OPTIONS returns 204", func(t *testing.T) {
		optReq := httptest.NewRequest(http.MethodOptions, "/data", nil)
		optReq.Header.Set("Origin", "https://xyz.co.id")
		optRec := httptest.NewRecorder()
		r.ServeHTTP(optRec, optReq)
		if optRec.Code != http.StatusNoContent {
			t.Errorf("OPTIONS allowed origin status = %d, want 204", optRec.Code)
		}
	})
}

func TestBodySizeLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(BodySizeLimit(32))
	r.POST("/submit", func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			dto.Error(c, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		c.Status(http.StatusOK)
	})

	// Within limit -> 200
	smallReq := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(`{"ok":true}`))
	smallRec := httptest.NewRecorder()
	r.ServeHTTP(smallRec, smallReq)
	if smallRec.Code != http.StatusOK {
		t.Errorf("small body status = %d, want 200", smallRec.Code)
	}

	// Exceeds limit (known Content-Length) -> 413
	bigReq := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(strings.Repeat("a", 64)))
	bigRec := httptest.NewRecorder()
	r.ServeHTTP(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body status = %d, want 413", bigRec.Code)
	}
}

func TestIPRateLimiter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rl := NewIPRateLimiter(1, 2, time.Minute)

	r := gin.New()
	r.Use(rl.Middleware())
	r.GET("/limited", func(c *gin.Context) { c.Status(http.StatusOK) })

	for i := 1; i <= 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if i <= 2 && rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i, rec.Code)
		}
		if i == 3 {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("request 3 status = %d, want 429", rec.Code)
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Errorf("expected Retry-After header on 429 response")
			}
		}
	}

	// Different IP should still be allowed
	otherReq := httptest.NewRequest(http.MethodGet, "/limited", nil)
	otherReq.RemoteAddr = "203.0.113.11:54321"
	otherRec := httptest.NewRecorder()
	r.ServeHTTP(otherRec, otherReq)
	if otherRec.Code != http.StatusOK {
		t.Errorf("different IP status = %d, want 200", otherRec.Code)
	}
}

func TestRecovery_SanitizedError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logBuf bytes.Buffer
	log := logger.NewWithWriter("test", &logBuf)

	r := gin.New()
	r.Use(Recovery(log))
	r.GET("/boom", func(c *gin.Context) {
		panic("sensitive SQL secret leaked")
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "SQL") {
		t.Fatalf("response leaked internal panic detail: %s", rec.Body.String())
	}

	var resp dto.APIResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Success || resp.Message != "internal server error" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if !strings.Contains(logBuf.String(), "panic_recovered") {
		t.Errorf("expected internal panic_recovered log entry")
	}
}
