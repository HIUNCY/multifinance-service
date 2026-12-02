package usecase

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

type memTxContextKey struct{}

type memTxSession struct {
	lockedCustomers     []uint64
	lockedSet           map[uint64]struct{}
	pendingUsedDelta    map[uint64]decimal.Decimal
	pendingTxs          []*domain.Transaction
	pendingInstallments []*domain.InstallmentPayment
}

// inMemoryInnoDBStore simulates MySQL InnoDB ACID transactions with per-row exclusive locks
// (SELECT ... FOR UPDATE on customers.id) so concurrent tests prove zero race conditions and zero overspending.
type inMemoryInnoDBStore struct {
	metaMu             sync.Mutex
	rowLocks           map[uint64]*sync.Mutex
	customers          map[uint64]*domain.Customer
	limits             map[uint64]map[uint8]decimal.Decimal
	byContract         map[string]*domain.Transaction
	byIdempotency      map[string]*domain.Transaction
	commitOrder        []domain.Transaction
	nextTxID           uint64
	installmentsByIdem map[string]*domain.InstallmentPayment
	installmentsByTx   map[uint64][]domain.InstallmentPayment
	installmentOrder   []domain.InstallmentPayment
	nextInstallmentID  uint64
}

func newInMemoryInnoDBStore() *inMemoryInnoDBStore {
	s := &inMemoryInnoDBStore{
		rowLocks:           make(map[uint64]*sync.Mutex),
		customers:          make(map[uint64]*domain.Customer),
		limits:             make(map[uint64]map[uint8]decimal.Decimal),
		byContract:         make(map[string]*domain.Transaction),
		byIdempotency:      make(map[string]*domain.Transaction),
		nextTxID:           1,
		installmentsByIdem: make(map[string]*domain.InstallmentPayment),
		installmentsByTx:   make(map[uint64][]domain.InstallmentPayment),
		nextInstallmentID:  1,
	}

	// Seed Budi & Annisa matching study_case.md
	s.customers[1] = &domain.Customer{
		ID:             1,
		UserID:         3,
		FullName:       "Budi",
		TotalUsedLimit: decimal.Zero,
	}
	s.customers[2] = &domain.Customer{
		ID:             2,
		UserID:         4,
		FullName:       "Annisa",
		TotalUsedLimit: decimal.Zero,
	}
	s.limits[1] = map[uint8]decimal.Decimal{
		1: decimal.NewFromInt(100000),
		2: decimal.NewFromInt(200000),
		3: decimal.NewFromInt(500000),
		6: decimal.NewFromInt(700000),
	}
	s.limits[2] = map[uint8]decimal.Decimal{
		1: decimal.NewFromInt(1000000),
		2: decimal.NewFromInt(1200000),
		3: decimal.NewFromInt(1500000),
		6: decimal.NewFromInt(2000000),
	}
	return s
}

func (s *inMemoryInnoDBStore) rowLockFor(customerID uint64) *sync.Mutex {
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	mu, ok := s.rowLocks[customerID]
	if !ok {
		mu = &sync.Mutex{}
		s.rowLocks[customerID] = mu
	}
	return mu
}

func (s *inMemoryInnoDBStore) releaseLocks(sess *memTxSession) {
	for i := len(sess.lockedCustomers) - 1; i >= 0; i-- {
		s.rowLockFor(sess.lockedCustomers[i]).Unlock()
	}
}

