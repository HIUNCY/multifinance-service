package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/crypto"
	"github.com/hiuncy/multifinance-service/internal/pkg/logger"
)

// TokenGenerator issues signed JWT access tokens.
type TokenGenerator interface {
	GenerateToken(userID, customerID uint64, role domain.Role) (token string, expiresIn int64, err error)
}

// PIICipher encrypts sensitive PII and generates deterministic blind indexes.
type PIICipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(encoded string) (string, error)
	BlindIndex(plaintext string) string
}

// RegisterInput carries validated registration parameters for a new CUSTOMER account.
type RegisterInput struct {
	Email          string
	Password       string
	NIK            string
	FullName       string
	LegalName      string
	BirthPlace     string
	BirthDate      time.Time
	Salary         decimal.Decimal
	KTPPhotoURL    *string
	SelfiePhotoURL *string
}

// RegisterOutput summarizes the newly created user and customer records.
type RegisterOutput struct {
	UserID     uint64
	CustomerID uint64
	Email      string
	Role       domain.Role
	FullName   string
}

// LoginOutput holds the issued JWT access token and actor identity metadata.
type LoginOutput struct {
	AccessToken string
	TokenType   string
	ExpiresIn   int64
	UserID      uint64
	CustomerID  uint64
	Role        domain.Role
}

// AuthService defines authentication operations exposed to HTTP handlers.
type AuthService interface {
	Register(ctx context.Context, input RegisterInput) (*RegisterOutput, error)
	Login(ctx context.Context, email, password string) (*LoginOutput, error)
}

var _ AuthService = (*AuthUsecase)(nil)

// AuthUsecase orchestrates user registration and multi-role JWT login.
type AuthUsecase struct {
	userRepo  domain.UserRepository
	txManager domain.TxManager
	hasher    crypto.PasswordHasher
	piiCipher PIICipher
	jwtMgr    TokenGenerator
	log       *slog.Logger
}

// NewAuthUsecase creates an AuthUsecase with injected Clean Architecture dependencies.
func NewAuthUsecase(
	userRepo domain.UserRepository,
	txManager domain.TxManager,
	hasher crypto.PasswordHasher,
	piiCipher PIICipher,
	jwtMgr TokenGenerator,
	log *slog.Logger,
) *AuthUsecase {
	return &AuthUsecase{
		userRepo:  userRepo,
		txManager: txManager,
		hasher:    hasher,
		piiCipher: piiCipher,
		jwtMgr:    jwtMgr,
		log:       log,
	}
}

