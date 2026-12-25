package runs

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/agents"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/tickets"
)

// curious is a world where Claude may look things up, with the real rules for who sees what. Bo and Ana are
// in two private channels, "secret" and "other", and talk to each other.
type curious struct {
	*world
	general, secret, other, direct string
}

func newCurious(t *testing.T) *curious {
	t.Helper()
	w := &curious{world: newWorld(t)}
	w.runs.rights = tickets.Rights{}
	yes := true
	changed, err := w.agents.Change(t.Context(), w.acme, w.bo, w.claude, agents.Change{WorkspaceTools: &yes})
	if err != nil || !changed.WorkspaceTools {
		t.Fatal(changed, err)
	}
	w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)
	w.general = w.text("SELECT id::text FROM channels WHERE workspace_id = $1", w.acme)
	w.exec("INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3), ($1, $2, $4) ON CONFLICT DO NOTHING", w.acme, w.general, w.ana, w.bo)
	w.secret, w.other = w.private("secret"), w.private("other")
	w.direct = w.private("")
	return w
}

// private makes a private channel with Ana and Bo. Without a name, it's a conversation.
func (w *curious) private(name string) string {
	w.t.Helper()
	var id string
	if name == "" {
		id = w.text("INSERT INTO channels (id, workspace_id, name, private, direct_key) VALUES (gen_random_uuid(), $1, '', true, 'ana bo') RETURNING id::text", w.acme)
	} else {
		id = w.text("INSERT INTO channels (id, workspace_id, name, private) VALUES (gen_random_uuid(), $1, $2, true) RETURNING id::text", w.acme, name)
	}
	w.exec("INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3), ($1, $2, $4)", w.acme, id, w.ana, w.bo)
	return id
}

func (w *curious) message(channelID, text string) string {
	w.t.Helper()
	sent, err := messages.New(w.pool, w.log).Send(w.t.Context(), w.acme, channelID, w.bo, newID(), text)
	if err != nil {
		w.t.Fatal(err)
	}
	return sent.ID
}

