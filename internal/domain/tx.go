package domain

import "context"

// TxManager executes a unit of work inside an ACID database transaction.
type TxManager interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
}
