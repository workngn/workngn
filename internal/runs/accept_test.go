package runs

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/tickets"
)

// withRuns are the tickets as the server has them. Those of the world know nothing of runs.
func (w *world) withRuns() *tickets.Service { return tickets.New(w.pool, w.log, w.runs) }

// inReview is a finished run whose ticket waits for a decision.
func (w *world) inReview() Run {
	w.t.Helper()
	run := w.finished()
	w.exec(`UPDATE tickets SET status = 'in_review', agent_id = $2, place = 'mm' || translate(lpad(number::text, 6, '0'), '0123456789', 'abcdefghij') WHERE id = $1`, run.TicketID, run.AgentID)
	return run
}

func (w *world) accept(personID string, run Run, commit string) (refused string) {
	w.t.Helper()
	err := w.withRuns().AcceptRun(w.t.Context(), w.acme, personID, run.ID, commit)
	var no tickets.NotAcceptable
	if err != nil && !errors.As(err, &no) {
		w.t.Fatal(err)
	}
	return string(no)
}

func (w *world) status(run Run) string {
	return w.text("SELECT status FROM tickets WHERE id = $1", run.TicketID)
}

func (w *world) toMerge() string {
	return w.text("SELECT coalesce(string_agg(u.name || ' reads ' || i.text, ', '), '') FROM inbox_items AS i JOIN users AS u ON u.id = i.user_id WHERE i.kind = 'run_accepted'")
}

func TestAcceptingAResult(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.inReview()
	if no := w.accept(w.ana, run, "abd"); !strings.Contains(no, "isn't the result") {
		t.Errorf("another commit: %q", no)
	}
	for range 2 { // the first answer got lost
		if no := w.accept(w.ana, run, "abc"); no != "" {
			t.Error(no)
		}
	}
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, run.TicketID)
	if err != nil || len(list) != 1 {
		t.Fatal(err)
	}
	yes := list[0].Accepted
	if yes == nil || yes.PersonID != w.ana || yes.PersonName != "Ana" || yes.Commit != "abc" || yes.At.IsZero() || list[0].OwnerID != w.bo || list[0].OwnerName != "Bo" || w.status(run) != "done" {
		t.Errorf("%+v, %+v, %s", yes, list[0], w.status(run))
	}
	if told := w.toMerge(); told != "Bo reads Ana accepted APP-1. It's ready to merge" {
		t.Errorf("%q", told)
	}
	if no := w.accept(w.bo, run, "abc"); no != "Ana has already accepted this." {
		t.Errorf("%q", no)
	}
}

// Ana started the runs, so she finds their ends in her inbox. What she decides herself is done there at once.
func TestADecisionClearsMyOwnInbox(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	open := func(what, want string) {
		t.Helper()
		if got := w.text("SELECT coalesce(string_agg(kind || ' ' || split_part(about, '/', 3), ', ' ORDER BY id), '') FROM inbox_items WHERE user_id = $1 AND done_at IS NULL", w.ana); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	run := w.inReview()
	open("it finished", "run_ended 1")
	if no := w.accept(w.ana, run, "nope"); no == "" {
		t.Error("accepted something else")
	}
	open("it wasn't accepted", "run_ended 1")
	if no := w.accept(w.ana, run, "abc"); no != "" {
		t.Error(no)
	}
	open("she accepted it", "")

	w.exec("UPDATE inbox_items SET done_at = NULL WHERE user_id = $1", w.ana)
	move := func(personID string, to tickets.Status) {
		t.Helper()
		if _, err := w.withRuns().Change(t.Context(), w.acme, run.TicketID, personID, tickets.Changes{Status: &to}); err != nil {
			t.Fatal(err)
		}
	}
	move(w.bo, tickets.InReview)
	open("Bo moved the ticket", "run_ended 1")
	move(w.ana, tickets.Backlog)
	open("she moved it herself", "")
}

func TestWhatCantBeAccepted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.inReview()
	refused := func(what, words string) {
		t.Helper()
		if no := w.accept(w.ana, run, "abc"); !strings.Contains(no, words) {
			t.Errorf("%s: %q", what, no)
		}
	}
	back := tickets.InProgress
	if _, err := w.withRuns().Change(t.Context(), w.acme, run.TicketID, w.bo, tickets.Changes{Status: &back}); err != nil {
		t.Fatal(err)
	}
	refused("someone moved the ticket", "APP-1 isn't in review any more, because Bo moved it.")
	if accepted := w.text("SELECT count(*)::text FROM runs WHERE accepted_by IS NOT NULL"); accepted != "0" {
		t.Error("it's accepted although the ticket stays")
	}
	w.exec("UPDATE tickets SET status = 'in_review' WHERE id = $1", run.TicketID)
	w.exec(`UPDATE runs SET work = jsonb_set(work, '{Saved}', 'false') WHERE id = $1`, run.ID)
	refused("work that isn't saved", "isn't saved")
	w.exec(`UPDATE runs SET work = jsonb_set(work, '{Saved}', 'true'), state = 'failed', told = 'failed' WHERE id = $1`, run.ID)
	refused("a run that failed", "has finished")
	w.exec("UPDATE runs SET state = 'finished', told = 'finished' WHERE id = $1", run.ID)

	w.forbid(w.ana+" use", true)
	if err := w.withRuns().AcceptRun(t.Context(), w.acme, w.ana, run.ID, "abc"); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("she may not use the agent: %v", err)
	}
	w.forbid(w.ana+" see", true)
	if err := w.withRuns().AcceptRun(t.Context(), w.acme, w.ana, run.ID, "abc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("she can't see the ticket: %v", err)
	}
	w.forbid(w.ana+" use", false)
	w.forbid(w.ana+" see", false)

	if _, err := w.start(run.TicketID, w.claude, w.ana); err != nil {
		t.Fatal(err)
	}
	refused("a newer run", "newer run")
}

