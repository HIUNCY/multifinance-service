package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/middleware"
	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/jwt"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

type stubCustomerService struct {
	getProfileFn     func(ctx context.Context, id uint64, role domain.Role) (*domain.Customer, error)
	updateProfileFn  func(ctx context.Context, id uint64, input usecase.UpdateCustomerProfileInput) (*domain.Customer, error)
	uploadDocumentFn func(ctx context.Context, id uint64, docType domain.DocumentType, data io.Reader) (string, error)
	getLimitsFn      func(ctx context.Context, id uint64) (*domain.CustomerLimitSummary, error)
	setLimitsFn      func(ctx context.Context, id uint64, items []usecase.SetTenorLimitInput) (*domain.CustomerLimitSummary, error)
}

func (s *stubCustomerService) GetProfile(ctx context.Context, id uint64, role domain.Role) (*domain.Customer, error) {
	return s.getProfileFn(ctx, id, role)
}
func (s *stubCustomerService) UpdateProfile(ctx context.Context, id uint64, input usecase.UpdateCustomerProfileInput) (*domain.Customer, error) {
	return s.updateProfileFn(ctx, id, input)
}
func (s *stubCustomerService) UploadDocument(ctx context.Context, id uint64, docType domain.DocumentType, data io.Reader) (string, error) {
	return s.uploadDocumentFn(ctx, id, docType, data)
}
func (s *stubCustomerService) GetLimits(ctx context.Context, id uint64) (*domain.CustomerLimitSummary, error) {
	return s.getLimitsFn(ctx, id)
}
func (s *stubCustomerService) SetLimits(ctx context.Context, id uint64, items []usecase.SetTenorLimitInput) (*domain.CustomerLimitSummary, error) {
	return s.setLimitsFn(ctx, id, items)
}

func setupCustomerTestRouter(t *testing.T, svc usecase.CustomerService) (*gin.Engine, *jwt.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwtMgr, err := jwt.NewManager("test-jwt-secret-key-minimum-32-characters-long", "xyz-multifinance-service", time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	r := gin.New()
	h := NewCustomerHandler(svc)
	cust := r.Group("/api/v1/customers", middleware.AuthRequired(jwtMgr))
	cust.GET("/:id", middleware.RequireCustomerAccess("id", domain.RoleAdmin, domain.RolePartner), h.GetProfile)
	cust.PUT("/:id", middleware.RequireCustomerAccess("id", domain.RoleAdmin), h.UpdateProfile)
	cust.POST("/:id/documents", middleware.RequireCustomerAccess("id", domain.RoleAdmin), h.UploadDocument)
	cust.GET("/:id/limits", middleware.RequireCustomerAccess("id", domain.RoleAdmin, domain.RolePartner), h.GetLimits)
	cust.PUT("/:id/limits", middleware.RequireRoles(domain.RoleAdmin), h.SetLimits)

	return r, jwtMgr
}

func signTestToken(t *testing.T, mgr *jwt.Manager, uid, cid uint64, role domain.Role) string {
	t.Helper()
	tok, _, err := mgr.GenerateToken(uid, cid, role)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	return tok
}

func TestCustomerHandler_GetProfileAndAntiIDOR(t *testing.T) {
	svc := &stubCustomerService{
		getProfileFn: func(_ context.Context, id uint64, role domain.Role) (*domain.Customer, error) {
			if id == 999 {
				return nil, domain.ErrNotFound
			}
			nik := "3171011405920001"
			if role == domain.RolePartner {
				nik = "3171********0001"
			}
			return &domain.Customer{
				ID:             id,
				UserID:         3,
				NIK:            nik,
				FullName:       "Budi",
				LegalName:      "BUDI SANTOSO",
				BirthPlace:     "Jakarta",
				BirthDate:      time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC),
				Salary:         decimal.NewFromInt(8000000),
				TotalUsedLimit: decimal.Zero,
			}, nil
		},
	}

	r, mgr := setupCustomerTestRouter(t, svc)
	budiTok := signTestToken(t, mgr, 3, 1, domain.RoleCustomer)
	adminTok := signTestToken(t, mgr, 1, 0, domain.RoleAdmin)

	// Budi accesses own profile -> 200
	req := httptest.NewRequest(http.MethodGet, "/api/v1/customers/1", nil)
	req.Header.Set("Authorization", "Bearer "+budiTok)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	// Budi tries to access Annisa's profile (IDOR) -> 403
	reqIDOR := httptest.NewRequest(http.MethodGet, "/api/v1/customers/2", nil)
	reqIDOR.Header.Set("Authorization", "Bearer "+budiTok)
	recIDOR := httptest.NewRecorder()
	r.ServeHTTP(recIDOR, reqIDOR)
	if recIDOR.Code != http.StatusForbidden {
		t.Fatalf("IDOR status = %d, want 403", recIDOR.Code)
	}

	// Admin requests missing customer -> 404
	req404 := httptest.NewRequest(http.MethodGet, "/api/v1/customers/999", nil)
	req404.Header.Set("Authorization", "Bearer "+adminTok)
	rec404 := httptest.NewRecorder()
	r.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("missing customer status = %d, want 404", rec404.Code)
	}
}

