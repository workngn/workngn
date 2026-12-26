package runs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/messages"
	"workbench/internal/tickets"
)

var which = Asked{Text: "Which one wins?\u202e", Choices: []string{"The older one", "", "The newer one"}}

func stretch(number int, cost float64) Result {
	return Result{Stretch: number, State: Finished, Branch: "agent/APP-1-1", Commit: fmt.Sprint("c", number), Cost: cost, CostKnown: true,
		Work: &Work{Folder: "APP-1-1", Saved: true, Files: number}, Summary: &Summary{Said: "Changed: a"}}
}

// paused is a run whose agent has asked its first question.
func (w *world) paused() Run {
	w.t.Helper()
	run := w.working()
	now, err := w.runs.Pause(w.t.Context(), w.laptop, run.ID, stretch(1, 2), which)
	if err != nil || now.State != Paused {
		w.t.Fatalf("%+v, %v", now, err)
	}
	return now
}

func (w *world) answer(personID string, run Run, question int, text string) error {
	return w.runs.Answer(context.Background(), w.acme, personID, run.ID, Reply{Question: question, Text: text})
}

func (w *world) goesOn() Taking {
	taking := w.taking()
	taking.GoesOn = true
	return taking
}

func TestARunPausesAndGoesOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first := w.goesOn()
	waits := w.waiting()
	run, err := w.runs.Take(t.Context(), w.laptop, first)
	if err != nil || run == nil || run.ID != waits.ID || run.Stretch != 1 {
		t.Fatalf("%+v, %v", run, err)
	}
	w.exec("UPDATE run_stretches SET taken_at = taken_at - interval '10 minutes' WHERE run_id = $1", run.ID)
	for range 2 { // the second time, the first answer got lost
		now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 2), which)
		if err != nil || now.State != Paused || now.EndedAt != nil || now.Cost != 2 || !now.CostKnown || now.Reason != "" {
			t.Fatalf("%+v, %v", now, err)
		}
	}
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, run.TicketID)
	if list[0].Worked < 600 || list[0].Worked > 660 || list[0].WorkingSince != nil {
		t.Errorf("the time: %+v", list[0])
	}
	if asked := list[0].Asked; err != nil || asked == nil || asked.Number != 1 || asked.Text != "Which one wins?" || len(asked.Choices) != 2 || asked.Answer != nil {
		t.Fatalf("%+v, %v", list, err)
	}

	// Silence means nothing now, and the computer may forget the run.
	w.exec("UPDATE runs SET heard_at = heard_at - interval '5 hours' WHERE id = $1", run.ID)
	if stop, more, err := w.hear(w.laptop); err != nil || len(stop) > 0 || more {
		t.Errorf("%v %v %v", stop, more, err)
	}
	w.check()
	w.expect(*run, Paused, "")
	if _, err := w.start(run.TicketID, w.claude, w.ana); !errors.Is(err, ErrOpen) {
		t.Errorf("a second run beside the paused one: %v", err)
	}

	// Without an answer, nothing goes on. The agent is free for another ticket.
	if none, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || none != nil {
		t.Errorf("%+v, %v", none, err)
	}
	other := w.working()
	before, _ := w.runs.Hint(t.Context(), w.laptop)
	if err := w.answer(w.bo, *run, 1, "The older one"); err != nil {
		t.Fatal(err)
	}
	if after, _ := w.runs.Hint(t.Context(), w.laptop); after == before {
		t.Error("the computer doesn't hear about the answer")
	}
	if none, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || none != nil {
		t.Errorf("the agent works on two at once: %+v, %v", none, err)
	}
	if _, err := w.runs.End(t.Context(), w.laptop, other.ID, good); err != nil {
		t.Fatal(err)
	}

	// Now it goes on, before a ticket that waits. A runner from before gets only that ticket.
	next := w.waiting()
	second := w.goesOn()
	for range 2 {
		run, err = w.runs.Take(t.Context(), w.laptop, second)
		if err != nil || run == nil || run.ID != waits.ID || run.Stretch != 2 || run.State != Working || run.CostKnown {
			t.Fatalf("%+v, %v", run, err)
		}
	}
	left, err := w.runs.Next(t.Context(), *run)
	if err != nil || left.Minutes != 49 || left.Seconds < 2940 || left.Seconds > 3000 || left.Used != 3600-left.Seconds || left.Cost != 8 || !left.MayAsk || left.Asked == nil || left.Asked.Answer == nil || left.Asked.Answer.Text != "The older one" || left.Asked.Answer.Author != "Bo" {
		t.Errorf("%+v, %v", left, err)
	}
	w.exec("UPDATE runs SET taken_at = taken_at - interval '3 hours' WHERE id = $1", run.ID) // the pause itself doesn't count
	if list, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, run.TicketID); err != nil || list[0].Worked > 660 || list[0].WorkingSince == nil {
		t.Errorf("the time: %+v, %v", list, err)
	}
	// What arrives late from the first stretch does nothing.
	if old, err := w.runs.Take(t.Context(), w.laptop, first); err != nil || old == nil || old.Stretch != 1 || !old.Stopping {
		t.Errorf("%+v, %v", old, err)
	}
	for _, late := range []func() (Run, error){
		func() (Run, error) { return w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 7), which) },
		func() (Run, error) { return w.runs.End(t.Context(), w.laptop, run.ID, stretch(1, 7)) },
	} {
		if now, err := late(); err != nil || now.State != Working || now.Cost != 2 {
			t.Errorf("%+v, %v", now, err)
		}
	}
	// It changed nothing more, so the work from before stays.
	end := Result{Stretch: 2, State: Finished, Cost: 1, CostKnown: true}
	if now, err := w.runs.End(t.Context(), w.laptop, run.ID, end); err != nil || now.State != Finished || now.Cost != 3 || !now.CostKnown || now.Commit != "c1" || now.Work == nil || now.EndedAt == nil {
		t.Errorf("%+v, %v", now, err)
	}
	w.expect(next, Waiting, "")
	if got, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || got == nil || got.ID != next.ID {
		t.Errorf("%+v, %v", got, err)
	}
}

