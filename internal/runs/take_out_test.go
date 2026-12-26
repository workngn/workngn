package runs

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/members"
)

func TestInstructionsAreTakenOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	const secret = "The password is hunter2"
	w.exec("UPDATE agents SET instructions = $2 WHERE id = $1", w.claude, secret)
	other := w.agent("Other", w.laptop)
	w.exec("UPDATE agents SET instructions = 'Of the other one' WHERE id = $1", other)
	out := func(personID string) error {
		return w.runs.TakeInstructionsOut(t.Context(), w.acme, personID, w.claude)
	}
	inside := func() string {
		return w.text("SELECT count(*)::text FROM run_parts WHERE text = $1 OR original = md5($1)", secret)
	}

	// While a run isn't over, nothing is taken out, also not from the earlier ones.
	first := w.waiting()
	if _, err := w.stop(t.Context(), w.ana, first.ID); err != nil {
		t.Fatal(err)
	}
	earlier := []Run{first}
	for _, open := range []func() Run{w.waiting, w.paused, w.working} {
		run := open()
		if err := out(w.bo); !errors.Is(err, ErrAgentHasRun) {
			t.Errorf("while a run is %s: %v", w.now(run).State, err)
		}
		if _, err := w.stop(t.Context(), w.ana, run.ID); err != nil {
			t.Fatal(err)
		}
		earlier = append(earlier, run)
	}
	working := earlier[3]
	if err := out(w.bo); !errors.Is(err, ErrAgentHasRun) { // its computer hasn't stopped it yet
		t.Errorf("while a run stops: %v", err)
	}
	if inside() != "4" {
		t.Error("a refused try took something out")
	}
	w.exec("UPDATE runs SET state = 'stopped', reason = 'person', ended_at = now() WHERE id = $1", working.ID)
	last, err := w.start(w.ticket(w.app), other, w.bo) // another agent's run is no reason to wait
	if err != nil {
		t.Fatal(err)
	}

	// Ana owns the workspace and started the runs, but it's Bo's agent.
	if err := out(w.ana); !errors.Is(err, ErrNotYours) {
		t.Errorf("someone else: %v", err)
	}
	if err := w.runs.TakeInstructionsOut(t.Context(), w.acme, w.bo, newID()); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such agent: %v", err)
	}
	elsewhere, err := w.workspaces.Create(t.Context(), w.bo, "Elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.runs.TakeInstructionsOut(t.Context(), elsewhere.ID, w.bo, w.claude); !errors.Is(err, ErrNotFound) {
		t.Errorf("through another workspace: %v", err)
	}
	w.exec("UPDATE members SET removed_at = now() WHERE workspace_id = $1 AND user_id = $2", w.acme, w.bo)
	if err := out(w.bo); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("after leaving: %v", err)
	}
	w.exec("UPDATE members SET removed_at = NULL WHERE workspace_id = $1 AND user_id = $2", w.acme, w.bo)
	if inside() != "4" {
		t.Error("a refused try took something out")
	}

	w.exec("UPDATE agents SET archived_at = now() WHERE id = $1", w.claude) // also then
	if err := out(w.bo); err != nil {
		t.Fatal(err)
	}
	if inside() != "0" {
		t.Error("the text or its sum is still in the database")
	}
	w.exec("UPDATE users SET name = 'Bob' WHERE id = $1", w.bo)
	news := "SELECT count(*)::text FROM events WHERE kind = 'agents_changed'"
	before := w.text(news)
	if err := out(w.bo); err != nil || w.text(news) != before { // nothing is left, so nobody hears about it
		t.Errorf("again: %v", err)
	}
	for _, run := range earlier {
		sent, err := w.runs.Sent(t.Context(), w.acme, w.ana, run.ID)
		if err != nil || len(sent.Parts) < 2 {
			t.Fatalf("%+v, %v", sent, err)
		}
		if part := sent.Parts[0]; part.Kind != "instructions" || part.Text != "" || part.Gone != "taken_out" || part.GoneBy != "Bo" || part.GoneAt == nil {
			t.Errorf("%+v", part)
		}
		if part := sent.Parts[1]; part.Text != "Do it" || part.Gone != "" || part.GoneAt != nil {
			t.Errorf("something else changed: %+v", part)
		}
	}
	if sent, err := w.runs.Sent(t.Context(), w.acme, w.ana, last.ID); err != nil || sent.Parts[0].Text != "Of the other one" {
		t.Errorf("the other agent: %+v, %v", sent, err)
	}
	if now := w.text("SELECT instructions FROM agents WHERE id = $1", w.claude); now != secret {
		t.Errorf("the agent itself: %q", now)
	}
}

// Either the run begins first and the text stays, or the text goes first and the run gets a new copy.
func TestARunBeginsWhileInstructionsAreTakenOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	w.exec("UPDATE agents SET instructions = 'Private' WHERE id = $1", w.claude)
	for range 10 {
		earlier := w.waiting()
		if _, err := w.stop(t.Context(), w.ana, earlier.ID); err != nil {
			t.Fatal(err)
		}
		ticket := w.ticket(w.app)
		var both sync.WaitGroup
		var run Run
		var started, taken error
		both.Go(func() { run, started = w.start(ticket, w.claude, w.ana) })
		both.Go(func() { taken = w.runs.TakeInstructionsOut(t.Context(), w.acme, w.bo, w.claude) })
		both.Wait()
		if started != nil || taken != nil && !errors.Is(taken, ErrAgentHasRun) {
			t.Fatalf("%v, %v", started, taken)
		}
		if text := w.text("SELECT text FROM run_parts WHERE run_id = $1 AND kind = 'instructions'", run.ID); text != "Private" {
			t.Fatalf("the new run lost its instructions: %q", text)
		}
		if text := w.text("SELECT text FROM run_parts WHERE run_id = $1 AND kind = 'instructions'", earlier.ID); (text == "") != (taken == nil) {
			t.Fatalf("%q, %v", text, taken)
		}
		if _, err := w.stop(t.Context(), w.ana, run.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// A run that is just being started isn't visible yet, but it counts.
func TestTakingOutWaitsForAStart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	w.exec("UPDATE agents SET instructions = 'Private' WHERE id = $1", w.claude)
	ticket := w.ticket(w.app)
	taken := make(chan error, 1)
	err := w.change(w.ana, func(tx pgx.Tx) error {
		if _, err := w.runs.Start(t.Context(), tx, Order{w.acme, ticket, w.app, w.claude, w.ana, w.yesIn(tx, ticket, w.claude, w.ana)}); err != nil {
			return err
		}
		go func() { taken <- w.runs.TakeInstructionsOut(t.Context(), w.acme, w.bo, w.claude) }()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			select {
			case err := <-taken:
				return errors.Join(errors.New("instruction removal didn't wait for the start"), err)
			default:
			}
			if w.text("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") != "0" {
				return nil
			}
			if time.Now().After(end) {
				return errors.New("waiting for instruction removal to block on the start")
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-taken; !errors.Is(err, ErrAgentHasRun) {
		t.Errorf("after the start: %v", err)
	}
}
