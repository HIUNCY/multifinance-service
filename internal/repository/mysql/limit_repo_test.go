package mysql

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

func TestLimitRepository_GetAndUpsert(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewLimitRepository(db)

	now := time.Now().UTC()
	cols := []string{"id", "customer_id", "tenor_months", "limit_amount", "created_at", "updated_at"}

	// GetByCustomerID
	rows := sqlmock.NewRows(cols).
		AddRow(1, 1, 1, "100000.00", now, now).
		AddRow(2, 1, 2, "200000.00", now, now).
		AddRow(3, 1, 3, "500000.00", now, now).
		AddRow(4, 1, 6, "700000.00", now, now)

	mock.ExpectQuery("SELECT id, customer_id, tenor_months, limit_amount, created_at, updated_at FROM customer_limits WHERE customer_id = \\? ORDER BY tenor_months ASC").
		WithArgs(uint64(1)).
		WillReturnRows(rows)

	limits, err := repo.GetByCustomerID(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetByCustomerID: %v", err)
	}
	if len(limits) != 4 || !limits[1].LimitAmount.Equal(decimal.NewFromInt(200000)) {
		t.Fatalf("unexpected limits: %+v", limits)
	}

	// GetByCustomerAndTenor found
	mock.ExpectQuery("SELECT id, customer_id, tenor_months, limit_amount, created_at, updated_at FROM customer_limits WHERE customer_id = \\? AND tenor_months = \\? LIMIT 1").
		WithArgs(uint64(1), uint8(2)).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(2, 1, 2, "200000.00", now, now))

	lim, err := repo.GetByCustomerAndTenor(context.Background(), 1, 2)
	if err != nil || lim.TenorMonths != 2 {
		t.Fatalf("GetByCustomerAndTenor = (%+v, %v)", lim, err)
	}

	// GetByCustomerAndTenor not found
	mock.ExpectQuery("SELECT id, customer_id, tenor_months, limit_amount, created_at, updated_at FROM customer_limits WHERE customer_id = \\? AND tenor_months = \\? LIMIT 1").
		WithArgs(uint64(1), uint8(12)).
		WillReturnError(sql.ErrNoRows)

	if _, err := repo.GetByCustomerAndTenor(context.Background(), 1, 12); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// UpsertLimits
	mock.ExpectExec("INSERT INTO customer_limits \\(customer_id, tenor_months, limit_amount\\) VALUES \\(\\?, \\?, \\?\\) ON DUPLICATE KEY UPDATE limit_amount = VALUES\\(limit_amount\\)").
		WithArgs(uint64(1), uint8(1), decimal.NewFromInt(150000)).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO customer_limits \\(customer_id, tenor_months, limit_amount\\) VALUES \\(\\?, \\?, \\?\\) ON DUPLICATE KEY UPDATE limit_amount = VALUES\\(limit_amount\\)").
		WithArgs(uint64(1), uint8(6), decimal.NewFromInt(900000)).
		WillReturnResult(sqlmock.NewResult(4, 2))

	err = repo.UpsertLimits(context.Background(), 1, []domain.CustomerLimit{
		{TenorMonths: 1, LimitAmount: decimal.NewFromInt(150000)},
		{TenorMonths: 6, LimitAmount: decimal.NewFromInt(900000)},
	})
	if err != nil {
		t.Fatalf("UpsertLimits: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}
