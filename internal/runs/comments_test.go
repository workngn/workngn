package runs

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/tickets"
)

// readable is a finished run in review, whose changes people can read.
func (w *world) readable() Run {
	w.t.Helper()
	run := w.inReview()
	if err := w.runs.AddChanges(w.t.Context(), w.laptop, run.ID, onePiece()); err != nil {
		w.t.Fatal(err)
	}
	return w.now(run)
}

func (w *world) comment(personID string, run Run, text string) Comment {
	w.t.Helper()
	saved, err := w.runs.AddComment(w.t.Context(), w.acme, personID, run.ID, NewComment{ID: newID(), Text: text, File: 1, Side: "new", Line: 2})
	if err != nil {
		w.t.Fatal(err)
	}
	return saved
}

// back is what this person says yes to when they send the run back.
func (w *world) back(personID string, run Run, leaveOut ...string) (*tickets.Yes, error) {
	offered, err := w.runs.Preview(w.t.Context(), w.acme, personID, run.TicketID, "", run.ID, leaveOut)
	return &offered.Yes, err
}

func (w *world) send(personID string, run Run, yes *tickets.Yes) error {
	todo := tickets.Todo
	var seen tickets.Seen // the person looks at the ticket right before
	if err := w.pool.QueryRow(w.t.Context(), "SELECT status, coalesce(agent_id::text, ''), (SELECT max(number) FROM runs WHERE ticket_id = $1) FROM tickets WHERE id = $1", run.TicketID).Scan(&seen.Status, &seen.AgentID, &seen.Run); err != nil {
		return err
	}
	_, err := w.withRuns().Change(w.t.Context(), w.acme, run.TicketID, personID, tickets.Changes{Status: &todo, Yes: yes, Seen: seen})
	return err
}

