package mysql

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

func transactionColumns() []string {
	return []string{
		"id", "contract_number", "idempotency_key", "customer_id", "created_by_user_id",
		"tenor_months", "channel", "otr", "admin_fee", "installment_amount", "interest_amount",
		"asset_name", "created_at",
	}
}

func TestTransactionRepository_CreateAndDuplicateErrors(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewTransactionRepository(db)

	tx := &domain.Transaction{
		ContractNumber:    "XYZ-20261202-ABCD1234",
		IdempotencyKey:    "idem-key-001",
		CustomerID:        1,
		CreatedByUserID:   3,
		TenorMonths:       2,
		Channel:           domain.ChannelEcommerce,
		OTR:               decimal.NewFromInt(150000),
		AdminFee:          decimal.NewFromInt(15000),
		InstallmentAmount: decimal.NewFromInt(85000),
		InterestAmount:    decimal.NewFromInt(5000),
		AssetName:         "Kulkas 2 Pintu",
	}

	// Create success
	mock.ExpectExec("INSERT INTO transactions").
		WithArgs(
			tx.ContractNumber, tx.IdempotencyKey, tx.CustomerID, tx.CreatedByUserID,
			tx.TenorMonths, tx.Channel, tx.OTR, tx.AdminFee, tx.InstallmentAmount,
			tx.InterestAmount, tx.AssetName,
		).
		WillReturnResult(sqlmock.NewResult(10, 1))

	if err := repo.Create(context.Background(), tx); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if tx.ID != 10 {
		t.Errorf("tx.ID = %d, want 10", tx.ID)
	}

	// Duplicate idempotency key (MySQL 1062) -> ErrDuplicateIdempotencyKey
	mock.ExpectExec("INSERT INTO transactions").
		WillReturnError(&mysqldriver.MySQLError{
			Number:  mysqlErrDuplicateEntry,
			Message: "Duplicate entry 'idem-key-001' for key 'transactions.uq_transactions_idempotency_key'",
		})
	if err := repo.Create(context.Background(), tx); !errors.Is(err, domain.ErrDuplicateIdempotencyKey) {
		t.Errorf("expected ErrDuplicateIdempotencyKey, got %v", err)
	}

	// Duplicate contract number (MySQL 1062) -> ErrConflict
	mock.ExpectExec("INSERT INTO transactions").
		WillReturnError(&mysqldriver.MySQLError{
			Number:  mysqlErrDuplicateEntry,
			Message: "Duplicate entry 'XYZ-20261202-ABCD1234' for key 'transactions.uq_transactions_contract_number'",
		})
	if err := repo.Create(context.Background(), tx); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("expected ErrConflict, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestTransactionRepository_QueriesAndPagination(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewTransactionRepository(db)

	now := time.Now().UTC()

	// GetByContractNumber found
	mock.ExpectQuery("SELECT .+ FROM transactions WHERE contract_number = \\? LIMIT 1").
		WithArgs("XYZ-20261202-ABCD1234").
		WillReturnRows(sqlmock.NewRows(transactionColumns()).AddRow(
			10, "XYZ-20261202-ABCD1234", "idem-key-001", 1, 3,
			2, "ECOMMERCE", "150000.00", "15000.00", "85000.00", "5000.00",
			"Kulkas 2 Pintu", now,
		))

	got, err := repo.GetByContractNumber(context.Background(), "XYZ-20261202-ABCD1234")
	if err != nil || got.ID != 10 || got.Channel != domain.ChannelEcommerce {
		t.Fatalf("GetByContractNumber = (%+v, %v)", got, err)
	}

	// GetByIdempotencyKey not found
	mock.ExpectQuery("SELECT .+ FROM transactions WHERE idempotency_key = \\? LIMIT 1").
		WithArgs("missing-key").
		WillReturnError(sql.ErrNoRows)

	if _, err := repo.GetByIdempotencyKey(context.Background(), "missing-key"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// ListByCustomerID clamps limit > 100 to 100
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM transactions WHERE customer_id = \\?").
		WithArgs(uint64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	mock.ExpectQuery("SELECT .+ FROM transactions WHERE customer_id = \\? ORDER BY created_at DESC, id DESC LIMIT \\? OFFSET \\?").
		WithArgs(uint64(1), 100, 0).
		WillReturnRows(sqlmock.NewRows(transactionColumns()).AddRow(
			10, "XYZ-20261202-ABCD1234", "idem-key-001", 1, 3,
			2, "ECOMMERCE", "150000.00", "15000.00", "85000.00", "5000.00",
			"Kulkas 2 Pintu", now,
		))

	items, total, err := repo.ListByCustomerID(context.Background(), 1, 500, -10)
	if err != nil {
		t.Fatalf("ListByCustomerID: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("got len=%d total=%d, want 1/1", len(items), total)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}
