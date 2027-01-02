package db

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"
)

// rebindingQuerier runs every query through sqlx.Rebind, which rewrites each ? to $1, $2, …
// in order, so a repository writes ? and never numbers or rewrites placeholders itself.
// Begin returns a rebindingTx, so a transaction opened from it rewrites too.
type rebindingQuerier struct {
	Querier
}

func (q rebindingQuerier) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return q.Querier.Exec(ctx, sqlx.Rebind(sqlx.DOLLAR, sql), args...)
}

func (q rebindingQuerier) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return q.Querier.Query(ctx, sqlx.Rebind(sqlx.DOLLAR, sql), args...)
}

func (q rebindingQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return q.Querier.QueryRow(ctx, sqlx.Rebind(sqlx.DOLLAR, sql), args...)
}

func (q rebindingQuerier) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := q.Querier.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rebindingTxFrom(tx), nil
}

// rebindingTx is a pgx.Tx whose queries go through sqlx.Rebind; Commit, Rollback and the
// rest reach the transaction unchanged.
type rebindingTx struct {
	pgx.Tx
}

func rebindingTxFrom(tx pgx.Tx) pgx.Tx {
	if rebound, ok := tx.(rebindingTx); ok {
		return rebound
	}
	return rebindingTx{Tx: tx}
}

func (t rebindingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return rebindingQuerier{Querier: t.Tx}.Exec(ctx, sql, args...)
}

func (t rebindingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return rebindingQuerier{Querier: t.Tx}.Query(ctx, sql, args...)
}

func (t rebindingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return rebindingQuerier{Querier: t.Tx}.QueryRow(ctx, sql, args...)
}

func (t rebindingTx) Begin(ctx context.Context) (pgx.Tx, error) {
	return rebindingQuerier{Querier: t.Tx}.Begin(ctx)
}

var (
	_ Querier = rebindingQuerier{}
	_ pgx.Tx  = rebindingTx{}
)
