package tickets_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/tickets"
)

// say sends a message to a channel, and returns it as a thread without replies.
func (s setup) say(t *testing.T, channel, person, text string) tickets.Thread {
	t.Helper()
	id := newID()
	if _, err := s.messages.Send(t.Context(), s.acme, channel, person, id, text); err != nil {
		t.Fatal(err)
	}
	return tickets.Thread{ChannelID: channel, MessageID: id}
}

func (s setup) from(t *testing.T, person, project string, thread tickets.Thread) (tickets.Ticket, error) {
	t.Helper()
	return s.CreateNew(t.Context(), s.acme, person, project, tickets.NewTicket{ID: newID(), Title: "From a thread", Thread: &thread})
}

// open is a project at home in #general, which everyone sees.
func (s setup) open(t *testing.T) (project, general string) {
	t.Helper()
	general = s.general(t)
	created, err := s.projects.Create(t.Context(), s.acme, s.ana, newID(), "Open", "OPEN", general)
	if err != nil {
		t.Fatal(err)
	}
	return created.ID, general
}

func (s setup) makePrivate(t *testing.T, channel string) {
	t.Helper()
	if _, err := s.channels.MakePrivate(t.Context(), s.acme, channel, s.ana); err != nil {
		t.Fatal(err)
	}
}

func TestATicketFromAThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, _ := s.open(t)
	thread := s.say(t, s.app, s.ana, "Login fails")
	id := newID()
	create := func(person, project string, thread tickets.Thread) (tickets.Ticket, error) {
		return s.CreateNew(t.Context(), s.acme, person, project, tickets.NewTicket{ID: id, Title: "Login fails", Description: "In Safari", Thread: &thread})
	}
	// Bo isn't in #app, and the project's home is another public channel.
	ticket, err := create(s.bo, open, thread)
	if err != nil || ticket.Number != 1 || ticket.ProjectID != open || ticket.ChannelID != s.app || ticket.ThreadID != thread.MessageID || ticket.Status != tickets.Todo {
		t.Fatalf("%+v %v", ticket, err)
	}
	if again, err := create(s.bo, open, thread); err != nil || again != ticket { // because the answer got lost
		t.Errorf("%+v %v", again, err)
	}
	if _, err := create(s.bo, open, s.say(t, s.app, s.ana, "Another")); !errors.Is(err, tickets.ErrIDTaken) {
		t.Errorf("the same ID for another thread: %v", err)
	}
	replies, err := s.messages.Replies(t.Context(), s.acme, s.app, s.ana, thread.MessageID, 0)
	if err != nil || len(replies.Messages) != 1 || replies.Messages[0].Text != "bo created OPEN-1" || !replies.Messages[0].Notice {
		t.Errorf("%+v %v", replies, err)
	}
	if _, err := s.from(t, s.ana, s.web, thread); !errors.Is(err, tickets.ErrHasTicket) {
		t.Errorf("a second one, in another project: %v", err)
	}
	if taken, found, err := s.OfThread(t.Context(), s.acme, s.ana, thread); err != nil || !taken || found == nil || *found != ticket {
		t.Errorf("%v %+v %v", taken, found, err)
	}
	// Deleting the message only empties it, so the ticket keeps its thread.
	if err := s.messages.Delete(t.Context(), s.acme, s.app, thread.MessageID, s.ana); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(t.Context(), s.acme, ticket.ID, s.ana); err != nil || got != ticket {
		t.Errorf("after deleting the message: %+v %v", got, err)
	}
}

