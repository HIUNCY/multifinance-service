package domain

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// Role defines authorization roles supported by the service (OWASP A01).
type Role string

const (
	RoleCustomer Role = "CUSTOMER"
	RolePartner  Role = "PARTNER"
	RoleAdmin    Role = "ADMIN"
)

// IsValid reports whether r is a recognized authorization role.
func (r Role) IsValid() bool {
	switch r {
	case RoleCustomer, RolePartner, RoleAdmin:
		return true
	default:
		return false
	}
}

// User represents an authenticated actor account stored in the users table.
type User struct {
	ID           uint64    `db:"id"`
	Email        string    `db:"email"`
	PasswordHash string    `db:"password_hash"`
	Role         Role      `db:"role"`
	CreatedAt    time.Time `db:"created_at"`
	UpdatedAt    time.Time `db:"updated_at"`
}

// CustomerRegistration carries the fields needed to create a customer profile during registration.
type CustomerRegistration struct {
	UserID         uint64
	NIKEncrypted   string
	NIKHash        string
	FullName       string
	LegalName      string
	BirthPlace     string
	BirthDate      time.Time
	Salary         decimal.Decimal
	KTPPhotoURL    *string
	SelfiePhotoURL *string
}

// UserRepository defines persistence operations for user accounts and auth-related customer lookups.
type UserRepository interface {
	Create(ctx context.Context, user *User) error
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetByID(ctx context.Context, id uint64) (*User, error)
	CreateCustomerProfile(ctx context.Context, profile *CustomerRegistration) (uint64, error)
	GetCustomerIDByUserID(ctx context.Context, userID uint64) (uint64, error)
	ExistsCustomerByNIKHash(ctx context.Context, nikHash string) (bool, error)
}
