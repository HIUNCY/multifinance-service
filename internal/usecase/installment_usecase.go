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
)

// PayInstallmentInput carries validated parameters for recording a sequential installment payment.
type PayInstallmentInput struct {
	ContractNumber    string
	IdempotencyKey    string
	InstallmentNumber uint8
	PrincipalPaid     decimal.Decimal
	InterestPaid      decimal.Decimal
}

// PayInstallmentOutput wraps the recorded or replayed installment payment and updated contract summary metadata.
type PayInstallmentOutput struct {
	Payment               *domain.InstallmentPayment
	ContractNumber        string
	RemainingPrincipal    decimal.Decimal
	RemainingInstallments uint8
	ContractStatus        domain.ContractStatus
	IdempotentReplay      bool
}

// InstallmentMetricsRecorder records installment repayment outcomes (wired to Prometheus in MF-034).
type InstallmentMetricsRecorder interface {
	RecordInstallmentPayment(status string)
}

// InstallmentService defines installment repayment operations exposed to HTTP handlers.
type InstallmentService interface {
	PayInstallment(ctx context.Context, actor ActorContext, input PayInstallmentInput) (*PayInstallmentOutput, error)
	GetSummary(ctx context.Context, actor ActorContext, contractNumber string) (*domain.InstallmentSummary, error)
}

var _ InstallmentService = (*InstallmentUsecase)(nil)

// InstallmentUsecase orchestrates ACID sequential installment repayments and atomic credit limit restoration.
type InstallmentUsecase struct {
	customerRepo    domain.CustomerRepository
	txRepo          domain.TransactionRepository
	installmentRepo domain.InstallmentRepository
	txManager       domain.TxManager
	metrics         InstallmentMetricsRecorder
	log             *slog.Logger
}

// NewInstallmentUsecase constructs an InstallmentUsecase with injected Clean Architecture dependencies.
func NewInstallmentUsecase(
	customerRepo domain.CustomerRepository,
	txRepo domain.TransactionRepository,
	installmentRepo domain.InstallmentRepository,
	txManager domain.TxManager,
	metrics InstallmentMetricsRecorder,
	log *slog.Logger,
) *InstallmentUsecase {
	return &InstallmentUsecase{
		customerRepo:    customerRepo,
		txRepo:          txRepo,
		installmentRepo: installmentRepo,
		txManager:       txManager,
		metrics:         metrics,
		log:             log,
	}
}

