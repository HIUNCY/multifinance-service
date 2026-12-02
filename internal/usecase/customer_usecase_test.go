package usecase

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/crypto"
	"github.com/hiuncy/multifinance-service/internal/pkg/storage"
)

type fakeCustomerRepo struct {
	customers map[uint64]*domain.Customer
}

func newFakeCustomerRepo() *fakeCustomerRepo {
	return &fakeCustomerRepo{customers: make(map[uint64]*domain.Customer)}
}

func (r *fakeCustomerRepo) Create(_ context.Context, c *domain.Customer) error {
	cp := *c
	r.customers[c.ID] = &cp
	return nil
}

func (r *fakeCustomerRepo) GetByID(_ context.Context, id uint64) (*domain.Customer, error) {
	c, ok := r.customers[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (r *fakeCustomerRepo) GetByUserID(_ context.Context, userID uint64) (*domain.Customer, error) {
	for _, c := range r.customers {
		if c.UserID == userID {
			cp := *c
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *fakeCustomerRepo) GetByNIKHash(_ context.Context, nikHash string) (*domain.Customer, error) {
	for _, c := range r.customers {
		if c.NIKHash == nikHash {
			cp := *c
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *fakeCustomerRepo) GetByIDForUpdate(ctx context.Context, id uint64) (*domain.Customer, error) {
	return r.GetByID(ctx, id)
}

func (r *fakeCustomerRepo) UpdateProfile(_ context.Context, c *domain.Customer) error {
	if _, ok := r.customers[c.ID]; !ok {
		return domain.ErrNotFound
	}
	cp := *c
	r.customers[c.ID] = &cp
	return nil
}

func (r *fakeCustomerRepo) UpdateDocumentURL(_ context.Context, customerID uint64, docType domain.DocumentType, url string) error {
	c, ok := r.customers[customerID]
	if !ok {
		return domain.ErrNotFound
	}
	u := url
	switch docType {
	case domain.DocumentTypeKTP:
		c.KTPPhotoURL = &u
	case domain.DocumentTypeSelfie:
		c.SelfiePhotoURL = &u
	default:
		return domain.ErrInvalidInput
	}
	return nil
}

func (r *fakeCustomerRepo) AddUsedLimit(_ context.Context, customerID uint64, delta decimal.Decimal) error {
	c, ok := r.customers[customerID]
	if !ok {
		return domain.ErrNotFound
	}
	c.TotalUsedLimit = c.TotalUsedLimit.Add(delta)
	return nil
}

func (r *fakeCustomerRepo) RestoreUsedLimit(_ context.Context, customerID uint64, amount decimal.Decimal) error {
	c, ok := r.customers[customerID]
	if !ok {
		return domain.ErrNotFound
	}
	updated := c.TotalUsedLimit.Sub(amount)
	if updated.IsNegative() {
		updated = decimal.Zero
	}
	c.TotalUsedLimit = updated
	return nil
}

type fakeLimitRepo struct {
	limits map[uint64]map[uint8]decimal.Decimal
}

func newFakeLimitRepo() *fakeLimitRepo {
	return &fakeLimitRepo{limits: make(map[uint64]map[uint8]decimal.Decimal)}
}

func (r *fakeLimitRepo) GetByCustomerID(_ context.Context, customerID uint64) ([]domain.CustomerLimit, error) {
	tenors := r.limits[customerID]
	out := make([]domain.CustomerLimit, 0, len(tenors))
	for t, amt := range tenors {
		out = append(out, domain.CustomerLimit{
			CustomerID:  customerID,
			TenorMonths: t,
			LimitAmount: amt,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TenorMonths < out[j].TenorMonths })
	return out, nil
}

func (r *fakeLimitRepo) GetByCustomerAndTenor(_ context.Context, customerID uint64, tenor uint8) (*domain.CustomerLimit, error) {
	amt, ok := r.limits[customerID][tenor]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &domain.CustomerLimit{CustomerID: customerID, TenorMonths: tenor, LimitAmount: amt}, nil
}

func (r *fakeLimitRepo) UpsertLimits(_ context.Context, customerID uint64, limits []domain.CustomerLimit) error {
	if r.limits[customerID] == nil {
		r.limits[customerID] = make(map[uint8]decimal.Decimal)
	}
	for _, lim := range limits {
		r.limits[customerID][lim.TenorMonths] = lim.LimitAmount
	}
	return nil
}

func newTestCustomerUsecase(t *testing.T) (*CustomerUsecase, *fakeCustomerRepo, *fakeLimitRepo, *crypto.PIICipher) {
	t.Helper()
	encKey, _ := hex.DecodeString("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	hmacKey, _ := hex.DecodeString("fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210")
	cipher, err := crypto.NewPIICipher(encKey, hmacKey)
	if err != nil {
		t.Fatalf("NewPIICipher: %v", err)
	}

	cRepo := newFakeCustomerRepo()
	lRepo := newFakeLimitRepo()

	budiEnc, _ := cipher.Encrypt("3171011405920001")
	annisaEnc, _ := cipher.Encrypt("3273026211940002")
	ktpURL := "/storage/uploads/ktp/budi.jpg"

	cRepo.customers[1] = &domain.Customer{
		ID:             1,
		UserID:         3,
		NIKEncrypted:   budiEnc,
		NIKHash:        cipher.BlindIndex("3171011405920001"),
		FullName:       "Budi",
		LegalName:      "BUDI SANTOSO",
		BirthPlace:     "Jakarta",
		BirthDate:      time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC),
		Salary:         decimal.NewFromInt(8000000),
		KTPPhotoURL:    &ktpURL,
		TotalUsedLimit: decimal.Zero,
	}
	cRepo.customers[2] = &domain.Customer{
		ID:             2,
		UserID:         4,
		NIKEncrypted:   annisaEnc,
		NIKHash:        cipher.BlindIndex("3273026211940002"),
		FullName:       "Annisa",
		LegalName:      "ANNISA PUTRI",
		BirthPlace:     "Bandung",
		BirthDate:      time.Date(1994, 11, 22, 0, 0, 0, 0, time.UTC),
		Salary:         decimal.NewFromInt(15000000),
		TotalUsedLimit: decimal.Zero,
	}

	lRepo.limits[1] = map[uint8]decimal.Decimal{
		1: decimal.NewFromInt(100000),
		2: decimal.NewFromInt(200000),
		3: decimal.NewFromInt(500000),
		6: decimal.NewFromInt(700000),
	}
	lRepo.limits[2] = map[uint8]decimal.Decimal{
		1: decimal.NewFromInt(1000000),
		2: decimal.NewFromInt(1200000),
		3: decimal.NewFromInt(1500000),
		6: decimal.NewFromInt(2000000),
	}

	localStore, err := storage.NewLocalStorage(t.TempDir(), 5*1024*1024)
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	uc := NewCustomerUsecase(cRepo, lRepo, noopTxManager{}, cipher, localStore, nil)
	return uc, cRepo, lRepo, cipher
}

func TestCustomerUsecase_GetProfile_RoleBasedNIKVisibility(t *testing.T) {
	uc, _, _, _ := newTestCustomerUsecase(t)
	ctx := context.Background()

	// CUSTOMER owner sees plaintext NIK
	ownerView, err := uc.GetProfile(ctx, 1, domain.RoleCustomer)
	if err != nil {
		t.Fatalf("GetProfile owner: %v", err)
	}
	if ownerView.NIK != "3171011405920001" {
		t.Errorf("owner NIK = %q, want plaintext", ownerView.NIK)
	}

	// ADMIN sees plaintext NIK
	adminView, err := uc.GetProfile(ctx, 1, domain.RoleAdmin)
	if err != nil {
		t.Fatalf("GetProfile admin: %v", err)
	}
	if adminView.NIK != "3171011405920001" {
		t.Errorf("admin NIK = %q, want plaintext", adminView.NIK)
	}

	// PARTNER receives masked NIK (least-privilege PII protection)
	partnerView, err := uc.GetProfile(ctx, 1, domain.RolePartner)
	if err != nil {
		t.Fatalf("GetProfile partner: %v", err)
	}
	if partnerView.NIK != "3171********0001" {
		t.Errorf("partner NIK = %q, want 3171********0001", partnerView.NIK)
	}

	// Missing customer -> ErrNotFound
	if _, err := uc.GetProfile(ctx, 999, domain.RoleAdmin); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestCustomerUsecase_GetLimits_SharedCrossTenorFormula(t *testing.T) {
	uc, cRepo, _, _ := newTestCustomerUsecase(t)
	ctx := context.Background()

	tests := []struct {
		name       string
		customerID uint64
		usedOTR    int64
		wantAvail  map[uint8]int64
	}{
		{
			name:       "Budi initial limits (used = 0)",
			customerID: 1,
			usedOTR:    0,
			wantAvail:  map[uint8]int64{1: 100000, 2: 200000, 3: 500000, 6: 700000},
		},
		{
			name:       "Budi spends 150k on Tenor 2 -> Tenor 1 clamped to 0, others reduced by 150k",
			customerID: 1,
			usedOTR:    150000,
			wantAvail:  map[uint8]int64{1: 0, 2: 50000, 3: 350000, 6: 550000},
		},
		{
			name:       "Budi exhausts max ceiling (used = 700k) -> all tenors 0",
			customerID: 1,
			usedOTR:    700000,
			wantAvail:  map[uint8]int64{1: 0, 2: 0, 3: 0, 6: 0},
		},
		{
			name:       "Annisa spends 1.1M -> T1=0, T2=100k, T3=400k, T6=900k",
			customerID: 2,
			usedOTR:    1100000,
			wantAvail:  map[uint8]int64{1: 0, 2: 100000, 3: 400000, 6: 900000},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cRepo.customers[tc.customerID].TotalUsedLimit = decimal.NewFromInt(tc.usedOTR)

			summary, err := uc.GetLimits(ctx, tc.customerID)
			if err != nil {
				t.Fatalf("GetLimits: %v", err)
			}
			if !summary.TotalUsedLimit.Equal(decimal.NewFromInt(tc.usedOTR)) {
				t.Errorf("TotalUsedLimit = %s, want %d", summary.TotalUsedLimit, tc.usedOTR)
			}
			for _, td := range summary.Tenors {
				want := decimal.NewFromInt(tc.wantAvail[td.TenorMonths])
				if !td.AvailableLimit.Equal(want) {
					t.Errorf("tenor %d available = %s, want %s", td.TenorMonths, td.AvailableLimit, want)
				}
			}
		})
	}
}

func TestCustomerUsecase_UpdateProfileAndSetLimits(t *testing.T) {
	uc, _, _, _ := newTestCustomerUsecase(t)
	ctx := context.Background()

	// Update profile preserves existing KTPPhotoURL when omitted
	updated, err := uc.UpdateProfile(ctx, 1, UpdateCustomerProfileInput{
		FullName:   "Budi Santoso",
		LegalName:  "BUDI SANTOSO",
		BirthPlace: "Jakarta Selatan",
		BirthDate:  time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC),
		Salary:     decimal.NewFromInt(10000000),
	})
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if updated.KTPPhotoURL == nil || *updated.KTPPhotoURL != "/storage/uploads/ktp/budi.jpg" {
		t.Errorf("expected existing KTPPhotoURL preserved, got %v", updated.KTPPhotoURL)
	}

	// Negative salary rejected
	if _, err := uc.UpdateProfile(ctx, 1, UpdateCustomerProfileInput{
		FullName: "Budi", LegalName: "BUDI", BirthPlace: "JKT",
		BirthDate: time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC),
		Salary:    decimal.NewFromInt(-100),
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for negative salary, got %v", err)
	}

	// SetLimits success
	summary, err := uc.SetLimits(ctx, 1, []SetTenorLimitInput{
		{TenorMonths: 1, LimitAmount: decimal.NewFromInt(250000)},
		{TenorMonths: 6, LimitAmount: decimal.NewFromInt(1000000)},
	})
	if err != nil {
		t.Fatalf("SetLimits: %v", err)
	}
	if len(summary.Tenors) != 4 || !summary.Tenors[0].LimitAmount.Equal(decimal.NewFromInt(250000)) {
		t.Errorf("unexpected updated summary: %+v", summary)
	}

	// SetLimits invalid tenor -> ErrInvalidTenor
	if _, err := uc.SetLimits(ctx, 1, []SetTenorLimitInput{
		{TenorMonths: 12, LimitAmount: decimal.NewFromInt(500000)},
	}); !errors.Is(err, domain.ErrInvalidTenor) {
		t.Errorf("expected ErrInvalidTenor, got %v", err)
	}

	// SetLimits duplicate tenor -> ErrInvalidInput
	if _, err := uc.SetLimits(ctx, 1, []SetTenorLimitInput{
		{TenorMonths: 1, LimitAmount: decimal.NewFromInt(100000)},
		{TenorMonths: 1, LimitAmount: decimal.NewFromInt(200000)},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for duplicate tenor, got %v", err)
	}

	// SetLimits missing customer -> ErrNotFound
	if _, err := uc.SetLimits(ctx, 999, []SetTenorLimitInput{
		{TenorMonths: 1, LimitAmount: decimal.NewFromInt(100000)},
	}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestCustomerUsecase_UploadDocument(t *testing.T) {
	uc, cRepo, _, _ := newTestCustomerUsecase(t)
	ctx := context.Background()

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0x00, 0x00, 0x00, 0x0D}

	// Valid selfie upload updates customer record
	url, err := uc.UploadDocument(ctx, 1, domain.DocumentTypeSelfie, bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("UploadDocument selfie: %v", err)
	}
	if !strings.HasPrefix(url, "/storage/uploads/selfie/") || !strings.HasSuffix(url, ".png") {
		t.Fatalf("unexpected uploaded url: %q", url)
	}
	if cRepo.customers[1].SelfiePhotoURL == nil || *cRepo.customers[1].SelfiePhotoURL != url {
		t.Errorf("expected customer SelfiePhotoURL updated to %q", url)
	}

	// Non-image payload rejected
	if _, err := uc.UploadDocument(ctx, 1, domain.DocumentTypeKTP, strings.NewReader("not-an-image")); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for non-image upload, got %v", err)
	}

	// Invalid docType rejected
	if _, err := uc.UploadDocument(ctx, 1, domain.DocumentType("other"), bytes.NewReader(pngBytes)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for invalid docType, got %v", err)
	}

	// Missing customer -> ErrNotFound
	if _, err := uc.UploadDocument(ctx, 999, domain.DocumentTypeKTP, bytes.NewReader(pngBytes)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing customer, got %v", err)
	}
}
