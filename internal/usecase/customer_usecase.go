package usecase

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/logger"
	"github.com/hiuncy/multifinance-service/internal/pkg/storage"
)

// UpdateCustomerProfileInput carries validated profile fields editable via PUT /api/v1/customers/:id.
type UpdateCustomerProfileInput struct {
	FullName       string
	LegalName      string
	BirthPlace     string
	BirthDate      time.Time
	Salary         decimal.Decimal
	KTPPhotoURL    *string
	SelfiePhotoURL *string
}

// SetTenorLimitInput represents a single tenor ceiling assignment for admin limit management.
type SetTenorLimitInput struct {
	TenorMonths uint8
	LimitAmount decimal.Decimal
}

// CustomerService defines customer profile, document upload, and credit limit usecases exposed to HTTP handlers.
type CustomerService interface {
	GetProfile(ctx context.Context, customerID uint64, requesterRole domain.Role) (*domain.Customer, error)
	UpdateProfile(ctx context.Context, customerID uint64, input UpdateCustomerProfileInput) (*domain.Customer, error)
	UploadDocument(ctx context.Context, customerID uint64, docType domain.DocumentType, data io.Reader) (string, error)
	GetLimits(ctx context.Context, customerID uint64) (*domain.CustomerLimitSummary, error)
	SetLimits(ctx context.Context, customerID uint64, items []SetTenorLimitInput) (*domain.CustomerLimitSummary, error)
}

var _ CustomerService = (*CustomerUsecase)(nil)

// CustomerUsecase orchestrates customer profile operations and shared cross-tenor limit calculations.
type CustomerUsecase struct {
	customerRepo domain.CustomerRepository
	limitRepo    domain.LimitRepository
	txManager    domain.TxManager
	piiCipher    PIICipher
	fileStorage  domain.FileStorage
	log          *slog.Logger
}

// NewCustomerUsecase constructs a CustomerUsecase with injected dependencies.
func NewCustomerUsecase(
	customerRepo domain.CustomerRepository,
	limitRepo domain.LimitRepository,
	txManager domain.TxManager,
	piiCipher PIICipher,
	fileStorage domain.FileStorage,
	log *slog.Logger,
) *CustomerUsecase {
	return &CustomerUsecase{
		customerRepo: customerRepo,
		limitRepo:    limitRepo,
		txManager:    txManager,
		piiCipher:    piiCipher,
		fileStorage:  fileStorage,
		log:          log,
	}
}

// ComputeAvailableLimit applies the shared cross-tenor business rule:
//
//	available_limit(tenor) = max(0, limit_amount(tenor) - total_used_limit)
func ComputeAvailableLimit(limitAmount, totalUsed decimal.Decimal) decimal.Decimal {
	remaining := limitAmount.Sub(totalUsed)
	if remaining.IsNegative() {
		return decimal.Zero
	}
	return remaining
}

// GetProfile fetches a customer profile and decrypts or masks NIK according to requesterRole.
// PARTNER callers always receive a masked NIK (least-privilege PII handling).
func (u *CustomerUsecase) GetProfile(ctx context.Context, customerID uint64, requesterRole domain.Role) (*domain.Customer, error) {
	customer, err := u.customerRepo.GetByID(ctx, customerID)
	if err != nil {
		return nil, err
	}

	plainNIK, err := u.piiCipher.Decrypt(customer.NIKEncrypted)
	if err != nil {
		return nil, fmt.Errorf("decrypt customer nik: %w", err)
	}

	if requesterRole == domain.RolePartner {
		customer.NIK = logger.MaskNIK(plainNIK)
	} else {
		customer.NIK = plainNIK
	}
	return customer, nil
}

// UpdateProfile validates and updates editable customer profile attributes.
func (u *CustomerUsecase) UpdateProfile(ctx context.Context, customerID uint64, input UpdateCustomerProfileInput) (*domain.Customer, error) {
	fullName := strings.TrimSpace(input.FullName)
	legalName := strings.TrimSpace(input.LegalName)
	birthPlace := strings.TrimSpace(input.BirthPlace)

	if fullName == "" {
		return nil, domain.NewValidationError("full_name", "is required")
	}
	if legalName == "" {
		return nil, domain.NewValidationError("legal_name", "is required")
	}
	if birthPlace == "" {
		return nil, domain.NewValidationError("birth_place", "is required")
	}
	if input.BirthDate.IsZero() || input.BirthDate.After(time.Now().UTC()) {
		return nil, domain.NewValidationError("birth_date", "must be a valid date in the past")
	}
	if input.Salary.IsNegative() {
		return nil, domain.NewValidationError("salary", "must be greater than or equal to 0")
	}
	if !isSafeOptionalURL(input.KTPPhotoURL) {
		return nil, domain.NewValidationError("ktp_photo_url", "must start with https://, http://, or /storage/")
	}
	if !isSafeOptionalURL(input.SelfiePhotoURL) {
		return nil, domain.NewValidationError("selfie_photo_url", "must start with https://, http://, or /storage/")
	}

	existing, err := u.customerRepo.GetByID(ctx, customerID)
	if err != nil {
		return nil, err
	}

	existing.FullName = fullName
	existing.LegalName = legalName
	existing.BirthPlace = birthPlace
	existing.BirthDate = input.BirthDate
	existing.Salary = input.Salary
	if input.KTPPhotoURL != nil {
		existing.KTPPhotoURL = sanitizeOptionalURL(input.KTPPhotoURL)
	}
	if input.SelfiePhotoURL != nil {
		existing.SelfiePhotoURL = sanitizeOptionalURL(input.SelfiePhotoURL)
	}

	if err := u.customerRepo.UpdateProfile(ctx, existing); err != nil {
		return nil, err
	}

	plainNIK, err := u.piiCipher.Decrypt(existing.NIKEncrypted)
	if err != nil {
		return nil, fmt.Errorf("decrypt customer nik: %w", err)
	}
	existing.NIK = plainNIK

	if u.log != nil {
		u.log.Info("customer profile updated", slog.Uint64("customer_id", customerID))
	}
	return existing, nil
}

