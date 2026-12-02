package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

// Querier abstracts common sqlx query methods implemented by both *sqlx.DB and *sqlx.Tx.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
	QueryRowxContext(ctx context.Context, query string, args ...any) *sqlx.Row
	Rebind(query string) string
}

var (
	_ Querier          = (*sqlx.DB)(nil)
	_ Querier          = (*sqlx.Tx)(nil)
	_ domain.TxManager = (*TxManager)(nil)
)

type txContextKey struct{}

// TxManager manages ACID MySQL transactions via context propagation.
type TxManager struct {
	db *sqlx.DB
}

// NewTxManager creates a new MySQL-backed TxManager.
func NewTxManager(db *sqlx.DB) *TxManager {
	return &TxManager{db: db}
}

// ExtractQuerier returns the active *sqlx.Tx from ctx when inside WithTx, or falls back to db.
func ExtractQuerier(ctx context.Context, db *sqlx.DB) Querier {
	if tx, ok := txFromContext(ctx); ok && tx != nil {
		return tx
	}
	return db
}

func txFromContext(ctx context.Context) (*sqlx.Tx, bool) {
	if ctx == nil {
		return nil, false
	}
	tx, ok := ctx.Value(txContextKey{}).(*sqlx.Tx)
	return tx, ok
}

// WithTx executes fn inside a REPEATABLE READ MySQL transaction.
// If ctx already carries an active transaction, fn reuses it without starting a nested transaction.
// Commits on nil error; rolls back on error or panic (re-panicking after rollback).
func (m *TxManager) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if existingTx, ok := txFromContext(ctx); ok && existingTx != nil {
		return fn(ctx)
	}

	tx, err := m.db.BeginTxx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
	})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback()
			panic(r)
		}
	}()

	txCtx := context.WithValue(ctx, txContextKey{}, tx)
	if err := fn(txCtx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			return fmt.Errorf("rollback failed (%v) after error: %w", rbErr, err)
		}
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}
