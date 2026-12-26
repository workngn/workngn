package messages

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Count calls without a database. Every candidate is a new follower.
type followerTx struct {
	pgx.Tx
	queries int
}

type followerRows struct {
	pgx.Rows
	remaining int
}

func (r *followerRows) Next() bool { r.remaining--; return r.remaining >= 0 }
func (r *followerRows) Close()     {}
func (r *followerRows) Err() error { return nil }
func (r *followerRows) Scan(dest ...any) error {
	*dest[0].(*string) = fmt.Sprint(r.remaining)
	return nil
}
func (tx *followerTx) Query(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
	tx.queries++
	return &followerRows{remaining: len(args[2].([]string))}, nil
}
func (tx *followerTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	tx.queries++
	return pgconn.CommandTag{}, nil
}

func TestFollowerQueries(t *testing.T) {
	for _, size := range []int{3, 300} {
		for _, from := range []int64{0, 42} {
			tx := new(followerTx)
			if err := addFollowers(t.Context(), tx, "workspace", "channel", "thread", make([]string, size), "", from); err != nil {
				t.Fatal(err)
			}
			if tx.queries != 1 {
				t.Errorf("%d new followers from %d took %d queries, want one", size, from, tx.queries)
			}
		}
	}
}
