package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

type fakeTransactionRepo struct {
	byContract    map[string]*domain.Transaction
	byIdempotency map[string]*domain.Transaction
	all           []domain.Transaction
	nextID        uint64
}

func newFakeTransactionRepo() *fakeTransactionRepo {
	return &fakeTransactionRepo{
		byContract:    make(map[string]*domain.Transaction),
		byIdempotency: make(map[string]*domain.Transaction),
		nextID:        1,
	}
}

func (r *fakeTransactionRepo) Create(_ context.Context, tx *domain.Transaction) error {
	if _, exists := r.byIdempotency[tx.IdempotencyKey]; exists {
		return domain.ErrDuplicateIdempotencyKey
	}
	if _, exists := r.byContract[tx.ContractNumber]; exists {
		return domain.ErrConflict
	}
	tx.ID = r.nextID
	r.nextID++
	cp := *tx
	r.byContract[cp.ContractNumber] = &cp
	r.byIdempotency[cp.IdempotencyKey] = &cp
	r.all = append(r.all, cp)
	return nil
}

func (r *fakeTransactionRepo) GetByContractNumber(_ context.Context, contractNumber string) (*domain.Transaction, error) {
	tx, ok := r.byContract[contractNumber]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *tx
	return &cp, nil
}

func (r *fakeTransactionRepo) GetByIdempotencyKey(_ context.Context, key string) (*domain.Transaction, error) {
	tx, ok := r.byIdempotency[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *tx
	return &cp, nil
}

func (r *fakeTransactionRepo) ListByCustomerID(_ context.Context, customerID uint64, limit, offset int) ([]domain.Transaction, int64, error) {
	var filtered []domain.Transaction
	for i := len(r.all) - 1; i >= 0; i-- {
		if r.all[i].CustomerID == customerID {
			filtered = append(filtered, r.all[i])
		}
	}
	total := int64(len(filtered))
	if offset >= len(filtered) {
		return []domain.Transaction{}, total, nil
	}
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[offset:end], total, nil
}

func newTestTransactionUsecase(t *testing.T) (*TransactionUsecase, *fakeCustomerRepo, *fakeLimitRepo, *fakeTransactionRepo) {
	t.Helper()
	_, cRepo, lRepo, _ := newTestCustomerUsecase(t)
	txRepo := newFakeTransactionRepo()
	uc := NewTransactionUsecase(cRepo, lRepo, txRepo, noopTxManager{}, nil, nil)
	return uc, cRepo, lRepo, txRepo
}

func TestTransactionUsecase_Create_CrossTenorOTROnlyAndIdempotency(t *testing.T) {
	uc, cRepo, _, _ := newTestTransactionUsecase(t)
	ctx := context.Background()
	budiActor := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}

	// Budi buys item with OTR = 150.000, admin_fee = 25.000, interest = 30.000 on Tenor 2 (limit = 200.000)
	// Note: OTR + admin_fee + interest = 205.000 (> 200.000), MUST SUCCEED because ONLY OTR deducts limit!
	out1, err := uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey:    "order-budi-001",
		TenorMonths:       2,
		Channel:           domain.ChannelEcommerce,
		OTR:               decimal.NewFromInt(150000),
		AdminFee:          decimal.NewFromInt(25000),
		InterestAmount:    decimal.NewFromInt(30000),
		InstallmentAmount: decimal.NewFromInt(102500),
		AssetName:         "Blender",
	})
	if err != nil {
		t.Fatalf("CreateTransaction 1: %v", err)
	}
	if out1.IdempotentReplay {
		t.Errorf("expected IdempotentReplay=false on first call")
	}
	if !strings.HasPrefix(out1.Transaction.ContractNumber, "XYZ-") {
		t.Errorf("unexpected contract number: %q", out1.Transaction.ContractNumber)
	}
	// Only OTR (150.000) deducted!
	if !cRepo.customers[1].TotalUsedLimit.Equal(decimal.NewFromInt(150000)) {
		t.Fatalf("TotalUsedLimit = %s, want 150000", cRepo.customers[1].TotalUsedLimit)
	}

	// Retry with same Idempotency-Key returns same contract without deducting again
	outReplay, err := uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey:    "order-budi-001",
		TenorMonths:       2,
		Channel:           domain.ChannelEcommerce,
		OTR:               decimal.NewFromInt(150000),
		AdminFee:          decimal.NewFromInt(25000),
		InterestAmount:    decimal.NewFromInt(30000),
		InstallmentAmount: decimal.NewFromInt(102500),
		AssetName:         "Blender",
	})
	if err != nil {
		t.Fatalf("CreateTransaction replay: %v", err)
	}
	if !outReplay.IdempotentReplay || outReplay.Transaction.ContractNumber != out1.Transaction.ContractNumber {
		t.Errorf("expected idempotent replay of %s, got %+v", out1.Transaction.ContractNumber, outReplay)
	}
	if !cRepo.customers[1].TotalUsedLimit.Equal(decimal.NewFromInt(150000)) {
		t.Fatalf("TotalUsedLimit changed after replay: %s", cRepo.customers[1].TotalUsedLimit)
	}

	// Cross-tenor check: Tenor 1 ceiling is 100.000, used is 150.000 -> available is 0 -> MUST FAIL
	_, err = uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey:    "order-budi-002",
		TenorMonths:       1,
		Channel:           domain.ChannelWeb,
		OTR:               decimal.NewFromInt(10000),
		AdminFee:          decimal.Zero,
		InterestAmount:    decimal.Zero,
		InstallmentAmount: decimal.NewFromInt(10000),
		AssetName:         "Setrika",
	})
	if !errors.Is(err, domain.ErrInsufficientLimit) {
		t.Errorf("expected ErrInsufficientLimit on exhausted Tenor 1, got %v", err)
	}

	// Cross-tenor check: Tenor 2 remaining is 50.000 -> OTR 60.000 MUST FAIL
	_, err = uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey:    "order-budi-003",
		TenorMonths:       2,
		Channel:           domain.ChannelDealer,
		OTR:               decimal.NewFromInt(60000),
		AdminFee:          decimal.Zero,
		InterestAmount:    decimal.Zero,
		InstallmentAmount: decimal.NewFromInt(30000),
		AssetName:         "Kipas Angin",
	})
	if !errors.Is(err, domain.ErrInsufficientLimit) {
		t.Errorf("expected ErrInsufficientLimit on Tenor 2 (>50k remaining), got %v", err)
	}

	// Cross-tenor check: Tenor 3 remaining is 500.000 - 150.000 = 350.000 -> OTR 350.000 MUST SUCCEED
	_, err = uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey:    "order-budi-004",
		TenorMonths:       3,
		Channel:           domain.ChannelDealer,
		OTR:               decimal.NewFromInt(350000),
		AdminFee:          decimal.NewFromInt(10000),
		InterestAmount:    decimal.NewFromInt(15000),
		InstallmentAmount: decimal.NewFromInt(125000),
		AssetName:         "TV LED",
	})
	if err != nil {
		t.Fatalf("expected Tenor 3 exact remaining 350k to succeed, got %v", err)
	}
	if !cRepo.customers[1].TotalUsedLimit.Equal(decimal.NewFromInt(500000)) {
		t.Errorf("TotalUsedLimit = %s, want 500000", cRepo.customers[1].TotalUsedLimit)
	}
}

