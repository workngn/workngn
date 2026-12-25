package runs

import (
	"slices"
	"testing"

	"workbench/internal/tickets"
)

// A computer may remove a copy 7 days after the ticket was finished. A run that is open, also one that waits
// for an answer, keeps it. So does a ticket that someone has opened again.
func TestOldCopies(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	desk := w.computer(w.ana)
	old := func(run Run) bool {
		t.Helper()
		ids, err := w.runs.Old(t.Context(), w.laptop, []string{"no ID", newID(), run.ID})
		if err != nil {
			t.Fatal(err)
		}
		if others, err := w.runs.Old(t.Context(), desk, []string{run.ID}); err != nil || len(others) != 0 {
			t.Errorf("another computer hears %v, %v", others, err)
		}
		return slices.Equal(ids, []string{run.ID})
	}
	finished := func(run Run, status tickets.Status, days int) {
		t.Helper()
		w.exec("UPDATE tickets SET status = $2, finished_at = now() - make_interval(days => $3, mins => 1) WHERE id = $1", run.TicketID, status, days)
	}

	run := w.finished()
	if old(run) {
		t.Error("it's old while the ticket is open")
	}
	for _, status := range []tickets.Status{tickets.Done, tickets.Cancelled} {
		if finished(run, status, 6); old(run) {
			t.Errorf("%s: old after 6 days", status)
		}
		if finished(run, status, 7); !old(run) {
			t.Errorf("%s: not old after 7 days", status)
		}
	}
	w.exec("UPDATE tickets SET status = 'todo', finished_at = NULL WHERE id = $1", run.TicketID)
	if old(run) {
		t.Error("it's old although the ticket is open again")
	}
}

func TestACopyOfAnOpenRunIsNotOld(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.paused()
	w.exec("UPDATE tickets SET status = 'done', finished_at = now() - interval '30 days' WHERE id = $1", run.TicketID)
	if ids, err := w.runs.Old(t.Context(), w.laptop, []string{run.ID}); err != nil || len(ids) != 0 {
		t.Errorf("%v, %v", ids, err)
	}
}
