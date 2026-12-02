package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

const (
	defaultListPage     = 1
	defaultListPageSize = 20
	maxListPageSize     = 100
)

// ActorContext identifies the authenticated user invoking a usecase operation.
type ActorContext struct {
	UserID     uint64
	CustomerID uint64
	Role       domain.Role
}

// CreateTransactionInput carries validated parameters for recording a new financing transaction.
type CreateTransactionInput struct {
	IdempotencyKey    string
	CustomerID        uint64
	TenorMonths       uint8
	Channel           domain.Channel
	OTR               decimal.Decimal
	AdminFee          decimal.Decimal
	InstallmentAmount decimal.Decimal
	InterestAmount    decimal.Decimal
	AssetName         string
}

// CreateTransactionOutput wraps the created or replayed transaction record.
type CreateTransactionOutput struct {
	Transaction      *domain.Transaction
	IdempotentReplay bool
}

// TransactionListOutput holds a paginated slice of customer transactions.
type TransactionListOutput struct {
	Items      []domain.Transaction
	Page       int
	PageSize   int
	TotalItems int64
	TotalPages int64
}

// TransactionMetricsRecorder records business transaction outcomes (wired to Prometheus in Phase 5).
type TransactionMetricsRecorder interface {
	RecordTransaction(channel domain.Channel, status string)
}

// TransactionService defines financing transaction operations exposed to HTTP handlers.
type TransactionService interface {
	CreateTransaction(ctx context.Context, actor ActorContext, input CreateTransactionInput) (*CreateTransactionOutput, error)
	GetByContractNumber(ctx context.Context, actor ActorContext, contractNumber string) (*domain.Transaction, error)
	ListByCustomer(ctx context.Context, actor ActorContext, customerID uint64, page, pageSize int) (*TransactionListOutput, error)
}

var _ TransactionService = (*TransactionUsecase)(nil)

// TransactionUsecase orchestrates ACID, concurrency-safe credit limit deduction and contract creation.
type TransactionUsecase struct {
	customerRepo domain.CustomerRepository
	limitRepo    domain.LimitRepository
	txRepo       domain.TransactionRepository
	txManager    domain.TxManager
	metrics      TransactionMetricsRecorder
	log          *slog.Logger
}

// NewTransactionUsecase constructs a TransactionUsecase with injected Clean Architecture dependencies.
func NewTransactionUsecase(
	customerRepo domain.CustomerRepository,
	limitRepo domain.LimitRepository,
	txRepo domain.TransactionRepository,
	txManager domain.TxManager,
	metrics TransactionMetricsRecorder,
	log *slog.Logger,
) *TransactionUsecase {
	return &TransactionUsecase{
		customerRepo: customerRepo,
		limitRepo:    limitRepo,
		txRepo:       txRepo,
		txManager:    txManager,
		metrics:      metrics,
		log:          log,
	}
}

