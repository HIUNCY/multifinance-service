package domain

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// DocumentType enumerates allowed identity document uploads for a customer.
type DocumentType string

const (
	DocumentTypeKTP    DocumentType = "ktp"
	DocumentTypeSelfie DocumentType = "selfie"
)

// IsValid reports whether d is a supported customer document type.
func (d DocumentType) IsValid() bool {
	return d == DocumentTypeKTP || d == DocumentTypeSelfie
}

// Customer represents a multifinance borrower profile and cumulative credit usage.
type Customer struct {
	ID             uint64          `db:"id"`
	UserID         uint64          `db:"user_id"`
	NIKEncrypted   string          `db:"nik_encrypted"`
	NIKHash        string          `db:"nik_hash"`
	NIK            string          `db:"-"` // Transiently decrypted or masked; never stored plaintext
	FullName       string          `db:"full_name"`
	LegalName      string          `db:"legal_name"`
	BirthPlace     string          `db:"birth_place"`
	BirthDate      time.Time       `db:"birth_date"`
	Salary         decimal.Decimal `db:"salary"`
	KTPPhotoURL    *string         `db:"ktp_photo_url"`
	SelfiePhotoURL *string         `db:"selfie_photo_url"`
	TotalUsedLimit decimal.Decimal `db:"total_used_limit"`
	CreatedAt      time.Time       `db:"created_at"`
	UpdatedAt      time.Time       `db:"updated_at"`
}

// CustomerRepository defines persistence operations for customer profiles and credit usage locking.
type CustomerRepository interface {
	Create(ctx context.Context, customer *Customer) error
	GetByID(ctx context.Context, id uint64) (*Customer, error)
	GetByUserID(ctx context.Context, userID uint64) (*Customer, error)
	GetByNIKHash(ctx context.Context, nikHash string) (*Customer, error)
	// GetByIDForUpdate locks the customer row via SELECT ... FOR UPDATE inside an active transaction.
	GetByIDForUpdate(ctx context.Context, id uint64) (*Customer, error)
	UpdateProfile(ctx context.Context, customer *Customer) error
	UpdateDocumentURL(ctx context.Context, customerID uint64, docType DocumentType, url string) error
	AddUsedLimit(ctx context.Context, customerID uint64, delta decimal.Decimal) error
	RestoreUsedLimit(ctx context.Context, customerID uint64, amount decimal.Decimal) error
}
