package usecase

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

type memInstallmentRepo struct{ s *inMemoryInnoDBStore }

func (r *memInstallmentRepo) Create(ctx context.Context, payment *domain.InstallmentPayment) error {
	s := r.s
	if sess, ok := ctx.Value(memTxContextKey{}).(*memTxSession); ok && sess != nil {
		s.metaMu.Lock()
		_, dupKey := s.installmentsByIdem[payment.IdempotencyKey]
		dupNum := false
		for _, existing := range s.installmentsByTx[payment.TransactionID] {
			if existing.InstallmentNumber == payment.InstallmentNumber {
				dupNum = true
				break
			}
		}
		s.metaMu.Unlock()
		if dupKey {
			return domain.ErrDuplicateIdempotencyKey
		}
		if dupNum {
			return domain.ErrInstallmentAlreadyPaid
		}
		sess.pendingInstallments = append(sess.pendingInstallments, payment)
		return nil
	}
	return errors.New("installment Create called outside transaction")
}

func (r *memInstallmentRepo) GetByIdempotencyKey(_ context.Context, key string) (*domain.InstallmentPayment, error) {
	s := r.s
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	p, ok := s.installmentsByIdem[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (r *memInstallmentRepo) ListByTransactionID(_ context.Context, transactionID uint64) ([]domain.InstallmentPayment, error) {
	s := r.s
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	src := s.installmentsByTx[transactionID]
	out := make([]domain.InstallmentPayment, len(src))
	copy(out, src)
	sort.Slice(out, func(i, j int) bool { return out[i].InstallmentNumber < out[j].InstallmentNumber })
	return out, nil
}

func newConcurrentInstallmentTestSuite() (*TransactionUsecase, *InstallmentUsecase, *inMemoryInnoDBStore) {
	store := newInMemoryInnoDBStore()
	cRepo := &memCustomerRepo{s: store}
	lRepo := &memLimitRepo{s: store}
	txRepo := &memTxRepo{s: store}
	instRepo := &memInstallmentRepo{s: store}

	txUC := NewTransactionUsecase(cRepo, lRepo, txRepo, store, nil, nil)
	instUC := NewInstallmentUsecase(cRepo, txRepo, instRepo, store, nil, nil)
	return txUC, instUC, store
}

// =============================================================================
// Concurrency & Race Condition Test Suite for Installment Repayments
// =============================================================================

func TestConcurrentInstallments_SameInstallmentBurst(t *testing.T) {
	txUC, instUC, store := newConcurrentInstallmentTestSuite()
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}

	// Seed Budi Tenor 2 contract with OTR = 150.000
	created, err := txUC.CreateTransaction(context.Background(), budi, CreateTransactionInput{
		IdempotencyKey:    "burst-seed-contract",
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

	const workers = 10
	startCh := make(chan struct{})
	var wg sync.WaitGroup
	var (
		mu         sync.Mutex
		succeeded  int
		conflicts  int
		unexpected []error
	)

	// 10 goroutines concurrently attempt to pay installment #1 with distinct idempotency keys
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh

			_, err := instUC.PayInstallment(context.Background(), budi, PayInstallmentInput{
				ContractNumber:    created.Transaction.ContractNumber,
				IdempotencyKey:    fmt.Sprintf("inst1-burst-%02d", idx),
				InstallmentNumber: 1,
				PrincipalPaid:     decimal.NewFromInt(75000),
				InterestPaid:      decimal.NewFromInt(2500),
			})

			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, domain.ErrInstallmentAlreadyPaid):
				conflicts++
			default:
				unexpected = append(unexpected, err)
			}
		}(i)
	}

	close(startCh)
	wg.Wait()

	if len(unexpected) > 0 {
		t.Fatalf("unexpected errors: %v", unexpected)
	}
	if succeeded != 1 || conflicts != workers-1 {
		t.Fatalf("succeeded=%d conflicts=%d, want 1/%d", succeeded, conflicts, workers-1)
	}

	// Limit must be restored EXACTLY once: 150.000 - 75.000 = 75.000
	budiState, _ := store.getCustomerByID(1)
	if !budiState.TotalUsedLimit.Equal(decimal.NewFromInt(75000)) {
		t.Fatalf("Budi TotalUsedLimit = %s, want 75000", budiState.TotalUsedLimit)
	}
}

