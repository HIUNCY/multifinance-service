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

type stubTransactionService struct {
	createFn func(ctx context.Context, actor usecase.ActorContext, input usecase.CreateTransactionInput) (*usecase.CreateTransactionOutput, error)
	getFn    func(ctx context.Context, actor usecase.ActorContext, contractNumber string) (*domain.Transaction, error)
	listFn   func(ctx context.Context, actor usecase.ActorContext, customerID uint64, page, pageSize int) (*usecase.TransactionListOutput, error)
}

func (s *stubTransactionService) CreateTransaction(ctx context.Context, actor usecase.ActorContext, input usecase.CreateTransactionInput) (*usecase.CreateTransactionOutput, error) {
	return s.createFn(ctx, actor, input)
}
func (s *stubTransactionService) GetByContractNumber(ctx context.Context, actor usecase.ActorContext, contractNumber string) (*domain.Transaction, error) {
	return s.getFn(ctx, actor, contractNumber)
}
func (s *stubTransactionService) ListByCustomer(ctx context.Context, actor usecase.ActorContext, customerID uint64, page, pageSize int) (*usecase.TransactionListOutput, error) {
	return s.listFn(ctx, actor, customerID, page, pageSize)
}

func setupTransactionTestRouter(t *testing.T, svc usecase.TransactionService) (*gin.Engine, *jwt.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	mgr, err := jwt.NewManager("test-jwt-secret-key-minimum-32-characters-long", "xyz-multifinance-service", time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	r := gin.New()
	h := NewTransactionHandler(svc)
	txGroup := r.Group("/api/v1/transactions",
		middleware.AuthRequired(mgr),
		middleware.RequireRoles(domain.RoleCustomer, domain.RolePartner, domain.RoleAdmin),
	)
	txGroup.POST("", h.Create)
	txGroup.GET("", h.List)
	txGroup.GET("/:contract_number", h.GetByContractNumber)

	return r, mgr
}

func TestTransactionHandler_Create_StatusCodesAndIdempotency(t *testing.T) {
	sampleTx := &domain.Transaction{
		ID:                1,
		ContractNumber:    "XYZ-20261202-ABCD1234",
		IdempotencyKey:    "idem-001",
		CustomerID:        1,
		CreatedByUserID:   3,
		TenorMonths:       2,
		Channel:           domain.ChannelEcommerce,
		OTR:               decimal.NewFromInt(150000),
		AdminFee:          decimal.NewFromInt(15000),
		InstallmentAmount: decimal.NewFromInt(85000),
		InterestAmount:    decimal.NewFromInt(5000),
		AssetName:         "Kulkas 2 Pintu",
		CreatedAt:         time.Now().UTC(),
	}

	svc := &stubTransactionService{
		createFn: func(_ context.Context, actor usecase.ActorContext, input usecase.CreateTransactionInput) (*usecase.CreateTransactionOutput, error) {
			switch input.IdempotencyKey {
			case "idem-replay":
				return &usecase.CreateTransactionOutput{Transaction: sampleTx, IdempotentReplay: true}, nil
			case "idem-insufficient":
				return nil, domain.ErrInsufficientLimit
			case "idem-idor":
				return nil, domain.ErrForbidden
			default:
				return &usecase.CreateTransactionOutput{Transaction: sampleTx, IdempotentReplay: false}, nil
			}
		},
	}

	r, mgr := setupTransactionTestRouter(t, svc)
	budiTok := signTestToken(t, mgr, 3, 1, domain.RoleCustomer)

	validPayload := `{
		"customer_id": 1,
		"tenor_months": 2,
		"channel": "ECOMMERCE",
		"otr": "150000.00",
		"admin_fee": "15000.00",
		"installment_amount": "85000.00",
		"interest_amount": "5000.00",
		"asset_name": "Kulkas 2 Pintu"
	}`

	tests := []struct {
		name       string
		idemKey    string
		body       string
		wantStatus int
		wantReplay string
	}{
		{name: "missing Idempotency-Key returns 400", idemKey: "", body: validPayload, wantStatus: http.StatusBadRequest},
		{name: "invalid decimal returns 400", idemKey: "k1", body: `{"tenor_months":2,"channel":"WEB","otr":"abc","admin_fee":"0","installment_amount":"10","interest_amount":"0","asset_name":"A"}`, wantStatus: http.StatusBadRequest},
		{name: "created returns 201", idemKey: "idem-001", body: validPayload, wantStatus: http.StatusCreated},
		{name: "idempotent replay returns 200 with header", idemKey: "idem-replay", body: validPayload, wantStatus: http.StatusOK, wantReplay: "true"},
		{name: "insufficient limit returns 422", idemKey: "idem-insufficient", body: validPayload, wantStatus: http.StatusUnprocessableEntity},
		{name: "IDOR returns 403", idemKey: "idem-idor", body: validPayload, wantStatus: http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/transactions", bytes.NewBufferString(tc.body))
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

func TestTransactionHandler_ListAndGetByContract(t *testing.T) {
	svc := &stubTransactionService{
		listFn: func(_ context.Context, _ usecase.ActorContext, customerID uint64, page, pageSize int) (*usecase.TransactionListOutput, error) {
			return &usecase.TransactionListOutput{
				Items: []domain.Transaction{
					{
						ID:                1,
						ContractNumber:    "XYZ-20261202-ABCD1234",
						CustomerID:        customerID,
						TenorMonths:       2,
						Channel:           domain.ChannelWeb,
						OTR:               decimal.NewFromInt(100000),
						AdminFee:          decimal.Zero,
						InstallmentAmount: decimal.NewFromInt(50000),
						InterestAmount:    decimal.Zero,
						AssetName:         "Rice Cooker",
					},
				},
				Page:       page,
				PageSize:   pageSize,
				TotalItems: 1,
				TotalPages: 1,
			}, nil
		},
		getFn: func(_ context.Context, _ usecase.ActorContext, contractNumber string) (*domain.Transaction, error) {
			if contractNumber == "MISSING" {
				return nil, domain.ErrNotFound
			}
			return &domain.Transaction{
				ID:             1,
				ContractNumber: contractNumber,
				CustomerID:     1,
				TenorMonths:    2,
				Channel:        domain.ChannelWeb,
				OTR:            decimal.NewFromInt(100000),
				AssetName:      "Rice Cooker",
			}, nil
		},
	}

	r, mgr := setupTransactionTestRouter(t, svc)
	budiTok := signTestToken(t, mgr, 3, 1, domain.RoleCustomer)

	// List -> 200 with pagination meta
	req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?page=1&page_size=10", nil)
	req.Header.Set("Authorization", "Bearer "+budiTok)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("List status = %d, want 200", rec.Code)
	}
	var resp dto.APIResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.Success || resp.Meta == nil {
		t.Fatalf("expected success with pagination meta, got %s", rec.Body.String())
	}

	// GetByContractNumber -> 200 and 404
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/XYZ-20261202-ABCD1234", nil)
	reqGet.Header.Set("Authorization", "Bearer "+budiTok)
	recGet := httptest.NewRecorder()
	r.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("Get status = %d, want 200", recGet.Code)
	}

	req404 := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/MISSING", nil)
	req404.Header.Set("Authorization", "Bearer "+budiTok)
	rec404 := httptest.NewRecorder()
	r.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("Get missing status = %d, want 404", rec404.Code)
	}
}