func (s *inMemoryInnoDBStore) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	sess := &memTxSession{
		lockedSet:        make(map[uint64]struct{}),
		pendingUsedDelta: make(map[uint64]decimal.Decimal),
	}
	txCtx := context.WithValue(ctx, memTxContextKey{}, sess)

	defer func() {
		if r := recover(); r != nil {
			s.releaseLocks(sess)
			panic(r)
		}
	}()

	if err := fn(txCtx); err != nil {
		// Rollback: discard all pending changes and release row locks.
		s.releaseLocks(sess)
		return err
	}

	// Commit atomically before releasing row locks.
	s.metaMu.Lock()
	for _, tx := range sess.pendingTxs {
		if _, dup := s.byIdempotency[tx.IdempotencyKey]; dup {
			s.metaMu.Unlock()
			s.releaseLocks(sess)
			return domain.ErrDuplicateIdempotencyKey
		}
	}
	for _, p := range sess.pendingInstallments {
		if _, dup := s.installmentsByIdem[p.IdempotencyKey]; dup {
			s.metaMu.Unlock()
			s.releaseLocks(sess)
			return domain.ErrDuplicateIdempotencyKey
		}
		for _, existing := range s.installmentsByTx[p.TransactionID] {
			if existing.InstallmentNumber == p.InstallmentNumber {
				s.metaMu.Unlock()
				s.releaseLocks(sess)
				return domain.ErrInstallmentAlreadyPaid
			}
		}
	}
	for cid, delta := range sess.pendingUsedDelta {
		updated := s.customers[cid].TotalUsedLimit.Add(delta)
		if updated.IsNegative() {
			updated = decimal.Zero
		}
		s.customers[cid].TotalUsedLimit = updated
	}
	for _, tx := range sess.pendingTxs {
		tx.ID = s.nextTxID
		s.nextTxID++
		cp := *tx
		s.byContract[cp.ContractNumber] = &cp
		s.byIdempotency[cp.IdempotencyKey] = &cp
		s.commitOrder = append(s.commitOrder, cp)
	}
	for _, p := range sess.pendingInstallments {
		p.ID = s.nextInstallmentID
		s.nextInstallmentID++
		cp := *p
		s.installmentsByIdem[cp.IdempotencyKey] = &cp
		s.installmentsByTx[cp.TransactionID] = append(s.installmentsByTx[cp.TransactionID], cp)
		s.installmentOrder = append(s.installmentOrder, cp)
	}
	s.metaMu.Unlock()

	s.releaseLocks(sess)
	return nil
}

type memCustomerRepo struct{ s *inMemoryInnoDBStore }
type memLimitRepo struct{ s *inMemoryInnoDBStore }
type memTxRepo struct{ s *inMemoryInnoDBStore }

func newConcurrentTestUsecase() (*TransactionUsecase, *inMemoryInnoDBStore) {
	store := newInMemoryInnoDBStore()
	uc := NewTransactionUsecase(
		&memCustomerRepo{s: store},
		&memLimitRepo{s: store},
		&memTxRepo{s: store},
		store,
		nil,
		nil,
	)
	return uc, store
}

// --- domain.CustomerRepository ---

func (r *memCustomerRepo) Create(_ context.Context, _ *domain.Customer) error { return nil }
func (r *memCustomerRepo) GetByUserID(_ context.Context, _ uint64) (*domain.Customer, error) {
	return nil, domain.ErrNotFound
}
func (r *memCustomerRepo) GetByNIKHash(_ context.Context, _ string) (*domain.Customer, error) {
	return nil, domain.ErrNotFound
}
func (r *memCustomerRepo) UpdateProfile(_ context.Context, _ *domain.Customer) error { return nil }
func (r *memCustomerRepo) UpdateDocumentURL(_ context.Context, _ uint64, _ domain.DocumentType, _ string) error {
	return nil
}

func (r *memCustomerRepo) GetByID(_ context.Context, id uint64) (*domain.Customer, error) {
	return r.s.getCustomerByID(id)
}