func (w *curious) projectIn(prefix, homeID string) string {
	w.t.Helper()
	made, err := projects.New(w.pool, w.log).Create(w.t.Context(), w.acme, w.ana, newID(), prefix, prefix, homeID)
	if err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

func (w *curious) ticketIn(projectID, title string) string {
	w.t.Helper()
	made, err := w.tickets.Create(w.t.Context(), w.acme, w.ana, projectID, newID(), title, "About zebras", tickets.Todo)
	if err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

// works starts a run of Ana on a ticket, with the yes that she is asked for, and lets the laptop take it.
func (w *curious) works(projectID, ticketID string) Run {
	w.t.Helper()
	w.approve(w.laptop)
	asked, err := w.runs.Preview(w.t.Context(), w.acme, w.ana, ticketID, w.claude, "", nil)
	if err != nil {
		w.t.Fatal(err)
	}
	err = w.change(w.ana, func(tx pgx.Tx) error {
		_, err := w.runs.Start(w.t.Context(), tx, Order{w.acme, ticketID, projectID, w.claude, w.ana, &asked.Yes})
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	taking := w.taking()
	taking.Projects = []string{projectID}
	run, err := w.runs.Take(w.t.Context(), w.laptop, taking)
	if err != nil || run == nil {
		w.t.Fatal(run, err)
	}
	return *run
}

// asks returns the answer as one line: the state, then the texts of messages and the names of tickets.
func (w *curious) asks(run Run, number int, kind, about string) string {
	w.t.Helper()
	answer, err := w.runs.LookUp(w.t.Context(), w.laptop, run.ID, Lookup{Number: number, Kind: kind, About: about})
	if err != nil {
		return "error: " + err.Error()
	}
	line := []string{string(answer.State)}
	for _, one := range answer.Messages {
		line = append(line, one.Text)
	}
	for _, one := range answer.Tickets {
		line = append(line, one.Name)
	}
	if answer.More {
		line = append(line, "more")
	}
	return strings.Join(line, " | ")
}

func (w *curious) expectAnswer(run Run, number int, kind, about, want string) {
	w.t.Helper()
	if got := w.asks(run, number, kind, about); got != want {
		w.t.Errorf("%s %q: got %q, want %q", kind, about, got, want)
	}
}

func TestAnAgentReadsOnlyWhatEveryoneWithItsTicketSees(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	open := w.message(w.general, "zebra in public")
	hidden := map[string]string{}
	for name, channelID := range map[string]string{"secret": w.secret, "other": w.other, "direct": w.direct} {
		hidden[name] = w.message(channelID, "zebra in "+name)
	}
	sec, oth := w.projectIn("SEC", w.secret), w.projectIn("OTH", w.other)
	first := w.ticketIn(w.app, "A public one")
	mine := w.ticketIn(sec, "A secret one")
	w.ticketIn(oth, "Another secret one")

	run := w.works(w.app, first)
	w.expectAnswer(run, 1, searchMessages, "zebra", "done | zebra in public")
	w.expectAnswer(run, 2, searchTickets, "zebras", "done | APP-1")
	w.expectAnswer(run, 3, searchTickets, "SEC-1", "done")
	w.expectAnswer(run, 4, readTicket, "SEC-1", "not-available")
	w.expectAnswer(run, 5, readTicket, "SEC-99", "not-available")
	w.expectAnswer(run, 6, readTicket, "app-1", "done | APP-1")
	w.expectAnswer(run, 7, readThread, open, "done | zebra in public")
	for i, id := range []string{hidden["secret"], hidden["other"], hidden["direct"], newID(), "nothing"} {
		w.expectAnswer(run, 8+i, readThread, id, "not-available")
	}
	w.end(run, Result{State: Finished})

	// A ticket in a private channel comes with that channel, but with no other one.
	run = w.works(sec, mine)
	w.expectAnswer(run, 1, searchMessages, "zebra", "done | zebra in secret | zebra in public")
	w.expectAnswer(run, 2, searchTickets, "zebras", "done | SEC-1 | APP-1")
	w.expectAnswer(run, 3, readThread, hidden["secret"], "done | zebra in secret")
	w.expectAnswer(run, 4, readThread, hidden["other"], "not-available")
	w.expectAnswer(run, 5, readThread, hidden["direct"], "not-available")
	w.expectAnswer(run, 6, readTicket, "OTH-1", "not-available")

	// Ana started it. As soon as she has left, it reads nothing more, not even what is public.
	w.exec("DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2", w.secret, w.ana)
	w.expectAnswer(run, 7, searchMessages, "zebra", "not-available")
	w.exec("INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3)", w.acme, w.secret, w.ana)
	w.expectAnswer(run, 8, readThread, hidden["secret"], "done | zebra in secret")
	// The same for Bo, because it's his computer.
	w.exec("DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2", w.secret, w.bo)
	w.expectAnswer(run, 9, searchMessages, "zebra", "not-available")
}

func TestATicketBetweenTwoChannelsReadsNothing(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	town := w.text("INSERT INTO channels (id, workspace_id, name) VALUES (gen_random_uuid(), $1, 'town') RETURNING id::text", w.acme)
	w.exec("INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3), ($1, $2, $4)", w.acme, town, w.ana, w.bo)
	project := w.projectIn("TWN", town)
	ticketID := w.ticketIn(project, "Talked about elsewhere")
	w.exec("UPDATE messages SET channel_id = $1 WHERE id = (SELECT thread_id FROM tickets WHERE id = $2)", w.general, ticketID)
	run := w.works(project, ticketID)
	w.message(w.general, "zebra")
	w.expectAnswer(run, 1, searchMessages, "zebra", "done | zebra")
	// Now everyone can read the thread, but not the ticket.
	w.exec("UPDATE channels SET private = true WHERE id = $1", town)
	w.expectAnswer(run, 2, searchMessages, "zebra", "not-available")
	if asked, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticketID, w.claude, "", nil); err != nil || asked.Workspace {
		t.Errorf("it's offered: %v, %v", asked.Workspace, err)
	}
}

func TestOnlyAWorkingRunWithAYesLooksThingsUp(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	w.message(w.general, "zebra")
	switchTo := func(on bool) {
		if _, err := w.agents.Change(t.Context(), w.acme, w.bo, w.claude, agents.Change{WorkspaceTools: &on}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.agents.Change(t.Context(), w.acme, w.ana, w.claude, agents.Change{WorkspaceTools: new(bool)}); !errors.Is(err, agents.ErrNotYours) {
		t.Errorf("Ana switches it: %v", err)
	}
	// A yes from before the switch isn't a yes to this.
	ticketID := w.ticketIn(w.app, "One")
	if _, err := w.start(ticketID, w.claude, w.ana); !errors.Is(err, ErrNeedsYes) {
		t.Errorf("an old yes: %v", err)
	}
	run := w.works(w.app, ticketID)
	w.expectAnswer(run, 1, searchMessages, "zebra", "done | zebra")
	switchTo(false)
	w.expectAnswer(run, 2, searchMessages, "zebra", "not-available")
	switchTo(true)
	w.exec("DELETE FROM agent_users WHERE agent_id = $1", w.claude)
	w.expectAnswer(run, 3, searchMessages, "zebra", "not-available")
	w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)

	refused := func(what string, want error, runID string, lookup Lookup) {
		t.Helper()
		if answer, err := w.runs.LookUp(t.Context(), w.laptop, runID, lookup); !errors.Is(err, want) || answer.State != "" {
			t.Errorf("%s: %+v, %v", what, answer, err)
		}
	}
	good := Lookup{Number: 4, Kind: searchMessages, About: "zebra"}
	if _, err := w.runs.LookUp(t.Context(), w.computer(w.bo), run.ID, good); !errors.Is(err, ErrNotFound) {
		t.Errorf("another computer: %v", err)
	}
	refused("no such run", ErrNotFound, newID(), good)
	refused("no ID", ErrNotFound, "x", good)
	for _, bad := range []Lookup{{Number: 0, Kind: searchMessages, About: "a"}, {Number: 4, Kind: "invite", About: "a"}, {Number: 4, Kind: searchMessages, About: " "}, {Number: 4, Kind: searchMessages, About: strings.Repeat("a", 201)}, {Number: 1, Kind: searchTickets, About: "zebra"}} {
		refused(fmt.Sprint(bad), ErrInvalidLookup, run.ID, bad)
	}
	if _, err := w.stop(t.Context(), w.ana, run.ID); err != nil {
		t.Fatal(err)
	}
	refused("asked to stop", ErrOver, run.ID, good)
	w.end(run, Result{State: Stopped})
	refused("ended", ErrOver, run.ID, good)

	// Without the switch at the start, switching it on later opens nothing.
	switchTo(false)
	run = w.works(w.app, w.ticketIn(w.app, "Two"))
	switchTo(true)
	refused("no yes to it", ErrOver, run.ID, good)
}

func TestTheLimitCountsEveryRequestOnce(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	w.message(w.general, "zebra")
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	w.exec(`INSERT INTO run_requests (workspace_id, run_id, number, kind, about) SELECT $1, $2, n, 'read-ticket', 'SEC-1' FROM generate_series(1, $3) AS n`, w.acme, run.ID, mostLookups-2)
	w.expectAnswer(run, 200, searchMessages, "zebra", "done | zebra")
	w.expectAnswer(run, 200, searchMessages, "zebra", "done | zebra") // the first answer got lost
	var all sync.WaitGroup
	got := make([]string, 8)
	for i := range got {
		all.Go(func() { got[i] = w.asks(run, 300+i, searchMessages, "zebra") })
	}
	all.Wait()
	if line := strings.Join(got, ","); strings.Count(line, "done") != 1 || strings.Count(line, "limit") != 7 {
		t.Errorf("eight at once for the last one: %s", line)
	}
	if n := w.text("SELECT count(*)::text FROM run_requests WHERE run_id = $1", run.ID); n != "100" {
		t.Errorf("%s requests are saved", n)
	}
}

func TestPeopleSeeWhatAnAgentLookedUp(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	sec := w.projectIn("SEC", w.secret)
	ticketID := w.ticketIn(sec, "One")
	long := w.message(w.secret, "<@person:"+w.ana+"> "+strings.Repeat("ä", foundLimit))
	if asked, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticketID, w.claude, "", nil); err != nil || !asked.Workspace || asked.PrivateChannel != "secret" {
		t.Errorf("the question: %v, %q, %v", asked.Workspace, asked.PrivateChannel, err)
	}
	run := w.works(sec, ticketID)
	answer, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, Lookup{Number: 1, Kind: searchMessages, About: "ana"})
	if err != nil || answer.State != Done {
		t.Fatal(answer, err)
	}
	thread, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, Lookup{Number: 2, Kind: readThread, About: long})
	if err != nil || len(thread.Messages) != 1 || !strings.HasPrefix(thread.Messages[0].Text, "@Ana ä") || thread.Messages[0].Author != "Bo" || thread.Messages[0].Channel != "secret" {
		t.Errorf("%+v, %v", thread, err)
	}
	w.exec("UPDATE tickets SET description = $2 WHERE id = $1", ticketID, "Ask <@person:"+w.ana+">")
	read, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, Lookup{Number: 3, Kind: readTicket, About: "SEC-1"})
	if err != nil || len(read.Tickets) != 1 || read.Tickets[0].Description != "Ask @Ana" || read.Tickets[0].Assignee != "" {
		t.Errorf("%+v, %v", read, err)
	}
	w.expectAnswer(run, 4, readTicket, "OTH-7", "not-available")

	list, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.bo, run.ID)
	if err != nil || len(list) != 4 {
		t.Fatal(list, err)
	}
	if one := list[1]; one.ChannelID != w.secret || one.ChannelName != "secret" || one.ThreadID != long || one.Found != 1 || !one.Done {
		t.Errorf("the thread: %+v", one)
	}
	if one := list[2]; one.TicketName != "SEC-1" || one.ProjectID != sec || one.TicketID != ticketID {
		t.Errorf("the ticket: %+v", one)
	}
	if one := list[3]; one.Done || one.About != "OTH-7" || one.TicketName != "" {
		t.Errorf("the refused one: %+v", one)
	}
	w.exec("DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2", w.secret, w.bo)
	if _, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.bo, run.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Bo has left: %v", err)
	}
	w.end(run, Result{State: Finished})
	w.exec("UPDATE runs SET ended_at = now() - interval '91 days' WHERE id = $1", run.ID)
	if err := w.runs.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if list, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.ana, run.ID); err != nil || len(list) != 0 {
		t.Errorf("after 90 days: %v, %v", list, err)
	}
}