// Register atomically creates a CUSTOMER user and their encrypted customer profile.
func (u *AuthUsecase) Register(ctx context.Context, input RegisterInput) (*RegisterOutput, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))
	nik := strings.TrimSpace(input.NIK)
	fullName := strings.TrimSpace(input.FullName)
	legalName := strings.TrimSpace(input.LegalName)
	birthPlace := strings.TrimSpace(input.BirthPlace)

	if err := validateRegisterInput(email, input.Password, nik, fullName, legalName, birthPlace, input.BirthDate, input.Salary, input.KTPPhotoURL, input.SelfiePhotoURL); err != nil {
		return nil, err
	}

	passwordHash, err := u.hasher.Hash(input.Password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	nikHash := u.piiCipher.BlindIndex(nik)
	nikEncrypted, err := u.piiCipher.Encrypt(nik)
	if err != nil {
		return nil, fmt.Errorf("encrypt nik: %w", err)
	}

	var out RegisterOutput
	err = u.txManager.WithTx(ctx, func(txCtx context.Context) error {
		if _, err := u.userRepo.GetByEmail(txCtx, email); err == nil {
			return domain.ErrConflict
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}

		exists, err := u.userRepo.ExistsCustomerByNIKHash(txCtx, nikHash)
		if err != nil {
			return err
		}
		if exists {
			return domain.ErrConflict
		}

		user := &domain.User{
			Email:        email,
			PasswordHash: passwordHash,
			Role:         domain.RoleCustomer,
		}
		if err := u.userRepo.Create(txCtx, user); err != nil {
			return err
		}

		customerID, err := u.userRepo.CreateCustomerProfile(txCtx, &domain.CustomerRegistration{
			UserID:         user.ID,
			NIKEncrypted:   nikEncrypted,
			NIKHash:        nikHash,
			FullName:       fullName,
			LegalName:      legalName,
			BirthPlace:     birthPlace,
			BirthDate:      input.BirthDate,
			Salary:         input.Salary,
			KTPPhotoURL:    sanitizeOptionalURL(input.KTPPhotoURL),
			SelfiePhotoURL: sanitizeOptionalURL(input.SelfiePhotoURL),
		})
		if err != nil {
			return err
		}

		out = RegisterOutput{
			UserID:     user.ID,
			CustomerID: customerID,
			Email:      user.Email,
			Role:       user.Role,
			FullName:   fullName,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if u.log != nil {
		u.log.Info("customer registered",
			slog.Uint64("user_id", out.UserID),
			slog.Uint64("customer_id", out.CustomerID),
			slog.String("email", logger.MaskEmail(out.Email)),
			slog.String("nik", logger.MaskNIK(nik)),
		)
	}

	return &out, nil
}

// Login authenticates an account and returns a signed JWT access token.
// Returns generic ErrInvalidCredentials for both unknown email and bad password to prevent account enumeration.
func (u *AuthUsecase) Login(ctx context.Context, email, password string) (*LoginOutput, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" || password == "" {
		return nil, domain.ErrInvalidCredentials
	}

	user, err := u.userRepo.GetByEmail(ctx, normalizedEmail)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			u.logFailedLogin(normalizedEmail, "user_not_found")
			return nil, domain.ErrInvalidCredentials
		}
		return nil, err
	}

	if err := u.hasher.Compare(user.PasswordHash, password); err != nil {
		u.logFailedLogin(normalizedEmail, "invalid_password")
		return nil, domain.ErrInvalidCredentials
	}

	var customerID uint64
	if user.Role == domain.RoleCustomer {
		customerID, err = u.userRepo.GetCustomerIDByUserID(ctx, user.ID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}

	token, expiresIn, err := u.jwtMgr.GenerateToken(user.ID, customerID, user.Role)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	if u.log != nil {
		u.log.Info("user authenticated",
			slog.Uint64("user_id", user.ID),
			slog.Uint64("customer_id", customerID),
			slog.String("role", string(user.Role)),
		)
	}

	return &LoginOutput{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   expiresIn,
		UserID:      user.ID,
		CustomerID:  customerID,
		Role:        user.Role,
	}, nil
}

func (u *AuthUsecase) logFailedLogin(email, reason string) {
	if u.log != nil {
		u.log.Warn("authentication failed",
			slog.String("event", "security_alert"),
			slog.String("email", logger.MaskEmail(email)),
			slog.String("reason", reason),
		)
	}
}

func validateRegisterInput(
	email, password, nik, fullName, legalName, birthPlace string,
	birthDate time.Time,
	salary decimal.Decimal,
	ktpURL, selfieURL *string,
) error {
	if email == "" || !strings.Contains(email, "@") {
		return domain.NewValidationError("email", "must be a valid email address")
	}
	if len(password) < 8 || len(password) > 72 {
		return domain.NewValidationError("password", "must be between 8 and 72 characters")
	}
	if !isValidNIK(nik) {
		return domain.NewValidationError("nik", "must be exactly 16 numeric digits")
	}
	if fullName == "" {
		return domain.NewValidationError("full_name", "is required")
	}
	if legalName == "" {
		return domain.NewValidationError("legal_name", "is required")
	}
	if birthPlace == "" {
		return domain.NewValidationError("birth_place", "is required")
	}
	if birthDate.IsZero() || birthDate.After(time.Now().UTC()) {
		return domain.NewValidationError("birth_date", "must be a valid date in the past")
	}
	if salary.IsNegative() {
		return domain.NewValidationError("salary", "must be greater than or equal to 0")
	}
	if !isSafeOptionalURL(ktpURL) {
		return domain.NewValidationError("ktp_photo_url", "must start with https://, http://, or /storage/")
	}
	if !isSafeOptionalURL(selfieURL) {
		return domain.NewValidationError("selfie_photo_url", "must start with https://, http://, or /storage/")
	}
	return nil
}

func isValidNIK(nik string) bool {
	if len(nik) != 16 {
		return false
	}
	for i := 0; i < len(nik); i++ {
		if nik[i] < '0' || nik[i] > '9' {
			return false
		}
	}
	return true
}

func isSafeOptionalURL(raw *string) bool {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return true
	}
	v := strings.TrimSpace(*raw)
	return strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "/storage/")
}

func sanitizeOptionalURL(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