func (s *inMemoryInnoDBStore) getCustomerByID(id uint64) (*domain.Customer, error) {
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	c, ok := s.customers[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (r *memCustomerRepo) GetByIDForUpdate(ctx context.Context, id uint64) (*domain.Customer, error) {
	s := r.s
	if sess, ok := ctx.Value(memTxContextKey{}).(*memTxSession); ok && sess != nil {
		if _, held := sess.lockedSet[id]; !held {
			s.rowLockFor(id).Lock()
			sess.lockedSet[id] = struct{}{}
			sess.lockedCustomers = append(sess.lockedCustomers, id)
		}
	}
	// Encourage scheduler interleaving while row lock is held to stress-test isolation.
	runtime.Gosched()

	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	c, ok := s.customers[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *c
	if sess, ok := ctx.Value(memTxContextKey{}).(*memTxSession); ok && sess != nil {
		if delta, exists := sess.pendingUsedDelta[id]; exists {
			cp.TotalUsedLimit = cp.TotalUsedLimit.Add(delta)
		}
	}
	return &cp, nil
}

func (r *memCustomerRepo) AddUsedLimit(ctx context.Context, customerID uint64, delta decimal.Decimal) error {
	s := r.s
	// Yield before applying mutation to maximize race-window pressure.
	time.Sleep(100 * time.Microsecond)
	if sess, ok := ctx.Value(memTxContextKey{}).(*memTxSession); ok && sess != nil {
		sess.pendingUsedDelta[customerID] = sess.pendingUsedDelta[customerID].Add(delta)
		return nil
	}
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	c, ok := s.customers[customerID]
	if !ok {
		return domain.ErrNotFound
	}
	c.TotalUsedLimit = c.TotalUsedLimit.Add(delta)
	return nil
}

func (r *memCustomerRepo) RestoreUsedLimit(ctx context.Context, customerID uint64, amount decimal.Decimal) error {
	return r.AddUsedLimit(ctx, customerID, amount.Neg())
}

// --- domain.LimitRepository ---

func (r *memLimitRepo) GetByCustomerID(_ context.Context, customerID uint64) ([]domain.CustomerLimit, error) {
	s := r.s
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	m := s.limits[customerID]
	out := make([]domain.CustomerLimit, 0, len(m))
	for t, amt := range m {
		out = append(out, domain.CustomerLimit{CustomerID: customerID, TenorMonths: t, LimitAmount: amt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TenorMonths < out[j].TenorMonths })
	return out, nil
}

func (r *memLimitRepo) GetByCustomerAndTenor(_ context.Context, customerID uint64, tenor uint8) (*domain.CustomerLimit, error) {
	s := r.s
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	amt, ok := s.limits[customerID][tenor]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &domain.CustomerLimit{CustomerID: customerID, TenorMonths: tenor, LimitAmount: amt}, nil
}

func (r *memLimitRepo) UpsertLimits(_ context.Context, _ uint64, _ []domain.CustomerLimit) error {
	return nil
}

// --- domain.TransactionRepository ---

func (r *memTxRepo) Create(ctx context.Context, tx *domain.Transaction) error {
	s := r.s
	if sess, ok := ctx.Value(memTxContextKey{}).(*memTxSession); ok && sess != nil {
		s.metaMu.Lock()
		_, dup := s.byIdempotency[tx.IdempotencyKey]
		s.metaMu.Unlock()
		if dup {
			return domain.ErrDuplicateIdempotencyKey
		}
		sess.pendingTxs = append(sess.pendingTxs, tx)
		return nil
	}
	return errors.New("Create called outside transaction")
}

func (r *memTxRepo) GetByContractNumber(_ context.Context, contractNumber string) (*domain.Transaction, error) {
	s := r.s
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	tx, ok := s.byContract[contractNumber]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *tx
	return &cp, nil
}

func (r *memTxRepo) GetByIdempotencyKey(_ context.Context, key string) (*domain.Transaction, error) {
	s := r.s
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	tx, ok := s.byIdempotency[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *tx
	return &cp, nil
}

func (r *memTxRepo) ListByCustomerID(_ context.Context, customerID uint64, limit, offset int) ([]domain.Transaction, int64, error) {
	s := r.s
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	var filtered []domain.Transaction
	for _, tx := range s.commitOrder {
		if tx.CustomerID == customerID {
			filtered = append(filtered, tx)
		}
	}
	return filtered, int64(len(filtered)), nil
}

// =============================================================================
// Concurrency & Race Condition Test Suite (run with `go test -race`)
// =============================================================================

func TestConcurrentTransactions_SameTenorBurst(t *testing.T) {
	uc, store := newConcurrentTestUsecase()
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}
	channels := []domain.Channel{domain.ChannelWeb, domain.ChannelEcommerce, domain.ChannelDealer}

	const workers = 20
	startCh := make(chan struct{})
	var wg sync.WaitGroup

	var (
		mu          sync.Mutex
		succeeded   int
		rejected    int
		unexpected  []error
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh

			_, err := uc.CreateTransaction(context.Background(), budi, CreateTransactionInput{
				IdempotencyKey:    fmt.Sprintf("burst-budi-%02d", idx),
				TenorMonths:       2, // Budi Tenor 2 ceiling = 200.000
				Channel:           channels[idx%len(channels)],
				OTR:               decimal.NewFromInt(150000),
				AdminFee:          decimal.NewFromInt(10000),
				InterestAmount:    decimal.NewFromInt(5000),
				InstallmentAmount: decimal.NewFromInt(82500),
				AssetName:         "White Goods Item",
			})

			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, domain.ErrInsufficientLimit):
				rejected++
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
	if succeeded != 1 || rejected != workers-1 {
		t.Fatalf("succeeded=%d rejected=%d, want 1/%d", succeeded, rejected, workers-1)
	}

	budiState, _ := store.getCustomerByID(1)
	if !budiState.TotalUsedLimit.Equal(decimal.NewFromInt(150000)) {
		t.Fatalf("Budi TotalUsedLimit = %s, want 150000", budiState.TotalUsedLimit)
	}

	// Verify cross-tenor remaining limits: T1=0, T2=50k, T3=350k, T6=550k
	expectedAvail := map[uint8]int64{1: 0, 2: 50000, 3: 350000, 6: 550000}
	for tenor, ceiling := range store.limits[1] {
		got := ComputeAvailableLimit(ceiling, budiState.TotalUsedLimit)
		want := decimal.NewFromInt(expectedAvail[tenor])
		if !got.Equal(want) {
			t.Errorf("tenor %d available = %s, want %s", tenor, got, want)
		}
	}
}

func TestConcurrentTransactions_CrossTenorSpending(t *testing.T) {
	uc, store := newConcurrentTestUsecase()
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}

	type reqSpec struct {
		tenor uint8
		otr   int64
	}
	var requests []reqSpec
	for i := 0; i < 5; i++ {
		requests = append(requests,
			reqSpec{tenor: 1, otr: 100000},
			reqSpec{tenor: 2, otr: 150000},
			reqSpec{tenor: 6, otr: 400000},
		)
	}

	startCh := make(chan struct{})
	var wg sync.WaitGroup
	errCh := make(chan error, len(requests))

	for i, r := range requests {
		wg.Add(1)
		go func(idx int, spec reqSpec) {
			defer wg.Done()
			<-startCh
			_, err := uc.CreateTransaction(context.Background(), budi, CreateTransactionInput{
				IdempotencyKey:    fmt.Sprintf("cross-tenor-%02d", idx),
				TenorMonths:       spec.tenor,
				Channel:           domain.ChannelEcommerce,
				OTR:               decimal.NewFromInt(spec.otr),
				AdminFee:          decimal.NewFromInt(5000),
				InterestAmount:    decimal.NewFromInt(2000),
				InstallmentAmount: decimal.NewFromInt(spec.otr),
				AssetName:         "Cross-Tenor Asset",
			})
			if err != nil && !errors.Is(err, domain.ErrInsufficientLimit) {
				errCh <- err
			}
		}(i, r)
	}

	close(startCh)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("unexpected error: %v", err)
	}

	// Prove strict serializability: replay committed transactions in commit order.
	runningUsed := decimal.Zero
	for i, tx := range store.commitOrder {
		ceiling := store.limits[1][tx.TenorMonths]
		available := ceiling.Sub(runningUsed)
		if available.LessThan(tx.OTR) {
			t.Fatalf("overspend detected at commit #%d: tenor=%d ceiling=%s runningUsed=%s otr=%s",
				i+1, tx.TenorMonths, ceiling, runningUsed, tx.OTR)
		}
		runningUsed = runningUsed.Add(tx.OTR)
	}

	budiState, _ := store.getCustomerByID(1)
	if !runningUsed.Equal(budiState.TotalUsedLimit) {
		t.Fatalf("committed OTR sum (%s) != TotalUsedLimit (%s)", runningUsed, budiState.TotalUsedLimit)
	}
	if budiState.TotalUsedLimit.GreaterThan(decimal.NewFromInt(700000)) {
		t.Fatalf("TotalUsedLimit (%s) exceeded Budi max ceiling 700000", budiState.TotalUsedLimit)
	}
}

func TestConcurrentTransactions_MultiCustomerParallelism(t *testing.T) {
	uc, store := newConcurrentTestUsecase()
	partner := ActorContext{UserID: 2, CustomerID: 0, Role: domain.RolePartner}

	startCh := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	budiOK, annisaOK := 0, 0

	// 10 parallel 100k requests for Budi on Tenor 2 (limit 200k -> exactly 2 must succeed)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh
			_, err := uc.CreateTransaction(context.Background(), partner, CreateTransactionInput{
				IdempotencyKey:    fmt.Sprintf("multi-budi-%02d", idx),
				CustomerID:        1,
				TenorMonths:       2,
				Channel:           domain.ChannelDealer,
				OTR:               decimal.NewFromInt(100000),
				AdminFee:          decimal.Zero,
				InterestAmount:    decimal.Zero,
				InstallmentAmount: decimal.NewFromInt(50000),
				AssetName:         "Budi Item",
			})
			if err == nil {
				mu.Lock()
				budiOK++
				mu.Unlock()
			}
		}(i)
	}

	// 10 parallel 500k requests for Annisa on Tenor 6 (limit 2.000.000 -> exactly 4 must succeed)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh
			_, err := uc.CreateTransaction(context.Background(), partner, CreateTransactionInput{
				IdempotencyKey:    fmt.Sprintf("multi-annisa-%02d", idx),
				CustomerID:        2,
				TenorMonths:       6,
				Channel:           domain.ChannelEcommerce,
				OTR:               decimal.NewFromInt(500000),
				AdminFee:          decimal.Zero,
				InterestAmount:    decimal.Zero,
				InstallmentAmount: decimal.NewFromInt(90000),
				AssetName:         "Annisa Item",
			})
			if err == nil {
				mu.Lock()
				annisaOK++
				mu.Unlock()
			}
		}(i)
	}

	close(startCh)
	wg.Wait()

	if budiOK != 2 {
		t.Errorf("Budi succeeded = %d, want 2", budiOK)
	}
	if annisaOK != 4 {
		t.Errorf("Annisa succeeded = %d, want 4", annisaOK)
	}

	budiState, _ := store.getCustomerByID(1)
	annisaState, _ := store.getCustomerByID(2)
	if !budiState.TotalUsedLimit.Equal(decimal.NewFromInt(200000)) {
		t.Errorf("Budi TotalUsedLimit = %s, want 200000", budiState.TotalUsedLimit)
	}
	if !annisaState.TotalUsedLimit.Equal(decimal.NewFromInt(2000000)) {
		t.Errorf("Annisa TotalUsedLimit = %s, want 2000000", annisaState.TotalUsedLimit)
	}
}