func (w *world) sentBack(personID string, run Run) Run {
	w.t.Helper()
	yes, err := w.back(personID, run)
	if err == nil {
		err = w.send(personID, run, yes)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return w.newestRun(run)
}

func (w *world) newestRun(run Run) Run {
	w.t.Helper()
	list, err := w.runs.OfTicket(w.t.Context(), w.acme, w.ana, run.TicketID)
	if err != nil {
		w.t.Fatal(err)
	}
	return list[0].Run
}

func (w *world) refusal(err error) string {
	w.t.Helper()
	var no tickets.CantContinue
	if !errors.As(err, &no) {
		w.t.Errorf("not refused: %v", err)
	}
	return string(no)
}

func TestCommentsOnAResult(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	works := w.working()
	add := func(personID string, run Run, comment NewComment) error {
		_, err := w.runs.AddComment(t.Context(), w.acme, personID, run.ID, comment)
		return err
	}
	if err := add(w.ana, works, NewComment{ID: newID(), Text: "x"}); !errors.Is(err, ErrNotEnded) {
		t.Errorf("while it works: %v", err)
	}
	w.end(works, Result{State: Failed, Reason: "crashed"})

	run := w.readable()
	first := NewComment{ID: newID(), Text: "Why new?", File: 1, Side: "new", Line: 2}
	for range 2 { // the answer got lost
		if err := add(w.ana, run, first); err != nil {
			t.Fatal(err)
		}
	}
	if err := add(w.bo, run, first); !errors.Is(err, ErrIDTaken) {
		t.Errorf("Bo has the same ID: %v", err)
	}
	if err := add(w.bo, run, NewComment{ID: newID(), Text: "Add a test."}); err != nil {
		t.Fatal(err)
	}
	if err := add(w.bo, run, NewComment{ID: newID(), Text: "Keep it", File: 1, Side: "old", Line: 2}); err != nil {
		t.Fatal(err)
	}
	list, err := w.runs.Comments(t.Context(), w.acme, w.bo, run.ID)
	if err != nil || len(list) != 3 || list[0].AuthorName != "Ana" || *list[0].Place != (CommentPlace{"a[U+202E].go", "new", 2, "new[U+202E]"}) || list[1].Place != nil || list[2].Place.Quote != "old" {
		t.Fatalf("%+v, %v", list, err)
	}

	for what, test := range map[string]struct {
		comment NewComment
		want    error
	}{
		"no text":                   {NewComment{Text: " \n"}, ErrInvalidComment},
		"too long":                  {NewComment{Text: strings.Repeat("x", mostComment+1)}, ErrInvalidComment},
		"a line that isn't there":   {NewComment{Text: "x", File: 1, Side: "new", Line: 9}, ErrNoLine},
		"a file that isn't there":   {NewComment{Text: "x", File: 7, Side: "new", Line: 1}, ErrNoLine},
		"a side that doesn't exist": {NewComment{Text: "x", File: 1, Side: "both", Line: 1}, ErrNoLine},
	} {
		test.comment.ID = newID()
		if err := add(w.ana, run, test.comment); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", what, err)
		}
	}

	// Only the writer changes or deletes one.
	if _, err := w.runs.ChangeComment(t.Context(), w.acme, w.bo, run.ID, first.ID, "Mine"); !errors.Is(err, ErrNotWriter) {
		t.Error(err)
	}
	if err := w.runs.DeleteComment(t.Context(), w.acme, w.bo, run.ID, first.ID); !errors.Is(err, ErrNotWriter) {
		t.Error(err)
	}
	if one, err := w.runs.ChangeComment(t.Context(), w.acme, w.ana, run.ID, first.ID, "Why?"); err != nil || one.Text != "Why?" || !one.Changed {
		t.Errorf("%+v, %v", one, err)
	}
	if err := w.runs.DeleteComment(t.Context(), w.acme, w.ana, works.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("through another run: %v", err)
	}

	// Whoever can't see the ticket finds nothing.
	w.forbid(w.ana+" see", true)
	_, err1 := w.runs.Comments(t.Context(), w.acme, w.ana, run.ID)
	_, err2 := w.runs.ChangeComment(t.Context(), w.acme, w.ana, run.ID, first.ID, "x")
	for i, err := range []error{err1, err2, add(w.ana, run, NewComment{ID: newID(), Text: "x"}), w.runs.DeleteComment(t.Context(), w.acme, w.ana, run.ID, first.ID)} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%d: %v", i, err)
		}
	}
	w.forbid(w.ana+" see", false)

	// Somebody deletes the changes, for example because of a key. The quoted lines go too, the words stay.
	if err := w.runs.DeleteChanges(t.Context(), w.acme, w.ana, run.ID); err != nil {
		t.Fatal(err)
	}
	list, err = w.runs.Comments(t.Context(), w.acme, w.ana, run.ID)
	if err != nil || len(list) != 3 || list[0].Place.Quote != "" || list[2].Place.Quote != "" || list[0].Text != "Why?" {
		t.Errorf("%+v, %v", list, err)
	}
	if err := add(w.ana, run, NewComment{ID: newID(), Text: "x", File: 1, Side: "new", Line: 2}); !errors.Is(err, ErrNoLine) {
		t.Errorf("on a deleted line: %v", err)
	}
	w.exec("UPDATE channels SET name = 'shop', archived_at = now() WHERE id = (SELECT home_channel_id FROM projects WHERE id = $1)", w.app)
	if err := add(w.ana, run, NewComment{ID: newID(), Text: "x"}); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("in an archived project: %v", err)
	}
}

func TestSendingBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.readable()
	if no := w.refusal(func() error { _, err := w.back(w.ana, run); return err }()); !strings.Contains(no, "Write a comment first") {
		t.Errorf("without a comment: %q", no)
	}
	mine, bos, other := w.comment(w.ana, run, "Use the old one"), w.comment(w.bo, run, "Hunter2 is my password"), w.comment(w.bo, run, "Not this one")
	yes, err := w.back(w.ana, run, other.ID)
	if err != nil || yes.Continues != run.ID || yes.Comments != mine.ID+","+bos.ID {
		t.Fatalf("%+v, %v", yes, err)
	}
	// Bo changes his words after Ana has read them, so she has to look again.
	if _, err := w.runs.ChangeComment(t.Context(), w.acme, w.bo, run.ID, bos.ID, "Something else"); err != nil {
		t.Fatal(err)
	}
	if err := w.send(w.ana, run, yes); !errors.Is(err, ErrNeedsYes) || w.status(run) != "in_review" {
		t.Fatalf("with a changed comment: %v, %s", err, w.status(run))
	}
	if yes, err = w.back(w.ana, run, other.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.send(w.ana, run, yes); err != nil {
		t.Fatal(err)
	}
	next := w.newestRun(run)
	if next.ID == run.ID || next.ContinuesID != run.ID || next.Branch != run.Branch || next.Commit != run.Commit || w.status(run) != "todo" {
		t.Fatalf("%+v", next)
	}
	list, err := w.runs.Comments(t.Context(), w.acme, w.ana, run.ID)
	if err != nil || list[0].SentWith != next.Number || list[1].SentWith != next.Number || list[2].SentWith != 0 {
		t.Errorf("%+v, %v", list, err)
	}
	if _, err := w.runs.ChangeComment(t.Context(), w.acme, w.ana, run.ID, mine.ID, "x"); !errors.Is(err, ErrSent) {
		t.Errorf("a sent one changes: %v", err)
	}

	// Bo comes second, with a page from before.
	if no := w.refusal(w.send(w.bo, run, yes)); no != "Ana has already sent this back." {
		t.Errorf("%q", no)
	}
	if no := w.accept(w.bo, run, "abc"); no != "Ana has already sent this back." {
		t.Errorf("%q", no)
	}

	// What Bo deletes before the start never reaches the agent.
	if err := w.runs.DeleteComment(t.Context(), w.acme, w.bo, run.ID, bos.ID); err != nil {
		t.Fatal(err)
	}
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken != nil {
		t.Fatalf("a runner from before can't go on: %+v, %v", taken, err)
	}
	taken, err := w.runs.Take(t.Context(), w.laptop, w.goesOn())
	if err != nil || taken == nil || taken.ID != next.ID {
		t.Fatalf("%+v, %v", taken, err)
	}
	text, err := w.runs.ForAgent(t.Context(), *taken)
	parts := slices.DeleteFunc(text.Parts, func(part Part) bool { return part.Kind != "comment" })
	if err != nil || len(parts) != 2 || parts[0].Text != "Use the old one" || parts[0].Author != "Ana" || parts[0].Place == nil || parts[0].Place.Quote != "new[U+202E]" ||
		parts[1].Text != "" || parts[1].Gone != "deleted" || parts[1].Place != nil {
		t.Errorf("%+v, %v", parts, err)
	}
	if on, err := w.runs.Next(t.Context(), *taken); err != nil || !on.GoesOn || on.Folder != "APP-1-1" {
		t.Errorf("%+v, %v", on, err)
	}
}

func TestWhatCantGoOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.readable()
	w.comment(w.ana, run, "Again")
	yes, err := w.back(w.ana, run)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(what, words string) {
		t.Helper()
		if no := w.refusal(w.send(w.ana, run, yes)); !strings.Contains(no, words) {
			t.Errorf("%s: %q", what, no)
		}
	}
	w.forbid(w.ana+" use", true)
	if err := w.send(w.ana, run, yes); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("she may not use the agent: %v", err)
	}
	w.forbid(w.ana+" use", false)
	w.exec("UPDATE tickets SET status = 'done' WHERE id = $1", run.TicketID)
	refused("a ticket that is done", "in the meantime")
	w.exec("UPDATE tickets SET status = 'todo' WHERE id = $1", run.TicketID)
	refused("a ticket that is in Todo already", "in the meantime")
	w.exec("UPDATE tickets SET status = 'in_review' WHERE id = $1", run.TicketID)
	w.exec(`UPDATE runs SET work = jsonb_set(work, '{Saved}', 'false') WHERE id = $1`, run.ID)
	refused("work that isn't saved", "isn't saved")
	w.exec(`UPDATE runs SET work = jsonb_set(work, '{Saved}', 'true') WHERE id = $1`, run.ID)
	another := w.computer(w.bo)
	w.approve(another)
	w.exec("UPDATE agents SET computer_id = $1", another.ID)
	refused("another computer", "The work is on Laptop")
	w.exec("UPDATE agents SET computer_id = $1", w.laptop.ID)
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", run.TicketID, w.agent("Other", w.laptop))
	refused("another agent", "Only Claude can go on")
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", run.TicketID, w.claude)
	if no := w.accept(w.bo, run, "abc"); no != "" {
		t.Fatal(no)
	}
	refused("an accepted one", "Bo has already accepted this.")
	if count := w.text("SELECT count(*)::text FROM runs"); count != "1" {
		t.Errorf("%s runs", count)
	}
}