func TestThreadsThatCantBecomeTickets(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, general := s.open(t)
	hidden, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "secret")
	if err != nil {
		t.Fatal(err)
	}
	inside, err := s.projects.Create(t.Context(), s.acme, s.ana, newID(), "Secret", "SEC", hidden.ID)
	if err != nil {
		t.Fatal(err)
	}
	private, public := s.say(t, hidden.ID, s.ana, "hush"), s.say(t, general, s.ana, "for all")
	reply, gone, answered := newID(), s.say(t, general, s.ana, "gone"), s.say(t, general, s.ana, "gone, with a reply")
	_, err1 := s.messages.SendReply(t.Context(), s.acme, general, s.ana, public.MessageID, reply, "a reply", false)
	_, err2 := s.messages.SendReply(t.Context(), s.acme, general, s.ana, answered.MessageID, newID(), "a reply", false)
	err3 := s.messages.Delete(t.Context(), s.acme, general, gone.MessageID, s.ana)
	err4 := s.messages.Delete(t.Context(), s.acme, general, answered.MessageID, s.ana)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		t.Fatal(err)
	}
	talk, err := s.channels.StartDirect(t.Context(), s.acme, s.ana, []string{s.bo})
	if err != nil {
		t.Fatal(err)
	}
	between := s.say(t, talk.ID, s.ana, "just us")
	before := s.recorded(t)
	for name, try := range map[string]struct {
		person, project string
		thread          tickets.Thread
		want            error
	}{
		"a private thread in an open project": {s.ana, open, private, tickets.ErrOtherPeople},
		"an open thread in a private project": {s.ana, inside.ID, public, tickets.ErrOtherPeople},
		"a thread that Bo can't see":          {s.bo, open, private, channels.ErrNotFound},
		"a project that Bo can't see":         {s.bo, inside.ID, public, projects.ErrNotFound},
		"a direct message":                    {s.ana, open, between, channels.ErrDirect},
		"a reply":                             {s.ana, open, tickets.Thread{ChannelID: general, MessageID: reply}, messages.ErrIsReply},
		"a deleted message":                   {s.ana, open, gone, messages.ErrNotFound},
		"a deleted message with a reply":      {s.ana, open, answered, messages.ErrNotFound},
		"a message of another channel":        {s.ana, open, tickets.Thread{ChannelID: s.app, MessageID: public.MessageID}, messages.ErrNotFound},
		"a hidden message in an open channel": {s.bo, open, tickets.Thread{ChannelID: general, MessageID: private.MessageID}, messages.ErrNotFound},
		"something that isn't an ID":          {s.ana, open, tickets.Thread{ChannelID: "x", MessageID: "x"}, channels.ErrNotFound},
		"a message that isn't an ID":          {s.ana, open, tickets.Thread{ChannelID: general, MessageID: "x"}, messages.ErrNotFound},
	} {
		if got, err := s.from(t, try.person, try.project, try.thread); !errors.Is(err, try.want) || got != (tickets.Ticket{}) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	for name, thread := range map[string]tickets.Thread{
		"hidden": private, "a reply": {ChannelID: general, MessageID: reply}, "hidden, with an open channel": {ChannelID: general, MessageID: private.MessageID}, "no ID": {ChannelID: "x", MessageID: "x"},
	} {
		if taken, ticket, err := s.OfThread(t.Context(), s.acme, s.bo, thread); !errors.Is(err, messages.ErrNotFound) || taken || ticket != nil {
			t.Errorf("the ticket of a thread, %s: %v %+v %v", name, taken, ticket, err)
		}
	}
	if after := s.recorded(t); after != before {
		t.Errorf("%d changes, before %d", after, before)
	}
	// Only the channel's own projects fit.
	if got, err := s.from(t, s.ana, inside.ID, private); err != nil || got.Number != 1 {
		t.Errorf("in its own project: %+v %v", got, err)
	}
	// An archived channel changes nothing any more, whichever of the two it is.
	thread := s.say(t, s.app, s.ana, "in #app")
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	for _, try := range []struct {
		project string
		thread  tickets.Thread
	}{{open, thread}, {s.web, public}} {
		if _, err := s.from(t, s.ana, try.project, try.thread); !errors.Is(err, channels.ErrArchived) {
			t.Errorf("archived: %v", err)
		}
	}
}

