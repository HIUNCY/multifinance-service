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

func customerColumns() []string {
	return []string{
		"id", "user_id", "nik_encrypted", "nik_hash",
		"full_name", "legal_name", "birth_place", "birth_date",
		"salary", "ktp_photo_url", "selfie_photo_url", "total_used_limit",
		"created_at", "updated_at",
	}
}

func TestCustomerRepository_CreateAndQueries(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewCustomerRepository(db)

	now := time.Now().UTC()
	birthDate := time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC)
	salary := decimal.NewFromInt(8000000)
	used := decimal.Zero

	// Create success
	mock.ExpectExec("INSERT INTO customers").
		WithArgs(uint64(3), "enc", "hash", "Budi", "BUDI SANTOSO", "Jakarta", birthDate, salary, nil, nil, used).
		WillReturnResult(sqlmock.NewResult(1, 1))

	c := &domain.Customer{
		UserID:         3,
		NIKEncrypted:   "enc",
		NIKHash:        "hash",
		FullName:       "Budi",
		LegalName:      "BUDI SANTOSO",
		BirthPlace:     "Jakarta",
		BirthDate:      birthDate,
		Salary:         salary,
		TotalUsedLimit: used,
	}
	if err := repo.Create(context.Background(), c); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if c.ID != 1 {
		t.Errorf("ID = %d, want 1", c.ID)
	}

	// Create duplicate NIK -> ErrConflict
	mock.ExpectExec("INSERT INTO customers").
		WillReturnError(&mysqldriver.MySQLError{Number: mysqlErrDuplicateEntry, Message: "Duplicate entry"})
	if err := repo.Create(context.Background(), c); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("expected ErrConflict, got %v", err)
	}

	// GetByIDForUpdate emits FOR UPDATE
	rows := sqlmock.NewRows(customerColumns()).AddRow(
		1, 3, "enc", "hash", "Budi", "BUDI SANTOSO", "Jakarta", birthDate,
		"8000000.00", nil, nil, "150000.00", now, now,
	)
	mock.ExpectQuery("SELECT .+ FROM customers WHERE id = \\? LIMIT 1 FOR UPDATE").
		WithArgs(uint64(1)).
		WillReturnRows(rows)

	locked, err := repo.GetByIDForUpdate(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetByIDForUpdate: %v", err)
	}
	if !locked.TotalUsedLimit.Equal(decimal.NewFromInt(150000)) {
		t.Errorf("TotalUsedLimit = %s, want 150000", locked.TotalUsedLimit)
	}

	// GetByID not found
	mock.ExpectQuery("SELECT .+ FROM customers WHERE id = \\? LIMIT 1").
		WithArgs(uint64(999)).
		WillReturnError(sql.ErrNoRows)
	if _, err := repo.GetByID(context.Background(), 999); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestCustomerRepository_UpdatesAndAddUsedLimit(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewCustomerRepository(db)

	birthDate := time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC)

	// UpdateProfile
	mock.ExpectExec("UPDATE customers SET full_name = \\?").
		WithArgs("Budi S", "BUDI SANTOSO", "Jakarta", birthDate, decimal.NewFromInt(9000000), nil, nil, uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := repo.UpdateProfile(context.Background(), &domain.Customer{
		ID:         1,
		FullName:   "Budi S",
		LegalName:  "BUDI SANTOSO",
		BirthPlace: "Jakarta",
		BirthDate:  birthDate,
		Salary:     decimal.NewFromInt(9000000),
	})
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	// UpdateDocumentURL (ktp & selfie)
	mock.ExpectExec("UPDATE customers SET ktp_photo_url = \\? WHERE id = \\?").
		WithArgs("/storage/uploads/ktp/abc.jpg", uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repo.UpdateDocumentURL(context.Background(), 1, domain.DocumentTypeKTP, "/storage/uploads/ktp/abc.jpg"); err != nil {
		t.Fatalf("UpdateDocumentURL ktp: %v", err)
	}

	mock.ExpectExec("UPDATE customers SET selfie_photo_url = \\? WHERE id = \\?").
		WithArgs("/storage/uploads/selfie/xyz.jpg", uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repo.UpdateDocumentURL(context.Background(), 1, domain.DocumentTypeSelfie, "/storage/uploads/selfie/xyz.jpg"); err != nil {
		t.Fatalf("UpdateDocumentURL selfie: %v", err)
	}

	// Invalid document type rejected without hitting DB
	if err := repo.UpdateDocumentURL(context.Background(), 1, domain.DocumentType("passport"), "/x"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for invalid docType, got %v", err)
	}

	// AddUsedLimit success
	mock.ExpectExec("UPDATE customers SET total_used_limit = total_used_limit \\+ \\? WHERE id = \\?").
		WithArgs(decimal.NewFromInt(150000), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repo.AddUsedLimit(context.Background(), 1, decimal.NewFromInt(150000)); err != nil {
		t.Fatalf("AddUsedLimit: %v", err)
	}

	// AddUsedLimit missing customer -> ErrNotFound
	mock.ExpectExec("UPDATE customers SET total_used_limit = total_used_limit \\+ \\? WHERE id = \\?").
		WithArgs(decimal.NewFromInt(150000), uint64(999)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := repo.AddUsedLimit(context.Background(), 999, decimal.NewFromInt(150000)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// RestoreUsedLimit success
	mock.ExpectExec("UPDATE customers SET total_used_limit = GREATEST\\(0\\.00, total_used_limit - \\?\\) WHERE id = \\?").
		WithArgs(decimal.NewFromInt(75000), uint64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repo.RestoreUsedLimit(context.Background(), 1, decimal.NewFromInt(75000)); err != nil {
		t.Fatalf("RestoreUsedLimit: %v", err)
	}

	// RestoreUsedLimit missing customer -> ErrNotFound
	mock.ExpectExec("UPDATE customers SET total_used_limit = GREATEST\\(0\\.00, total_used_limit - \\?\\) WHERE id = \\?").
		WithArgs(decimal.NewFromInt(75000), uint64(999)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := repo.RestoreUsedLimit(context.Background(), 999, decimal.NewFromInt(75000)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound on RestoreUsedLimit, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}