// CreateTransaction executes an ACID financing transaction:
//  1. Validates actor authorization (anti-IDOR) and financial payload fields.
//  2. Locks the single parent customers row via SELECT ... FOR UPDATE to serialize concurrent
//     requests for the same borrower without cross-row deadlocks.
//  3. Checks Idempotency-Key inside the transaction for safe network retries.
//  4. Validates OTR <= (limit_amount(tenor) - total_used_limit) and deducts ONLY OTR.
//  5. Records the contract with admin_fee, interest_amount, and installment_amount verbatim.
func (u *TransactionUsecase) CreateTransaction(
	ctx context.Context,
	actor ActorContext,
	input CreateTransactionInput,
) (*CreateTransactionOutput, error) {
	targetCustomerID, err := resolveTransactionCustomerID(actor, input.CustomerID)
	if err != nil {
		return nil, err
	}

	idempotencyKey := strings.TrimSpace(input.IdempotencyKey)
	assetName := strings.TrimSpace(input.AssetName)
	if err := validateCreateTransactionInput(idempotencyKey, assetName, input); err != nil {
		return nil, err
	}

	var output *CreateTransactionOutput
	err = u.txManager.WithTx(ctx, func(txCtx context.Context) error {
		// Step 1: Lock the parent customer row FIRST (single-row pessimistic lock).
		customer, err := u.customerRepo.GetByIDForUpdate(txCtx, targetCustomerID)
		if err != nil {
			return err
		}

		// Step 2: Check idempotency key after acquiring the row lock.
		existing, err := u.txRepo.GetByIdempotencyKey(txCtx, idempotencyKey)
		if err == nil {
			if existing.CustomerID != targetCustomerID {
				return domain.ErrConflict
			}
			output = &CreateTransactionOutput{
				Transaction:      existing,
				IdempotentReplay: true,
			}
			return nil
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}

		// Step 3: Fetch base ceiling for the requested tenor.
		limit, err := u.limitRepo.GetByCustomerAndTenor(txCtx, targetCustomerID, input.TenorMonths)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return domain.ErrInvalidTenor
			}
			return err
		}

		// Step 4: Validate shared cross-tenor available limit (ONLY OTR is checked & deducted).
		available := limit.LimitAmount.Sub(customer.TotalUsedLimit)
		if available.LessThan(input.OTR) {
			return domain.ErrInsufficientLimit
		}

		// Step 5: Deduct ONLY OTR from shared cumulative limit.
		if err := u.customerRepo.AddUsedLimit(txCtx, targetCustomerID, input.OTR); err != nil {
			return err
		}

		// Step 6: Generate unique contract number and insert transaction record.
		contractNumber, err := generateContractNumber(time.Now().UTC())
		if err != nil {
			return fmt.Errorf("generate contract number: %w", err)
		}

		newTx := &domain.Transaction{
			ContractNumber:    contractNumber,
			IdempotencyKey:    idempotencyKey,
			CustomerID:        targetCustomerID,
			CreatedByUserID:   actor.UserID,
			TenorMonths:       input.TenorMonths,
			Channel:           input.Channel,
			OTR:               input.OTR,
			AdminFee:          input.AdminFee,
			InstallmentAmount: input.InstallmentAmount,
			InterestAmount:    input.InterestAmount,
			AssetName:         assetName,
			CreatedAt:         time.Now().UTC(),
		}
		if err := u.txRepo.Create(txCtx, newTx); err != nil {
			return err
		}

		output = &CreateTransactionOutput{
			Transaction:      newTx,
			IdempotentReplay: false,
		}
		return nil
	})

	if err != nil {
		// Handle rare cross-customer or snapshot duplicate idempotency key race cleanly.
		if errors.Is(err, domain.ErrDuplicateIdempotencyKey) {
			existing, lookupErr := u.txRepo.GetByIdempotencyKey(ctx, idempotencyKey)
			if lookupErr == nil {
				if existing.CustomerID != targetCustomerID {
					u.recordMetric(input.Channel, "error")
					return nil, domain.ErrConflict
				}
				u.recordMetric(input.Channel, "idempotent_replay")
				return &CreateTransactionOutput{
					Transaction:      existing,
					IdempotentReplay: true,
				}, nil
			}
		}

		if errors.Is(err, domain.ErrInsufficientLimit) {
			u.recordMetric(input.Channel, "rejected_limit")
			if u.log != nil {
				u.log.Warn("transaction rejected due to insufficient credit limit",
					slog.Uint64("customer_id", targetCustomerID),
					slog.Uint64("actor_user_id", actor.UserID),
					slog.String("channel", string(input.Channel)),
					slog.Int("tenor_months", int(input.TenorMonths)),
					slog.String("otr", input.OTR.StringFixed(2)),
				)
			}
			return nil, err
		}

		u.recordMetric(input.Channel, "error")
		return nil, err
	}

	if output.IdempotentReplay {
		u.recordMetric(input.Channel, "idempotent_replay")
		if u.log != nil {
			u.log.Info("idempotent transaction replayed",
				slog.String("contract_number", output.Transaction.ContractNumber),
				slog.Uint64("customer_id", targetCustomerID),
				slog.String("channel", string(input.Channel)),
			)
		}
		return output, nil
	}

	u.recordMetric(input.Channel, "success")
	if u.log != nil {
		u.log.Info("financing transaction created",
			slog.String("event", "transaction_audit"),
			slog.String("contract_number", output.Transaction.ContractNumber),
			slog.Uint64("customer_id", targetCustomerID),
			slog.Uint64("actor_user_id", actor.UserID),
			slog.String("actor_role", string(actor.Role)),
			slog.String("channel", string(input.Channel)),
			slog.Int("tenor_months", int(input.TenorMonths)),
			slog.String("otr", input.OTR.StringFixed(2)),
			slog.String("admin_fee", input.AdminFee.StringFixed(2)),
			slog.String("interest_amount", input.InterestAmount.StringFixed(2)),
			slog.String("installment_amount", input.InstallmentAmount.StringFixed(2)),
		)
	}
	return output, nil
}

