package runs

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/tickets"
)

type brokenLookupRights struct{ Rights }

func (brokenLookupRights) MayUse(context.Context, pgx.Tx, string, string, string) (bool, error) {
	return false, errors.New("could not check the agent")
}

func TestWorkspaceFailuresAndRefusals(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	read := Lookup{Number: 1, Kind: readTicket, About: "APP-1"}
	write := Lookup{Number: 2, Kind: comment, Text: "Hello"}
	rights := w.runs.rights
	w.runs.rights = brokenLookupRights{rights}
	for _, ask := range []Lookup{read, write} {
		if _, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, ask); err == nil {
			t.Fatal("expected the rights check to fail")
		}
	}
	w.runs.rights = rights
	w.expectAnswer(run, 3, readThread, w.message(w.secret, "Hidden"), "not-available")
	w.expectAnswer(run, 4, readThread, newID(), "not-available")
	list, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.bo, run.ID)
	if err != nil || len(list) != 4 {
		t.Fatal(list, err)
	}
	for i, one := range list {
		if one.Done || one.Failed != (i < 2) || one.Found != 0 || one.TicketID != "" || one.ChannelName != "" || one.ThreadID != "" {
			t.Errorf("request %d: %+v", i, one)
		}
	}
	for _, ask := range []Lookup{read, write} {
		if a, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, ask); err != nil || a.State != Done {
			t.Fatal(a, err)
		}
	}
	list, err = w.runs.WorkspaceUse(t.Context(), w.acme, w.bo, run.ID)
	if err != nil || len(list) != 4 || list[0].Failed || list[1].Failed || !list[0].Done || !list[1].Done {
		t.Fatal(list, err)
	}
}

func TestWorkspaceLimitsShownOnce(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	sec := w.projectIn("SEC", w.secret)
	run := w.works(sec, w.ticketIn(sec, "One"))
	next := 1
	for _, group := range []struct {
		kind    string
		maximum int
	}{
		{readTicket, mostLookups}, {comment, commentsPerRun},
		{createTicket, ticketsPerRun}, {suggestChange, suggestionsPerRun},
	} {
		w.exec(`INSERT INTO run_requests (workspace_id, run_id, number, kind, about)
			SELECT $1, $2, n, $3, '' FROM generate_series($4::int, $5::int) AS n`,
			w.acme, run.ID, group.kind, next, next+group.maximum-1)
		next += group.maximum
	}
	for n := range 2 {
		i := next + 4*n
		w.expectAnswer(run, i, searchMessages, "hidden", "limit")
		w.expectWrite("comment", w.writes(run, i+1, comment, "", "Hello"), "limit")
		w.expectWrite("ticket", w.writes(run, i+2, createTicket, "Two", ""), "limit")
		w.expectWrite("suggestion", w.suggests(run, i+3, "SEC-2", tickets.Suggested{Title: "Two"}), "limit")
	}
	list, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.bo, run.ID)
	if err != nil || len(list) != next-1 {
		t.Fatal(len(list), err)
	}
	limits := map[string]int{}
	for _, one := range list {
		if one.LimitReached {
			limits[one.Kind]++
		}
	}
	for _, kind := range []string{readTicket, comment, createTicket, suggestChange} {
		if limits[kind] != 1 {
			t.Errorf("limits: %v", limits)
		}
	}
	w.exec("DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2", w.secret, w.bo)
	if _, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.bo, run.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("after leaving: %v", err)
	}
}

func TestMixedRequestsShareTheReadLimit(t *testing.T) {
	list := []Used{{Kind: comment, Found: 1, Done: true}, {Kind: readThread, Found: -1}}
	for i := 1; i < mostLookups; i++ {
		list = append(list, Used{Kind: searchTickets})
	}
	markOutcomes(list)
	for i, one := range list {
		if one.LimitReached != (i == len(list)-1) || one.Failed != (i == 1) || one.Found < 0 {
			t.Errorf("request %d: %+v", i, one)
		}
	}
}
