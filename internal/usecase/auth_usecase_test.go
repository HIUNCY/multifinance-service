package usecase

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/crypto"
	"github.com/hiuncy/multifinance-service/internal/pkg/jwt"
)

type noopTxManager struct{}

func (noopTxManager) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type fakeUserRepo struct {
	usersByEmail map[string]*domain.User
	nikHashes    map[string]bool
	customerByU  map[uint64]uint64
	nextUserID   uint64
	nextCustID   uint64
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{
		usersByEmail: make(map[string]*domain.User),
		nikHashes:    make(map[string]bool),
		customerByU:  make(map[uint64]uint64),
		nextUserID:   1,
		nextCustID:   1,
	}
}

func (r *fakeUserRepo) Create(_ context.Context, user *domain.User) error {
	if _, exists := r.usersByEmail[user.Email]; exists {
		return domain.ErrConflict
	}
	user.ID = r.nextUserID
	r.nextUserID++
	cp := *user
	r.usersByEmail[user.Email] = &cp
	return nil
}

func (r *fakeUserRepo) GetByEmail(_ context.Context, email string) (*domain.User, error) {
	u, ok := r.usersByEmail[email]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *fakeUserRepo) GetByID(_ context.Context, id uint64) (*domain.User, error) {
	for _, u := range r.usersByEmail {
		if u.ID == id {
			cp := *u
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *fakeUserRepo) CreateCustomerProfile(_ context.Context, p *domain.CustomerRegistration) (uint64, error) {
	if r.nikHashes[p.NIKHash] {
		return 0, domain.ErrConflict
	}
	cid := r.nextCustID
	r.nextCustID++
	r.nikHashes[p.NIKHash] = true
	r.customerByU[p.UserID] = cid
	return cid, nil
}

func (r *fakeUserRepo) GetCustomerIDByUserID(_ context.Context, userID uint64) (uint64, error) {
	cid, ok := r.customerByU[userID]
	if !ok {
		return 0, domain.ErrNotFound
	}
	return cid, nil
}

func (r *fakeUserRepo) ExistsCustomerByNIKHash(_ context.Context, nikHash string) (bool, error) {
	return r.nikHashes[nikHash], nil
}

func newTestAuthUsecase(t *testing.T) (*AuthUsecase, *fakeUserRepo, *jwt.Manager) {
	t.Helper()
	repo := newFakeUserRepo()
	hasher, err := crypto.NewBcryptHasher(bcrypt.MinCost)
	if err != nil {
		t.Fatalf("NewBcryptHasher: %v", err)
	}
	encKey, _ := hex.DecodeString("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	hmacKey, _ := hex.DecodeString("fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210")
	cipher, err := crypto.NewPIICipher(encKey, hmacKey)
	if err != nil {
		t.Fatalf("NewPIICipher: %v", err)
	}
	jwtMgr, err := jwt.NewManager("test-jwt-secret-key-minimum-32-characters-long", "xyz-multifinance-service", time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	uc := NewAuthUsecase(repo, noopTxManager{}, hasher, cipher, jwtMgr, nil)
	return uc, repo, jwtMgr
}

func TestAuthUsecase_RegisterAndLogin(t *testing.T) {
	uc, _, jwtMgr := newTestAuthUsecase(t)
	ctx := context.Background()

	regOut, err := uc.Register(ctx, RegisterInput{
		Email:      "Budi@Example.com",
		Password:   "Budi@123456",
		NIK:        "3171011405920001",
		FullName:   "Budi",
		LegalName:  "BUDI SANTOSO",
		BirthPlace: "Jakarta",
		BirthDate:  time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC),
		Salary:     decimal.NewFromInt(8000000),
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if regOut.Email != "budi@example.com" || regOut.Role != domain.RoleCustomer || regOut.CustomerID == 0 {
		t.Fatalf("unexpected register output: %+v", regOut)
	}

	// Duplicate email rejected
	_, err = uc.Register(ctx, RegisterInput{
		Email:      "budi@example.com",
		Password:   "AnotherPass123",
		NIK:        "3273026211940002",
		FullName:   "Other",
		LegalName:  "OTHER",
		BirthPlace: "Bandung",
		BirthDate:  time.Date(1994, 1, 1, 0, 0, 0, 0, time.UTC),
		Salary:     decimal.NewFromInt(5000000),
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("expected ErrConflict for duplicate email, got %v", err)
	}

	// Duplicate NIK rejected
	_, err = uc.Register(ctx, RegisterInput{
		Email:      "other@example.com",
		Password:   "AnotherPass123",
		NIK:        "3171011405920001",
		FullName:   "Other",
		LegalName:  "OTHER",
		BirthPlace: "Bandung",
		BirthDate:  time.Date(1994, 1, 1, 0, 0, 0, 0, time.UTC),
		Salary:     decimal.NewFromInt(5000000),
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("expected ErrConflict for duplicate NIK, got %v", err)
	}

	// Login success
	loginOut, err := uc.Login(ctx, "BUDI@example.com", "Budi@123456")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if loginOut.TokenType != "Bearer" || loginOut.AccessToken == "" || loginOut.CustomerID != regOut.CustomerID {
		t.Fatalf("unexpected login output: %+v", loginOut)
	}

	claims, err := jwtMgr.VerifyToken(loginOut.AccessToken)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if claims.UserID != regOut.UserID || claims.CustomerID != regOut.CustomerID || claims.Role != domain.RoleCustomer {
		t.Errorf("unexpected JWT claims: %+v", claims)
	}

	// Unknown email vs wrong password return identical ErrInvalidCredentials (anti account-enumeration)
	if _, err := uc.Login(ctx, "unknown@example.com", "Budi@123456"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("expected ErrInvalidCredentials for unknown email, got %v", err)
	}
	if _, err := uc.Login(ctx, "budi@example.com", "WrongPassword"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("expected ErrInvalidCredentials for wrong password, got %v", err)
	}
}

func TestAuthUsecase_RegisterValidation(t *testing.T) {
	uc, _, _ := newTestAuthUsecase(t)
	badJS := "javascript:alert(1)"

	cases := []struct {
		name  string
		input RegisterInput
	}{
		{
			name: "short password",
			input: RegisterInput{
				Email: "a@b.com", Password: "123", NIK: "3171011405920001",
				FullName: "A", LegalName: "A", BirthPlace: "JKT",
				BirthDate: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC), Salary: decimal.NewFromInt(1000),
			},
		},
		{
			name: "non-numeric NIK",
			input: RegisterInput{
				Email: "a@b.com", Password: "Password123", NIK: "317101140592000A",
				FullName: "A", LegalName: "A", BirthPlace: "JKT",
				BirthDate: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC), Salary: decimal.NewFromInt(1000),
			},
		},
		{
			name: "negative salary",
			input: RegisterInput{
				Email: "a@b.com", Password: "Password123", NIK: "3171011405920001",
				FullName: "A", LegalName: "A", BirthPlace: "JKT",
				BirthDate: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC), Salary: decimal.NewFromInt(-1),
			},
		},
		{
			name: "unsafe javascript URL",
			input: RegisterInput{
				Email: "a@b.com", Password: "Password123", NIK: "3171011405920001",
				FullName: "A", LegalName: "A", BirthPlace: "JKT",
				BirthDate: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC), Salary: decimal.NewFromInt(1000),
				KTPPhotoURL: &badJS,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := uc.Register(context.Background(), tc.input); !errors.Is(err, domain.ErrInvalidInput) {
				t.Errorf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}
