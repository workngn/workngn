package runs

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/messages"
	"workbench/internal/tickets"
)

type failedTicketSearch struct {
	pgx.Tx
	err error
}

func (tx failedTicketSearch) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, tx.err
}

func TestWholeTaskTicketFailure(t *testing.T) {
	failure := errors.New("search failed")
	_, _, err := ticket(t.Context(), failedTicketSearch{err: failure}, Run{}, &messages.Scope{}, "APP-1")
	if !errors.Is(err, failure) || errors.Is(err, ErrNotFound) {
		t.Errorf("search failure looks like a missing ticket: %v", err)
	}
}

func TestWholeTaskAfterLastLookup(t *testing.T) {
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	w.exec(`INSERT INTO run_requests (workspace_id, run_id, number, kind, about) SELECT $1, $2, n, 'read-ticket', 'APP-9' FROM generate_series(1, 99) AS n`, w.acme, run.ID)
	w.expectAnswer(run, 100, readTicket, "APP-9", "not-available")
	w.expectAnswer(run, 101, searchMessages, "blue", "limit")
	for range 2 {
		w.expectWrite("comment", w.writes(run, 101, comment, "", "Checking"), "done")
		w.expectWrite("ticket", w.writes(run, 102, createTicket, "Next", ""), "done APP-2")
	}
	w.expectWrite("once each", w.written(), "1 1")
	w.expectWrite("suggestion", w.suggests(run, 103, "APP-2", tickets.Suggested{Priority: tickets.High}), "done")
	list, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.ana, run.ID)
	if err != nil || len(list) != 103 || list[99].Done || list[99].About != "APP-9" || !list[100].Done || list[101].TicketName != "APP-2" || !list[102].Done {
		t.Fatalf("unexpected request history (%d entries): %v", len(list), err)
	}
}