// Whoever deletes all comments of a waiting run takes away its reason. And a run that never worked loses no comment.
func TestAFollowUpThatNeverWorked(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.readable()
	only := w.comment(w.ana, run, "Use the old one")
	next := w.sentBack(w.ana, run)
	if err := w.withRuns().StopRun(t.Context(), w.acme, w.ana, next.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := w.runs.Comments(t.Context(), w.acme, w.ana, run.ID); err != nil || list[0].SentWith != 0 {
		t.Fatalf("it counts as sent: %+v, %v", list, err)
	}
	// It was a mistake: she can still accept the finished work, as if the stopped run weren't there.
	w.exec("UPDATE tickets SET status = 'in_review' WHERE id = $1", run.TicketID)
	accepted := w.log.Save(t.Context(), w.acme, func(tx pgx.Tx) error {
		if _, err := w.runs.AcceptRun(t.Context(), tx, w.acme, w.ana, run.ID, "abc"); err != nil {
			return err
		}
		_, _, err := basis(t.Context(), tx, w.acme, run.TicketID, w.claude, next.ID)
		return err // which takes the acceptance back
	})
	if no := w.refusal(accepted); no != "Ana has already accepted this." {
		t.Errorf("going on from accepted work through the stopped run: %q", no)
	}
	third := w.sentBack(w.bo, next)
	if no := w.accept(w.ana, run, "abc"); no != "Bo has already sent this back." {
		t.Errorf("while the next one waits: %q", no)
	}
	w.exec("UPDATE runs SET ended_at = now() - interval '91 days' WHERE id = $1", run.ID)
	if err := w.runs.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := w.text("SELECT count(*)::text FROM run_parts WHERE place ? 'Quote'"); left != "0" {
		t.Errorf("%s quoted lines are left after 90 days", left)
	}
	w.exec("UPDATE runs SET ended_at = now() WHERE id = $1", run.ID)
	if third.ContinuesID != run.ID || third.Commit != run.Commit {
		t.Errorf("%+v", third)
	}
	if err := w.runs.DeleteComment(t.Context(), w.acme, w.ana, run.ID, only.ID); err != nil {
		t.Fatal(err)
	}
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || taken != nil {
		t.Errorf("it starts without a reason: %+v, %v", taken, err)
	}
	if list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID); err != nil || !list[0].CommentsGone || list[0].Continues != run.Number {
		t.Errorf("%+v, %v", list, err)
	}
}

// Of two people who decide at the same moment, one wins, and the other one learns it.
func TestTwoPeopleDecide(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	for round := range 12 {
		run := w.readable()
		theirs := w.comment(w.bo, run, "Again")
		yes, err := w.back(w.ana, run)
		if err != nil {
			t.Fatal(err)
		}
		var all sync.WaitGroup
		results := make([]error, 3)
		all.Go(func() { results[0] = w.send(w.ana, run, yes) })
		all.Go(func() {
			if round%2 == 0 {
				results[1] = w.send(w.bo, run, yes)
			} else {
				results[1] = w.withRuns().AcceptRun(t.Context(), w.acme, w.bo, run.ID, "abc")
			}
		})
		if round%3 == 0 {
			all.Go(func() { results[2] = w.runs.DeleteComment(t.Context(), w.acme, w.bo, run.ID, theirs.ID) })
		}
		all.Wait()
		won := 0
		for _, err := range results[:2] {
			var late tickets.CantContinue
			var no tickets.NotAcceptable
			switch {
			case err == nil:
				won++
			case errors.As(err, &late), errors.As(err, &no), round%3 == 0 && errors.Is(err, ErrNeedsYes):
			default:
				t.Errorf("round %d: %v", round, err)
			}
		}
		if results[2] != nil || won > 1 || won == 0 && round%3 != 0 {
			t.Errorf("round %d: %d won, %v", round, won, results)
		}
		if next := w.newestRun(run); next.ID != run.ID {
			if next.Number != run.Number+1 {
				t.Errorf("round %d: %+v", round, next)
			}
			if err := w.withRuns().StopRun(t.Context(), w.acme, w.ana, next.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
}