// Ana sent the result back, but then the agent didn't finish. The first result is still there.
func TestAcceptingAnEarlierResult(t *testing.T) {
	t.Parallel()
	for _, state := range []State{Failed, Stopped, Interrupted, Finished} {
		w := newWorld(t)
		w.approve(w.laptop)
		run := w.inReview()
		newer, err := w.start(run.TicketID, w.claude, w.ana)
		if err != nil {
			t.Fatal(err)
		}
		if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken == nil || taken.ID != newer.ID {
			t.Fatal(taken, err)
		}
		w.exec("UPDATE runs SET continues_id = $2 WHERE id = $1", newer.ID, run.ID)
		if no := w.accept(w.ana, run, "abc"); !strings.Contains(no, "already sent this back") {
			t.Errorf("while the agent works: %q", no)
		}
		w.exec("UPDATE runs SET state = $2, told = $2, ended_at = now() WHERE id = $1", newer.ID, string(state))
		if err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
			return w.runs.MayContinue(t.Context(), tx, w.acme, run.TicketID, run.AgentID, run.ID)
		}); err == nil {
			t.Errorf("%s: it can go on from the earlier run, but its branch has newer work", state)
		}
		w.exec("UPDATE tickets SET status = 'in_review' WHERE id = $1", run.TicketID)
		no := w.accept(w.ana, run, "abc")
		if (no == "") != (state != Finished) || (w.status(run) == "done") != (no == "") {
			t.Errorf("%s: %q, the ticket is in %s", state, no, w.status(run))
		}
	}
}

// Without changed files there is no commit and nothing to merge.
func TestAcceptingARunWithoutChanges(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.working()
	w.end(run, Result{State: Finished, Branch: "agent/APP-1-1", Work: &Work{Folder: "APP-1-1", Saved: true}})
	w.exec("UPDATE tickets SET status = 'in_review' WHERE id = $1", run.TicketID)
	if no := w.accept(w.ana, run, ""); no != "" || w.status(run) != "done" || w.toMerge() != "" {
		t.Errorf("%q, %s, %q", no, w.status(run), w.toMerge())
	}
}

// Ana accepts while Bo sends the ticket back to Todo by hand. One of them wins, and the other hears of it.
func TestAcceptingWhileSomeoneMovesTheTicket(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	for range 8 {
		run := w.inReview()
		var both sync.WaitGroup
		var anas, bos string
		both.Go(func() { anas = w.accept(w.ana, run, "abc") })
		both.Go(func() { bos = w.accept(w.bo, run, "abc") })
		both.Go(func() {
			back := tickets.Backlog
			if _, err := w.withRuns().Change(t.Context(), w.acme, run.TicketID, w.bo, tickets.Changes{Status: &back}); err != nil {
				t.Error(err)
			}
		})
		both.Wait()
		accepted := w.now(run).State == Finished && w.text("SELECT count(accepted_by)::text FROM runs WHERE id = $1", run.ID) == "1"
		if anas == "" && bos == "" || accepted != (anas == "" || bos == "") {
			t.Errorf("Ana %q, Bo %q, accepted %t", anas, bos, accepted)
		}
	}
}

func TestAcceptingFinishesTheTicketForItsCreator(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.inReview()
	if no := w.accept(w.bo, run, "abc"); no != "" {
		t.Fatal(no)
	}
	if got := w.text("SELECT coalesce(string_agg(text, ', '), '') FROM inbox_items WHERE user_id = $1 AND kind = 'ticket_finished'", w.ana); got != "Bo finished APP-1" {
		t.Errorf("Ana got %q", got)
	}
}
