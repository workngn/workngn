package runs

import (
	"slices"
	"testing"

	"workbench/internal/tickets"
)

func TestOpenedAgainAfterAcceptance(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)
	first := w.readable()
	w.comment(w.ana, first, "Check the receipt")
	if no := w.accept(w.ana, first, "abc"); no != "" {
		t.Fatal(no)
	}
	old := func(run Run, want bool) {
		t.Helper()
		ids, err := w.runs.Old(ctx, w.laptop, []string{run.ID})
		if err != nil || slices.Contains(ids, run.ID) != want {
			t.Fatalf("old copies: %v, want old %v, error %v", ids, want, err)
		}
	}
	w.exec("UPDATE tickets SET finished_at = now() - interval '31 days' WHERE id = $1", first.TicketID)
	old(first, true)
	if _, err := w.back(w.ana, first); w.refusal(err) != "Ana has already accepted this." {
		t.Fatalf("sending back an accepted result: %v", err)
	}
	offer, err := w.runs.Preview(ctx, w.acme, w.ana, first.TicketID, "", "", nil)
	if err != nil || offer.Continues != "" || offer.Comments != "" || offer.Leaves != nil {
		t.Fatalf("expected a fresh start: %+v, %v", offer.Yes, err)
	}
	if err := w.send(w.ana, first, &offer.Yes); err != nil {
		t.Fatal(err)
	}
	old(first, false)
	// A repeated acceptance of run 1 must not finish run 2.
	if no := w.accept(w.ana, first, "abc"); no != "" || w.status(first) != "todo" || w.waits(w.ana) != "APP-1 run 2" {
		t.Fatalf("after repeated acceptance: %q, %s, %s", no, w.status(first), w.waits(w.ana))
	}
	second, err := w.runs.Take(ctx, w.laptop, w.goesOn())
	if err != nil || second == nil || second.Number != 2 || second.ContinuesID != "" {
		t.Fatalf("second start: %+v, %v", second, err)
	}
	w.end(*second, Result{State: Finished, Branch: "agent/APP-1-2", Commit: "def", Work: &Work{Folder: "APP-1-2", Saved: true, Files: 1}})
	list, err := w.runs.OfTicket(ctx, w.acme, w.ana, first.TicketID)
	if err != nil || len(list) != 2 || list[0].Accepted != nil || list[1].Accepted == nil || list[1].Accepted.Commit != "abc" || w.waits(w.ana) != "APP-1 run 2" {
		t.Fatalf("only the first result was accepted: %+v, %v", list, err)
	}
	if no := w.accept(w.ana, *second, "def"); no != "" || w.status(first) != "done" || w.waits(w.ana) != "" {
		t.Fatalf("second acceptance: %q, %s", no, w.status(first))
	}
	old(first, false)
	old(*second, false)
	w.exec("UPDATE tickets SET finished_at = now() - interval '8 days' WHERE id = $1", first.TicketID)
	old(*second, true)
}

func TestOpenedAgainForComments(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	first := w.readable()
	w.comment(w.ana, first, "Check the receipt")
	move := func(status tickets.Status) {
		t.Helper()
		if _, err := w.withRuns().Change(ctx, w.acme, first.TicketID, w.ana, tickets.Changes{Status: &status}); err != nil {
			t.Fatal(err)
		}
	}
	// A manual move to Done leaves a result that can still be sent back from review.
	move(tickets.Done)
	w.exec("UPDATE tickets SET finished_at = now() - interval '31 days' WHERE id = $1", first.TicketID)
	move(tickets.InReview)
	next := w.sentBack(w.ana, first)
	taken, err := w.runs.Take(ctx, w.laptop, w.goesOn())
	if err != nil || taken == nil || taken.ID != next.ID || taken.ContinuesID != first.ID || taken.Branch != first.Branch {
		t.Fatalf("follow-up: %+v, %v", taken, err)
	}
	on, err := w.runs.Next(ctx, *taken)
	if err != nil || !on.GoesOn || on.Folder != first.Work.Folder {
		t.Fatalf("earlier copy: %+v, %v", on, err)
	}
	text, err := w.runs.ForAgent(ctx, *taken)
	if err != nil || !slices.ContainsFunc(text.Parts, func(p Part) bool {
		return p.Kind == "comment" && p.Text == "Check the receipt"
	}) {
		t.Fatalf("missing comment: %v", err)
	}
	w.end(*taken, Result{State: Failed, Reason: "branch-gone"})
	w.expect(*taken, Failed, "branch-gone")
	if w.status(first) != "in_progress" {
		t.Fatal("the missing branch needs a person")
	}
}

func TestOpenedAgainWhileAnotherRunWorks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	repair := w.ticket(w.app)
	move := func(status tickets.Status) {
		t.Helper()
		if _, err := w.withRuns().Change(ctx, w.acme, repair, w.ana, tickets.Changes{Status: &status}); err != nil {
			t.Fatal(err)
		}
	}
	first, second := w.waiting(), w.waiting()
	for _, run := range []Run{first, second} {
		if _, err := w.withRuns().AddLink(ctx, w.acme, repair, w.ana, tickets.Blocks, run.TicketID); err != nil {
			t.Fatal(err)
		}
	}
	move(tickets.Done)
	w.exec("UPDATE tickets SET finished_at = now() - interval '31 days' WHERE id = $1", repair)
	started, err := w.runs.Take(ctx, w.laptop, w.taking())
	if err != nil || started == nil || started.ID != first.ID {
		t.Fatalf("first start: %+v, %v", started, err)
	}
	move(tickets.Todo)
	w.check()
	w.expect(first, Working, "")
	w.end(first, good)
	if got, err := w.runs.Take(ctx, w.laptop, w.taking()); err != nil || got != nil {
		t.Fatalf("the second run should still wait: %+v, %v", got, err)
	}
	move(tickets.Done)
	if got, err := w.runs.Take(ctx, w.laptop, w.taking()); err != nil || got == nil || got.ID != second.ID {
		t.Fatalf("second start: %+v, %v", got, err)
	}
}
