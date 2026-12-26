package dbtest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Together holds both requests at the membership check until Postgres sees both.
// Each test has its own database. The timeout only guards against a missing request.
func Together(t *testing.T, pool *pgxpool.Pool, request func(int) error) (answers [2]error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var both sync.WaitGroup
	// Release the lock before waiting, even if a query fails.
	defer func() {
		if err := tx.Rollback(t.Context()); err != nil {
			t.Errorf("release membership lock: %v", err)
		}
		both.Wait()
	}()
	if _, err := tx.Exec(ctx, "LOCK TABLE members IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	for i := range answers {
		both.Go(func() { answers[i] = request(i) })
	}
	for {
		var waiting int
		if err := tx.QueryRow(ctx, `
			SELECT count(DISTINCT pid) FROM pg_locks
			WHERE database = (SELECT oid FROM pg_database WHERE datname = current_database())
			AND relation = 'members'::regclass AND NOT granted`).Scan(&waiting); err != nil {
			t.Fatalf("waiting for both requests: %v", err)
		}
		if waiting == 2 {
			return
		}
	}
}

// Winner checks that exactly one save succeeded and the other reported the conflict.
func Winner(t *testing.T, answers [2]error, conflict error) int {
	t.Helper()
	for i, err := range answers {
		if err == nil && errors.Is(answers[1-i], conflict) {
			return i
		}
	}
	t.Fatalf("want one save and one %v, got %v", conflict, answers)
	return -1
}

// Changes counts live updates for a channel in this test's database.
func Changes(t *testing.T, pool *pgxpool.Pool, kind, channel string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM events WHERE kind=$1 AND channel_id=$2", kind, channel).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