// PayInstallment executes an ACID sequential installment repayment:
//  1. Validates input and enforces anti-IDOR contract ownership.
//  2. Acquires the single-row SELECT ... FOR UPDATE lock on customers FIRST (matching CreateTransaction
//     lock ordering so concurrent borrowing and repayments never deadlock).
//  3. Verifies idempotency key for retry safety.
//  4. Enforces strict sequential order (1 -> 2 -> ... -> tenor_months) and exact principal accounting.
//  5. Records the payment and atomically restores customers.total_used_limit by principal_paid only.
func (u *InstallmentUsecase) PayInstallment(
	ctx context.Context,
	actor ActorContext,
	input PayInstallmentInput,
) (*PayInstallmentOutput, error) {
	contractNumber := strings.TrimSpace(input.ContractNumber)
	idempotencyKey := strings.TrimSpace(input.IdempotencyKey)

	if err := validatePayInstallmentInput(contractNumber, idempotencyKey, input); err != nil {
		return nil, err
	}

	tx, err := u.txRepo.GetByContractNumber(ctx, contractNumber)
	if err != nil {
		return nil, err
	}

	if err := authorizeContractAccess(actor, tx.CustomerID); err != nil {
		return nil, err
	}

	if input.InstallmentNumber > tx.TenorMonths {
		return nil, domain.NewValidationError(
			"installment_number",
			fmt.Sprintf("must be between 1 and %d for this contract", tx.TenorMonths),
		)
	}

	var output *PayInstallmentOutput
	err = u.txManager.WithTx(ctx, func(txCtx context.Context) error {
		// Step 1: Lock parent customers row FIRST (identical lock order to CreateTransaction -> deadlock-free).
		if _, err := u.customerRepo.GetByIDForUpdate(txCtx, tx.CustomerID); err != nil {
			return err
		}

		// Step 2: Check idempotency key after acquiring the row lock.
		existing, err := u.installmentRepo.GetByIdempotencyKey(txCtx, idempotencyKey)
		if err == nil {
			if existing.TransactionID != tx.ID {
				return domain.ErrConflict
			}
			paidList, listErr := u.installmentRepo.ListByTransactionID(txCtx, tx.ID)
			if listErr != nil {
				return listErr
			}
			summary := buildInstallmentSummary(tx, paidList)
			output = &PayInstallmentOutput{
				Payment:               existing,
				ContractNumber:        tx.ContractNumber,
				RemainingPrincipal:    summary.RemainingPrincipal,
				RemainingInstallments: summary.RemainingInstallments,
				ContractStatus:        summary.Status,
				IdempotentReplay:      true,
			}
			return nil
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}

		// Step 3: Load existing payments and validate sequential ordering.
		paidList, err := u.installmentRepo.ListByTransactionID(txCtx, tx.ID)
		if err != nil {
			return err
		}

		paidCount := len(paidList)
		if paidCount >= int(tx.TenorMonths) {
			return domain.ErrContractAlreadyPaidOff
		}

		expected := uint8(paidCount + 1)
		if input.InstallmentNumber < expected {
			return domain.ErrInstallmentAlreadyPaid
		}
		if input.InstallmentNumber > expected {
			return domain.NewValidationError(
				"installment_number",
				fmt.Sprintf("must be paid sequentially: expected installment %d", expected),
			)
		}

		// Step 4: Validate principal_paid against remaining contract OTR.
		paidPrincipal := decimal.Zero
		for _, p := range paidList {
			paidPrincipal = paidPrincipal.Add(p.PrincipalPaid)
		}
		remainingPrincipal := tx.OTR.Sub(paidPrincipal)

		if input.PrincipalPaid.GreaterThan(remainingPrincipal) {
			return domain.NewValidationError(
				"principal_paid",
				fmt.Sprintf("exceeds remaining contract principal (%s)", remainingPrincipal.StringFixed(2)),
			)
		}
		if input.InstallmentNumber == tx.TenorMonths {
			if !input.PrincipalPaid.Equal(remainingPrincipal) {
				return domain.NewValidationError(
					"principal_paid",
					fmt.Sprintf("final installment must settle exact remaining principal (%s)", remainingPrincipal.StringFixed(2)),
				)
			}
		} else if !input.PrincipalPaid.LessThan(remainingPrincipal) {
			return domain.NewValidationError(
				"principal_paid",
				"non-final installment must leave positive remaining principal for subsequent installments",
			)
		}

		// Step 5: Insert installment record and atomically restore ONLY principal_paid to customer limit.
		payment := &domain.InstallmentPayment{
			TransactionID:     tx.ID,
			CreatedByUserID:   actor.UserID,
			IdempotencyKey:    idempotencyKey,
			InstallmentNumber: input.InstallmentNumber,
			PrincipalPaid:     input.PrincipalPaid,
			InterestPaid:      input.InterestPaid,
			PaidAt:            time.Now().UTC(),
		}
		if err := u.installmentRepo.Create(txCtx, payment); err != nil {
			return err
		}

		if err := u.customerRepo.RestoreUsedLimit(txCtx, tx.CustomerID, input.PrincipalPaid); err != nil {
			return err
		}

		updatedList := append(paidList, *payment)
		summary := buildInstallmentSummary(tx, updatedList)
		output = &PayInstallmentOutput{
			Payment:               payment,
			ContractNumber:        tx.ContractNumber,
			RemainingPrincipal:    summary.RemainingPrincipal,
			RemainingInstallments: summary.RemainingInstallments,
			ContractStatus:        summary.Status,
			IdempotentReplay:      false,
		}
		return nil
	})

	if err != nil {
		if errors.Is(err, domain.ErrDuplicateIdempotencyKey) {
			existing, lookupErr := u.installmentRepo.GetByIdempotencyKey(ctx, idempotencyKey)
			if lookupErr == nil {
				if existing.TransactionID != tx.ID {
					u.recordMetric("error")
					return nil, domain.ErrConflict
				}
				paidList, listErr := u.installmentRepo.ListByTransactionID(ctx, tx.ID)
				if listErr == nil {
					summary := buildInstallmentSummary(tx, paidList)
					u.recordMetric("idempotent_replay")
					return &PayInstallmentOutput{
						Payment:               existing,
						ContractNumber:        tx.ContractNumber,
						RemainingPrincipal:    summary.RemainingPrincipal,
						RemainingInstallments: summary.RemainingInstallments,
						ContractStatus:        summary.Status,
						IdempotentReplay:      true,
					}, nil
				}
			}
		}

		if errors.Is(err, domain.ErrInstallmentAlreadyPaid) || errors.Is(err, domain.ErrContractAlreadyPaidOff) {
			u.recordMetric("rejected_conflict")
		} else {
			u.recordMetric("error")
		}
		return nil, err
	}

	if output.IdempotentReplay {
		u.recordMetric("idempotent_replay")
		if u.log != nil {
			u.log.Info("idempotent installment payment replayed",
				slog.String("contract_number", tx.ContractNumber),
				slog.Uint64("customer_id", tx.CustomerID),
				slog.Int("installment_number", int(output.Payment.InstallmentNumber)),
			)
		}
		return output, nil
	}

	u.recordMetric("success")
	if u.log != nil {
		u.log.Info("installment payment recorded",
			slog.String("event", "installment_audit"),
			slog.String("contract_number", tx.ContractNumber),
			slog.Uint64("customer_id", tx.CustomerID),
			slog.Uint64("actor_user_id", actor.UserID),
			slog.String("actor_role", string(actor.Role)),
			slog.Int("installment_number", int(output.Payment.InstallmentNumber)),
			slog.String("principal_paid", output.Payment.PrincipalPaid.StringFixed(2)),
			slog.String("interest_paid", output.Payment.InterestPaid.StringFixed(2)),
			slog.String("remaining_principal", output.RemainingPrincipal.StringFixed(2)),
			slog.String("contract_status", string(output.ContractStatus)),
		)
	}
	return output, nil
}