// UploadDocument validates magic bytes, stores the KTP or Selfie image via FileStorage, and updates the customer URL.
func (u *CustomerUsecase) UploadDocument(ctx context.Context, customerID uint64, docType domain.DocumentType, data io.Reader) (string, error) {
	if !docType.IsValid() {
		return "", domain.NewValidationError("type", "must be ktp or selfie")
	}
	if data == nil {
		return "", domain.NewValidationError("file", "file is required")
	}
	if u.fileStorage == nil {
		return "", fmt.Errorf("file storage is not configured")
	}

	if _, err := u.customerRepo.GetByID(ctx, customerID); err != nil {
		return "", err
	}

	ext, fullStream, err := storage.SniffImageExtension(data)
	if err != nil {
		return "", err
	}

	savedURL, err := u.fileStorage.Save(ctx, string(docType), ext, fullStream)
	if err != nil {
		return "", err
	}

	if err := u.customerRepo.UpdateDocumentURL(ctx, customerID, docType, savedURL); err != nil {
		return "", err
	}

	if u.log != nil {
		u.log.Info("customer document uploaded",
			slog.Uint64("customer_id", customerID),
			slog.String("doc_type", string(docType)),
		)
	}
	return savedURL, nil
}

// GetLimits returns cumulative OTR usage and remaining available limits across all tenors.
func (u *CustomerUsecase) GetLimits(ctx context.Context, customerID uint64) (*domain.CustomerLimitSummary, error) {
	customer, err := u.customerRepo.GetByID(ctx, customerID)
	if err != nil {
		return nil, err
	}

	limits, err := u.limitRepo.GetByCustomerID(ctx, customerID)
	if err != nil {
		return nil, err
	}

	return buildLimitSummary(customer.ID, customer.TotalUsedLimit, limits), nil
}

// SetLimits atomically upserts per-tenor credit ceilings for a customer (ADMIN operation).
func (u *CustomerUsecase) SetLimits(ctx context.Context, customerID uint64, items []SetTenorLimitInput) (*domain.CustomerLimitSummary, error) {
	if len(items) == 0 {
		return nil, domain.NewValidationError("limits", "must contain at least one tenor limit")
	}

	seen := make(map[uint8]struct{}, len(items))
	domainLimits := make([]domain.CustomerLimit, 0, len(items))
	for _, item := range items {
		if !domain.IsValidTenor(item.TenorMonths) {
			return nil, domain.ErrInvalidTenor
		}
		if _, dup := seen[item.TenorMonths]; dup {
			return nil, domain.NewValidationError("limits", fmt.Sprintf("duplicate tenor_months %d", item.TenorMonths))
		}
		if item.LimitAmount.IsNegative() {
			return nil, domain.NewValidationError("limit_amount", "must be greater than or equal to 0")
		}
		seen[item.TenorMonths] = struct{}{}
		domainLimits = append(domainLimits, domain.CustomerLimit{
			CustomerID:  customerID,
			TenorMonths: item.TenorMonths,
			LimitAmount: item.LimitAmount,
		})
	}

	var summary *domain.CustomerLimitSummary
	err := u.txManager.WithTx(ctx, func(txCtx context.Context) error {
		customer, err := u.customerRepo.GetByID(txCtx, customerID)
		if err != nil {
			return err
		}
		if err := u.limitRepo.UpsertLimits(txCtx, customerID, domainLimits); err != nil {
			return err
		}
		updated, err := u.limitRepo.GetByCustomerID(txCtx, customerID)
		if err != nil {
			return err
		}
		summary = buildLimitSummary(customer.ID, customer.TotalUsedLimit, updated)
		return nil
	})
	if err != nil {
		return nil, err
	}

	if u.log != nil {
		u.log.Info("customer limits updated",
			slog.Uint64("customer_id", customerID),
			slog.Int("tenor_count", len(domainLimits)),
		)
	}
	return summary, nil
}

func buildLimitSummary(customerID uint64, totalUsed decimal.Decimal, limits []domain.CustomerLimit) *domain.CustomerLimitSummary {
	tenors := make([]domain.TenorLimitDetail, 0, len(limits))
	for _, lim := range limits {
		tenors = append(tenors, domain.TenorLimitDetail{
			TenorMonths:    lim.TenorMonths,
			LimitAmount:    lim.LimitAmount,
			AvailableLimit: ComputeAvailableLimit(lim.LimitAmount, totalUsed),
		})
	}
	return &domain.CustomerLimitSummary{
		CustomerID:     customerID,
		TotalUsedLimit: totalUsed,
		Tenors:         tenors,
	}
}