// A ticket has two channels here. Each of them can become private later, and then Bo must lose the ticket.
func TestATicketNeedsBothChannels(t *testing.T) {
	t.Parallel()
	for name, homeIsHidden := range map[string]bool{"the project's home becomes private": true, "the thread's channel becomes private": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := setUp(t)
			project, general := s.open(t)
			thread := s.say(t, s.app, s.ana, "Login fails")
			if homeIsHidden {
				project, thread = s.web, s.say(t, general, s.ana, "Login fails")
			}
			ticket, err := s.from(t, s.ana, project, thread)
			if err != nil {
				t.Fatal(err)
			}
			s.change(t, s.ana, ticket.ID, tickets.Changes{AssigneeID: &s.bo}) // Bo still sees both
			s.change(t, s.ana, ticket.ID, tickets.Changes{AssigneeID: to("")})
			s.makePrivate(t, s.app)

			_, getErr := s.Get(t.Context(), s.acme, ticket.ID, s.bo)
			_, changeErr := s.Change(t.Context(), s.acme, ticket.ID, s.bo, tickets.Changes{Title: to("x")})
			if !errors.Is(getErr, tickets.ErrNotFound) || !errors.Is(changeErr, tickets.ErrNotFound) {
				t.Errorf("get: %v, change: %v", getErr, changeErr)
			}
			if _, err := s.Change(t.Context(), s.acme, ticket.ID, s.ana, tickets.Changes{AssigneeID: &s.bo}); !errors.Is(err, tickets.ErrInvalidAssignee) {
				t.Errorf("given to Bo: %v", err)
			}
			taken, found, err := s.OfThread(t.Context(), s.acme, s.bo, thread)
			if homeIsHidden { // Bo still talks in the thread, and learns only that there is a ticket
				if err != nil || !taken || found != nil {
					t.Errorf("%v %+v %v", taken, found, err)
				}
				open, err := s.projects.Create(t.Context(), s.acme, s.bo, newID(), "Bo", "BO", general)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.from(t, s.bo, open.ID, thread); !errors.Is(err, tickets.ErrHasTicket) {
					t.Errorf("a second one: %v", err)
				}
			} else {
				if !errors.Is(err, messages.ErrNotFound) || taken || found != nil {
					t.Errorf("%v %+v %v", taken, found, err)
				}
				if list, err := s.List(t.Context(), s.acme, project, s.bo); err != nil || len(list) != 0 {
					t.Errorf("%+v %v", list, err)
				}
			}
			if got, err := s.Get(t.Context(), s.acme, ticket.ID, s.ana); err != nil || got.ID != ticket.ID {
				t.Errorf("Ana: %+v %v", got, err)
			}
		})
	}
}

// Someone else is faster by a moment. The ticket waits for them, and then must notice what they did.
func TestWhatHappensWhileATicketWaits(t *testing.T) {
	t.Parallel()
	for name, try := range map[string]struct {
		sql  string
		args func(s setup, thread tickets.Thread) []any
		want error
	}{
		"the thread's channel becomes private": {"UPDATE channels SET private = true WHERE id = $1",
			func(s setup, _ tickets.Thread) []any { return []any{s.app} }, tickets.ErrOtherPeople},
		"the message is deleted": {"UPDATE messages SET text = '', deleted_at = now() WHERE id = $1",
			func(_ setup, thread tickets.Thread) []any { return []any{thread.MessageID} }, messages.ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := setUp(t)
			project, _ := s.open(t)
			thread := s.say(t, s.app, s.ana, "Login fails")
			if _, err := s.messages.SendReply(t.Context(), s.acme, s.app, s.ana, thread.MessageID, newID(), "a reply", false); err != nil {
				t.Fatal(err)
			}
			faster, err := s.pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer faster.Rollback(t.Context())
			if _, err := faster.Exec(t.Context(), try.sql, try.args(s, thread)...); err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			go func() {
				_, err := s.from(t, s.ana, project, thread)
				result <- err
			}()
			s.someoneWaits(t)
			if _, err := faster.Exec(t.Context(), "SELECT 1 FROM projects WHERE id = $1 FOR UPDATE NOWAIT", project); err != nil {
				t.Errorf("the project is already locked: %v", err)
			}
			if err := faster.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-result; !errors.Is(err, try.want) {
				t.Errorf("%v, want %v", err, try.want)
			}
		})
	}
}

func TestManyWantOneThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, _ := s.open(t)
	thread := s.say(t, s.app, s.ana, "Login fails")
	var created atomic.Int32
	var all sync.WaitGroup
	for n := range 20 {
		all.Go(func() {
			_, err := s.from(t, []string{s.ana, s.bo}[n%2], []string{open, s.web}[n/2%2], thread)
			if err == nil {
				created.Add(1)
			} else if !errors.Is(err, tickets.ErrHasTicket) {
				t.Error(err)
			}
		})
	}
	all.Wait()
	var numbers int
	if err := s.pool.QueryRow(t.Context(), "SELECT sum(last_ticket) FROM projects").Scan(&numbers); err != nil {
		t.Fatal(err)
	}
	if created.Load() != 1 || numbers != 1 {
		t.Errorf("%d tickets, and %d numbers taken", created.Load(), numbers)
	}
}
