package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/jwt"
)

func newTestJWTManager(t *testing.T) *jwt.Manager {
	t.Helper()
	mgr, err := jwt.NewManager("test-jwt-secret-key-minimum-32-characters-long", "xyz-multifinance-service", time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return mgr
}

func mustToken(t *testing.T, mgr *jwt.Manager, uid, cid uint64, role domain.Role) string {
	t.Helper()
	tok, _, err := mgr.GenerateToken(uid, cid, role)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	return tok
}

func TestAuthRequired(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mgr := newTestJWTManager(t)

	r := gin.New()
	r.GET("/protected", AuthRequired(mgr), func(c *gin.Context) {
		auth, ok := GetAuthContext(c)
		if !ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.JSON(http.StatusOK, gin.H{"uid": auth.UserID, "cid": auth.CustomerID, "role": auth.Role})
	})

	validTok := mustToken(t, mgr, 3, 1, domain.RoleCustomer)

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{name: "missing header", authHeader: "", wantStatus: http.StatusUnauthorized},
		{name: "wrong scheme", authHeader: "Basic dXNlcjpwYXNz", wantStatus: http.StatusUnauthorized},
		{name: "empty bearer token", authHeader: "Bearer ", wantStatus: http.StatusUnauthorized},
		{name: "invalid token", authHeader: "Bearer invalid.jwt.token", wantStatus: http.StatusUnauthorized},
		{name: "valid bearer token", authHeader: "Bearer " + validTok, wantStatus: http.StatusOK},
		{name: "case-insensitive bearer prefix", authHeader: "bearer " + validTok, wantStatus: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestRequireRoles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mgr := newTestJWTManager(t)

	r := gin.New()
	r.PUT("/admin-only", AuthRequired(mgr), RequireRoles(domain.RoleAdmin), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	adminTok := mustToken(t, mgr, 1, 0, domain.RoleAdmin)
	partnerTok := mustToken(t, mgr, 2, 0, domain.RolePartner)
	customerTok := mustToken(t, mgr, 3, 1, domain.RoleCustomer)

	tests := []struct {
		name       string
		token      string
		wantStatus int
	}{
		{name: "admin allowed", token: adminTok, wantStatus: http.StatusOK},
		{name: "partner forbidden", token: partnerTok, wantStatus: http.StatusForbidden},
		{name: "customer forbidden", token: customerTok, wantStatus: http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/admin-only", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestRequireCustomerAccess_AntiIDOR(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mgr := newTestJWTManager(t)

	r := gin.New()
	r.GET("/customers/:id/limits",
		AuthRequired(mgr),
		RequireCustomerAccess("id", domain.RoleAdmin, domain.RolePartner),
		func(c *gin.Context) { c.Status(http.StatusOK) },
	)
	r.PUT("/customers/:id",
		AuthRequired(mgr),
		RequireCustomerAccess("id", domain.RoleAdmin),
		func(c *gin.Context) { c.Status(http.StatusOK) },
	)

	adminTok := mustToken(t, mgr, 1, 0, domain.RoleAdmin)
	partnerTok := mustToken(t, mgr, 2, 0, domain.RolePartner)
	budiTok := mustToken(t, mgr, 3, 1, domain.RoleCustomer)
	orphanCustomerTok := mustToken(t, mgr, 99, 0, domain.RoleCustomer)

	tests := []struct {
		name       string
		method     string
		path       string
		token      string
		wantStatus int
	}{
		{name: "Budi accesses own limits", method: http.MethodGet, path: "/customers/1/limits", token: budiTok, wantStatus: http.StatusOK},
		{name: "Budi IDOR attempt on Annisa limits blocked", method: http.MethodGet, path: "/customers/2/limits", token: budiTok, wantStatus: http.StatusForbidden},
		{name: "Customer with zero cid blocked", method: http.MethodGet, path: "/customers/1/limits", token: orphanCustomerTok, wantStatus: http.StatusForbidden},
		{name: "Admin accesses Annisa limits", method: http.MethodGet, path: "/customers/2/limits", token: adminTok, wantStatus: http.StatusOK},
		{name: "Partner accesses Annisa limits", method: http.MethodGet, path: "/customers/2/limits", token: partnerTok, wantStatus: http.StatusOK},
		{name: "Partner forbidden on profile update (Admin+Owner only)", method: http.MethodPut, path: "/customers/2", token: partnerTok, wantStatus: http.StatusForbidden},
		{name: "Budi updates own profile", method: http.MethodPut, path: "/customers/1", token: budiTok, wantStatus: http.StatusOK},
		{name: "Budi IDOR attempt on Annisa profile update blocked", method: http.MethodPut, path: "/customers/2", token: budiTok, wantStatus: http.StatusForbidden},
		{name: "Invalid non-numeric customer id returns 400", method: http.MethodGet, path: "/customers/abc/limits", token: adminTok, wantStatus: http.StatusBadRequest},
		{name: "Zero customer id returns 400", method: http.MethodGet, path: "/customers/0/limits", token: adminTok, wantStatus: http.StatusBadRequest},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}