// The computer counts only since the agent's last question. People read about the whole run.
func TestTheSummaryIsAboutTheWholeRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first := stretch(1, 2)
	first.Summary = &Summary{Said: "I must know something.", Ran: 6, Commands: []Command{{"a", false}, {"b", false}, {"c", false}, {"go vet", false}, {"go test", true}}}
	run := w.working()
	for range 2 { // the first answer got lost, and nothing counts twice
		if _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, first, which); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.answer(w.ana, run, 1, "The older one"); err != nil {
		t.Fatal(err)
	}
	if again, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || again == nil {
		t.Fatalf("%+v, %v", again, err)
	}
	// It ran nothing after the answer, but it changed files.
	if _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(2, 1), which); err != nil {
		t.Fatal(err)
	}
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, run.TicketID)
	if err != nil {
		t.Fatal(err)
	}
	if sum := list[0].Summary; sum == nil || sum.Said != "Changed: a" || sum.Ran != 6 || len(sum.Commands) != 5 || !sum.ChangedAfter {
		t.Errorf("after an answer without commands: %+v", sum)
	}
	if err := w.answer(w.ana, run, 2, "The older one"); err != nil {
		t.Fatal(err)
	}
	if again, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || again == nil {
		t.Fatalf("%+v, %v", again, err)
	}
	last := stretch(3, 1)
	last.Summary = &Summary{Said: "Done.", Ran: 2, Commands: []Command{{"go test", false}, {"make", false}}}
	if _, err := w.runs.End(t.Context(), w.laptop, run.ID, last); err != nil {
		t.Fatal(err)
	}
	list, err = w.runs.OfTicket(t.Context(), w.acme, w.bo, run.TicketID)
	want := []Command{{"b", false}, {"c", false}, {"go vet", false}, {"go test", false}, {"make", false}}
	if sum := list[0].Summary; err != nil || sum.Ran != 8 || !slices.Equal(sum.Commands, want) || sum.ChangedAfter {
		t.Errorf("at the end: %+v, %v", sum, err)
	}
}

func TestARunnerFromBeforeNeverGoesOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.paused()
	if err := w.answer(w.ana, run, 1, "x"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || got != nil {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := w.runs.Take(t.Context(), w.computer(w.bo), w.goesOn()); err != nil || got != nil {
		t.Errorf("another computer: %+v, %v", got, err)
	}
}

func TestWhoMayAnswer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.paused()
	refused := func(what string, want, err error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	w.forbid(w.ana+" use", true)
	refused("someone who may not use the agent", ErrNotAllowed, w.answer(w.ana, run, 1, "x"))
	w.forbid(w.ana+" use", false)
	w.forbid(w.ana+" see", true)
	refused("someone who can't see the ticket", ErrNotFound, w.answer(w.ana, run, 1, "x"))
	w.forbid(w.ana+" see", false)
	refused("nothing", ErrInvalidAnswer, w.answer(w.ana, run, 1, " \n"))
	refused("too much", ErrInvalidAnswer, w.answer(w.ana, run, 1, strings.Repeat("é", 10_001)))
	refused("another question", ErrAnswered, w.answer(w.ana, run, 2, "x"))
	refused("no run", ErrNotFound, w.answer(w.ana, Run{ID: newID()}, 1, "x"))
	waits := w.waiting()
	refused("a run that asked nothing", ErrOver, w.answer(w.ana, waits, 1, "x"))

	// A reply can be the answer, but only from this thread, and with the words that the person saw.
	reply := func(ticketID, text string) string {
		return w.text(`INSERT INTO messages (id, workspace_id, channel_id, author_id, number, text, thread_id)
			SELECT gen_random_uuid(), m.workspace_id, m.channel_id, $2, (SELECT max(number) + 1 FROM messages WHERE channel_id = m.channel_id), $3, m.id
			FROM tickets AS t JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id WHERE t.id = $1 RETURNING id::text`, ticketID, w.bo, text)
	}
	choose := func(messageID, text string) error {
		return w.runs.Answer(t.Context(), w.acme, w.ana, run.ID, Reply{Question: 1, Text: text, MessageID: messageID})
	}
	refused("a reply to another ticket", ErrMessageChanged, choose(reply(waits.TicketID, "yes"), "yes"))
	said := reply(run.TicketID, "The older one")
	refused("other words", ErrMessageChanged, choose(said, "The newer one"))
	refused("no message", ErrMessageChanged, choose("x", "x"))
	if err := choose(said, "The older one"); err != nil {
		t.Fatal(err)
	}
	refused("the second answer", ErrAnswered, w.answer(w.ana, run, 1, "x"))
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID)
	if answer := list[0].Asked.Answer; err != nil || answer == nil || answer.Author != "Bo" || answer.ChosenBy != "Ana" || answer.Text != "The older one" {
		t.Errorf("%+v, %v", list, err)
	}
	// Bo takes it back, and it's gone here too.
	if err := messages.New(w.pool, w.log).Delete(t.Context(), w.acme, w.text("SELECT channel_id::text FROM messages WHERE id = $1", said), said, w.bo); err != nil {
		t.Fatal(err)
	}
	if text, err := w.runs.Sent(t.Context(), w.acme, w.ana, run.ID); err != nil || text.Parts[len(text.Parts)-1].Kind != "answer" || text.Parts[len(text.Parts)-1].Text != "" || text.Parts[len(text.Parts)-1].Gone != "deleted" {
		t.Errorf("%+v, %v", text, err)
	}
}

// Whatever comes at the same moment, one wins, and nothing starts twice.
func TestAtTheSameMoment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	together := func(steps ...func() error) (problems []error) {
		problems = make([]error, len(steps))
		var all sync.WaitGroup
		for i, step := range steps {
			all.Go(func() { problems[i] = step() })
		}
		all.Wait()
		return problems
	}
	for range 10 {
		run := w.paused()
		got := together(func() error { return w.answer(w.ana, run, 1, "Ana") }, func() error { return w.answer(w.bo, run, 1, "Bo") })
		if (got[0] == nil) == (got[1] == nil) || !errors.Is(errors.Join(got...), ErrAnswered) {
			t.Fatalf("two answers: %v", got)
		}
		var taken [2]*Run
		got = together(
			func() (err error) { taken[0], err = w.runs.Take(t.Context(), w.laptop, w.goesOn()); return err },
			func() (err error) { taken[1], err = w.runs.Take(t.Context(), w.laptop, w.goesOn()); return err },
		)
		if errors.Join(got...) != nil || (taken[0] == nil) == (taken[1] == nil) {
			t.Fatalf("two questions for work: %v %v", taken, got)
		}
		// The agent asks again, and a person stops it.
		got = together(
			func() error { _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(2, 1), which); return err },
			func() error { _, err := w.stop(t.Context(), w.ana, run.ID); return err },
		)
		if errors.Join(got...) != nil {
			t.Fatal(got)
		}
		w.expect(run, Stopped, ByPerson)

		run = w.paused()
		got = together(func() error { return w.answer(w.ana, run, 1, "x") }, func() error { _, err := w.stop(t.Context(), w.bo, run.ID); return err })
		if got[1] != nil || got[0] != nil && !errors.Is(got[0], ErrOver) {
			t.Fatalf("answer and stop: %v", got)
		}
		w.expect(run, Stopped, ByPerson)

		run = w.paused()
		w.exec("UPDATE run_questions SET asked_at = asked_at - interval '25 hours' WHERE run_id = $1", run.ID)
		got = together(func() error { return w.answer(w.ana, run, 1, "x") }, func() error { return w.runs.Check(t.Context()) })
		now := w.now(run)
		if got[1] != nil || (got[0] == nil) != (now.State == Paused) || got[0] != nil && (!errors.Is(got[0], ErrOver) || now.Reason != NobodyAnswered) {
			t.Fatalf("answer and the end of the time: %v %+v", got, now)
		}
		w.stop(t.Context(), w.ana, run.ID)
	}
}

