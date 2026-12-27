package runs

import (
	"errors"
	"testing"
	"time"

	"workbench/internal/channels"
	"workbench/internal/projects"
	"workbench/internal/tickets"
)

type outcome struct {
	state              State
	status             tickets.Status
	attention, refused bool
	unspecified        bool
}

// The public page promises this: a run that failed, was stopped or was interrupted never starts again by itself.
func TestRunTransitions(t *testing.T) {
	// Features 7 and 8. The state is the newest run's. A new waiting run
	// never replaces the earlier run's history. A refusal includes a Take
	// that returns no work or a heartbeat answered with Stop. A gap marks
	// an unspecified combination. Still check the assumed outcome.
	wait := outcome{state: Waiting, status: tickets.Todo}
	work := outcome{state: Working, status: tickets.InProgress}
	pause := outcome{state: Paused, status: tickets.InProgress}
	finish := outcome{state: Finished, status: tickets.InReview}
	fail := outcome{state: Failed, status: tickets.InProgress, attention: true}
	stop := outcome{state: Stopped, status: tickets.InProgress, attention: true}
	lost := outcome{state: Interrupted, status: tickets.InProgress, attention: true}
	no := func(o outcome) outcome { o.refused = true; return o }
	gap := func(o outcome) outcome { o.unspecified = true; return o }
	at := func(s State, status tickets.Status) outcome { return outcome{state: s, status: status} }
	back := at(Stopped, tickets.Backlog)
	todo := at(Stopped, tickets.Todo)
	review := at(Stopped, tickets.InReview)
	done := at(Stopped, tickets.Done)
	cancel := at(Stopped, tickets.Cancelled)
	unassigned := at(Stopped, tickets.InProgress)
	columns := []string{
		"take", "step", "question", "command", "finish", "fail", "away", "return",
		"answer", "stop", "accept", "send back", "retry",
		"backlog", "todo", "in_progress", "in_review", "done", "cancelled",
		"reassign", "block", "archive agent", "archive channel", "answer timeout", "time limit",
	}
	rows := map[State][]outcome{
		Waiting: {
			work, gap(no(wait)), gap(no(wait)), gap(no(wait)), gap(no(wait)), gap(no(wait)), wait, gap(no(wait)),
			no(wait), back, no(wait), no(wait), gap(wait),
			back, wait, gap(stop), review, done, cancel,
			todo, wait, gap(todo), todo, wait, gap(no(wait)),
		},
		Working: {
			no(work), work, pause, pause, finish, fail, lost, work,
			no(work), stop, no(work), no(work), gap(no(work)),
			gap(back), gap(no(work)), work, gap(review), done, cancel,
			unassigned, work, gap(stop), stop, work, stop,
		},
		Paused: {
			no(pause), gap(pause), gap(pause), gap(pause), gap(pause), gap(pause), pause, gap(no(pause)),
			pause, stop, no(pause), no(pause), gap(no(pause)),
			gap(back), gap(no(pause)), pause, gap(review), done, cancel,
			unassigned, gap(pause), gap(stop), stop, stop, pause,
		},
		Finished: {
			no(finish), gap(finish), gap(finish), gap(finish), gap(finish), gap(finish), finish, gap(no(finish)),
			no(finish), gap(finish), at(Finished, tickets.Done), wait, gap(wait),
			at(Finished, tickets.Backlog), wait, at(Finished, tickets.InProgress), finish, at(Finished, tickets.Done), at(Finished, tickets.Cancelled),
			at(Finished, tickets.InProgress), finish, finish, finish, finish, gap(finish),
		},
		Failed: {
			no(fail), gap(fail), gap(fail), gap(fail), gap(fail), gap(fail), fail, gap(no(fail)),
			no(fail), gap(fail), no(fail), wait, wait,
			at(Failed, tickets.Backlog), wait, fail, at(Failed, tickets.InReview), at(Failed, tickets.Done), at(Failed, tickets.Cancelled),
			at(Failed, tickets.InProgress), fail, fail, fail, fail, gap(fail),
		},
		Stopped: {
			no(stop), gap(stop), gap(stop), gap(stop), gap(stop), gap(stop), stop, gap(no(stop)),
			no(stop), gap(stop), no(stop), wait, wait,
			back, wait, stop, review, done, cancel,
			unassigned, stop, stop, stop, stop, gap(stop),
		},
		Interrupted: {
			no(lost), gap(lost), gap(lost), gap(lost), gap(lost), gap(lost), lost, gap(no(lost)),
			no(lost), gap(lost), no(lost), wait, wait,
			at(Interrupted, tickets.Backlog), wait, lost, at(Interrupted, tickets.InReview), at(Interrupted, tickets.Done), at(Interrupted, tickets.Cancelled),
			at(Interrupted, tickets.InProgress), lost, lost, lost, lost, gap(lost),
		},
	}
	states := []State{Waiting, Working, Paused, Finished, Failed, Stopped, Interrupted}
	t.Run("table", func(t *testing.T) {
		seen := map[string]bool{}
		for _, event := range columns {
			if seen[event] {
				t.Errorf("duplicate event %q", event)
			}
			seen[event] = true
		}
		for _, state := range states {
			if len(rows[state]) != len(columns) {
				t.Errorf("%s: got %d outcomes, want %d", state, len(rows[state]), len(columns))
			}
			for i, want := range rows[state] {
				if want.state == "" || want.status == "" {
					t.Errorf("%s column %d has no expectation", state, i+1)
				}
			}
		}
	})
	if t.Failed() {
		return
	}
	for _, state := range states {
		t.Run(string(state), func(t *testing.T) {
			w := newWorld(t)
			// Use a home channel that can be archived, unlike #general.
			home, err := channels.New(w.pool, w.log).Create(t.Context(), w.acme, w.ana, "shop")
			if err != nil {
				t.Fatal(err)
			}
			project, err := projects.New(w.pool, w.log).Create(t.Context(), w.acme, w.ana, newID(), "Shop", "SHOP", home.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.app = project.ID
			w.approve(w.laptop)
			for i, event := range columns {
				t.Run(event, func(t *testing.T) {
					w.t = t
					w.testTransition(state, event, home.ID, rows[state][i])
				})
			}
		})
	}
}

// Each row shares a database. Leave the queue empty between columns.
func (w *world) testTransition(state State, event, home string, want outcome) {
	t := w.t
	ctx := t.Context()
	if want.unspecified {
		t.Log("Not specified in features 7 or 8")
	}
	run := w.given()
	defer w.clearTransition(run, event, home)
	if state != Waiting {
		w.begins(run)
		result := stretch(1, 1)
		var err error
		switch state {
		case Working:
		case Paused:
			_, err = w.runs.Pause(ctx, w.laptop, run.ID, result, which)
		default:
			result.State = state
			_, err = w.runs.End(ctx, w.laptop, run.ID, result)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	run = w.now(run)
	if run.State != state {
		t.Fatalf("setup got %s, want %s", run.State, state)
	}
	deliver := w.transitionEvent(run, event, home)
	var first string
	for attempt := range 2 {
		err := deliver()
		var continued tickets.CantContinue
		// A repeated send can be refused because its follow-up already exists.
		again := attempt == 1 && event == "send back" && !want.refused && errors.As(err, &continued)
		if err != nil && !again && !transitionRefusal(event, err) {
			t.Errorf("delivery %d: %v", attempt+1, err)
		}
		if event != "away" && event != "answer timeout" {
			w.check()
		}
		// The computer saves the work and acknowledges the stop separately.
		if attempt == 0 && state == Working && want.state == Stopped && event != "time limit" {
			if !w.now(run).Stopping {
				t.Error("missing stop request")
			} else {
				saved := stretch(1, 1)
				saved.State = Stopped
				if _, err := w.runs.End(ctx, w.laptop, run.ID, saved); err != nil {
					t.Fatal(err)
				}
				w.check()
			}
		}
		ticket, readErr := w.tickets.Get(ctx, w.acme, run.TicketID, w.ana)
		if readErr != nil {
			t.Fatal(readErr)
		}
		latest, readErr := one(ctx, w.pool, "WHERE ticket_id = $1 ORDER BY number DESC LIMIT 1", run.TicketID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		got := outcome{latest.State, ticket.Status, ticket.NeedsAttention, err != nil && !again, want.unspecified}
		if got != want {
			t.Errorf("delivery %d: got %+v (%v), want %+v", attempt+1, got, err, want)
		}
		if want.state == Waiting && state != Waiting {
			from := ""
			if event == "send back" {
				from = run.ID
			}
			if latest.Number != 2 || w.now(run).State != state || latest.ContinuesID != from {
				t.Error("expected one new attempt and the earlier result unchanged")
			}
		} else if latest.ID != run.ID {
			t.Error("unexpected new run")
		}
		if event == "reassign" && ticket.AssigneeID != w.ana {
			t.Error("ticket was not reassigned")
		}
		if event == "block" && !ticket.Blocked {
			t.Error("ticket was not blocked")
		}
		if state == Working && event == "time limit" && latest.Reason != TimeLimit {
			t.Errorf("reason %q, want time limit", latest.Reason)
		}
		if state == Paused && event == "answer timeout" && latest.Reason != NobodyAnswered {
			t.Errorf("reason %q, want nobody answered", latest.Reason)
		}
		if state == Paused && event == "answer" && w.asked1(run).Answer == nil {
			t.Error("answer was not saved")
		}
		if state == Working && (event == "question" || event == "command") && w.asked1(run).Kind != event {
			t.Errorf("expected a %s", event)
		}
		if event == "step" && state != Waiting && w.text("SELECT count(*)::text FROM run_log WHERE run_id = $1", run.ID) != "1" {
			t.Error("expected one log line")
		}

		if w.text(`SELECT count(*)::text FROM runs r JOIN tickets t ON t.id = r.ticket_id
			WHERE t.status IN ('done', 'cancelled') AND r.state IN ('waiting', 'working', 'paused')`) != "0" {
			t.Error("open run on a closed ticket")
		}
		if w.text(`SELECT EXISTS (SELECT FROM runs WHERE state = 'working' GROUP BY agent_id HAVING count(*) > 1)::text`) != "false" {
			t.Error("an agent is working on two runs")
		}
		// A heartbeat refreshes heard_at even when nothing else changes.
		snapshot := w.text(`SELECT jsonb_build_array(t,
			(SELECT jsonb_agg(to_jsonb(r) - 'heard_at' ORDER BY number) FROM runs r WHERE ticket_id = t.id),
			(SELECT count(*) FROM run_questions), (SELECT count(*) FROM run_parts),
			(SELECT count(*) FROM run_stretches), (SELECT count(*) FROM run_log),
			(SELECT count(*) FROM ticket_changes), (SELECT count(*) FROM messages),
			(SELECT count(*) FROM events), (SELECT count(*) FROM inbox_items),
			(SELECT count(*) FROM ticket_links))::text FROM tickets t WHERE t.id = $1`, run.TicketID)
		if attempt == 0 {
			first = snapshot
		} else if snapshot != first {
			t.Error("replay changed the ticket, runs or their history")
		}
	}
}

func (w *world) clearTransition(run Run, event, home string) {
	t := w.t
	ctx := t.Context()
	if event == "archive agent" {
		if _, err := w.agents.Restore(ctx, w.acme, w.bo, w.claude); err != nil {
			t.Fatal(err)
		}
	}
	if event == "archive channel" {
		if _, err := channels.New(w.pool, w.log).Restore(ctx, w.acme, home, w.ana); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := one(ctx, w.pool, "WHERE ticket_id = $1 ORDER BY number DESC LIMIT 1", run.TicketID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.State == Working {
		if _, err := w.runs.End(ctx, w.laptop, latest.ID, Result{State: Stopped}); err != nil {
			t.Fatal(err)
		}
	} else if latest.State == Waiting || latest.State == Paused {
		if err := w.withRuns().StopRun(ctx, w.acme, w.ana, latest.ID); err != nil {
			t.Fatal(err)
		}
	}
}

var noWork = errors.New("nothing to take")

func transitionRefusal(event string, err error) bool {
	switch event {
	case "take":
		return errors.Is(err, noWork)
	case "step", "question", "command", "finish", "fail", "time limit":
		return errors.Is(err, ErrNotFound)
	case "answer", "return":
		return errors.Is(err, ErrOver)
	case "accept":
		var reason tickets.NotAcceptable
		return errors.As(err, &reason)
	case "send back", "retry", "todo":
		return errors.Is(err, ErrOpen)
	}
	return false
}

// Build the request once, including the claim, confirmation and clock changes.
func (w *world) transitionEvent(run Run, event, home string) func() error {
	t := w.t
	ctx := t.Context()
	result := stretch(1, 1)
	switch event {
	case "take":
		request := w.goesOn()
		return func() error {
			taken, err := w.runs.Take(ctx, w.laptop, request)
			if err != nil {
				return err
			}
			if taken == nil {
				return noWork
			}
			if taken.ID != run.ID {
				t.Fatal("took a different ticket")
			}
			return nil
		}
	case "step":
		lines := []LogLine{{Number: 1, HappenedAt: time.Now(), Kind: "said", Text: "Started"}}
		return func() error { return w.runs.AddLog(ctx, w.laptop, run.ID, lines) }
	case "question", "command":
		asked := which
		if event == "command" {
			asked = install
		}
		return func() error { _, err := w.runs.Pause(ctx, w.laptop, run.ID, result, asked); return err }
	case "finish", "fail":
		if event == "fail" {
			result.State, result.Reason = Failed, "no-start"
		}
		return func() error { _, err := w.runs.End(ctx, w.laptop, run.ID, result); return err }
	case "away":
		w.quiet(run, 7)
		return func() error { return w.runs.Check(ctx) }
	case "return":
		w.quiet(run, 1)
		holds := Holds{Question: w.question(), Runs: []string{run.ID}}
		return func() error {
			stop, _, err := w.runs.Hear(ctx, w.laptop, holds)
			if err == nil && len(stop) != 0 {
				return ErrOver
			}
			return err
		}
	case "answer":
		return func() error { return w.answer(w.ana, run, 1, "The older one") }
	case "stop":
		return func() error { return w.withRuns().StopRun(ctx, w.acme, w.ana, run.ID) }
	case "accept":
		return func() error { return w.withRuns().AcceptRun(ctx, w.acme, w.ana, run.ID, run.Commit) }
	case "send back", "retry", "todo":
		from := ""
		if event == "send back" {
			from = run.ID
			if run.EndedAt != nil {
				_, err := w.runs.AddComment(ctx, w.acme, w.ana, run.ID, NewComment{ID: newID(), Text: "Add a test."})
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		todo := tickets.Todo
		change := tickets.Changes{Status: &todo}
		return func() error {
			if change.Yes == nil {
				offer, err := w.runs.Preview(ctx, w.acme, w.ana, run.TicketID, "", from, nil)
				if err != nil {
					return err
				}
				change.Yes, change.Seen = &offer.Yes, offer.Seen
			}
			return w.moves(w.ana, run, change)
		}
	case "backlog", "in_progress", "in_review", "done", "cancelled":
		status := tickets.Status(event)
		return func() error { return w.moves(w.ana, run, tickets.Changes{Status: &status, Stop: run.ID}) }
	case "reassign":
		return func() error { return w.moves(w.ana, run, tickets.Changes{AssigneeID: &w.ana, Stop: run.ID}) }
	case "block":
		other := w.ticket(w.app)
		return func() error {
			_, err := w.withRuns().AddLink(ctx, w.acme, run.TicketID, w.ana, tickets.BlockedBy, other)
			return err
		}
	case "archive agent":
		return func() error { _, err := w.agents.Archive(ctx, w.acme, w.bo, w.claude); return err }
	case "archive channel":
		return func() error { _, err := channels.New(w.pool, w.log).Archive(ctx, w.acme, home, w.ana); return err }
	case "answer timeout":
		w.exec("UPDATE run_questions SET asked_at = asked_at - interval '25 hours' WHERE run_id = $1", run.ID)
		return func() error { return w.runs.Check(ctx) }
	case "time limit":
		w.exec("UPDATE run_stretches SET taken_at = taken_at - make_interval(mins => $2) WHERE run_id = $1 AND ended_at IS NULL", run.ID, run.MostMinutes)
		return func() error { _, err := w.runs.GoOn(ctx, w.laptop, run.ID, result); return err }
	default:
		t.Fatalf("unknown event %q", event)
		return nil
	}
}
