package runs

import (
	"errors"
	"sync"
	"testing"

	"workbench/internal/tickets"
)

// given is a run of Claude that waits, on a ticket that has Claude as its assignee.
func (w *world) given() Run {
	w.t.Helper()
	run := w.waiting()
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", run.TicketID, w.claude)
	return run
}

func (w *world) begins(run Run) {
	w.t.Helper()
	taken, err := w.runs.Take(w.t.Context(), w.laptop, w.goesOn())
	if err != nil || taken == nil || taken.ID != run.ID {
		w.t.Fatalf("took %+v, %v", taken, err)
	}
}

func (w *world) moves(personID string, run Run, changes tickets.Changes) error {
	_, err := w.withRuns().Change(w.t.Context(), w.acme, run.TicketID, personID, changes)
	return err
}

// Bo looks while the run waits, and it begins before his change arrives. So the page asked nothing.
func TestNoChangeStopsAnAgentWithoutAYes(t *testing.T) {
	t.Parallel()
	done, backlog, review, cancelled, progress := tickets.Done, tickets.Backlog, tickets.InReview, tickets.Cancelled, tickets.InProgress
	nobody, title := "", "Another title"
	for _, state := range []State{Working, Paused} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			run := w.given()
			w.begins(run)
			if state == Paused {
				if _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 2), which); err != nil {
					t.Fatal(err)
				}
			}
			ticket := func() string { return w.text("SELECT t::text FROM tickets AS t WHERE id = $1", run.TicketID) }
			before := ticket()
			for name, changes := range map[string]tickets.Changes{
				"done":              {Status: &done},
				"backlog":           {Status: &backlog},
				"in review":         {Status: &review},
				"cancelled":         {Status: &cancelled},
				"nobody":            {AgentID: &nobody},
				"a person":          {AssigneeID: &w.bo},
				"with a title":      {Status: &done, Title: &title},
				"a yes to another":  {Status: &done, Stop: newID()},
				"a yes to nonsense": {Status: &done, Stop: "yes"},
			} {
				if err := w.moves(w.bo, run, changes); !errors.Is(err, ErrStopNeedsYes) {
					t.Errorf("%s: %v", name, err)
				}
			}
			if now := w.expect(run, state, ""); now.Stopping || ticket() != before {
				t.Errorf("something changed: %+v, %s", now, ticket())
			}
			if err := w.moves(w.bo, run, tickets.Changes{Status: &progress, Title: &title}); err != nil {
				t.Errorf("a change that stops nothing: %v", err)
			}
			if err := w.moves(w.bo, run, tickets.Changes{Status: &done, Stop: run.ID}); err != nil {
				t.Fatal(err)
			}
			if now := w.now(run); !now.Stopping && now.State != Stopped || w.status(run) != "done" {
				t.Errorf("after the yes: %+v, %s", now, w.status(run))
			}
			if err := w.moves(w.ana, run, tickets.Changes{Status: &backlog}); err != nil {
				t.Errorf("it stops already: %v", err)
			}
		})
	}
}

func TestAWaitingRunNeedsNoYesToStop(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run, done := w.given(), tickets.Done
	if err := w.moves(w.bo, run, tickets.Changes{Status: &done}); err != nil {
		t.Fatal(err)
	}
	w.expect(run, Stopped, ByPerson)
}

// The computer takes the run at the moment when Bo moves the ticket, and Ana agrees to stop it.
func TestAnAgentBeginsWhileSomeoneMovesItsTicket(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	done, backlog := tickets.Done, tickets.Backlog
	began := 0
	for round := range 25 {
		run := w.given()
		var all sync.WaitGroup
		var taken *Run
		var takes, bos error
		take := func() { taken, takes = w.runs.Take(t.Context(), w.laptop, w.taking()) }
		move := func() { bos = w.moves(w.bo, run, tickets.Changes{Status: &done}) }
		// Exercise each order explicitly and keep racing the remaining requests.
		switch round % 5 {
		case 0:
			take()
			move()
		case 1:
			move()
			take()
		default:
			all.Go(take)
			all.Go(move)
			all.Wait()
		}
		if round%5 == 0 && taken == nil || round%5 == 1 && taken != nil {
			t.Fatalf("round %d: unexpected start: %v, %v, %v", round, taken, takes, bos)
		}
		if takes != nil || bos != nil && !errors.Is(bos, ErrStopNeedsYes) {
			t.Fatal(takes, bos)
		}
		now := w.now(run)
		if taken == nil {
			if bos != nil || now.State != Stopped {
				t.Fatalf("it never began: %v, %+v", bos, now)
			}
			continue
		}
		began++
		if bos == nil || now.State != Working || now.Stopping || w.status(run) == "done" {
			t.Fatalf("it had begun, and nobody was asked: %v, %+v, %s", bos, now, w.status(run))
		}
		// Now both were asked. Ana says yes, and Bo's page sends the change without one.
		var anas error
		all.Go(func() { anas = w.moves(w.ana, run, tickets.Changes{Status: &backlog, Stop: run.ID}) })
		all.Go(func() { bos = w.moves(w.bo, run, tickets.Changes{Status: &done}) })
		all.Wait()
		if anas != nil || bos != nil && !errors.Is(bos, ErrStopNeedsYes) {
			t.Fatal(anas, bos)
		}
		if by := w.text("SELECT stop_asked_by::text FROM runs WHERE id = $1", run.ID); by != w.ana {
			t.Fatalf("stopped by %s, but only Ana agreed", by)
		}
		w.end(run, Result{State: Stopped, Reason: ByPerson})
	}
	t.Logf("it began first %d times", began)
}
