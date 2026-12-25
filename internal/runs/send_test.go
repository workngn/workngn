package runs

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"workbench/internal/messages"
)

// reply is a new message of Bo in the thread of a ticket.
func (w *world) reply(ticketID, text string) string {
	w.t.Helper()
	return w.text(`INSERT INTO messages (id, workspace_id, channel_id, author_id, number, text, thread_id)
		SELECT gen_random_uuid(), m.workspace_id, m.channel_id, $2, (SELECT max(number) + 1 FROM messages WHERE channel_id = m.channel_id), $3, m.id
		FROM tickets AS t JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id WHERE t.id = $1 RETURNING id::text`, ticketID, w.bo, text)
}

func (w *world) sendMessage(personID string, run Run, messageID, text string) error {
	return w.runs.Send(w.t.Context(), w.acme, personID, run.ID, messageID, text)
}

// passes checks what the computer still has to pass on.
func (w *world) passes(run Run, texts ...string) []Sending {
	w.t.Helper()
	list, err := w.runs.ToPass(w.t.Context(), w.laptop, run.ID)
	got := []string{}
	for _, one := range list {
		got = append(got, one.Text)
	}
	if err != nil || !slices.Equal(got, append([]string{}, texts...)) {
		w.t.Fatalf("it passes on %q, %v, want %q", got, err, texts)
	}
	return list
}

func (w *world) states(run Run) (states string) {
	w.t.Helper()
	list, err := w.runs.OfTicket(w.t.Context(), w.acme, w.ana, run.TicketID)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, one := range list {
		if one.ID == run.ID {
			for _, sent := range one.Sent {
				states += sent.State + sent.Gone + " "
			}
		}
	}
	return states
}

func TestAMessageForAnAgent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	before, _ := w.runs.Hint(t.Context(), w.laptop)
	first := w.reply(run.TicketID, "Use blue")
	for range 2 { // the second time counts for nothing
		if err := w.sendMessage(w.ana, run, first, "Use blue"); err != nil {
			t.Fatal(err)
		}
	}
	if now, err := w.runs.Hint(t.Context(), w.laptop); err != nil || now == before {
		t.Errorf("the computer isn't woken up: %q, %v", now, err)
	}
	sent := w.passes(run, "Use blue")
	if sent[0].Author != "Bo" || sent[0].ChosenBy != "Ana" || w.states(run) != "waiting " {
		t.Errorf("%+v, %s", sent, w.states(run))
	}
	if text, err := w.runs.Sent(t.Context(), w.acme, w.ana, run.ID); err != nil || slices.ContainsFunc(text.Parts, func(p Part) bool { return p.Kind == "sent" }) {
		t.Errorf("the agent doesn't have it yet: %+v, %v", text, err)
	}
	for range 2 {
		if err := w.runs.Heard(t.Context(), w.laptop, run.ID, []int{sent[0].Number, 1, -5, 1 << 40}); err != nil {
			t.Fatal(err)
		}
	}
	w.passes(run)

	// While it waits for an answer, a message stays here. It goes along when the run goes on.
	second := w.reply(run.TicketID, "And bigger")
	if _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 2), which); err != nil {
		t.Fatal(err)
	}
	if err := w.sendMessage(w.ana, run, second, "And bigger"); err != nil {
		t.Fatal(err)
	}
	w.passes(run)
	if err := w.answer(w.ana, run, 1, "x"); err != nil {
		t.Fatal(err)
	}
	if next, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || next == nil {
		t.Fatalf("%+v, %v", next, err)
	}
	w.passes(run, "And bigger")

	// Bo takes his words back before the agent has them. Another one comes too late.
	if err := messages.New(w.pool, w.log).Delete(t.Context(), w.acme, w.text("SELECT channel_id::text FROM messages WHERE id = $1", second), second, w.bo); err != nil {
		t.Fatal(err)
	}
	w.passes(run)
	if err := w.sendMessage(w.ana, run, w.reply(run.TicketID, "Late"), "Late"); err != nil {
		t.Fatal(err)
	}
	w.stop(t.Context(), w.ana, run.ID)
	w.passes(run) // it must stop, so nothing more goes to it
	if _, err := w.runs.End(t.Context(), w.laptop, run.ID, stretch(2, 1)); err != nil {
		t.Fatal(err)
	}
	if got := w.states(run); got != "heard latedeleted late " {
		t.Errorf("at the end: %s", got)
	}
}

