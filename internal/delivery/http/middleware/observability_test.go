package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/logger"
)

func TestRequestID_PropagationAndAntiLogInjection(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(RequestID())
	r.GET("/check", func(c *gin.Context) {
		ctxID := RequestIDFromContext(c.Request.Context())
		c.JSON(http.StatusOK, gin.H{"gin_id": GetRequestID(c), "ctx_id": ctxID})
	})

	t.Run("generates UUID when header absent", func(t *testing.T) {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/check", nil))

		hdr := rec.Header().Get(RequestIDHeader)
		if len(hdr) != 36 {
			t.Fatalf("expected 36-char UUID X-Request-ID, got %q", hdr)
		}
	})

	t.Run("propagates valid incoming X-Request-ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/check", nil)
		req.Header.Set(RequestIDHeader, "trace-abc-123.45")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if got := rec.Header().Get(RequestIDHeader); got != "trace-abc-123.45" {
			t.Errorf("X-Request-ID = %q, want trace-abc-123.45", got)
		}
	})

	t.Run("replaces malicious CRLF log-injection header with fresh UUID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/check", nil)
		req.Header.Set(RequestIDHeader, "evil\r\n{\"event\":\"forged\"}")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		got := rec.Header().Get(RequestIDHeader)
		if strings.ContainsAny(got, "\r\n{}") || len(got) != 36 {
			t.Errorf("expected forged header to be replaced with UUID, got %q", got)
		}
	})
}

func TestAuditLog_SecurityEscalationAndNoTokenLeak(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var buf bytes.Buffer
	log := logger.NewWithWriter("development", &buf)

	r := gin.New()
	r.Use(RequestID())
	r.Use(AuditLog(log))
	r.GET("/ok", func(c *gin.Context) {
		SetAuthContext(c, AuthContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer})
		c.Status(http.StatusOK)
	})
	r.GET("/denied", func(c *gin.Context) { c.Status(http.StatusForbidden) })
	r.GET("/unauth", func(c *gin.Context) { c.Status(http.StatusUnauthorized) })
	r.GET("/crash", func(c *gin.Context) { c.Status(http.StatusInternalServerError) })

	cases := []struct {
		path      string
		wantLevel string
		wantEvent string
	}{
		{path: "/ok", wantLevel: "INFO", wantEvent: "http_access"},
		{path: "/denied", wantLevel: "WARN", wantEvent: "security_alert"},
		{path: "/unauth", wantLevel: "WARN", wantEvent: "security_alert"},
		{path: "/crash", wantLevel: "ERROR", wantEvent: "server_error"},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			buf.Reset()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Authorization", "Bearer super-secret-jwt-value")
			req.Header.Set(RequestIDHeader, "req-test-001")
			r.ServeHTTP(httptest.NewRecorder(), req)

			rawLog := buf.String()
			if strings.Contains(rawLog, "super-secret-jwt-value") {
				t.Fatalf("audit log leaked Authorization token: %s", rawLog)
			}

			var entry map[string]any
			if err := json.Unmarshal([]byte(rawLog), &entry); err != nil {
				t.Fatalf("invalid JSON log: %v (%s)", err, rawLog)
			}
			if entry["level"] != tc.wantLevel {
				t.Errorf("level = %v, want %s", entry["level"], tc.wantLevel)
			}
			if entry["event"] != tc.wantEvent {
				t.Errorf("event = %v, want %s", entry["event"], tc.wantEvent)
			}
			if entry["request_id"] != "req-test-001" {
				t.Errorf("request_id = %v, want req-test-001", entry["request_id"])
			}
		})
	}
}
