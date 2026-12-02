package dto

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

// PayInstallmentRequest defines the JSON payload for POST /api/v1/transactions/:contract_number/installments.
type PayInstallmentRequest struct {
	InstallmentNumber uint8            `json:"installment_number" binding:"required,min=1,max=6" example:"1"`
	PrincipalPaid     *decimal.Decimal `json:"principal_paid" binding:"required" swaggertype:"string" example:"75000.00"`
	InterestPaid      *decimal.Decimal `json:"interest_paid" binding:"required" swaggertype:"string" example:"2500.00"`
}

// InstallmentPaymentResponse represents a single recorded installment payment.
type InstallmentPaymentResponse struct {
	ID                uint64    `json:"id"`
	TransactionID     uint64    `json:"transaction_id"`
	CreatedByUserID   uint64    `json:"created_by_user_id"`
	IdempotencyKey    string    `json:"idempotency_key"`
	InstallmentNumber uint8     `json:"installment_number"`
	PrincipalPaid     string    `json:"principal_paid"`
	InterestPaid      string    `json:"interest_paid"`
	PaidAt            time.Time `json:"paid_at"`
}

// PayInstallmentResponse wraps the recorded payment along with updated contract settlement state.
type PayInstallmentResponse struct {
	ContractNumber        string                     `json:"contract_number"`
	ContractStatus        domain.ContractStatus      `json:"contract_status"`
	RemainingPrincipal    string                     `json:"remaining_principal"`
	RemainingInstallments uint8                      `json:"remaining_installments"`
	Payment               InstallmentPaymentResponse `json:"payment"`
}

// InstallmentSummaryResponse represents the full repayment status and history of a contract.
type InstallmentSummaryResponse struct {
	ContractNumber        string                       `json:"contract_number"`
	CustomerID            uint64                       `json:"customer_id"`
	TenorMonths           uint8                        `json:"tenor_months"`
	OTR                   string                       `json:"otr"`
	PaidInstallments      uint8                        `json:"paid_installments"`
	RemainingInstallments uint8                        `json:"remaining_installments"`
	TotalPrincipalPaid    string                       `json:"total_principal_paid"`
	RemainingPrincipal    string                       `json:"remaining_principal"`
	Status                domain.ContractStatus        `json:"status"`
	Payments              []InstallmentPaymentResponse `json:"payments"`
}

// ToInstallmentPaymentResponse maps domain.InstallmentPayment to its HTTP DTO.
func ToInstallmentPaymentResponse(p *domain.InstallmentPayment) InstallmentPaymentResponse {
	return InstallmentPaymentResponse{
		ID:                p.ID,
		TransactionID:     p.TransactionID,
		CreatedByUserID:   p.CreatedByUserID,
		IdempotencyKey:    p.IdempotencyKey,
		InstallmentNumber: p.InstallmentNumber,
		PrincipalPaid:     p.PrincipalPaid.StringFixed(2),
		InterestPaid:      p.InterestPaid.StringFixed(2),
		PaidAt:            p.PaidAt,
	}
}

// ToPayInstallmentResponse maps usecase.PayInstallmentOutput to its HTTP DTO.
func ToPayInstallmentResponse(out *usecase.PayInstallmentOutput) PayInstallmentResponse {
	return PayInstallmentResponse{
		ContractNumber:        out.ContractNumber,
		ContractStatus:        out.ContractStatus,
		RemainingPrincipal:    out.RemainingPrincipal.StringFixed(2),
		RemainingInstallments: out.RemainingInstallments,
		Payment:               ToInstallmentPaymentResponse(out.Payment),
	}
}

// ToInstallmentSummaryResponse maps domain.InstallmentSummary to its HTTP DTO.
func ToInstallmentSummaryResponse(s *domain.InstallmentSummary) InstallmentSummaryResponse {
	payments := make([]InstallmentPaymentResponse, 0, len(s.Payments))
	for i := range s.Payments {
		payments = append(payments, ToInstallmentPaymentResponse(&s.Payments[i]))
	}
	return InstallmentSummaryResponse{
		ContractNumber:        s.ContractNumber,
		CustomerID:            s.CustomerID,
		TenorMonths:           s.TenorMonths,
		OTR:                   s.OTR.StringFixed(2),
		PaidInstallments:      s.PaidInstallments,
		RemainingInstallments: s.RemainingInstallments,
		TotalPrincipalPaid:    s.TotalPrincipalPaid.StringFixed(2),
		RemainingPrincipal:    s.RemainingPrincipal.StringFixed(2),
		Status:                s.Status,
		Payments:              payments,
	}
}
