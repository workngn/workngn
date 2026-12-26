package tickets_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"workbench/internal/inbox"
	"workbench/internal/tickets"
)

// inbox returns the lines of a person's open items about tickets, newest first.
func (s setup) inbox(t *testing.T, person string) string {
	t.Helper()
	page, err := s.messages.Inbox(t.Context(), s.acme, person, false, "")
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, item := range page.Items {
		if item.Kind == "ticket_assigned" {
			all = append(all, item.Text)
		}
	}
	return strings.Join(all, "|")
}

func (s setup) give(t *testing.T, by, ticket, to string) {
	t.Helper()
	s.change(t, by, ticket, tickets.Changes{AssigneeID: &to})
}

func TestAnAssignmentReachesTheInbox(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first, second := s.create(t, s.ana, "Login fails"), s.create(t, s.ana, "Search is slow")
	want := func(when, anas, bos string) {
		t.Helper()
		if ana, bo := s.inbox(t, s.ana), s.inbox(t, s.bo); ana != anas || bo != bos {
			t.Errorf("%s: Ana has %q, Bo has %q", when, ana, bo)
		}
	}
	s.give(t, s.ana, first.ID, s.bo)
	want("given to Bo", "", "ana assigned WEB-1 to you")
	page, err := s.messages.Inbox(t.Context(), s.acme, s.bo, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if item := page.Items[0]; item.About != s.web+"/"+first.ID || item.ChannelID != s.app {
		t.Errorf("%+v", item)
	}
	s.give(t, s.ana, first.ID, s.bo) // again, which changes nothing
	s.change(t, s.ana, first.ID, tickets.Changes{Status: to(tickets.InProgress)})
	want("another change", "", "ana assigned WEB-1 to you")
	for _, finished := range []tickets.Status{tickets.Done, tickets.Cancelled} {
		s.give(t, s.ana, second.ID, s.bo)
		want("and the second", "", "ana assigned WEB-2 to you|ana assigned WEB-1 to you")
		s.change(t, s.ana, second.ID, tickets.Changes{Status: &finished})
		want("finished while Bo was away", "", "ana assigned WEB-1 to you") // it doesn't wait for him any more
		s.give(t, s.ana, second.ID, "")
		s.change(t, s.ana, second.ID, tickets.Changes{Status: to(tickets.Todo)})
	}
	s.give(t, s.bo, second.ID, s.bo)
	want("Bo took one", "", "ana assigned WEB-1 to you")
	s.give(t, s.bo, first.ID, s.ana)
	want("Bo gave it back", "bo assigned WEB-1 to you", "")
	s.give(t, s.bo, first.ID, "")
	want("nobody's", "", "")

	// What Bo has marked as done stays done. A new assignment is new.
	s.give(t, s.ana, first.ID, s.bo)
	page, err = s.messages.Inbox(t.Context(), s.acme, s.bo, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.messages.SetDone(t.Context(), s.acme, s.bo, page.Items[0].ID, true); err != nil {
		t.Fatal(err)
	}
	s.give(t, s.ana, first.ID, "")
	want("done and taken back", "", "")
	s.give(t, s.ana, first.ID, s.bo)
	want("given again", "", "ana assigned WEB-1 to you")
}

// A ticket can be about two channels. Losing either one ends the item, also for good if the person comes back.
func TestLosingAChannelEndsTheAssignment(t *testing.T) {
	t.Parallel()
	for name, homeIsHidden := range map[string]bool{"the project's home": true, "the thread's channel": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := setUp(t)
			project, general := s.open(t)
			thread := s.say(t, s.app, s.ana, "x")
			if homeIsHidden {
				project, thread = s.web, s.say(t, general, s.ana, "x")
			}
			ticket, err := s.from(t, s.ana, project, thread)
			if err != nil {
				t.Fatal(err)
			}
			s.give(t, s.ana, ticket.ID, s.bo)
			if s.inbox(t, s.bo) == "" {
				t.Fatal("Bo wasn't told")
			}
			s.makePrivate(t, s.app)
			if got := s.inbox(t, s.bo); got != "" {
				t.Errorf("Bo still has %q", got)
			}
			if err := s.messages.AddPerson(t.Context(), s.acme, s.app, s.ana, s.bo); err != nil {
				t.Fatal(err)
			}
			if got := s.inbox(t, s.bo); got != "" {
				t.Errorf("back in the channel, Bo has %q", got)
			}
		})
	}
}

// Reading asks the rule again, also for the second channel. So an item can't show more than the ticket does.
func TestAnItemAboutAHiddenTicketIsntShown(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, _ := s.open(t)
	ticket, err := s.from(t, s.ana, open, s.say(t, s.app, s.ana, "x"))
	if err != nil {
		t.Fatal(err)
	}
	s.give(t, s.ana, ticket.ID, s.bo)
	s.exec(t, "UPDATE channels SET private = true WHERE id = '"+s.app+"'") // nothing ended the item
	if got := s.inbox(t, s.bo); got != "" {
		t.Errorf("Bo has %q", got)
	}
	// Even a line that was read a moment earlier gets no title.
	for person, want := range map[string]string{s.ana: "line: " + ticket.Title, s.bo: "line"} {
		item := inbox.Item{Kind: "ticket_assigned", About: ticket.ProjectID + "/" + ticket.ID, Text: "line"}
		if err := s.WithTitles(t.Context(), s.acme, person, []*inbox.Item{&item}); err != nil || item.Text != want {
			t.Errorf("got %q, %v; want %q", item.Text, err, want)
		}
		// Two runs of one ticket are two items, and each gets the title.
		runs := []*inbox.Item{{Kind: tickets.RunEnded, About: item.About + "/1", Text: "line"}, {Kind: tickets.RunEnded, About: item.About + "/2", Text: "line"}}
		if err := s.WithTitles(t.Context(), s.acme, person, runs); err != nil || runs[0].Text != want || runs[1].Text != want {
			t.Errorf("got %q and %q, %v; want %q", runs[0].Text, runs[1].Text, err, want)
		}
	}
}

