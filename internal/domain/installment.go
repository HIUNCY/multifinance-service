package domain

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// ContractStatus indicates whether a financing contract still has unpaid installments.
type ContractStatus string

const (
	ContractStatusActive  ContractStatus = "ACTIVE"
	ContractStatusPaidOff ContractStatus = "PAID_OFF"
)

// InstallmentPayment represents a single recorded monthly installment repayment.
type InstallmentPayment struct {
	ID                uint64          `db:"id"`
	TransactionID     uint64          `db:"transaction_id"`
	CreatedByUserID   uint64          `db:"created_by_user_id"`
	IdempotencyKey    string          `db:"idempotency_key"`
	InstallmentNumber uint8           `db:"installment_number"`
	PrincipalPaid     decimal.Decimal `db:"principal_paid"`
	InterestPaid      decimal.Decimal `db:"interest_paid"`
	PaidAt            time.Time       `db:"paid_at"`
}

// InstallmentSummary aggregates repayment progress and payment history for a financing contract.
type InstallmentSummary struct {
	ContractNumber        string
	CustomerID            uint64
	TenorMonths           uint8
	OTR                   decimal.Decimal
	PaidInstallments      uint8
	RemainingInstallments uint8
	TotalPrincipalPaid    decimal.Decimal
	RemainingPrincipal    decimal.Decimal
	Status                ContractStatus
	Payments              []InstallmentPayment
}

// InstallmentRepository defines persistence operations for installment repayments.
type InstallmentRepository interface {
	Create(ctx context.Context, payment *InstallmentPayment) error
	GetByIdempotencyKey(ctx context.Context, key string) (*InstallmentPayment, error)
	ListByTransactionID(ctx context.Context, transactionID uint64) ([]InstallmentPayment, error)
}
