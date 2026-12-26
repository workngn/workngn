package runs

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func (w *world) answeredBy(want string, err error) {
	w.t.Helper()
	var by *AnsweredError
	if !errors.As(err, &by) || by.By != want {
		w.t.Errorf("want to read that %s answered, got %v", want, err)
	}
}

// The person counts, and not their name.
func TestTheSameAnswerFromSomeoneElse(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec("UPDATE users SET name = 'Ana' WHERE id = $1", w.bo) // two people with one name

	run := w.paused()
	if err := w.answer(w.ana, run, 1, "Yes"); err != nil {
		t.Fatal(err)
	}
	if err := w.answer(w.ana, run, 1, "Yes"); err != nil { // the first reply got lost
		t.Errorf("the same person again: %v", err)
	}
	w.answeredBy("Ana", w.answer(w.bo, run, 1, "Yes"))
	w.answeredBy("Ana", w.answer(w.ana, run, 1, "No"))

	w.exec("UPDATE users SET name = 'Anna' WHERE id = $1", w.ana)
	if err := w.answer(w.ana, run, 1, "Yes"); err != nil {
		t.Errorf("the same person with a new name: %v", err)
	}
	w.answeredBy("Ana", w.answer(w.bo, run, 1, "Yes")) // the name from that moment

	// Whoever chooses somebody else's reply is the one who answered.
	run = w.paused()
	said := w.text(`INSERT INTO messages (id, workspace_id, channel_id, author_id, number, text, thread_id)
		SELECT gen_random_uuid(), m.workspace_id, m.channel_id, $2, (SELECT max(number) + 1 FROM messages WHERE channel_id = m.channel_id), 'Yes', m.id
		FROM tickets AS t JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id WHERE t.id = $1 RETURNING id::text`, run.TicketID, w.bo)
	choose := func(personID string) error {
		return w.runs.Answer(t.Context(), w.acme, personID, run.ID, Reply{Question: 1, Text: "Yes", MessageID: said})
	}
	for range 2 {
		if err := choose(w.ana); err != nil {
			t.Fatal(err)
		}
	}
	w.answeredBy("Anna", choose(w.bo)) // he wrote it, but she answered

	// Two at once with the same name and the same words: one answered, and the other one reads it.
	w.exec("UPDATE users SET name = 'Ana' WHERE id = $1", w.ana)
	for range 10 {
		run := w.paused()
		var both sync.WaitGroup
		var one, two error
		both.Go(func() { one = w.answer(w.ana, run, 1, "Yes") })
		both.Go(func() { two = w.answer(w.bo, run, 1, "Yes") })
		both.Wait()
		if (one == nil) == (two == nil) {
			t.Fatalf("two at once: %v, %v", one, two)
		}
		w.answeredBy("Ana", errors.Join(one, two))
	}
}

// The server before this one doesn't save whose answer it was.
func TestAnAnswerFromBeforeSaysNobody(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.paused()
	if err := w.answer(w.ana, run, 1, "Yes"); err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE run_parts SET answered_by = NULL WHERE run_id = $1", run.ID)
	w.answeredBy("Ana", w.answer(w.bo, run, 1, "Yes"))
	w.answeredBy("Ana", w.answer(w.ana, run, 1, "Yes"))
	if next, err := w.runs.Take(context.Background(), w.laptop, w.goesOn()); err != nil || next == nil || next.ID != run.ID {
		t.Errorf("it doesn't go on: %+v, %v", next, err)
	}
}

// Only the computer's owner decides about a command. So the same decision again is always from them.
func TestADecisionAgainWithANewName(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.wantsCommand()
	if err := w.decide(w.bo, run, 1, AllowOnce); err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE users SET name = 'Bob' WHERE id = $1", w.bo)
	if err := w.decide(w.bo, run, 1, AllowOnce); err != nil {
		t.Errorf("the same decision with a new name: %v", err)
	}
	w.answeredBy("Bo", w.decide(w.bo, run, 1, RefuseIt))
	if err := w.decide(w.ana, run, 1, AllowOnce); !errors.Is(err, ErrNotTheOwner) {
		t.Errorf("someone else: %v", err)
	}
}