func TestALongMessageIsCutInASearch(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	w.message(w.general, "zebra "+strings.Repeat("ä", foundLimit))
	for range mostFound {
		w.message(w.general, "zebra")
	}
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	answer, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, Lookup{Number: 1, Kind: searchMessages, About: "zebra"})
	if err != nil || len(answer.Messages) != mostFound || !answer.More {
		t.Fatalf("%d messages, more %v, %v", len(answer.Messages), answer.More, err)
	}
	answer, err = w.runs.LookUp(t.Context(), w.laptop, run.ID, Lookup{Number: 2, Kind: searchMessages, About: "zebra ä"})
	if err != nil || len(answer.Messages) != 1 || !answer.Messages[0].Cut || len([]rune(answer.Messages[0].Text)) != foundLimit {
		t.Errorf("%+v, %v", answer, err)
	}
}

func TestAskingAgainNeverHidesWhatWasRead(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	w.expectAnswer(run, 1, readTicket, "APP-1", "done | APP-1")
	w.exec("DELETE FROM agent_users WHERE agent_id = $1", w.claude) // Ana may not use it any more
	w.expectAnswer(run, 1, readTicket, "APP-1", "not-available")
	list, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.bo, run.ID)
	if err != nil || len(list) != 1 || !list[0].Done || list[0].Found != 1 || list[0].TicketName != "APP-1" {
		t.Errorf("the list: %+v, %v", list, err)
	}
}
