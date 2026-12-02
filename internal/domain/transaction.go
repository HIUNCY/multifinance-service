package domain

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// Channel identifies the sales channel originating a financing transaction.
type Channel string

const (
	ChannelWeb       Channel = "WEB"
	ChannelEcommerce Channel = "ECOMMERCE"
	ChannelDealer    Channel = "DEALER"
)

// IsValid reports whether c is a supported financing channel.
func (c Channel) IsValid() bool {
	switch c {
	case ChannelWeb, ChannelEcommerce, ChannelDealer:
		return true
	default:
		return false
	}
}

// Transaction represents a recorded financing contract in the transactions table.
type Transaction struct {
	ID                uint64          `db:"id"`
	ContractNumber    string          `db:"contract_number"`
	IdempotencyKey    string          `db:"idempotency_key"`
	CustomerID        uint64          `db:"customer_id"`
	CreatedByUserID   uint64          `db:"created_by_user_id"`
	TenorMonths       uint8           `db:"tenor_months"`
	Channel           Channel         `db:"channel"`
	OTR               decimal.Decimal `db:"otr"`
	AdminFee          decimal.Decimal `db:"admin_fee"`
	InstallmentAmount decimal.Decimal `db:"installment_amount"`
	InterestAmount    decimal.Decimal `db:"interest_amount"`
	AssetName         string          `db:"asset_name"`
	CreatedAt         time.Time       `db:"created_at"`
}

// TransactionRepository defines persistence operations for financing contracts.
type TransactionRepository interface {
	Create(ctx context.Context, tx *Transaction) error
	GetByContractNumber(ctx context.Context, contractNumber string) (*Transaction, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*Transaction, error)
	ListByCustomerID(ctx context.Context, customerID uint64, limit, offset int) ([]Transaction, int64, error)
}
