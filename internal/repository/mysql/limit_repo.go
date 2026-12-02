package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

var _ domain.LimitRepository = (*LimitRepository)(nil)

// LimitRepository implements domain.LimitRepository using parameterized sqlx queries.
type LimitRepository struct {
	db *sqlx.DB
}

// NewLimitRepository constructs a MySQL LimitRepository.
func NewLimitRepository(db *sqlx.DB) *LimitRepository {
	return &LimitRepository{db: db}
}

// GetByCustomerID returns all configured tenor limits for a customer sorted ascending by tenor_months.
func (r *LimitRepository) GetByCustomerID(ctx context.Context, customerID uint64) ([]domain.CustomerLimit, error) {
	const query = `
		SELECT id, customer_id, tenor_months, limit_amount, created_at, updated_at
		FROM customer_limits
		WHERE customer_id = ?
		ORDER BY tenor_months ASC
	`
	q := ExtractQuerier(ctx, r.db)
	var limits []domain.CustomerLimit
	if err := q.SelectContext(ctx, &limits, query, customerID); err != nil {
		return nil, fmt.Errorf("select customer limits: %w", err)
	}
	return limits, nil
}

// GetByCustomerAndTenor fetches the credit ceiling for a specific customer and tenor.
func (r *LimitRepository) GetByCustomerAndTenor(ctx context.Context, customerID uint64, tenor uint8) (*domain.CustomerLimit, error) {
	const query = `
		SELECT id, customer_id, tenor_months, limit_amount, created_at, updated_at
		FROM customer_limits
		WHERE customer_id = ? AND tenor_months = ?
		LIMIT 1
	`
	q := ExtractQuerier(ctx, r.db)
	var limit domain.CustomerLimit
	if err := q.GetContext(ctx, &limit, query, customerID, tenor); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("get customer limit by tenor: %w", err)
	}
	return &limit, nil
}

// UpsertLimits inserts or updates per-tenor limit rows for a customer using parameterized queries.
func (r *LimitRepository) UpsertLimits(ctx context.Context, customerID uint64, limits []domain.CustomerLimit) error {
	const query = `
		INSERT INTO customer_limits (customer_id, tenor_months, limit_amount)
		VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE limit_amount = VALUES(limit_amount)
	`
	q := ExtractQuerier(ctx, r.db)
	for _, lim := range limits {
		if _, err := q.ExecContext(ctx, query, customerID, lim.TenorMonths, lim.LimitAmount); err != nil {
			return fmt.Errorf("upsert limit for tenor %d: %w", lim.TenorMonths, err)
		}
	}
	return nil
}