func TestWhatEndsAPausedRun(t *testing.T) {
	t.Parallel()
	for reason, happens := range map[string]func(w *world, run Run){
		ByPerson: func(w *world, run Run) {
			if err := w.change(w.ana, func(tx pgx.Tx) error {
				return w.runs.StopTicket(context.Background(), tx, w.acme, w.ana, run.TicketID, false, run.ID)
			}); err != nil {
				w.t.Error(err)
			}
		},
		NoRight:         func(w *world, _ Run) { w.forbid(w.ana+" use", true) },
		AgentArchived:   func(w *world, _ Run) { w.exec("UPDATE agents SET archived_at = now()") },
		ComputerGone:    func(w *world, _ Run) { w.exec("UPDATE computers SET disconnected_at = now()") },
		FolderRemoved:   func(w *world, _ Run) { w.exec("UPDATE approved_folders SET removed_at = now()") },
		ProjectArchived: func(w *world, _ Run) { w.exec("UPDATE channels SET name = 'x', archived_at = now()") },
		AgentMoved: func(w *world, _ Run) {
			other := w.computer(w.bo)
			w.approve(other)
			w.exec("UPDATE agents SET computer_id = $1", other.ID)
		},
		NobodyAnswered: func(w *world, _ Run) { w.exec("UPDATE run_questions SET asked_at = asked_at - interval '25 hours'") },
	} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			run := w.paused()
			happens(w, run)
			w.check()
			if now := w.expect(run, Stopped, reason); now.EndedAt == nil || now.Cost != 2 {
				t.Errorf("%+v", now)
			}
			if err := w.answer(w.bo, run, 1, "x"); !errors.Is(err, ErrOver) && !errors.Is(err, ErrNotFound) {
				t.Errorf("an answer afterwards: %v", err)
			}
			if got, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); reason != ComputerGone && err != nil || got != nil {
				t.Errorf("it went on: %+v, %v", got, err)
			}
		})
	}
	t.Run("an answer in time", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		run := w.paused()
		if err := w.answer(w.ana, run, 1, "x"); err != nil {
			t.Fatal(err)
		}
		w.exec("UPDATE run_questions SET asked_at = asked_at - interval '5 days'")
		w.check()
		w.expect(run, Paused, "") // the computer may be off for days
		if err := w.change(w.ana, func(tx pgx.Tx) error {
			return w.runs.StopTicket(t.Context(), tx, w.acme, w.ana, run.TicketID, true, run.ID)
		}); err != nil {
			t.Error(err)
		}
		w.expect(run, Paused, "") // its ticket belongs in In progress
	})
}

