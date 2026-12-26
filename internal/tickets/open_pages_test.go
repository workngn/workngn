package tickets_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/inbox"
	"workbench/internal/messages"
	"workbench/internal/runs"
	"workbench/internal/tickets"
	"workbench/internal/unread"
)

// Keep one recent assignment among 10,000 old tickets. Every search matches the
// whole history, and the first inbox page holds mentions but no assignments.
func TestOpeningPages(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := setUp(t)
	one := s.create(t, s.ana, "Lunch")
	s.give(t, s.ana, one.ID, s.bo)
	s.exec(t, `INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text)
		SELECT workspace_id, gen_random_uuid(), channel_id, author_id, 1000+n, 'Lunch'
		FROM messages, generate_series(1, 100000) n WHERE id IN (SELECT thread_id FROM tickets)`)
	s.exec(t, `INSERT INTO tickets (workspace_id, id, project_id, number, title, description, status, finished_at, creator_id, thread_id, place)
		SELECT t.workspace_id, gen_random_uuid(), t.project_id, m.number, 'Lunch', '', 'done', now()-interval '1 year', t.creator_id, m.id,
			translate(lpad(m.number::text, 8, '0'), '0123456789', 'abcdefghij')
		FROM tickets t JOIN messages m ON m.workspace_id = t.workspace_id AND m.number BETWEEN 1001 AND 11000`)
	s.exec(t, `INSERT INTO inbox_items (workspace_id, user_id, kind, channel_id, message_id)
		SELECT t.workspace_id, t.assignee_id, 'mention', m.channel_id, m.id
		FROM tickets t JOIN messages m ON m.workspace_id = t.workspace_id AND m.number BETWEEN 1001 AND 4000 WHERE t.number = 1`)
	s.exec(t, "ANALYZE")

	// Only the connection that ran a query can flush its statistics.
	config := s.pool.Config()
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	service := tickets.New(pool, s.log, nil)
	ms := messages.New(pool, s.log)
	w, u := s.acme, s.bo
	prev := map[string]int{}
	// Count failed index probes too. There are no runs to fetch in this workspace.
	read := func(name string, err error) map[string]int {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "SELECT pg_stat_force_next_flush()"); err != nil {
			t.Fatal(err)
		}
		rows, err := pool.Query(ctx, `
			SELECT relname, seq_tup_read + coalesce(idx_tup_fetch, 0) FROM pg_stat_user_tables
			UNION ALL SELECT 'run scans', seq_scan + coalesce(idx_scan, 0) FROM pg_stat_user_tables WHERE relname = 'runs'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		d := map[string]int{}
		for rows.Next() {
			var rel string
			var n int
			if err := rows.Scan(&rel, &n); err != nil {
				t.Fatal(err)
			}
			if n != prev[rel] {
				d[rel] = n - prev[rel]
			}
			prev[rel] = n
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if name != "" {
			t.Log(name, d)
		}
		return d
	}
	read("", nil)
	waiting, err := service.Awaiting(ctx, w, u)
	if d := read("awaiting", err); len(waiting) != 0 || d["run scans"] > 0 {
		t.Errorf("without an agent got %d waiting runs, reads %v", len(waiting), d)
	}
	_, err = service.Mine(ctx, w, u)
	read("mine", err)
	list, older, err := service.Recent(ctx, w, s.web, u)
	board := read("recent", err)
	if len(list) != 1 || list[0].ID != one.ID || older[tickets.Done] != 10000 {
		t.Fatalf("got %d cards and %v older tickets", len(list), older)
	}
	// One thread per visibility check, and only the current card needs a run.
	if board["messages"] > len(list)+older[tickets.Done] || board["run scans"] > len(list) {
		t.Errorf("board read unrelated messages or runs: %v", board)
	}
	_, err = service.Get(ctx, w, one.ID, u)
	read("get", err)
	_, _, err = service.History(ctx, w, one.ID, u, 0)
	read("changes", err)
	_, err = service.Links(ctx, w, one.ID, u)
	read("links", err)
	_, err = runs.New(pool, s.log, tickets.Rights{}).OfTicket(ctx, w, u, one.ID)
	read("runs", err)
	_, err = ms.List(ctx, w, s.app, u, 0)
	read("channel", err)
	_, err = ms.Replies(ctx, w, s.app, u, one.ThreadID, 0)
	read("thread", err)
	page, err := ms.Inbox(ctx, w, u, false, "")
	items := read("inbox", err)
	open, _, err := inbox.Summary(ctx, pool, w, u)
	summary := read("summary", err)
	if open != 3001 || len(page.Items) != 50 || !page.Earlier {
		t.Fatalf("got %d open, %d on page, earlier %v", open, len(page.Items), page.Earlier)
	}
	// Group all 3,000 mentions, then fetch the messages on this page.
	if items["messages"] > 3000+len(page.Items) || summary["messages"] > 3000 {
		t.Errorf("inbox read unrelated messages: list %v, summary %v", items, summary)
	}
	_, err = unread.Load(ctx, pool, w, u)
	read("unread", err)
	_, err = ms.Search(ctx, w, u, messages.Search{Words: "Lunch"})
	read("search", err)
	_, err = service.Search(ctx, w, u, messages.Search{Words: "Lunch"}, "")
	read("search tickets", err)
}
