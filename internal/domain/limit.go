package domain

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// IsValidTenor reports whether tenor is one of the allowed multifinance tenors (1, 2, 3, or 6 months).
func IsValidTenor(tenor uint8) bool {
	switch tenor {
	case 1, 2, 3, 6:
		return true
	default:
		return false
	}
}

// CustomerLimit represents the base credit ceiling assigned to a customer for a specific tenor.
type CustomerLimit struct {
	ID          uint64          `db:"id"`
	CustomerID  uint64          `db:"customer_id"`
	TenorMonths uint8           `db:"tenor_months"`
	LimitAmount decimal.Decimal `db:"limit_amount"`
	CreatedAt   time.Time       `db:"created_at"`
	UpdatedAt   time.Time       `db:"updated_at"`
}

// TenorLimitDetail represents the base ceiling and computed remaining limit for one tenor.
type TenorLimitDetail struct {
	TenorMonths    uint8
	LimitAmount    decimal.Decimal
	AvailableLimit decimal.Decimal
}

// CustomerLimitSummary aggregates cumulative OTR usage and per-tenor available limits.
type CustomerLimitSummary struct {
	CustomerID     uint64
	TotalUsedLimit decimal.Decimal
	Tenors         []TenorLimitDetail
}

// LimitRepository defines persistence operations for per-tenor customer credit limits.
type LimitRepository interface {
	GetByCustomerID(ctx context.Context, customerID uint64) ([]CustomerLimit, error)
	GetByCustomerAndTenor(ctx context.Context, customerID uint64, tenor uint8) (*CustomerLimit, error)
	UpsertLimits(ctx context.Context, customerID uint64, limits []CustomerLimit) error
}
