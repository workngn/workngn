package runs

import (
	"testing"

	"workbench/internal/tickets"
)

func TestTakeOverAndOfferTheTicketAgain(t *testing.T) {
	for _, state := range []State{Finished, Stopped, Failed} {
		t.Run(string(state), func(t *testing.T) {
			w := newWorld(t)
			w.approve(w.laptop)
			w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)
			run := w.working()
			w.exec("UPDATE tickets SET agent_id = $2, status = 'in_progress' WHERE id = $1", run.TicketID, w.claude)
			w.end(run, Result{State: state, Branch: "agent/APP-1-1", Commit: "abc", Work: &Work{Folder: "APP-1-1", Saved: true, Files: 1}})
			open := func() string {
				return w.text("SELECT count(*)::text FROM inbox_items WHERE user_id = $1 AND kind = 'run_ended' AND done_at IS NULL", w.ana)
			}
			if w.waits(w.ana) == "" || open() != "1" {
				t.Fatal("Ana should see the run in My work and her inbox")
			}
			change := func(changes tickets.Changes) tickets.Ticket {
				t.Helper()
				got, err := w.withRuns().Change(t.Context(), w.acme, run.TicketID, w.bo, changes)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			got := change(tickets.Changes{AssigneeID: &w.bo})
			if got.Status != tickets.InProgress || got.AssigneeID != w.bo || w.waits(w.ana) != "" || open() != "0" {
				t.Fatalf("Bo took over: %+v, waiting %q, inbox %s", got, w.waits(w.ana), open())
			}
			done, backlog := tickets.Done, tickets.Backlog
			change(tickets.Changes{Status: &done})
			change(tickets.Changes{Status: &backlog})
			w.exec("UPDATE computers SET name = 'Desk' WHERE id = $1", w.laptop.ID)
			other := w.agent("Rex", w.computer(w.bo))
			for _, id := range []string{other, w.claude} {
				change(tickets.Changes{AgentID: &id})
				offer, err := w.runs.Preview(t.Context(), w.acme, w.bo, run.TicketID, id, "", nil)
				if err != nil || offer.Leaves == nil || offer.Leaves.Branch != "agent/APP-1-1" {
					t.Fatalf("fresh start: %+v, %v", offer.Leaves, err)
				}
				if id == other {
					_, err := w.back(w.bo, run)
					if w.refusal(err) == "" {
						t.Fatal("another agent could use the original branch")
					}
				}
			}
			if state == Finished {
				review := tickets.InReview
				change(tickets.Changes{Status: &review})
				if _, err := w.runs.AddComment(t.Context(), w.acme, w.bo, run.ID, NewComment{ID: newID(), Text: "Check my changes"}); err != nil {
					t.Fatal(err)
				}
			}
			if next := w.sentBack(w.bo, run); next.ContinuesID != run.ID {
				t.Fatalf("went on from %q, want %q", next.ContinuesID, run.ID)
			}
		})
	}
}
