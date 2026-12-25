package runs

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

var install = Asked{Kind: KindCommand, Text: "pnpm add zod", Reason: "The form needs it.\u202e", Choices: []string{"never shown"}}

// wantsCommand is a run whose agent has asked for a command.
func (w *world) wantsCommand() Run {
	w.t.Helper()
	run := w.working()
	now, err := w.runs.Pause(w.t.Context(), w.laptop, run.ID, stretch(1, 2), install)
	if err != nil || now.State != Paused {
		w.t.Fatalf("%+v, %v", now, err)
	}
	return now
}

func (w *world) decide(personID string, run Run, question int, decision Decision) error {
	return w.runs.Decide(context.Background(), w.acme, personID, run.ID, question, decision)
}

func (w *world) asked1(run Run) *Asked {
	w.t.Helper()
	list, err := w.runs.OfTicket(w.t.Context(), w.acme, w.ana, run.TicketID)
	if err != nil || len(list) == 0 || list[0].Asked == nil {
		w.t.Fatalf("%+v, %v", list, err)
	}
	return list[0].Asked
}

func TestAllowingACommand(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.wantsCommand()
	asked := w.asked1(run)
	if asked.Kind != KindCommand || asked.Text != "pnpm add zod" || asked.Reason != "The form needs it." || len(asked.Choices) != 0 || asked.Decision != "" || asked.Answer != nil ||
		asked.Until == nil || asked.Until.Sub(asked.At) != 30*time.Minute {
		t.Fatalf("%+v", asked)
	}
	if none, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || none != nil {
		t.Errorf("it goes on without a yes: %+v, %v", none, err)
	}
	before, _ := w.runs.Hint(t.Context(), w.laptop)
	for range 2 { // the second time, the first reply got lost
		if err := w.decide(w.bo, run, 1, AllowOnce); err != nil {
			t.Fatal(err)
		}
	}
	if after, _ := w.runs.Hint(t.Context(), w.laptop); after == before {
		t.Error("the computer doesn't hear about the yes")
	}
	var second *AnsweredError
	if err := w.decide(w.bo, run, 1, RefuseIt); !errors.As(err, &second) || second.By != "Bo" {
		t.Errorf("another decision: %v", err)
	}
	next, err := w.runs.Take(t.Context(), w.laptop, w.goesOn())
	if err != nil || next == nil || next.Stretch != 2 {
		t.Fatalf("%+v, %v", next, err)
	}
	if left, err := w.runs.Next(t.Context(), *next); err != nil || left.Asked == nil || left.Asked.Number != 1 || left.Asked.Text != "pnpm add zod" || left.Asked.Decision != AllowOnce || left.Asked.Answer.Author != "Bo" || left.Asked.Answer.Text != "" {
		t.Errorf("%+v, %v", left, err)
	}

	// The command has ended, and the run goes on without anyone, also if the computer needs a second try.
	for range 2 {
		if now, err := w.runs.GoOn(t.Context(), w.laptop, run.ID, Result{Stretch: 2, State: Finished, Cost: 1, CostKnown: true}); err != nil || now.State != Paused || now.Cost != 3 {
			t.Fatalf("%+v, %v", now, err)
		}
	}
	if next, err = w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || next == nil || next.Stretch != 3 {
		t.Fatalf("%+v, %v", next, err)
	}
	if now, err := w.runs.Hold(t.Context(), w.laptop, run.ID, 3, "copy-changed"); err != nil || now.State != Paused {
		t.Fatalf("%+v, %v", now, err)
	}
	w.exec("UPDATE runs SET held_until = now()")
	if next, err = w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || next == nil || next.Stretch != 4 {
		t.Fatalf("%+v, %v", next, err)
	}

	// A yes to the first request opens no second one.
	if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(4, 1), install); err != nil || now.State != Paused {
		t.Fatalf("%+v, %v", now, err)
	}
	if none, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || none != nil {
		t.Errorf("the old yes counts again: %+v, %v", none, err)
	}
	if err := w.decide(w.bo, run, 1, AllowOnce); !errors.Is(err, ErrAnswered) {
		t.Errorf("the old request: %v", err)
	}
	if err := w.decide(w.bo, run, 2, RefuseIt); err != nil {
		t.Fatal(err)
	}
	if next, err = w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || next == nil {
		t.Fatalf("%+v, %v", next, err)
	}
	if left, err := w.runs.Next(t.Context(), *next); err != nil || left.Asked.Decision != RefuseIt {
		t.Errorf("%+v, %v", left, err)
	}
}

