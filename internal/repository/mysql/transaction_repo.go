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

const (
	defaultTxPageSize = 20
	maxTxPageSize     = 100
)

var _ domain.TransactionRepository = (*TransactionRepository)(nil)

const transactionSelectCols = `
	id, contract_number, idempotency_key, customer_id, created_by_user_id,
	tenor_months, channel, otr, admin_fee, installment_amount, interest_amount,
	asset_name, created_at
`

// TransactionRepository implements domain.TransactionRepository using parameterized sqlx queries.
type TransactionRepository struct {
	db *sqlx.DB
}

// NewTransactionRepository constructs a MySQL TransactionRepository.
func NewTransactionRepository(db *sqlx.DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

// Create inserts a new financing transaction contract and populates tx.ID.
func (r *TransactionRepository) Create(ctx context.Context, tx *domain.Transaction) error {
	const query = `
		INSERT INTO transactions (
			contract_number, idempotency_key, customer_id, created_by_user_id,
			tenor_months, channel, otr, admin_fee, installment_amount, interest_amount,
			asset_name
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(
		ctx,
		query,
		tx.ContractNumber,
		tx.IdempotencyKey,
		tx.CustomerID,
		tx.CreatedByUserID,
		tx.TenorMonths,
		tx.Channel,
		tx.OTR,
		tx.AdminFee,
		tx.InstallmentAmount,
		tx.InterestAmount,
		tx.AssetName,
	)
	if err != nil {
		var mysqlErr *mysqldriver.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlErrDuplicateEntry {
			if strings.Contains(strings.ToLower(mysqlErr.Message), "contract_number") {
				return domain.ErrConflict
			}
			return domain.ErrDuplicateIdempotencyKey
		}
		return fmt.Errorf("insert transaction: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("fetch inserted transaction id: %w", err)
	}
	tx.ID = uint64(id)
	return nil
}

// GetByContractNumber retrieves a transaction by its unique contract number.
func (r *TransactionRepository) GetByContractNumber(ctx context.Context, contractNumber string) (*domain.Transaction, error) {
	const query = `SELECT ` + transactionSelectCols + ` FROM transactions WHERE contract_number = ? LIMIT 1`
	return r.getOne(ctx, query, contractNumber)
}

// GetByIdempotencyKey retrieves a transaction by its unique idempotency key.
func (r *TransactionRepository) GetByIdempotencyKey(ctx context.Context, key string) (*domain.Transaction, error) {
	const query = `SELECT ` + transactionSelectCols + ` FROM transactions WHERE idempotency_key = ? LIMIT 1`
	return r.getOne(ctx, query, key)
}

// ListByCustomerID returns a paginated list of transactions for a customer ordered newest-first,
// along with the total record count.
func (r *TransactionRepository) ListByCustomerID(ctx context.Context, customerID uint64, limit, offset int) ([]domain.Transaction, int64, error) {
	if limit <= 0 {
		limit = defaultTxPageSize
	}
	if limit > maxTxPageSize {
		limit = maxTxPageSize
	}
	if offset < 0 {
		offset = 0
	}

	q := ExtractQuerier(ctx, r.db)

	const countQuery = `SELECT COUNT(*) FROM transactions WHERE customer_id = ?`
	var total int64
	if err := q.GetContext(ctx, &total, countQuery, customerID); err != nil {
		return nil, 0, fmt.Errorf("count customer transactions: %w", err)
	}
	if total == 0 {
		return []domain.Transaction{}, 0, nil
	}

	const listQuery = `
		SELECT ` + transactionSelectCols + `
		FROM transactions
		WHERE customer_id = ?
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?
	`
	var items []domain.Transaction
	if err := q.SelectContext(ctx, &items, listQuery, customerID, limit, offset); err != nil {
		return nil, 0, fmt.Errorf("list customer transactions: %w", err)
	}
	return items, total, nil
}

func (r *TransactionRepository) getOne(ctx context.Context, query string, arg any) (*domain.Transaction, error) {
	q := ExtractQuerier(ctx, r.db)
	var tx domain.Transaction
	if err := q.GetContext(ctx, &tx, query, arg); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("query transaction: %w", err)
	}
	return &tx, nil
}
