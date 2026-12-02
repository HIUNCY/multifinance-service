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

func installmentColumns() []string {
	return []string{
		"id", "transaction_id", "created_by_user_id", "idempotency_key",
		"installment_number", "principal_paid", "interest_paid", "paid_at",
	}
}

func TestInstallmentRepository_CreateAndDuplicateErrors(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewInstallmentRepository(db)

	payment := &domain.InstallmentPayment{
		TransactionID:     1,
		CreatedByUserID:   3,
		IdempotencyKey:    "pay-budi-001",
		InstallmentNumber: 1,
		PrincipalPaid:     decimal.NewFromInt(75000),
		InterestPaid:      decimal.NewFromInt(2500),
	}

	// Create success
	mock.ExpectExec("INSERT INTO installment_payments").
		WithArgs(uint64(1), uint64(3), "pay-budi-001", uint8(1), decimal.NewFromInt(75000), decimal.NewFromInt(2500)).
		WillReturnResult(sqlmock.NewResult(5, 1))

	if err := repo.Create(context.Background(), payment); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if payment.ID != 5 {
		t.Errorf("payment.ID = %d, want 5", payment.ID)
	}

	// Duplicate idempotency key -> ErrDuplicateIdempotencyKey
	mock.ExpectExec("INSERT INTO installment_payments").
		WillReturnError(&mysqldriver.MySQLError{
			Number:  mysqlErrDuplicateEntry,
			Message: "Duplicate entry 'pay-budi-001' for key 'installment_payments.uq_installment_idempotency_key'",
		})
	if err := repo.Create(context.Background(), payment); !errors.Is(err, domain.ErrDuplicateIdempotencyKey) {
		t.Errorf("expected ErrDuplicateIdempotencyKey, got %v", err)
	}

	// Duplicate installment number on same contract -> ErrInstallmentAlreadyPaid
	mock.ExpectExec("INSERT INTO installment_payments").
		WillReturnError(&mysqldriver.MySQLError{
			Number:  mysqlErrDuplicateEntry,
			Message: "Duplicate entry '1-1' for key 'installment_payments.uq_installment_tx_number'",
		})
	if err := repo.Create(context.Background(), payment); !errors.Is(err, domain.ErrInstallmentAlreadyPaid) {
		t.Errorf("expected ErrInstallmentAlreadyPaid, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestInstallmentRepository_Queries(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewInstallmentRepository(db)

	now := time.Now().UTC()

	// GetByIdempotencyKey found
	mock.ExpectQuery("SELECT .+ FROM installment_payments WHERE idempotency_key = \\? LIMIT 1").
		WithArgs("pay-budi-001").
		WillReturnRows(sqlmock.NewRows(installmentColumns()).AddRow(
			5, 1, 3, "pay-budi-001", 1, "75000.00", "2500.00", now,
		))

	got, err := repo.GetByIdempotencyKey(context.Background(), "pay-budi-001")
	if err != nil || got.ID != 5 || !got.PrincipalPaid.Equal(decimal.NewFromInt(75000)) {
		t.Fatalf("GetByIdempotencyKey = (%+v, %v)", got, err)
	}

	// GetByIdempotencyKey not found
	mock.ExpectQuery("SELECT .+ FROM installment_payments WHERE idempotency_key = \\? LIMIT 1").
		WithArgs("missing-key").
		WillReturnError(sql.ErrNoRows)

	if _, err := repo.GetByIdempotencyKey(context.Background(), "missing-key"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// ListByTransactionID ordered ascending
	mock.ExpectQuery("SELECT .+ FROM installment_payments WHERE transaction_id = \\? ORDER BY installment_number ASC").
		WithArgs(uint64(1)).
		WillReturnRows(sqlmock.NewRows(installmentColumns()).
			AddRow(5, 1, 3, "pay-budi-001", 1, "75000.00", "2500.00", now).
			AddRow(6, 1, 3, "pay-budi-002", 2, "75000.00", "2500.00", now))

	list, err := repo.ListByTransactionID(context.Background(), 1)
	if err != nil || len(list) != 2 || list[1].InstallmentNumber != 2 {
		t.Fatalf("ListByTransactionID = (%+v, %v)", list, err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}