func TestWhoMayAllowACommand(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.wantsCommand()
	refused := func(what string, want, err error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, decision := range []Decision{AllowOnce, AllowForRun, RefuseIt} {
		refused("the workspace's owner, who may use the agent", ErrNotTheOwner, w.decide(w.ana, run, 1, decision))
	}
	refused("a text that says yes", ErrNeedsDecision, w.answer(w.ana, run, 1, "yes, run it"))
	refused("a text from the owner", ErrNeedsDecision, w.answer(w.bo, run, 1, "yes, run it"))
	w.forbid(w.ana+" use", true)
	refused("someone who may not use the agent", ErrNotAllowed, w.decide(w.ana, run, 1, AllowOnce))
	w.forbid(w.ana+" use", false)
	w.forbid(w.bo+" see", true)
	refused("an owner who can't see the ticket", ErrNotFound, w.decide(w.bo, run, 1, AllowOnce))
	w.forbid(w.bo+" see", false)
	refused("another request", ErrAnswered, w.decide(w.bo, run, 2, AllowOnce))
	refused("no decision", ErrInvalidDecision, w.decide(w.bo, run, 1, "yes"))
	refused("no run", ErrNotFound, w.decide(w.bo, Run{ID: newID()}, 1, AllowOnce))
	if asked := w.asked1(run); asked.Decision != "" {
		t.Errorf("%+v", asked)
	}
	w.stop(t.Context(), w.bo, run.ID)
	refused("a stopped run", ErrOver, w.decide(w.bo, run, 1, AllowOnce))

	question := w.paused()
	refused("a question in words", ErrAnswered, w.decide(w.bo, question, 1, AllowOnce))
	refused("a run that no computer has", ErrNotTheOwner, w.decide(w.bo, w.waiting(), 1, AllowOnce))
}

// Nobody decides for 30 minutes. That is a no, and the run goes on.
func TestNobodyDecides(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.wantsCommand()
	w.exec("UPDATE run_questions SET until = clock_timestamp()")
	for _, decision := range []Decision{AllowOnce, RefuseIt} {
		if err := w.decide(w.bo, run, 1, decision); !errors.Is(err, ErrTimeIsOver) {
			t.Errorf("too late: %v", err)
		}
	}
	if asked := w.asked1(run); asked.Decision != RefuseIt || asked.Answer == nil || asked.Answer.Author != "" || asked.Answer.SentAt == nil {
		t.Errorf("%+v", asked)
	}
	w.check()
	w.expect(run, Paused, "")
	next, err := w.runs.Take(t.Context(), w.laptop, w.goesOn())
	if err != nil || next == nil {
		t.Fatalf("%+v, %v", next, err)
	}
	if left, err := w.runs.Next(t.Context(), *next); err != nil || left.Asked.Decision != RefuseIt || left.Asked.Answer.Author != "" {
		t.Errorf("%+v, %v", left, err)
	}
}

func TestTwoDecisionsAtTheSameMoment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	together := func(steps ...func() error) []error {
		problems := make([]error, len(steps))
		var all sync.WaitGroup
		for i, step := range steps {
			all.Go(func() { problems[i] = step() })
		}
		all.Wait()
		return problems
	}
	for i := range 10 {
		run := w.wantsCommand()
		got := together(func() error { return w.decide(w.bo, run, 1, AllowOnce) }, func() error { return w.decide(w.bo, run, 1, RefuseIt) })
		if (got[0] == nil) == (got[1] == nil) || !errors.Is(errors.Join(got...), ErrAnswered) {
			t.Fatalf("yes and no: %v", got)
		}
		if asked := w.asked1(run); (asked.Decision == AllowOnce) != (got[0] == nil) {
			t.Fatalf("%v %+v", got, asked)
		}
		w.stop(t.Context(), w.bo, run.ID)

		run = w.wantsCommand()
		got = together(func() error { return w.decide(w.bo, run, 1, AllowOnce) }, func() error { _, err := w.stop(t.Context(), w.ana, run.ID); return err })
		if got[1] != nil || got[0] != nil && !errors.Is(got[0], ErrOver) {
			t.Fatalf("yes and stop: %v", got)
		}
		w.expect(run, Stopped, ByPerson)

		// The yes comes in the moment in which the time runs out.
		run = w.wantsCommand()
		w.exec("UPDATE run_questions SET until = clock_timestamp() + make_interval(secs => $2) WHERE run_id = $1", run.ID, float64(i)*0.002)
		var taken *Run
		got = together(func() error { return w.decide(w.bo, run, 1, AllowOnce) }, func() (err error) {
			for taken == nil && err == nil {
				taken, err = w.runs.Take(t.Context(), w.laptop, w.goesOn())
			}
			return err
		})
		left, err := w.runs.Next(t.Context(), *taken)
		if err != nil || got[1] != nil || (got[0] == nil) != (left.Asked.Decision == AllowOnce) || got[0] != nil && !errors.Is(got[0], ErrTimeIsOver) {
			t.Fatalf("yes and the end of the time: %v, %+v, %v", got, left.Asked, err)
		}
		if _, err := w.runs.End(t.Context(), w.laptop, run.ID, stretch(2, 1)); err != nil {
			t.Fatal(err)
		}
	}
}

// A computer that sends something else than one readable command asks nobody.
func TestACommandThatNobodyCanRead(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, command := range []string{"", "  ", "rm x\u202e", "one\ntwo", strings.Repeat("x", 201)} {
		run := w.working()
		if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 1), Asked{Kind: KindCommand, Text: command}); err != nil || now.State != Finished {
			t.Errorf("%q: %+v, %v", command, now, err)
		}
	}
	// Nothing is left of the limit, or its cost isn't known.
	for _, result := range []Result{stretch(1, 10), {Stretch: 1, State: Finished}} {
		run := w.working()
		if now, err := w.runs.GoOn(t.Context(), w.laptop, run.ID, result); err != nil || now.State != Finished {
			t.Errorf("%+v, %v", now, err)
		}
	}
	// It goes on, although it never asked anything. No answer fits that.
	run := w.working()
	if now, err := w.runs.GoOn(t.Context(), w.laptop, run.ID, stretch(1, 1)); err != nil || now.State != Paused {
		t.Fatalf("%+v, %v", now, err)
	}
	if err := w.answer(w.bo, run, 1, "x"); !errors.Is(err, ErrOver) {
		t.Errorf("an answer to nothing: %v", err)
	}
	if next, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || next == nil || next.ID != run.ID {
		t.Errorf("%+v, %v", next, err)
	}
	lines := w.text("SELECT coalesce(string_agg(text, '|'), '') FROM messages WHERE notice AND text LIKE '%has a question%'")
	if lines != "" {
		t.Errorf("someone is called for nothing: %s", lines)
	}
}
