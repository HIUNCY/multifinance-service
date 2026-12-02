package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

var _ domain.InstallmentRepository = (*InstallmentRepository)(nil)

const installmentSelectCols = `
	id, transaction_id, created_by_user_id, idempotency_key,
	installment_number, principal_paid, interest_paid, paid_at
`

// InstallmentRepository implements domain.InstallmentRepository using parameterized sqlx queries.
type InstallmentRepository struct {
	db *sqlx.DB
}

// NewInstallmentRepository constructs a MySQL InstallmentRepository.
func NewInstallmentRepository(db *sqlx.DB) *InstallmentRepository {
	return &InstallmentRepository{db: db}
}

// Create inserts a new installment payment record and populates payment.ID.
func (r *InstallmentRepository) Create(ctx context.Context, payment *domain.InstallmentPayment) error {
	const query = `
		INSERT INTO installment_payments (
			transaction_id, created_by_user_id, idempotency_key,
			installment_number, principal_paid, interest_paid
		)
		VALUES (?, ?, ?, ?, ?, ?)
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(
		ctx,
		query,
		payment.TransactionID,
		payment.CreatedByUserID,
		payment.IdempotencyKey,
		payment.InstallmentNumber,
		payment.PrincipalPaid,
		payment.InterestPaid,
	)
	if err != nil {
		var mysqlErr *mysqldriver.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlErrDuplicateEntry {
			msg := strings.ToLower(mysqlErr.Message)
			if strings.Contains(msg, "uq_installment_tx_number") || strings.Contains(msg, "installment_number") {
				return domain.ErrInstallmentAlreadyPaid
			}
			return domain.ErrDuplicateIdempotencyKey
		}
		return fmt.Errorf("insert installment payment: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("fetch inserted installment payment id: %w", err)
	}
	payment.ID = uint64(id)
	return nil
}

// GetByIdempotencyKey retrieves an installment payment by its unique idempotency key.
func (r *InstallmentRepository) GetByIdempotencyKey(ctx context.Context, key string) (*domain.InstallmentPayment, error) {
	const query = `SELECT ` + installmentSelectCols + ` FROM installment_payments WHERE idempotency_key = ? LIMIT 1`
	q := ExtractQuerier(ctx, r.db)
	var payment domain.InstallmentPayment
	if err := q.GetContext(ctx, &payment, query, key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("get installment payment by idempotency key: %w", err)
	}
	return &payment, nil
}

// ListByTransactionID returns all recorded installment payments for a transaction sorted sequentially ascending.
func (r *InstallmentRepository) ListByTransactionID(ctx context.Context, transactionID uint64) ([]domain.InstallmentPayment, error) {
	const query = `
		SELECT ` + installmentSelectCols + `
		FROM installment_payments
		WHERE transaction_id = ?
		ORDER BY installment_number ASC
	`
	q := ExtractQuerier(ctx, r.db)
	var payments []domain.InstallmentPayment
	if err := q.SelectContext(ctx, &payments, query, transactionID); err != nil {
		return nil, fmt.Errorf("list installment payments by transaction id: %w", err)
	}
	if payments == nil {
		payments = []domain.InstallmentPayment{}
	}
	return payments, nil
}
