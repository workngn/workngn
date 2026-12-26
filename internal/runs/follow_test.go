package runs

import (
	"testing"

	"workbench/internal/tickets"
)

// The public page promises this: a finished run waits for a person, and never sets its ticket to Done.
func TestTheTicketFollowsItsRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	status := func(run Run) string {
		return w.text("SELECT status FROM tickets WHERE id = $1", run.TicketID)
	}
	expect := func(run Run, want tickets.Status) {
		t.Helper()
		if got := status(run); got != string(want) {
			t.Errorf("the ticket is in %s, want %s", got, want)
		}
	}
	end := func(run Run, result Result) {
		t.Helper()
		if _, err := w.runs.End(t.Context(), w.laptop, run.ID, result); err != nil {
			t.Fatal(err)
		}
	}
	run := func() Run {
		t.Helper()
		waits := w.waiting()
		w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", waits.TicketID, w.claude)
		expect(waits, tickets.Todo)
		taken, err := w.runs.Take(t.Context(), w.laptop, w.taking())
		if err != nil || taken == nil {
			t.Fatal(taken, err)
		}
		expect(*taken, tickets.InProgress)
		return *taken
	}

	finished := run()
	end(finished, good)
	expect(finished, tickets.InReview)
	lines, _, err := w.tickets.History(t.Context(), w.acme, finished.TicketID, w.ana, 0)
	if err != nil || len(lines) != 2 || lines[0].AgentName != "Claude" || lines[0].PersonID != "" || lines[0].To != string(tickets.InReview) {
		t.Errorf("%+v, %v", lines, err)
	}

	failed := run()
	end(failed, Result{State: Failed, Reason: "no-start"})
	expect(failed, tickets.InProgress)

	moved := run()
	w.exec("UPDATE tickets SET status = 'cancelled' WHERE id = $1", moved.TicketID)
	end(moved, good)
	expect(moved, tickets.Cancelled)

	// An archived project stays as it is, but the run ends.
	archived := run()
	w.exec("UPDATE channels SET name = 'x', archived_at = now()")
	end(archived, good)
	expect(archived, tickets.InProgress)
	w.exec("UPDATE channels SET archived_at = NULL")
	w.check()
	expect(archived, tickets.InProgress)

	// If the step got lost, for example because the server stopped, Check does it.
	late := run()
	w.exec("UPDATE runs SET told = 'waiting' WHERE id = $1", late.ID)
	w.exec("UPDATE tickets SET status = 'todo' WHERE id = $1", late.TicketID)
	w.check()
	expect(late, tickets.InProgress)
	end(late, good)
	if left := w.text("SELECT count(*)::text FROM runs WHERE told <> state"); left != "0" {
		t.Errorf("%s tickets didn't follow", left)
	}
}
