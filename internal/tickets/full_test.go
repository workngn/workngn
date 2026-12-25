package tickets_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/tickets"
)

// Opening a channel asks for the tickets that its messages name. That may not read all messages of the
// workspace. This counts what Postgres reads, so a slow computer changes nothing.
func TestAFullWorkspaceIsNotReadForAFewTickets(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for range 3 {
		s.create(t, s.ana, "Login fails")
	}
	s.exec(t, `INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text, sent_at, notice, quiet)
		SELECT workspace_id, gen_random_uuid(), channel_id, author_id, 1000 + n, 'Lunch', now(), false, false
		FROM (SELECT * FROM messages LIMIT 1) AS one, generate_series(1, 20000) AS n`)
	// 1,000 tickets, because with only a few of them Postgres takes the right way by chance.
	s.exec(t, `INSERT INTO tickets (workspace_id, id, project_id, number, title, description, status, creator_id, thread_id, priority, place)
		SELECT t.workspace_id, gen_random_uuid(), t.project_id, 100 + m.number, 'Login fails', '', 'todo', t.creator_id, m.id, 'none', 'b' || translate(lpad(m.number::text, 8, '0'), '0123456789', 'abcdefghij')
		FROM (SELECT * FROM tickets LIMIT 1) AS t, (SELECT * FROM messages WHERE number > 1000 ORDER BY number LIMIT 1000) AS m`)
	s.exec(t, "ANALYZE")

	// One connection, because each one reports for itself what it read.
	config := s.pool.Config()
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	service := tickets.New(pool, s.log, nil)
	read := func() (rows int) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), "SELECT pg_stat_force_next_flush()"); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(t.Context(), "SELECT seq_tup_read + coalesce(idx_tup_fetch, 0) FROM pg_stat_user_tables WHERE relname = 'messages'").Scan(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}

	before := read()
	if list, err := service.Named(t.Context(), s.acme, s.bo, []string{"WEB-1", "WEB-2"}); err != nil || len(list) != 2 {
		t.Fatal(len(list), err)
	}
	if rows := read() - before; rows > 10 {
		t.Errorf("two tickets by name read %d messages", rows)
	}
}
