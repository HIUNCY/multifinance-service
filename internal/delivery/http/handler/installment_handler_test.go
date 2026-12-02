package handler

import (
	"bytes"
	"context"
	"encoding/json"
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

type stubInstallmentService struct {
	payFn     func(ctx context.Context, actor usecase.ActorContext, input usecase.PayInstallmentInput) (*usecase.PayInstallmentOutput, error)
	summaryFn func(ctx context.Context, actor usecase.ActorContext, contractNumber string) (*domain.InstallmentSummary, error)
}

func (s *stubInstallmentService) PayInstallment(ctx context.Context, actor usecase.ActorContext, input usecase.PayInstallmentInput) (*usecase.PayInstallmentOutput, error) {
	return s.payFn(ctx, actor, input)
}
func (s *stubInstallmentService) GetSummary(ctx context.Context, actor usecase.ActorContext, contractNumber string) (*domain.InstallmentSummary, error) {
	return s.summaryFn(ctx, actor, contractNumber)
}

func setupInstallmentTestRouter(t *testing.T, svc usecase.InstallmentService) (*gin.Engine, *jwt.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	mgr, err := jwt.NewManager("test-jwt-secret-key-minimum-32-characters-long", "xyz-multifinance-service", time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	r := gin.New()
	h := NewInstallmentHandler(svc)
	grp := r.Group("/api/v1/transactions",
		middleware.AuthRequired(mgr),
		middleware.RequireRoles(domain.RoleCustomer, domain.RolePartner, domain.RoleAdmin),
	)
	grp.POST("/:contract_number/installments", h.Pay)
	grp.GET("/:contract_number/installments", h.GetSummary)
	return r, mgr
}

func TestInstallmentHandler_Pay_StatusCodesAndIdempotency(t *testing.T) {
	samplePayment := &domain.InstallmentPayment{
		ID:                1,
		TransactionID:     10,
		CreatedByUserID:   3,
		IdempotencyKey:    "pay-001",
		InstallmentNumber: 1,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
		PaidAt:            time.Now().UTC(),
	}

	svc := &stubInstallmentService{
		payFn: func(_ context.Context, _ usecase.ActorContext, input usecase.PayInstallmentInput) (*usecase.PayInstallmentOutput, error) {
			switch input.IdempotencyKey {
			case "pay-replay":
				return &usecase.PayInstallmentOutput{
					Payment:               samplePayment,
					ContractNumber:        input.ContractNumber,
					RemainingPrincipal:    decimal.NewFromInt(75000),
					RemainingInstallments: 1,
					ContractStatus:        domain.ContractStatusActive,
					IdempotentReplay:      true,
				}, nil
			case "pay-dup":
				return nil, domain.ErrInstallmentAlreadyPaid
			case "pay-paidoff":
				return nil, domain.ErrContractAlreadyPaidOff
			case "pay-idor":
				return nil, domain.ErrForbidden
			case "pay-404":
				return nil, domain.ErrNotFound
			case "pay-out-of-order":
				return nil, domain.NewValidationError("installment_number", "must be paid sequentially: expected installment 1")
			default:
				return &usecase.PayInstallmentOutput{
					Payment:               samplePayment,
					ContractNumber:        input.ContractNumber,
					RemainingPrincipal:    decimal.NewFromInt(75000),
					RemainingInstallments: 1,
					ContractStatus:        domain.ContractStatusActive,
					IdempotentReplay:      false,
				}, nil
			}
		},
	}

	r, mgr := setupInstallmentTestRouter(t, svc)
	budiTok := signTestToken(t, mgr, 3, 1, domain.RoleCustomer)

	validBody := `{"installment_number":1,"principal_paid":"75000.00","interest_paid":"2500.00"}`

	tests := []struct {
		name       string
		idemKey    string
		body       string
		wantStatus int
		wantReplay string
	}{
		{name: "missing Idempotency-Key returns 400", idemKey: "", body: validBody, wantStatus: http.StatusBadRequest},
		{name: "invalid payload returns 400", idemKey: "k1", body: `{"installment_number":99}`, wantStatus: http.StatusBadRequest},
		{name: "out-of-order returns 400", idemKey: "pay-out-of-order", body: validBody, wantStatus: http.StatusBadRequest},
		{name: "created returns 201", idemKey: "pay-001", body: validBody, wantStatus: http.StatusCreated},
		{name: "idempotent replay returns 200 with header", idemKey: "pay-replay", body: validBody, wantStatus: http.StatusOK, wantReplay: "true"},
		{name: "already paid returns 409", idemKey: "pay-dup", body: validBody, wantStatus: http.StatusConflict},
		{name: "already paid off returns 409", idemKey: "pay-paidoff", body: validBody, wantStatus: http.StatusConflict},
		{name: "IDOR returns 403", idemKey: "pay-idor", body: validBody, wantStatus: http.StatusForbidden},
		{name: "missing contract returns 404", idemKey: "pay-404", body: validBody, wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/transactions/XYZ-20261202-ABCD1234/installments", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+budiTok)
			if tc.idemKey != "" {
				req.Header.Set(idempotencyKeyHeader, tc.idemKey)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantReplay != "" && rec.Header().Get("Idempotency-Replayed") != tc.wantReplay {
				t.Errorf("Idempotency-Replayed = %q, want %q", rec.Header().Get("Idempotency-Replayed"), tc.wantReplay)
			}
		})
	}
}

func TestInstallmentHandler_GetSummary(t *testing.T) {
	svc := &stubInstallmentService{
		summaryFn: func(_ context.Context, _ usecase.ActorContext, contractNumber string) (*domain.InstallmentSummary, error) {
			if contractNumber == "MISSING" {
				return nil, domain.ErrNotFound
			}
			return &domain.InstallmentSummary{
				ContractNumber:        contractNumber,
				CustomerID:            1,
				TenorMonths:           2,
				OTR:                   decimal.NewFromInt(150000),
				PaidInstallments:      1,
				RemainingInstallments: 1,
				TotalPrincipalPaid:    decimal.NewFromInt(75000),
				RemainingPrincipal:    decimal.NewFromInt(75000),
				Status:                domain.ContractStatusActive,
				Payments: []domain.InstallmentPayment{
					{ID: 1, TransactionID: 10, InstallmentNumber: 1, PrincipalPaid: decimal.NewFromInt(75000), InterestPaid: decimal.NewFromInt(2500)},
				},
			}, nil
		},
	}

	r, mgr := setupInstallmentTestRouter(t, svc)
	budiTok := signTestToken(t, mgr, 3, 1, domain.RoleCustomer)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/XYZ-20261202-ABCD1234/installments", nil)
	req.Header.Set("Authorization", "Bearer "+budiTok)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GetSummary status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var resp dto.APIResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.Success {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}

	req404 := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/MISSING/installments", nil)
	req404.Header.Set("Authorization", "Bearer "+budiTok)
	rec404 := httptest.NewRecorder()
	r.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("GetSummary missing status = %d, want 404", rec404.Code)
	}
}