func TestCustomerHandler_LimitsAndAdminRBAC(t *testing.T) {
	svc := &stubCustomerService{
		getLimitsFn: func(_ context.Context, id uint64) (*domain.CustomerLimitSummary, error) {
			return &domain.CustomerLimitSummary{
				CustomerID:     id,
				TotalUsedLimit: decimal.NewFromInt(150000),
				Tenors: []domain.TenorLimitDetail{
					{TenorMonths: 1, LimitAmount: decimal.NewFromInt(100000), AvailableLimit: decimal.Zero},
					{TenorMonths: 2, LimitAmount: decimal.NewFromInt(200000), AvailableLimit: decimal.NewFromInt(50000)},
				},
			}, nil
		},
		setLimitsFn: func(_ context.Context, id uint64, items []usecase.SetTenorLimitInput) (*domain.CustomerLimitSummary, error) {
			return &domain.CustomerLimitSummary{
				CustomerID:     id,
				TotalUsedLimit: decimal.Zero,
				Tenors: []domain.TenorLimitDetail{
					{TenorMonths: items[0].TenorMonths, LimitAmount: items[0].LimitAmount, AvailableLimit: items[0].LimitAmount},
				},
			}, nil
		},
	}

	r, mgr := setupCustomerTestRouter(t, svc)
	budiTok := signTestToken(t, mgr, 3, 1, domain.RoleCustomer)
	partnerTok := signTestToken(t, mgr, 2, 0, domain.RolePartner)
	adminTok := signTestToken(t, mgr, 1, 0, domain.RoleAdmin)

	// GET limits by owner -> 200
	req := httptest.NewRequest(http.MethodGet, "/api/v1/customers/1/limits", nil)
	req.Header.Set("Authorization", "Bearer "+budiTok)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET limits status = %d, want 200", rec.Code)
	}

	// PUT limits by PARTNER -> 403 Forbidden (ADMIN only)
	body := `{"limits":[{"tenor_months":1,"limit_amount":"250000.00"}]}`
	reqPartner := httptest.NewRequest(http.MethodPut, "/api/v1/customers/1/limits", bytes.NewBufferString(body))
	reqPartner.Header.Set("Content-Type", "application/json")
	reqPartner.Header.Set("Authorization", "Bearer "+partnerTok)
	recPartner := httptest.NewRecorder()
	r.ServeHTTP(recPartner, reqPartner)
	if recPartner.Code != http.StatusForbidden {
		t.Fatalf("PARTNER PUT limits status = %d, want 403", recPartner.Code)
	}

	// PUT limits by ADMIN with invalid tenor -> 400
	badBody := `{"limits":[{"tenor_months":12,"limit_amount":"250000.00"}]}`
	reqBad := httptest.NewRequest(http.MethodPut, "/api/v1/customers/1/limits", bytes.NewBufferString(badBody))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", "Bearer "+adminTok)
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("invalid tenor status = %d, want 400", recBad.Code)
	}

	// PUT limits by ADMIN valid -> 200
	reqAdmin := httptest.NewRequest(http.MethodPut, "/api/v1/customers/1/limits", bytes.NewBufferString(body))
	reqAdmin.Header.Set("Content-Type", "application/json")
	reqAdmin.Header.Set("Authorization", "Bearer "+adminTok)
	recAdmin := httptest.NewRecorder()
	r.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("ADMIN PUT limits status = %d, want 200; body=%s", recAdmin.Code, recAdmin.Body.String())
	}
}

func TestCustomerHandler_UploadDocument(t *testing.T) {
	svc := &stubCustomerService{
		uploadDocumentFn: func(_ context.Context, id uint64, docType domain.DocumentType, _ io.Reader) (string, error) {
			return "/storage/uploads/" + string(docType) + "/uuid.jpg", nil
		},
	}

	r, mgr := setupCustomerTestRouter(t, svc)
	budiTok := signTestToken(t, mgr, 3, 1, domain.RoleCustomer)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("type", "ktp")
	part, _ := mw.CreateFormFile("file", "ktp.jpg")
	_, _ = part.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/customers/1/documents", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+budiTok)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("UploadDocument status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var resp dto.APIResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.Success {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
}