// GetByContractNumber fetches a single transaction enforcing CUSTOMER ownership (anti-IDOR).
func (u *TransactionUsecase) GetByContractNumber(
	ctx context.Context,
	actor ActorContext,
	contractNumber string,
) (*domain.Transaction, error) {
	cleanContract := strings.TrimSpace(contractNumber)
	if cleanContract == "" {
		return nil, domain.NewValidationError("contract_number", "is required")
	}

	tx, err := u.txRepo.GetByContractNumber(ctx, cleanContract)
	if err != nil {
		return nil, err
	}

	if actor.Role == domain.RoleCustomer && (actor.CustomerID == 0 || tx.CustomerID != actor.CustomerID) {
		return nil, domain.ErrForbidden
	}
	return tx, nil
}

// ListByCustomer returns paginated transactions for a customer enforcing CUSTOMER ownership (anti-IDOR).
func (u *TransactionUsecase) ListByCustomer(
	ctx context.Context,
	actor ActorContext,
	customerID uint64,
	page, pageSize int,
) (*TransactionListOutput, error) {
	targetCustomerID, err := resolveTransactionCustomerID(actor, customerID)
	if err != nil {
		return nil, err
	}

	if page <= 0 {
		page = defaultListPage
	}
	if pageSize <= 0 {
		pageSize = defaultListPageSize
	}
	if pageSize > maxListPageSize {
		pageSize = maxListPageSize
	}
	offset := (page - 1) * pageSize

	items, total, err := u.txRepo.ListByCustomerID(ctx, targetCustomerID, pageSize, offset)
	if err != nil {
		return nil, err
	}

	var totalPages int64
	if total > 0 {
		totalPages = (total + int64(pageSize) - 1) / int64(pageSize)
	}

	return &TransactionListOutput{
		Items:      items,
		Page:       page,
		PageSize:   pageSize,
		TotalItems: total,
		TotalPages: totalPages,
	}, nil
}

func (u *TransactionUsecase) recordMetric(channel domain.Channel, status string) {
	if u.metrics != nil {
		u.metrics.RecordTransaction(channel, status)
	}
}

func resolveTransactionCustomerID(actor ActorContext, requestedCustomerID uint64) (uint64, error) {
	switch actor.Role {
	case domain.RoleCustomer:
		if actor.CustomerID == 0 {
			return 0, domain.ErrForbidden
		}
		if requestedCustomerID == 0 {
			return actor.CustomerID, nil
		}
		if requestedCustomerID != actor.CustomerID {
			return 0, domain.ErrForbidden
		}
		return actor.CustomerID, nil
	case domain.RolePartner, domain.RoleAdmin:
		if requestedCustomerID == 0 {
			return 0, domain.NewValidationError("customer_id", "is required for partner and admin actors")
		}
		return requestedCustomerID, nil
	default:
		return 0, domain.ErrForbidden
	}
}

func validateCreateTransactionInput(idempotencyKey, assetName string, input CreateTransactionInput) error {
	if idempotencyKey == "" || len(idempotencyKey) > 128 {
		return domain.NewValidationError("idempotency_key", "is required and must be at most 128 characters")
	}
	if !domain.IsValidTenor(input.TenorMonths) {
		return domain.ErrInvalidTenor
	}
	if !input.Channel.IsValid() {
		return domain.NewValidationError("channel", "must be WEB, ECOMMERCE, or DEALER")
	}
	if !input.OTR.GreaterThan(decimal.Zero) {
		return domain.NewValidationError("otr", "must be greater than 0")
	}
	if input.AdminFee.IsNegative() {
		return domain.NewValidationError("admin_fee", "must be greater than or equal to 0")
	}
	if input.InterestAmount.IsNegative() {
		return domain.NewValidationError("interest_amount", "must be greater than or equal to 0")
	}
	if !input.InstallmentAmount.GreaterThan(decimal.Zero) {
		return domain.NewValidationError("installment_amount", "must be greater than 0")
	}
	if assetName == "" || len(assetName) > 255 {
		return domain.NewValidationError("asset_name", "is required and must be at most 255 characters")
	}
	return nil
}

func generateContractNumber(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("XYZ-%s-%s", now.Format("20060102"), strings.ToUpper(hex.EncodeToString(b[:]))), nil
}
