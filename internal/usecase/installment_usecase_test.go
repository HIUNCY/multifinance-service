package usecase

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

type fakeInstallmentRepo struct {
	byIdem map[string]*domain.InstallmentPayment
	byTx   map[uint64][]domain.InstallmentPayment
	nextID uint64
}

func newFakeInstallmentRepo() *fakeInstallmentRepo {
	return &fakeInstallmentRepo{
		byIdem: make(map[string]*domain.InstallmentPayment),
		byTx:   make(map[uint64][]domain.InstallmentPayment),
		nextID: 1,
	}
}

func (r *fakeInstallmentRepo) Create(_ context.Context, p *domain.InstallmentPayment) error {
	if _, exists := r.byIdem[p.IdempotencyKey]; exists {
		return domain.ErrDuplicateIdempotencyKey
	}
	for _, existing := range r.byTx[p.TransactionID] {
		if existing.InstallmentNumber == p.InstallmentNumber {
			return domain.ErrInstallmentAlreadyPaid
		}
	}
	p.ID = r.nextID
	r.nextID++
	cp := *p
	r.byIdem[cp.IdempotencyKey] = &cp
	r.byTx[cp.TransactionID] = append(r.byTx[cp.TransactionID], cp)
	return nil
}

func (r *fakeInstallmentRepo) GetByIdempotencyKey(_ context.Context, key string) (*domain.InstallmentPayment, error) {
	p, ok := r.byIdem[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (r *fakeInstallmentRepo) ListByTransactionID(_ context.Context, transactionID uint64) ([]domain.InstallmentPayment, error) {
	src := r.byTx[transactionID]
	out := make([]domain.InstallmentPayment, len(src))
	copy(out, src)
	sort.Slice(out, func(i, j int) bool { return out[i].InstallmentNumber < out[j].InstallmentNumber })
	return out, nil
}

func newTestInstallmentUsecase(t *testing.T) (*InstallmentUsecase, *fakeCustomerRepo, *fakeTransactionRepo, *fakeInstallmentRepo) {
	t.Helper()
	txUC, cRepo, _, txRepo := newTestTransactionUsecase(t)
	instRepo := newFakeInstallmentRepo()

	// Seed Budi Tenor 2 contract with OTR = 150.000
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}
	out, err := txUC.CreateTransaction(context.Background(), budi, CreateTransactionInput{
		IdempotencyKey:    "seed-budi-contract",
		TenorMonths:       2,
		Channel:           domain.ChannelEcommerce,
		OTR:               decimal.NewFromInt(150000),
		AdminFee:          decimal.NewFromInt(15000),
		InterestAmount:    decimal.NewFromInt(5000),
		InstallmentAmount: decimal.NewFromInt(85000),
		AssetName:         "Kulkas 2 Pintu",
	})
	if err != nil {
		t.Fatalf("seed contract: %v", err)
	}
	_ = out

	uc := NewInstallmentUsecase(cRepo, txRepo, instRepo, noopTxManager{}, nil, nil)
	return uc, cRepo, txRepo, instRepo
}

func TestInstallmentUsecase_SequentialPaymentAndProRataLimitRestoration(t *testing.T) {
	uc, cRepo, txRepo, _ := newTestInstallmentUsecase(t)
	ctx := context.Background()
	contractNo := txRepo.all[0].ContractNumber
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}

	// Skipping installment #1 to pay #2 -> ValidationError (400)
	_, err := uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "skip-to-2",
		InstallmentNumber: 2,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when skipping installment 1, got %v", err)
	}

	// Pay installment #1 (principal=75.000, interest=2.500) -> restores ONLY 75.000 (used: 150k -> 75k)
	pay1, err := uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "pay-1",
		InstallmentNumber: 1,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if err != nil {
		t.Fatalf("PayInstallment #1: %v", err)
	}
	if pay1.IdempotentReplay || pay1.ContractStatus != domain.ContractStatusActive || pay1.RemainingInstallments != 1 {
		t.Fatalf("unexpected pay1 output: %+v", pay1)
	}
	if !cRepo.customers[1].TotalUsedLimit.Equal(decimal.NewFromInt(75000)) {
		t.Fatalf("TotalUsedLimit = %s, want 75000", cRepo.customers[1].TotalUsedLimit)
	}

	// Idempotent replay of installment #1 -> returns same payment, does NOT restore limit again!
	replay1, err := uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "pay-1",
		InstallmentNumber: 1,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if err != nil || !replay1.IdempotentReplay || replay1.Payment.ID != pay1.Payment.ID {
		t.Fatalf("expected idempotent replay, got (%+v, %v)", replay1, err)
	}
	if !cRepo.customers[1].TotalUsedLimit.Equal(decimal.NewFromInt(75000)) {
		t.Fatalf("TotalUsedLimit changed after replay: %s", cRepo.customers[1].TotalUsedLimit)
	}

	// Re-paying installment #1 with different key -> ErrInstallmentAlreadyPaid (409)
	_, err = uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "pay-1-dup",
		InstallmentNumber: 1,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if !errors.Is(err, domain.ErrInstallmentAlreadyPaid) {
		t.Fatalf("expected ErrInstallmentAlreadyPaid, got %v", err)
	}

	// Final installment #2 underpayment (70k instead of 75k) -> ErrInvalidInput (400)
	_, err = uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "pay-2-under",
		InstallmentNumber: 2,
		PrincipalPaid:     decimal.NewFromInt(70000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput on final underpayment, got %v", err)
	}

	// Final installment #2 overpayment (80k > 75k) -> ErrInvalidInput (400)
	_, err = uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "pay-2-over",
		InstallmentNumber: 2,
		PrincipalPaid:     decimal.NewFromInt(80000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput on overpayment, got %v", err)
	}

	// Final installment #2 exact settlement (75k) -> contract PAID_OFF, TotalUsedLimit restored to 0.00!
	pay2, err := uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "pay-2",
		InstallmentNumber: 2,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if err != nil {
		t.Fatalf("PayInstallment #2: %v", err)
	}
	if pay2.ContractStatus != domain.ContractStatusPaidOff || !pay2.RemainingPrincipal.IsZero() {
		t.Fatalf("expected PAID_OFF with 0 remaining, got %+v", pay2)
	}
	if !cRepo.customers[1].TotalUsedLimit.IsZero() {
		t.Fatalf("TotalUsedLimit = %s, want 0", cRepo.customers[1].TotalUsedLimit)
	}

	// Paying again after contract is PAID_OFF -> ErrContractAlreadyPaidOff (409)
	_, err = uc.PayInstallment(ctx, budi, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "pay-after-paid-off",
		InstallmentNumber: 2,
		PrincipalPaid:     decimal.NewFromInt(1000),
		InterestPaid:      decimal.Zero,
	})
	if !errors.Is(err, domain.ErrContractAlreadyPaidOff) {
		t.Fatalf("expected ErrContractAlreadyPaidOff, got %v", err)
	}

	// GetSummary reflects PAID_OFF and 2 chronological payments
	summary, err := uc.GetSummary(ctx, budi, contractNo)
	if err != nil {
		t.Fatalf("GetSummary: %v", err)
	}
	if summary.Status != domain.ContractStatusPaidOff || summary.PaidInstallments != 2 || len(summary.Payments) != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestInstallmentUsecase_AntiIDORAndPartnerAccess(t *testing.T) {
	uc, _, txRepo, _ := newTestInstallmentUsecase(t)
	ctx := context.Background()
	contractNo := txRepo.all[0].ContractNumber

	annisa := ActorContext{UserID: 4, CustomerID: 2, Role: domain.RoleCustomer}
	partner := ActorContext{UserID: 2, CustomerID: 0, Role: domain.RolePartner}

	// IDOR: Annisa cannot view or pay Budi's contract -> ErrForbidden
	if _, err := uc.GetSummary(ctx, annisa, contractNo); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("expected ErrForbidden on IDOR GetSummary, got %v", err)
	}
	if _, err := uc.PayInstallment(ctx, annisa, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "idor-pay",
		InstallmentNumber: 1,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.Zero,
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("expected ErrForbidden on IDOR PayInstallment, got %v", err)
	}

	// Partner CAN record payment for Budi's contract
	pay, err := uc.PayInstallment(ctx, partner, PayInstallmentInput{
		ContractNumber:    contractNo,
		IdempotencyKey:    "partner-pay-1",
		InstallmentNumber: 1,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
	})
	if err != nil {
		t.Fatalf("partner PayInstallment: %v", err)
	}
	if pay.Payment.CreatedByUserID != partner.UserID {
		t.Errorf("CreatedByUserID = %d, want %d", pay.Payment.CreatedByUserID, partner.UserID)
	}
}
