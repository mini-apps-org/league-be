package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type recordingTx struct {
	pgx.Tx
	queries []string
}

func (tx *recordingTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	tx.queries = append(tx.queries, sql)
	return pgconn.CommandTag{}, nil
}

func (tx *recordingTx) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	tx.queries = append(tx.queries, sql)
	return nil, nil
}

func (tx *recordingTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	tx.queries = append(tx.queries, sql)
	return nil
}

func (tx *recordingTx) Begin(context.Context) (pgx.Tx, error) {
	return tx, nil
}

// Every path a repository can reach the database by — a plain call, a transaction it
// opens, a nested savepoint — must rewrite ? before pgx sees it.
func TestRebindingQuerierRewritesEveryPath(t *testing.T) {
	ctx := context.Background()
	inner := &recordingTx{}
	conn := rebindingQuerier{Querier: inner}

	_, _ = conn.Exec(ctx, "DELETE FROM t WHERE id = ?")
	_, _ = conn.Query(ctx, "SELECT ?")
	conn.QueryRow(ctx, "SELECT ?, ?")

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = tx.Exec(ctx, "UPDATE t SET a = ?")

	savepoint, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = savepoint.Query(ctx, "SELECT ? FROM t")

	want := []string{
		"DELETE FROM t WHERE id = $1",
		"SELECT $1",
		"SELECT $1, $2",
		"UPDATE t SET a = $1",
		"SELECT $1 FROM t",
	}
	if len(inner.queries) != len(want) {
		t.Fatalf("queries = %q, want %q", inner.queries, want)
	}
	for i := range want {
		if inner.queries[i] != want[i] {
			t.Errorf("query %d = %q, want %q", i, inner.queries[i], want[i])
		}
	}
}

func TestRebindingTxFromDoesNotWrapTwice(t *testing.T) {
	once := rebindingTxFrom(&recordingTx{})
	if twice := rebindingTxFrom(once); twice != once {
		t.Errorf("rebindingTxFrom wrapped an already rebinding tx")
	}
}