func TestTheComputerCannotGoOnYet(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.paused()
	if err := w.answer(w.ana, run, 1, "x"); err != nil {
		t.Fatal(err)
	}
	for number := 2; number < 4; number++ {
		if got, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || got == nil || got.Stretch != number {
			t.Fatalf("%+v, %v", got, err)
		}
		now, err := w.runs.Hold(t.Context(), w.laptop, run.ID, number, "copy-changed")
		if err != nil || now.State != Paused || now.HoldReason != "copy-changed" || now.Cost != 2 || !now.CostKnown || now.Work == nil {
			t.Fatalf("%+v, %v", now, err)
		}
		if got, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || got != nil {
			t.Errorf("it tries again at once: %+v, %v", got, err)
		}
		before, _ := w.runs.Hint(t.Context(), w.laptop)
		w.exec("UPDATE runs SET held_until = now() - interval '1 second'")
		if after, _ := w.runs.Hint(t.Context(), w.laptop); after == before {
			t.Error("the computer doesn't hear that it can try again")
		}
	}
	// One question is one line in the thread, however often the computer tries.
	if n := w.text("SELECT count(*)::text FROM messages WHERE run_id = $1 AND text LIKE '%has a question on%'", run.ID); n != "1" {
		t.Errorf("%s lines say that the agent needs someone", n)
	}
	if got, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || got == nil || got.HoldReason != "" {
		t.Errorf("%+v, %v", got, err)
	}
	if first, err := w.runs.Hold(t.Context(), w.laptop, w.workingElse(run).ID, 1, "no-copy"); err != nil || first.State != Failed || first.Reason != "no-copy" {
		t.Errorf("a first stretch has no answer to wait with: %+v, %v", first, err)
	}
}

// workingElse ends a run, and takes another one.
func (w *world) workingElse(run Run) Run {
	w.t.Helper()
	if _, err := w.runs.End(w.t.Context(), w.laptop, run.ID, stretch(w.now(run).Stretch, 0)); err != nil {
		w.t.Fatal(err)
	}
	return w.working()
}

// When nothing is left for an answer, the question is simply the end.
func TestNoRoomForAnAnswer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	unknown := stretch(1, 1)
	unknown.CostKnown = false
	for name, result := range map[string]Result{"nobody knows the cost": unknown} {
		run := w.working()
		if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, result, which); err != nil || now.State != Finished {
			t.Errorf("%s: %+v, %v", name, now, err)
		}
	}
	run := w.working()
	if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 1), Asked{Text: "\u202e "}); err != nil || now.State != Finished {
		t.Errorf("an empty question: %+v, %v", now, err)
	}
	run = w.working()
	for number := 1; number <= mostQuestions; number++ {
		if next, err := w.runs.Next(t.Context(), w.now(run)); err != nil || !next.MayAsk {
			t.Fatalf("%d: %+v, %v", number, next, err)
		}
		if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(number, 0.1), which); err != nil || now.State != Paused {
			t.Fatalf("%d: %+v, %v", number, now, err)
		}
		if err := w.answer(w.ana, run, number, "x"); err != nil {
			t.Fatal(err)
		}
		if got, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || got == nil {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	if next, err := w.runs.Next(t.Context(), w.now(run)); err != nil || next.MayAsk {
		t.Errorf("%+v, %v", next, err)
	}
	if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(mostQuestions+1, 0.1), which); err != nil || now.State != Finished {
		t.Errorf("%+v, %v", now, err)
	}
}

// again is the run's next stretch, after an answer.
func (w *world) again(run Run, question int) Run {
	w.t.Helper()
	if err := w.answer(w.ana, run, question, "x"); err != nil {
		w.t.Fatal(err)
	}
	next, err := w.runs.Take(w.t.Context(), w.laptop, w.goesOn())
	if err != nil || next == nil || next.ID != run.ID {
		w.t.Fatalf("%+v, %v", next, err)
	}
	return *next
}