// One person gives Bo the ticket while another hides its channel. Bo must never keep the item.
func TestAssigningWhileTheChannelIsHidden(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, _ := s.open(t)
	for range 10 {
		channel, err := s.channels.Create(t.Context(), s.acme, s.ana, "c"+newID()[:8])
		if err != nil {
			t.Fatal(err)
		}
		ticket, err := s.from(t, s.ana, open, s.say(t, channel.ID, s.ana, "x"))
		if err != nil {
			t.Fatal(err)
		}
		var both sync.WaitGroup
		both.Go(func() {
			_, _ = s.Change(t.Context(), s.acme, ticket.ID, s.ana, tickets.Changes{AssigneeID: &s.bo}) // it may be too late
		})
		both.Go(func() {
			if _, err := s.channels.MakePrivate(t.Context(), s.acme, channel.ID, s.ana); err != nil {
				t.Error(err)
			}
		})
		both.Wait()
		var left int
		if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox_items WHERE user_id = $1", s.bo).Scan(&left); err != nil || left != 0 {
			t.Fatalf("Bo keeps %d items, %v", left, err)
		}
	}
}

func TestAssignAtCreation(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	label := s.label(t, "Bug")
	wanted := tickets.NewTicket{ID: newID(), Title: "Login", Priority: tickets.Urgent, Labels: []string{label}}
	create := func() (tickets.Ticket, error) {
		return s.CreateNew(t.Context(), s.acme, s.ana, s.web, wanted)
	}
	for _, person := range []string{"bad", s.cy, newID()} {
		wanted.AssigneeID = person
		if _, err := create(); !errors.Is(err, tickets.ErrInvalidAssignee) || len(s.list(t, s.ana)) != 0 {
			t.Fatalf("refused assignment: %v", err)
		}
	}
	wanted.AssigneeID = s.bo
	for range 2 {
		got, err := create()
		if err != nil || got.ID != wanted.ID || got.Number != 1 || got.AssigneeID != s.bo || got.Priority != tickets.Urgent || got.LabelIDs != label {
			t.Fatalf("%+v %v", got, err)
		}
		if len(s.history(t, got.ID)) != 0 || s.inbox(t, s.bo) != "ana assigned WEB-1 to you" || len(s.list(t, s.ana)) != 1 {
			t.Fatal("expected one ticket, one assignment and no changes")
		}
	}
	wanted.ID, wanted.AssigneeID = newID(), s.ana
	if got, err := create(); err != nil || got.AssigneeID != s.ana || s.inbox(t, s.ana) != "" {
		t.Fatalf("self assignment: %+v %v", got, err)
	}
}

func TestNewTicketNeedsAnAssigneeWhoCanSeeIt(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.exec(t, onlyMembersSee)
	wanted := tickets.NewTicket{ID: newID(), Title: "Login", AssigneeID: s.bo}
	if _, err := s.CreateNew(t.Context(), s.acme, s.ana, s.web, wanted); !errors.Is(err, tickets.ErrInvalidAssignee) || len(s.list(t, s.ana)) != 0 {
		t.Fatalf("hidden ticket: %v", err)
	}
}

func TestAssignFromPrivateThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.makePrivate(t, s.app)
	thread := s.say(t, s.app, s.ana, "Cards")
	wanted := tickets.NewTicket{ID: newID(), Title: "Cards", Thread: &thread, AssigneeID: s.bo}
	create := func() (tickets.Ticket, error) {
		return s.CreateNew(t.Context(), s.acme, s.ana, s.web, wanted)
	}
	if _, err := create(); !errors.Is(err, tickets.ErrInvalidAssignee) || s.inbox(t, s.bo) != "" {
		t.Fatalf("outside the private channel: %v", err)
	}
	wanted.AssigneeID = s.ana
	if got, err := create(); err != nil || got.AssigneeID != s.ana {
		t.Fatalf("inside the private channel: %+v %v", got, err)
	}
}

func TestAssignFromAnotherPublicChannelOnce(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project, _ := s.open(t)
	thread := s.say(t, s.app, s.ana, "Cards")
	wanted := tickets.NewTicket{ID: newID(), Title: "Cards", Thread: &thread, AssigneeID: s.bo, Priority: tickets.Urgent}
	create := func() (tickets.Ticket, error) {
		return s.CreateNew(t.Context(), s.acme, s.ana, project, wanted)
	}
	for range 2 {
		got, err := create()
		if err != nil || got.ID != wanted.ID || got.AssigneeID != s.bo || got.Priority != tickets.Urgent || got.ChannelID != s.app {
			t.Fatalf("%+v %v", got, err)
		}
	}
	wanted.ID = newID()
	if _, err := create(); !errors.Is(err, tickets.ErrHasTicket) {
		t.Fatalf("another ticket: %v", err)
	}
	list, err := s.List(t.Context(), s.acme, project, s.bo)
	if err != nil || len(list) != 1 || s.inbox(t, s.bo) != "ana assigned OPEN-1 to you" {
		t.Fatalf("expected one ticket and one assignment: %+v %v", list, err)
	}
}