// GetSummary returns repayment progress and chronological installment history for a contract.
func (u *InstallmentUsecase) GetSummary(
	ctx context.Context,
	actor ActorContext,
	contractNumber string,
) (*domain.InstallmentSummary, error) {
	cleanContract := strings.TrimSpace(contractNumber)
	if cleanContract == "" {
		return nil, domain.NewValidationError("contract_number", "is required")
	}

	tx, err := u.txRepo.GetByContractNumber(ctx, cleanContract)
	if err != nil {
		return nil, err
	}

	if err := authorizeContractAccess(actor, tx.CustomerID); err != nil {
		return nil, err
	}

	paidList, err := u.installmentRepo.ListByTransactionID(ctx, tx.ID)
	if err != nil {
		return nil, err
	}

	return buildInstallmentSummary(tx, paidList), nil
}

func (u *InstallmentUsecase) recordMetric(status string) {
	if u.metrics != nil {
		u.metrics.RecordInstallmentPayment(status)
	}
}

func authorizeContractAccess(actor ActorContext, ownerCustomerID uint64) error {
	switch actor.Role {
	case domain.RoleAdmin, domain.RolePartner:
		return nil
	case domain.RoleCustomer:
		if actor.CustomerID == 0 || actor.CustomerID != ownerCustomerID {
			return domain.ErrForbidden
		}
		return nil
	default:
		return domain.ErrForbidden
	}
}

func validatePayInstallmentInput(contractNumber, idempotencyKey string, input PayInstallmentInput) error {
	if contractNumber == "" {
		return domain.NewValidationError("contract_number", "is required")
	}
	if idempotencyKey == "" || len(idempotencyKey) > 128 {
		return domain.NewValidationError("idempotency_key", "is required and must be at most 128 characters")
	}
	if input.InstallmentNumber == 0 {
		return domain.NewValidationError("installment_number", "must be greater than or equal to 1")
	}
	if !input.PrincipalPaid.GreaterThan(decimal.Zero) {
		return domain.NewValidationError("principal_paid", "must be greater than 0")
	}
	if input.InterestPaid.IsNegative() {
		return domain.NewValidationError("interest_paid", "must be greater than or equal to 0")
	}
	return nil
}

func buildInstallmentSummary(tx *domain.Transaction, payments []domain.InstallmentPayment) *domain.InstallmentSummary {
	totalPrincipal := decimal.Zero
	for _, p := range payments {
		totalPrincipal = totalPrincipal.Add(p.PrincipalPaid)
	}
	remainingPrincipal := tx.OTR.Sub(totalPrincipal)
	if remainingPrincipal.IsNegative() {
		remainingPrincipal = decimal.Zero
	}

	paidCount := uint8(len(payments))
	var remainingCount uint8
	if tx.TenorMonths > paidCount {
		remainingCount = tx.TenorMonths - paidCount
	}

	status := domain.ContractStatusActive
	if remainingCount == 0 || remainingPrincipal.IsZero() {
		status = domain.ContractStatusPaidOff
	}

	if payments == nil {
		payments = []domain.InstallmentPayment{}
	}

	return &domain.InstallmentSummary{
		ContractNumber:        tx.ContractNumber,
		CustomerID:            tx.CustomerID,
		TenorMonths:           tx.TenorMonths,
		OTR:                   tx.OTR,
		PaidInstallments:      paidCount,
		RemainingInstallments: remainingCount,
		TotalPrincipalPaid:    totalPrincipal,
		RemainingPrincipal:    remainingPrincipal,
		Status:                status,
		Payments:              payments,
	}
}
