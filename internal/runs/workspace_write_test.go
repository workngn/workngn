package runs

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/messages"
	"workbench/internal/tickets"
)

// writes returns the state of the answer, and the name of a ticket that the agent made.
func (w *curious) writes(run Run, number int, kind, about, text string) string {
	w.t.Helper()
	answer, err := w.runs.LookUp(w.t.Context(), w.laptop, run.ID, Lookup{Number: number, Kind: kind, About: about, Text: text})
	if err != nil {
		return "error: " + err.Error()
	}
	line := string(answer.State)
	for _, one := range answer.Tickets {
		line += " " + one.Name
	}
	return line
}

func (w *curious) expectWrite(what, got, want string) {
	w.t.Helper()
	if got != want {
		w.t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

// written says how many comments and tickets of agents there are.
func (w *curious) written() string {
	w.t.Helper()
	return w.text("SELECT (SELECT count(*) FROM messages WHERE agent_id IS NOT NULL) || ' ' || (SELECT count(*) FROM tickets WHERE made_by IS NOT NULL)")
}

func TestAnAgentCommentsAndCreatesTickets(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	ticketID := w.ticketIn(w.app, "One")
	run := w.works(w.app, ticketID)
	told := w.text("SELECT count(*)::text FROM inbox_items")
	mention := "Ask <@person:" + w.bo + "> and <@channel>"
	w.expectWrite("a comment", w.writes(run, 1, comment, "", " "+mention+"\n"), "done")
	w.expectWrite("the answer got lost", w.writes(run, 1, comment, "", mention), "done")
	w.expectWrite("a ticket", w.writes(run, 2, createTicket, "Old accounts exist twice", mention), "done APP-2")
	w.expectWrite("the answer got lost", w.writes(run, 2, createTicket, "Old accounts exist twice", mention), "done APP-2")
	w.expectWrite("everything once", w.written(), "1 1")
	w.expectWrite("nobody is told", w.text("SELECT count(*)::text FROM inbox_items"), told)

	threadID := w.text("SELECT thread_id::text FROM tickets WHERE id = $1", ticketID)
	chat := messages.New(w.pool, w.log)
	thread, err := chat.Replies(t.Context(), w.acme, w.general, w.ana, threadID, 0)
	if err != nil {
		t.Fatal(err)
	}
	said := thread.Messages[len(thread.Messages)-1]
	if said.Text != "Ask @Bo and @channel" || !said.ByAgent || said.AuthorName != "Claude" || said.AuthorID != w.claude || said.Run == nil || said.Run.StarterID != w.ana || said.Run.OwnerID != w.bo || len(said.Mentions) != 0 {
		t.Errorf("the comment: %+v", said)
	}
	made, err := w.tickets.Get(t.Context(), w.acme, w.text("SELECT id::text FROM tickets WHERE made_by IS NOT NULL"), w.ana)
	if err != nil || made.Status != tickets.Backlog || made.AgentID != "" || made.AssigneeID != "" || made.Description != "Ask @Bo and @channel" ||
		made.CreatorID != w.ana || made.MakerName != "Claude" || made.MadeIn != "APP-1" || made.MadeInID != ticketID || made.MadeInNumber != 1 {
		t.Errorf("the ticket: %+v, %v", made, err)
	}
	w.expectWrite("its line", w.text("SELECT text FROM messages WHERE id = $1", made.ThreadID), "Claude created APP-2")

	list, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.ana, run.ID)
	if err != nil || len(list) != 2 || !list[0].Done || list[0].TicketName != "APP-1" || !list[1].Done || list[1].TicketName != "APP-2" || list[1].About != "Old accounts exist twice" {
		t.Errorf("the list: %+v, %v", list, err)
	}
	if _, err := chat.Edit(t.Context(), w.acme, w.general, said.ID, w.ana, "I never said that"); !errors.Is(err, messages.ErrNotYours) {
		t.Errorf("the starter edits it: %v", err)
	}
	cy, _, err := accounts.New(w.pool, true).SignUp(t.Context(), "Cy", "cy@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	w.exec("INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, cy.ID)
	if err := chat.Delete(t.Context(), w.acme, w.general, said.ID, cy.ID); !errors.Is(err, messages.ErrNotYours) {
		t.Errorf("someone else deletes it: %v", err)
	}
	if err := chat.Delete(t.Context(), w.acme, w.general, said.ID, w.bo); err != nil {
		t.Errorf("the computer's owner deletes it: %v", err)
	}
	w.expectWrite("a deleted comment doesn't come back", w.writes(run, 1, comment, "", mention), "done")
}

func TestAnAgentWritesOnlyWhereEveryoneSeesItsTicket(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	inside := w.works(w.projectIn("SEC", w.secret), w.ticketIn(w.text("SELECT id::text FROM projects WHERE prefix = 'SEC'"), "One"))
	w.expectWrite("inside one private channel", w.writes(inside, 1, comment, "", "Hello"), "done")
	w.expectWrite("inside one private channel", w.writes(inside, 2, createTicket, "Two", ""), "done SEC-2")
	w.exec("DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2", w.secret, w.bo)
	w.expectWrite("the owner has left the channel", w.writes(inside, 3, comment, "", "Hello"), "not-available")
	w.expectWrite("the owner has left the channel", w.writes(inside, 4, createTicket, "Three", ""), "not-available")
	w.expectWrite("only the first two", w.written(), "1 1")
	w.end(inside, Result{State: Finished})

	// The project is open to everyone, but after the start the ticket's thread becomes private.
	mixed := w.ticketIn(w.app, "Mixed")
	between := w.works(w.app, mixed)
	w.exec("UPDATE messages SET channel_id = $2 WHERE id = (SELECT thread_id FROM tickets WHERE id = $1)", mixed, w.other)
	w.expectWrite("a comment", w.writes(between, 1, comment, "", "Hello"), "not-available")
	w.expectWrite("a ticket would tell everyone", w.writes(between, 2, createTicket, "Two", ""), "not-available")
	w.expectWrite("nothing more", w.written(), "1 1")
}

func TestOnlyAWorkingRunWithAYesWrites(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	for name, wrong := range map[string]Lookup{
		"an empty comment":         {Number: 1, Kind: comment, About: "", Text: " \n"},
		"a long comment":           {Number: 1, Kind: comment, About: "", Text: strings.Repeat("ä", commentLength+1)},
		"a comment for another":    {Number: 1, Kind: comment, About: "APP-9", Text: "Hello"},
		"a ticket without a title": {Number: 1, Kind: createTicket, About: " ", Text: "Hello"},
		"a search with a text":     {Number: 1, Kind: searchMessages, About: "zebra", Text: "Hello"},
	} {
		if _, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, wrong); !errors.Is(err, ErrInvalidLookup) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.runs.LookUp(t.Context(), w.computer(w.ana), run.ID, Lookup{Number: 1, Kind: comment, Text: "Hello"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another computer: %v", err)
	}
	no, yes := false, true
	if _, err := w.agents.Change(t.Context(), w.acme, w.bo, w.claude, agents.Change{WorkspaceTools: &no}); err != nil {
		t.Fatal(err)
	}
	w.expectWrite("switched off", w.writes(run, 1, comment, "", "Hello"), "not-available")
	if _, err := w.agents.Change(t.Context(), w.acme, w.bo, w.claude, agents.Change{WorkspaceTools: &yes}); err != nil {
		t.Fatal(err)
	}
	w.end(run, Result{State: Finished})
	if _, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, Lookup{Number: 2, Kind: createTicket, About: "Two"}); !errors.Is(err, ErrOver) {
		t.Errorf("after the end: %v", err)
	}
	w.expectWrite("nothing", w.written(), "0 0")
}

func TestAnAgentWritesOnlySoMuch(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	const tries = 16
	got := make([]string, 2*tries)
	var all sync.WaitGroup
	for i := range tries {
		all.Go(func() { got[2*i] = w.writes(run, 100+i, comment, "", "Hello") })
		all.Go(func() { got[2*i+1] = strings.Fields(w.writes(run, 200+i/2*2, createTicket, "Two", "") + " -")[0] })
	}
	all.Wait()
	for i := range 20 {
		w.writes(run, 300+i, createTicket, "Two", "")
	}
	w.expectWrite("all at once: "+strings.Join(got, ","), w.written(), "5 10")
	w.expectWrite("reading still works", w.asks(run, 400, readTicket, "APP-1"), "done | APP-1")
}

// People change things in the same thread and project while the agent writes. Nothing waits forever.
func TestWritingWhilePeopleChangeThings(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	ticketID := w.ticketIn(w.app, "One")
	run := w.works(w.app, ticketID)
	chat := messages.New(w.pool, w.log)
	first := w.text("SELECT thread_id::text FROM tickets WHERE id = $1", ticketID)
	var all sync.WaitGroup
	for i := range 5 {
		all.Go(func() { w.expectWrite("a comment", w.writes(run, 1+i, comment, "", "Hello"), "done") })
		all.Go(func() {
			if got := w.writes(run, 11+i, createTicket, "Two", ""); !strings.HasPrefix(got, "done") {
				t.Error(got)
			}
		})
		all.Go(func() {
			if _, err := w.tickets.Create(t.Context(), w.acme, w.bo, w.app, newID(), "By Bo", "", tickets.Backlog); err != nil {
				t.Error(err)
			}
		})
		all.Go(func() {
			if _, err := chat.SendReply(t.Context(), w.acme, w.general, w.ana, first, newID(), "Hi", false); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	w.expectWrite("all of it", w.written(), "5 5")
}