// All parts of a run together stay within its time, to the second. The run may work for 60 minutes.
func TestThePartsOfARunShareItsTime(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	worked := func(number int, long string) Run {
		t.Helper()
		w.exec("UPDATE run_stretches SET taken_at = clock_timestamp() - $3::interval WHERE run_id = $1 AND number = $2", run.ID, number, long)
		now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(number, 1), which)
		if err != nil {
			t.Fatal(err)
		}
		return now
	}
	if now := worked(1, "30 minutes"); now.State != Paused {
		t.Fatalf("%+v", now)
	}
	run = w.again(run, 1)
	// The computer can't go on for a while. That takes no time from the agent.
	w.exec("UPDATE run_stretches SET taken_at = taken_at - interval '40 minutes' WHERE run_id = $1 AND number = 2", run.ID)
	if now, err := w.runs.Hold(t.Context(), w.laptop, run.ID, 2, "copy-changed"); err != nil || now.State != Paused {
		t.Fatalf("%+v, %v", now, err)
	}
	w.exec("UPDATE runs SET held_until = now() - interval '1 second' WHERE id = $1", run.ID)
	next, err := w.runs.Take(t.Context(), w.laptop, w.goesOn())
	if err != nil || next == nil || next.Stretch != 3 {
		t.Fatalf("%+v, %v", next, err)
	}
	if now := worked(3, "29 minutes 45 seconds"); now.State != Paused {
		t.Fatalf("%+v", now)
	}
	run = w.again(run, 2)
	if left, err := w.runs.Next(t.Context(), run); err != nil || left.Seconds < 1 || left.Seconds > 15 || left.Used != 3600-left.Seconds || left.Minutes != 1 {
		t.Errorf("15 seconds are left: %+v, %v", left, err)
	}
	now := worked(4, "15 seconds")
	if now.State != Stopped || now.Reason != "time-limit" || now.EndedAt == nil {
		t.Errorf("nothing is left: %+v", now)
	}
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, run.TicketID)
	if err != nil || list[0].Asked == nil || list[0].Asked.Number != 3 {
		t.Errorf("people can't read the last question: %+v, %v", list, err)
	}
}

// The same for money, of US$10. It also counts if the run would go on by itself, without a person.
func TestThePartsOfARunShareItsMoney(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, last := range map[string]func(Run, Result) (Run, error){
		"a question": func(run Run, result Result) (Run, error) {
			return w.runs.Pause(t.Context(), w.laptop, run.ID, result, which)
		},
		"by itself": func(run Run, result Result) (Run, error) {
			return w.runs.GoOn(t.Context(), w.laptop, run.ID, result)
		},
	} {
		run := w.working()
		for number, cost := range []float64{4, 5.5} {
			if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(number+1, cost), which); err != nil || now.State != Paused {
				t.Fatalf("%+v, %v", now, err)
			}
			run = w.again(run, number+1)
		}
		if left, err := w.runs.Next(t.Context(), run); err != nil || left.Cost != 0.5 {
			t.Errorf("%+v, %v", left, err)
		}
		if now, err := last(run, stretch(3, 0.5)); err != nil || now.State != Stopped || now.Reason != "cost-limit" || now.Cost != 10 {
			t.Errorf("%s: %+v, %v", name, now, err)
		}
	}
}

// The connection was gone for too long, and only then the computer says that the agent has asked.
func TestAQuestionThatComesTooLate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	w.quiet(run, 10)
	w.check()
	w.expect(run, Interrupted, ConnectionLost)
	now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 2), which)
	if err != nil || now.State != Interrupted || !now.Late || now.Commit != "c1" || now.Cost != 2 {
		t.Errorf("%+v, %v", now, err)
	}
	if err := w.answer(w.ana, run, 1, "x"); !errors.Is(err, ErrOver) {
		t.Error(err)
	}
}

// The ticket stays in In progress, and its thread gets one line for each question.
func TestAPausedRunsTicket(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.waiting()
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", run.TicketID, w.claude)
	for number := 1; number < 3; number++ {
		if got, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || got == nil {
			t.Fatalf("%+v, %v", got, err)
		}
		if number > 1 {
			break
		}
		if _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 1), which); err != nil {
			t.Fatal(err)
		}
		if err := w.answer(w.ana, run, 1, "x"); err != nil {
			t.Fatal(err)
		}
	}
	lines := w.text(`SELECT string_agg(text, '|' ORDER BY number) FROM messages WHERE run_id = $1`, run.ID)
	if status := w.text("SELECT status FROM tickets WHERE id = $1", run.TicketID); status != string(tickets.InProgress) || strings.Count(lines, "started on") != 1 || strings.Count(lines, "has a question on") != 1 {
		t.Errorf("%s: %s", status, lines)
	}
}

// A person has asked for the stop, and then the computer says that the agent has a question.
func TestAStopBeforeTheQuestion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	if now, err := w.stop(t.Context(), w.ana, run.ID); err != nil || now.State != Working || !now.Stopping {
		t.Fatalf("%+v, %v", now, err)
	}
	if now, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 2), which); err != nil || now.State != Stopped || now.Reason != ByPerson || now.EndedAt == nil || now.Commit != "c1" {
		t.Errorf("%+v, %v", now, err)
	}
}
