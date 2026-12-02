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

func TestUserRepository_CreateAndDuplicate(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewUserRepository(db)

	mock.ExpectExec("INSERT INTO users").
		WithArgs("budi@example.com", "hashed-pw", domain.RoleCustomer).
		WillReturnResult(sqlmock.NewResult(3, 1))

	user := &domain.User{
		Email:        "budi@example.com",
		PasswordHash: "hashed-pw",
		Role:         domain.RoleCustomer,
	}
	if err := repo.Create(context.Background(), user); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if user.ID != 3 {
		t.Errorf("user.ID = %d, want 3", user.ID)
	}

	mock.ExpectExec("INSERT INTO users").
		WithArgs("budi@example.com", "hashed-pw", domain.RoleCustomer).
		WillReturnError(&mysqldriver.MySQLError{Number: mysqlErrDuplicateEntry, Message: "Duplicate entry"})

	if err := repo.Create(context.Background(), user); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("expected ErrConflict on duplicate email, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestUserRepository_GetByEmailAndNotFound(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewUserRepository(db)

	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{"id", "email", "password_hash", "role", "created_at", "updated_at"}).
		AddRow(3, "budi@example.com", "hashed-pw", "CUSTOMER", now, now)

	mock.ExpectQuery("SELECT id, email, password_hash, role, created_at, updated_at FROM users WHERE email = \\?").
		WithArgs("budi@example.com").
		WillReturnRows(rows)

	user, err := repo.GetByEmail(context.Background(), "budi@example.com")
	if err != nil {
		t.Fatalf("GetByEmail: %v", err)
	}
	if user.ID != 3 || user.Role != domain.RoleCustomer {
		t.Errorf("unexpected user: %+v", user)
	}

	mock.ExpectQuery("SELECT id, email, password_hash, role, created_at, updated_at FROM users WHERE email = \\?").
		WithArgs("missing@example.com").
		WillReturnError(sql.ErrNoRows)

	if _, err := repo.GetByEmail(context.Background(), "missing@example.com"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestUserRepository_CustomerAuthHelpers(t *testing.T) {
	db, mock := newMockSQLX(t)
	repo := NewUserRepository(db)

	birthDate := time.Date(1992, 5, 14, 0, 0, 0, 0, time.UTC)
	salary := decimal.NewFromInt(8000000)

	mock.ExpectExec("INSERT INTO customers").
		WithArgs(uint64(3), "enc-nik", "hash-nik", "Budi", "BUDI SANTOSO", "Jakarta", birthDate, salary, nil, nil).
		WillReturnResult(sqlmock.NewResult(1, 1))

	cid, err := repo.CreateCustomerProfile(context.Background(), &domain.CustomerRegistration{
		UserID:       3,
		NIKEncrypted: "enc-nik",
		NIKHash:      "hash-nik",
		FullName:     "Budi",
		LegalName:    "BUDI SANTOSO",
		BirthPlace:   "Jakarta",
		BirthDate:    birthDate,
		Salary:       salary,
	})
	if err != nil || cid != 1 {
		t.Fatalf("CreateCustomerProfile = (%d, %v), want (1, nil)", cid, err)
	}

	mock.ExpectQuery("SELECT id FROM customers WHERE user_id = \\?").
		WithArgs(uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	gotCID, err := repo.GetCustomerIDByUserID(context.Background(), 3)
	if err != nil || gotCID != 1 {
		t.Fatalf("GetCustomerIDByUserID = (%d, %v), want (1, nil)", gotCID, err)
	}

	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM customers WHERE nik_hash = \\?\\)").
		WithArgs("hash-nik").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	exists, err := repo.ExistsCustomerByNIKHash(context.Background(), "hash-nik")
	if err != nil || !exists {
		t.Fatalf("ExistsCustomerByNIKHash = (%v, %v), want (true, nil)", exists, err)
	}
}