func TestConcurrentTransactions_DuplicateIdempotencyKeyRace(t *testing.T) {
	uc, store := newConcurrentTestUsecase()
	budi := ActorContext{UserID: 3, CustomerID: 1, Role: domain.RoleCustomer}

	const workers = 10
	startCh := make(chan struct{})
	var wg sync.WaitGroup

	var (
		mu        sync.Mutex
		created   int
		replayed  int
		contracts = make(map[string]struct{})
		errs      []error
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh

			out, err := uc.CreateTransaction(context.Background(), budi, CreateTransactionInput{
				IdempotencyKey:    "shared-race-idem-key-001",
				TenorMonths:       2,
				Channel:           domain.ChannelWeb,
				OTR:               decimal.NewFromInt(100000),
				AdminFee:          decimal.NewFromInt(5000),
				InterestAmount:    decimal.NewFromInt(2000),
				InstallmentAmount: decimal.NewFromInt(53500),
				AssetName:         "Microwave",
			})

			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			contracts[out.Transaction.ContractNumber] = struct{}{}
			if out.IdempotentReplay {
				replayed++
			} else {
				created++
			}
		}()
	}

	close(startCh)
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("unexpected errors on duplicate idempotency race: %v", errs)
	}
	if created != 1 || replayed != workers-1 {
		t.Fatalf("created=%d replayed=%d, want 1/%d", created, replayed, workers-1)
	}
	if len(contracts) != 1 {
		t.Fatalf("expected all %d callers to receive 1 identical contract number, got %d distinct", workers, len(contracts))
	}

	budiState, _ := store.getCustomerByID(1)
	if !budiState.TotalUsedLimit.Equal(decimal.NewFromInt(100000)) {
		t.Fatalf("TotalUsedLimit = %s, want 100000 (no double deduction)", budiState.TotalUsedLimit)
	}
}
