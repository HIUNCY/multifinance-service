package dto

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

// CreateTransactionRequest defines the JSON payload for POST /api/v1/transactions.
// Monetary fields accept both JSON strings ("150000.00") and JSON numbers (150000) without float rounding loss.
type CreateTransactionRequest struct {
	CustomerID        uint64           `json:"customer_id" example:"1"`
	TenorMonths       uint8            `json:"tenor_months" binding:"required,oneof=1 2 3 6" example:"2"`
	Channel           domain.Channel   `json:"channel" binding:"required,oneof=WEB ECOMMERCE DEALER" example:"ECOMMERCE"`
	OTR               *decimal.Decimal `json:"otr" binding:"required" swaggertype:"string" example:"150000.00"`
	AdminFee          *decimal.Decimal `json:"admin_fee" binding:"required" swaggertype:"string" example:"15000.00"`
	InstallmentAmount *decimal.Decimal `json:"installment_amount" binding:"required" swaggertype:"string" example:"85000.00"`
	InterestAmount    *decimal.Decimal `json:"interest_amount" binding:"required" swaggertype:"string" example:"5000.00"`
	AssetName         string           `json:"asset_name" binding:"required,max=255" example:"Kulkas 2 Pintu"`
}

// TransactionResponse represents a serialized financing contract returned by HTTP endpoints.
type TransactionResponse struct {
	ID                uint64         `json:"id"`
	ContractNumber    string         `json:"contract_number"`
	IdempotencyKey    string         `json:"idempotency_key"`
	CustomerID        uint64         `json:"customer_id"`
	CreatedByUserID   uint64         `json:"created_by_user_id"`
	TenorMonths       uint8          `json:"tenor_months"`
	Channel           domain.Channel `json:"channel"`
	OTR               string         `json:"otr"`
	AdminFee          string         `json:"admin_fee"`
	InstallmentAmount string         `json:"installment_amount"`
	InterestAmount    string         `json:"interest_amount"`
	AssetName         string         `json:"asset_name"`
	CreatedAt         time.Time      `json:"created_at"`
}

// ToTransactionResponse maps domain.Transaction into its HTTP DTO.
func ToTransactionResponse(tx *domain.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:                tx.ID,
		ContractNumber:    tx.ContractNumber,
		IdempotencyKey:    tx.IdempotencyKey,
		CustomerID:        tx.CustomerID,
		CreatedByUserID:   tx.CreatedByUserID,
		TenorMonths:       tx.TenorMonths,
		Channel:           tx.Channel,
		OTR:               tx.OTR.StringFixed(2),
		AdminFee:          tx.AdminFee.StringFixed(2),
		InstallmentAmount: tx.InstallmentAmount.StringFixed(2),
		InterestAmount:    tx.InterestAmount.StringFixed(2),
		AssetName:         tx.AssetName,
		CreatedAt:         tx.CreatedAt,
	}
}