func TestTransactionUsecase_AuthorizationAndValidation(t *testing.T) {
	uc, _, _, _ := newTestTransactionUsecase(t)
	ctx := context.Background()

	budiActor := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}
	annisaActor := ActorContext{UserID: 4, CustomerID: 2, Role: domain.RoleCustomer}
	partnerActor := ActorContext{UserID: 2, CustomerID: 0, Role: domain.RolePartner}

	// IDOR: Budi tries to create transaction for Annisa (customer_id=2) -> ErrForbidden
	_, err := uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey:    "idor-attempt",
		CustomerID:        2,
		TenorMonths:       1,
		Channel:           domain.ChannelWeb,
		OTR:               decimal.NewFromInt(50000),
		AdminFee:          decimal.Zero,
		InterestAmount:    decimal.Zero,
		InstallmentAmount: decimal.NewFromInt(50000),
		AssetName:         "Item",
	})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("expected ErrForbidden on IDOR transaction creation, got %v", err)
	}

	// Partner creates transaction on behalf of Annisa -> succeeds
	out, err := uc.CreateTransaction(ctx, partnerActor, CreateTransactionInput{
		IdempotencyKey:    "partner-annisa-001",
		CustomerID:        2,
		TenorMonths:       6,
		Channel:           domain.ChannelDealer,
		OTR:               decimal.NewFromInt(1000000),
		AdminFee:          decimal.NewFromInt(50000),
		InterestAmount:    decimal.NewFromInt(120000),
		InstallmentAmount: decimal.NewFromInt(195000),
		AssetName:         "Motor Matic",
	})
	if err != nil {
		t.Fatalf("partner transaction for Annisa: %v", err)
	}
	if out.Transaction.CreatedByUserID != partnerActor.UserID {
		t.Errorf("CreatedByUserID = %d, want %d", out.Transaction.CreatedByUserID, partnerActor.UserID)
	}

	// IDOR: Budi tries to view Annisa's contract -> ErrForbidden
	if _, err := uc.GetByContractNumber(ctx, budiActor, out.Transaction.ContractNumber); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("expected ErrForbidden on IDOR GetByContractNumber, got %v", err)
	}

	// Annisa views her own contract -> succeeds
	if _, err := uc.GetByContractNumber(ctx, annisaActor, out.Transaction.ContractNumber); err != nil {
		t.Errorf("Annisa GetByContractNumber: %v", err)
	}

	// Partner lists Annisa's transactions -> succeeds
	list, err := uc.ListByCustomer(ctx, partnerActor, 2, 1, 10)
	if err != nil || list.TotalItems != 1 || len(list.Items) != 1 {
		t.Errorf("ListByCustomer = (%+v, %v), want 1 item", list, err)
	}

	// Invalid inputs
	if _, err := uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey: "", TenorMonths: 1, Channel: domain.ChannelWeb,
		OTR: decimal.NewFromInt(1000), InstallmentAmount: decimal.NewFromInt(1000), AssetName: "A",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for empty idempotency key, got %v", err)
	}

	if _, err := uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey: "bad-tenor", TenorMonths: 12, Channel: domain.ChannelWeb,
		OTR: decimal.NewFromInt(1000), InstallmentAmount: decimal.NewFromInt(1000), AssetName: "A",
	}); !errors.Is(err, domain.ErrInvalidTenor) {
		t.Errorf("expected ErrInvalidTenor, got %v", err)
	}

	if _, err := uc.CreateTransaction(ctx, budiActor, CreateTransactionInput{
		IdempotencyKey: "zero-otr", TenorMonths: 1, Channel: domain.ChannelWeb,
		OTR: decimal.Zero, InstallmentAmount: decimal.NewFromInt(1000), AssetName: "A",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for zero OTR, got %v", err)
	}
}
