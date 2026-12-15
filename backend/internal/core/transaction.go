package core

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A batch is the only caller that supplies an outer transaction. Independent
// HTTP requests still own their transactions. The pool is part of the key so
// that a command cannot accidentally run on a different deployment.
type unitOfWork struct{ pool *pgxpool.Pool }

func WithTransaction(ctx context.Context, pool *pgxpool.Pool, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, unitOfWork{pool}, tx)
}

func BeginTx(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, error) {
	if tx, ok := ctx.Value(unitOfWork{pool}).(pgx.Tx); ok {
		return tx.Begin(ctx) // pgx savepoint, released only into the outer transaction
	}
	return pool.Begin(ctx)
}