func TestConcurrentInstallments_DuplicateIdempotencyKeyRace(t *testing.T) {
	txUC, instUC, store := newConcurrentInstallmentTestSuite()
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}

	created, err := txUC.CreateTransaction(context.Background(), budi, CreateTransactionInput{
		IdempotencyKey:    "idem-seed-contract",
		TenorMonths:       2,
		Channel:           domain.ChannelWeb,
		OTR:               decimal.NewFromInt(150000),
		AdminFee:          decimal.Zero,
		InterestAmount:    decimal.Zero,
		InstallmentAmount: decimal.NewFromInt(75000),
		AssetName:         "Mesin Cuci",
	})
	if err != nil {
		t.Fatalf("seed contract: %v", err)
	}

	const workers = 10
	startCh := make(chan struct{})
	var wg sync.WaitGroup
	var (
		mu         sync.Mutex
		createdCnt int
		replayCnt  int
		paymentIDs = make(map[uint64]struct{})
		errs       []error
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh

			out, err := instUC.PayInstallment(context.Background(), budi, PayInstallmentInput{
				ContractNumber:    created.Transaction.ContractNumber,
				IdempotencyKey:    "shared-repayment-idem-001",
				InstallmentNumber: 1,
				PrincipalPaid:     decimal.NewFromInt(75000),
				InterestPaid:      decimal.NewFromInt(2500),
			})

			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			paymentIDs[out.Payment.ID] = struct{}{}
			if out.IdempotentReplay {
				replayCnt++
			} else {
				createdCnt++
			}
		}()
	}

	close(startCh)
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if createdCnt != 1 || replayCnt != workers-1 || len(paymentIDs) != 1 {
		t.Fatalf("created=%d replayed=%d distinctIDs=%d, want 1/%d/1", createdCnt, replayCnt, len(paymentIDs), workers-1)
	}

	budiState, _ := store.getCustomerByID(1)
	if !budiState.TotalUsedLimit.Equal(decimal.NewFromInt(75000)) {
		t.Fatalf("TotalUsedLimit = %s, want 75000 (no double restoration)", budiState.TotalUsedLimit)
	}
}

func TestConcurrentInstallments_MixedBorrowingAndRepayment(t *testing.T) {
	txUC, instUC, store := newConcurrentInstallmentTestSuite()
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}

	// Start with Budi borrowing 200.000 on Tenor 2 (exhausting Tenor 2 completely)
	seedTx, err := txUC.CreateTransaction(context.Background(), budi, CreateTransactionInput{
		IdempotencyKey:    "mixed-seed-tx",
		TenorMonths:       2,
		Channel:           domain.ChannelDealer,
		OTR:               decimal.NewFromInt(200000),
		AdminFee:          decimal.NewFromInt(10000),
		InterestAmount:    decimal.NewFromInt(10000),
		InstallmentAmount: decimal.NewFromInt(110000),
		AssetName:         "AC Split",
	})
	if err != nil {
		t.Fatalf("seed contract: %v", err)
	}

	startCh := make(chan struct{})
	var wg sync.WaitGroup
	errCh := make(chan error, 20)

	// Worker group A: Sequentially repay installment #1 (100k) and #2 (100k) while concurrent borrows happen
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-startCh
		for inst := uint8(1); inst <= 2; inst++ {
			if _, err := instUC.PayInstallment(context.Background(), budi, PayInstallmentInput{
				ContractNumber:    seedTx.Transaction.ContractNumber,
				IdempotencyKey:    fmt.Sprintf("mixed-repay-%d", inst),
				InstallmentNumber: inst,
				PrincipalPaid:     decimal.NewFromInt(100000),
				InterestPaid:      decimal.NewFromInt(5000),
			}); err != nil {
				errCh <- fmt.Errorf("repay #%d: %w", inst, err)
			}
		}
	}()

	// Worker group B: 10 concurrent new borrowing requests on Tenor 2 (OTR 100k) & Tenor 6 (OTR 300k)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh
			tenor := uint8(2)
			otr := int64(100000)
			if idx%2 == 1 {
				tenor = 6
				otr = 300000
			}
			_, err := txUC.CreateTransaction(context.Background(), budi, CreateTransactionInput{
				IdempotencyKey:    fmt.Sprintf("mixed-borrow-%02d", idx),
				TenorMonths:       tenor,
				Channel:           domain.ChannelEcommerce,
				OTR:               decimal.NewFromInt(otr),
				AdminFee:          decimal.Zero,
				InterestAmount:    decimal.Zero,
				InstallmentAmount: decimal.NewFromInt(otr),
				AssetName:         "Concurrent Asset",
			})
			if err != nil && !errors.Is(err, domain.ErrInsufficientLimit) {
				errCh <- fmt.Errorf("borrow #%d: %w", idx, err)
			}
		}(i)
	}

	close(startCh)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("unexpected error in mixed borrowing/repayment test: %v", err)
	}

	// Verify exact accounting invariant:
	//   final total_used_limit == sum(committed tx OTR) - sum(committed installment principal_paid)
	totalBorrowed := decimal.Zero
	for _, tx := range store.commitOrder {
		totalBorrowed = totalBorrowed.Add(tx.OTR)
	}
	totalRepaid := decimal.Zero
	for _, p := range store.installmentOrder {
		totalRepaid = totalRepaid.Add(p.PrincipalPaid)
	}

	expectedUsed := totalBorrowed.Sub(totalRepaid)
	budiState, _ := store.getCustomerByID(1)

	if !budiState.TotalUsedLimit.Equal(expectedUsed) {
		t.Fatalf("accounting mismatch: TotalUsedLimit=%s, expected borrowed(%s) - repaid(%s) = %s",
			budiState.TotalUsedLimit, totalBorrowed, totalRepaid, expectedUsed)
	}
	if budiState.TotalUsedLimit.IsNegative() || budiState.TotalUsedLimit.GreaterThan(decimal.NewFromInt(700000)) {
		t.Fatalf("TotalUsedLimit (%s) out of valid bounds [0, 700000]", budiState.TotalUsedLimit)
	}
}