func TestWhoMaySend(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run, waits := w.working(), w.waiting()
	said := w.reply(run.TicketID, "Use blue")
	refused := func(what string, want, err error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	w.forbid(w.ana+" use", true)
	refused("someone who may not use the agent", ErrNotAllowed, w.sendMessage(w.ana, run, said, "Use blue"))
	w.forbid(w.ana+" use", false)
	w.forbid(w.ana+" see", true)
	refused("someone who can't see the ticket", ErrNotFound, w.sendMessage(w.ana, run, said, "Use blue"))
	w.forbid(w.ana+" see", false)
	refused("no run", ErrNotFound, w.sendMessage(w.ana, Run{ID: newID()}, said, "Use blue"))
	refused("other words", ErrMessageChanged, w.sendMessage(w.ana, run, said, "Use red"))
	refused("a message from another ticket", ErrMessageChanged, w.sendMessage(w.ana, run, w.reply(waits.TicketID, "yes"), "yes"))
	refused("no message", ErrMessageChanged, w.sendMessage(w.ana, run, "x", "x"))
	refused("nothing", ErrInvalidMessage, w.sendMessage(w.ana, run, said, " \n"))
	refused("too much", ErrInvalidMessage, w.sendMessage(w.ana, run, said, strings.Repeat("é", 10_001)))
	refused("a run that hasn't started", ErrOver, w.sendMessage(w.ana, waits, w.reply(waits.TicketID, "Hi"), "Hi"))
	w.passes(run)

	// Many at the same moment, and still no more than 20.
	var all sync.WaitGroup
	problems := make([]error, 25)
	for i := range problems {
		text := strings.Repeat("x", i+1)
		id := w.reply(run.TicketID, text)
		all.Go(func() { problems[i] = w.sendMessage([]string{w.ana, w.bo}[i%2], run, id, text) })
	}
	all.Wait()
	saved := 0
	for _, err := range problems {
		if err == nil {
			saved++
		} else {
			refused("the 21st", ErrTooManySent, err)
		}
	}
	if saved != mostSent {
		t.Errorf("%d were saved", saved)
	}
	w.stop(t.Context(), w.ana, run.ID)
	refused("a run that must stop", ErrOver, w.sendMessage(w.ana, run, said, "Use blue"))
}

// A result goes back to the agent with a comment. The message that comes on top doesn't replace it.
func TestAMessageBesideComments(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.readable()
	w.comment(w.ana, run, "Why new?")
	next := w.sentBack(w.ana, run)
	if got, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || got == nil || got.ID != next.ID {
		t.Fatalf("%+v, %v", got, err)
	}
	if err := w.sendMessage(w.ana, next, w.reply(run.TicketID, "Use blue"), "Use blue"); err != nil {
		t.Fatal(err)
	}
	if err := w.runs.Heard(t.Context(), w.laptop, next.ID, []int{w.passes(next, "Use blue")[0].Number}); err != nil {
		t.Fatal(err)
	}
	text, err := w.runs.ForAgent(t.Context(), next)
	got := ""
	for _, part := range text.Parts {
		if part.Kind == "comment" || part.Kind == "sent" {
			got += part.Kind + ": " + part.Text + "\n"
		}
	}
	if err != nil || got != "comment: Why new?\nsent: Use blue\n" {
		t.Errorf("%q, %v", got, err)
	}
}
