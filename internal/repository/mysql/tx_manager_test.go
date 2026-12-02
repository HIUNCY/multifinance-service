package mysql

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/hiuncy/multifinance-service/internal/config"
	"github.com/hiuncy/multifinance-service/internal/domain"
)

func newMockSQLX(t *testing.T) (*sqlx.DB, sqlmock.Sqlmock) {
	t.Helper()
	rawDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("failed to create sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = rawDB.Close() })
	return sqlx.NewDb(rawDB, "mysql"), mock
}

func TestBuildDSN_SecurityAndFormat(t *testing.T) {
	dsn := BuildDSN(config.DatabaseConfig{
		Host:     "127.0.0.1",
		Port:     3306,
		User:     "multifinance",
		Password: "secret@pass/with?chars",
		Name:     "multifinance",
	})

	parsed, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("BuildDSN produced unparseable DSN %q: %v", dsn, err)
	}
	if parsed.MultiStatements {
		t.Errorf("expected MultiStatements=false (OWASP A03), got true")
	}
	if !parsed.ParseTime {
		t.Errorf("expected ParseTime=true, got false")
	}
	if parsed.Loc != time.UTC {
		t.Errorf("expected Loc=UTC, got %v", parsed.Loc)
	}
	if parsed.DBName != "multifinance" || parsed.Addr != "127.0.0.1:3306" {
		t.Errorf("unexpected DSN target: db=%q addr=%q", parsed.DBName, parsed.Addr)
	}
}

func TestTxManager_WithTx_Commit(t *testing.T) {
	db, mock := newMockSQLX(t)
	txMgr := NewTxManager(db)

	mock.ExpectBegin()
	mock.ExpectCommit()

	var insideTx bool
	err := txMgr.WithTx(context.Background(), func(txCtx context.Context) error {
		q := ExtractQuerier(txCtx, db)
		_, insideTx = q.(*sqlx.Tx)
		return nil
	})

	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if !insideTx {
		t.Errorf("expected ExtractQuerier inside WithTx to return *sqlx.Tx")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestTxManager_WithTx_RollbackOnError(t *testing.T) {
	db, mock := newMockSQLX(t)
	txMgr := NewTxManager(db)

	mock.ExpectBegin()
	mock.ExpectRollback()

	err := txMgr.WithTx(context.Background(), func(txCtx context.Context) error {
		return domain.ErrInsufficientLimit
	})

	if !errors.Is(err, domain.ErrInsufficientLimit) {
		t.Fatalf("expected ErrInsufficientLimit, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestTxManager_WithTx_RollbackOnPanic(t *testing.T) {
	db, mock := newMockSQLX(t)
	txMgr := NewTxManager(db)

	mock.ExpectBegin()
	mock.ExpectRollback()

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		_ = txMgr.WithTx(context.Background(), func(txCtx context.Context) error {
			panic("unexpected crash inside tx")
		})
	}()

	if recovered != "unexpected crash inside tx" {
		t.Fatalf("expected panic to propagate, got %v", recovered)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestTxManager_WithTx_BeginError(t *testing.T) {
	db, mock := newMockSQLX(t)
	txMgr := NewTxManager(db)

	beginErr := errors.New("connection refused")
	mock.ExpectBegin().WillReturnError(beginErr)

	called := false
	err := txMgr.WithTx(context.Background(), func(txCtx context.Context) error {
		called = true
		return nil
	})

	if !errors.Is(err, beginErr) {
		t.Fatalf("expected wrapped begin error, got %v", err)
	}
	if called {
		t.Errorf("expected callback not to be invoked when Begin fails")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestTxManager_WithTx_NestedReuse(t *testing.T) {
	db, mock := newMockSQLX(t)
	txMgr := NewTxManager(db)

	mock.ExpectBegin()
	mock.ExpectCommit()

	var outerQ, innerQ Querier
	err := txMgr.WithTx(context.Background(), func(txCtx context.Context) error {
		outerQ = ExtractQuerier(txCtx, db)
		return txMgr.WithTx(txCtx, func(nestedCtx context.Context) error {
			innerQ = ExtractQuerier(nestedCtx, db)
			return nil
		})
	})

	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if outerQ != innerQ {
		t.Errorf("expected nested WithTx to reuse the active *sqlx.Tx")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestExtractQuerier_NoActiveTx(t *testing.T) {
	db, _ := newMockSQLX(t)

	if q := ExtractQuerier(context.Background(), db); q != db {
		t.Errorf("expected *sqlx.DB when no tx in context")
	}
	if q := ExtractQuerier(context.TODO(), db); q != db {
		t.Errorf("expected *sqlx.DB for TODO context")
	}
}
