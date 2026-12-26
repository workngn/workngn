package runs

import (
	"errors"
	"sync"
	"testing"

	"workbench/internal/tickets"
)

// Ana and Bo have the question open while a whole run takes place. Neither yes counts then. After they looked
// again, both say yes at the same moment, and only one run starts.
func TestALateYesStartsNoSecondRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	service := w.withRuns()
	ticketID := w.ticket(w.app)
	backlog, todo := tickets.Backlog, tickets.Todo
	change := func(personID string, changes tickets.Changes) error {
		_, err := service.Change(t.Context(), w.acme, ticketID, personID, changes)
		return err
	}
	look := func(personID string) tickets.Changes {
		t.Helper()
		offered, err := w.runs.Preview(t.Context(), w.acme, personID, ticketID, w.claude, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return tickets.Changes{Status: &todo, AgentID: &w.claude, Yes: &offered.Yes, Seen: offered.Seen}
	}
	runs := func() (n int) {
		t.Helper()
		if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM runs WHERE ticket_id = $1", ticketID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := change(w.ana, tickets.Changes{Status: &backlog, AgentID: &w.claude}); err != nil {
		t.Fatal(err)
	}
	for round := range 5 {
		anas, bos := look(w.ana), look(w.bo)
		if anas.Seen.Run != 2*round {
			t.Fatalf("they saw run %d", anas.Seen.Run)
		}
		over := func() {
			t.Helper()
			w.exec("UPDATE runs SET state = 'finished', told = 'finished', ended_at = now() WHERE ticket_id = $1", ticketID)
			if err := change(w.ana, tickets.Changes{Status: &backlog}); err != nil {
				t.Fatal(err)
			}
		}
		if err := change(w.ana, look(w.ana)); err != nil {
			t.Fatal(err)
		}
		over()
		for _, late := range []error{change(w.ana, anas), change(w.bo, bos)} {
			if !errors.Is(late, tickets.ErrNoStart) {
				t.Fatalf("a late yes: %v", late)
			}
		}
		if n := runs(); n != 2*round+1 {
			t.Fatalf("%d runs", n)
		}

		anas, bos = look(w.ana), look(w.bo)
		var both sync.WaitGroup
		var one, two error
		both.Go(func() { one = change(w.ana, anas) })
		both.Go(func() { two = change(w.bo, bos) })
		both.Wait()
		// The second one gets what they wanted, or hears that it isn't so any more.
		if err := errors.Join(one, two); err != nil && !errors.Is(err, tickets.ErrNoStart) {
			t.Fatalf("two at once: %v, %v", one, two)
		}
		if n := runs(); n != 2*round+2 {
			t.Fatalf("two at once: %d runs", n)
		}
		over()
	}
}

func TestAssigningAnAgentAddsNoFollower(t *testing.T) {
	w := newWorld(t)
	id := w.ticket(w.app)
	backlog := tickets.Backlog
	ticket, err := w.withRuns().Change(t.Context(), w.acme, id, w.bo, tickets.Changes{Status: &backlog, AgentID: &w.claude})
	if err != nil {
		t.Fatal(err)
	}
	var followers int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM thread_followers WHERE workspace_id=$1 AND thread_id=$2 AND following", w.acme, ticket.ThreadID).Scan(&followers); err != nil || followers != 1 {
		t.Errorf("only the creator should follow, got %d, %v", followers, err)
	}
}
