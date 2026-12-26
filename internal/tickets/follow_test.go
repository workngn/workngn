package tickets_test

import (
	"errors"
	"sync"
	"testing"

	"workbench/internal/inbox"
	"workbench/internal/tickets"
	"workbench/internal/unread"
)

func (s setup) wantFollow(t *testing.T, ticket tickets.Ticket, person string, want bool) {
	t.Helper()
	thread, err := s.messages.Replies(t.Context(), s.acme, ticket.ChannelID, person, ticket.ThreadID, 0)
	if err != nil || thread.Following != want {
		t.Errorf("following = %v, want %v, error %v", thread.Following, want, err)
	}
}

func TestTicketFollowers(t *testing.T) {
	s := setUp(t)
	ctx := t.Context()
	ticket, err := s.CreateNew(ctx, s.acme, s.ana, s.web, tickets.NewTicket{ID: newID(), Title: "First", AssigneeID: s.bo})
	if err != nil {
		t.Fatal(err)
	}
	s.wantFollow(t, ticket, s.ana, true)
	s.wantFollow(t, ticket, s.bo, true)
	if _, err := s.messages.SendReply(ctx, s.acme, s.app, s.ana, ticket.ThreadID, newID(), "Look here", false); err != nil {
		t.Fatal(err)
	}
	title := "Second"
	s.change(t, s.ana, ticket.ID, tickets.Changes{Title: &title})
	page, err := s.messages.Inbox(ctx, s.acme, s.bo, false, "")
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("items = %v, %v", page.Items, err)
	}
	reply := &page.Items[0].Item
	if err := s.WithTitles(ctx, s.acme, s.bo, []*inbox.Item{reply}); err != nil || reply.Kind != inbox.Reply || reply.Text != "WEB-1: Second" {
		t.Errorf("%+v %v", reply, err)
	}
	s.give(t, s.ana, ticket.ID, s.ana)
	s.wantFollow(t, ticket, s.bo, true)
	s.give(t, s.ana, ticket.ID, "")
	s.wantFollow(t, ticket, s.ana, true)
	if err := s.messages.Follow(ctx, s.acme, s.app, ticket.ThreadID, s.bo, false); err != nil {
		t.Fatal(err)
	}
	s.give(t, s.ana, ticket.ID, s.bo)
	s.wantFollow(t, ticket, s.bo, false)
}

func TestConcurrentTicketFollowers(t *testing.T) {
	s := setUp(t)
	ticket, err := s.from(t, s.ana, s.web, s.say(t, s.general(t), s.bo, "Start"))
	if err != nil {
		t.Fatal(err)
	}
	s.wantFollow(t, ticket, s.ana, true)
	var wg sync.WaitGroup
	for _, person := range []string{s.ana, s.bo} {
		wg.Go(func() {
			if _, err := s.Change(t.Context(), s.acme, ticket.ID, person, tickets.Changes{AssigneeID: &person}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	s.wantFollow(t, ticket, s.ana, true)
	s.wantFollow(t, ticket, s.bo, true)
}

func TestTicketFollowersStartNow(t *testing.T) {
	s := setUp(t)
	ctx := t.Context()
	general := s.general(t)
	thread := s.say(t, general, s.ana, "Start")
	reply := func(text string) {
		t.Helper()
		if _, err := s.messages.SendReply(ctx, s.acme, general, s.ana, thread.MessageID, newID(), text, false); err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		reply("Earlier")
	}
	ticket, err := s.from(t, s.bo, s.web, thread)
	if err != nil {
		t.Fatal(err)
	}
	s.wantFollow(t, ticket, s.bo, true)
	news, err := unread.Load(ctx, s.pool, s.acme, s.bo)
	if err != nil {
		t.Fatal(err)
	}
	for _, place := range news {
		if place.ThreadID == ticket.ThreadID {
			t.Errorf("old replies are new: %+v", place)
		}
	}
	reply("First new reply")
	s.give(t, s.ana, ticket.ID, s.bo)
	reply("Another")
	check := func(done bool, title string) string {
		t.Helper()
		page, err := s.messages.Inbox(ctx, s.acme, s.bo, done, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range page.Items {
			if row.Kind != inbox.Reply {
				continue
			}
			if err := s.WithTitles(ctx, s.acme, s.bo, []*inbox.Item{&row.Item}); err != nil || row.Text != title || row.Count != 2 {
				t.Errorf("reply: %+v, %v", row.Item, err)
			}
			return row.ID
		}
		t.Fatal("no replies")
		return ""
	}
	id := check(false, "WEB-1: From a thread")
	if err := s.messages.SetDone(ctx, s.acme, s.bo, id, true); err != nil {
		t.Fatal(err)
	}
	check(true, "WEB-1: From a thread")
	s.makePrivate(t, s.app)
	s.wantFollow(t, ticket, s.bo, true)
	check(true, "")
}

func TestTicketFollowersRespectChannelAccess(t *testing.T) {
	s := setUp(t)
	ctx := t.Context()
	if _, err := s.channels.Join(ctx, s.acme, s.app, s.bo); err != nil {
		t.Fatal(err)
	}
	ticket := s.create(t, s.ana, "First")
	s.give(t, s.ana, ticket.ID, s.bo)
	s.wantFollow(t, ticket, s.bo, true)
	if _, err := s.channels.Leave(ctx, s.acme, s.app, s.bo); err != nil {
		t.Fatal(err)
	}
	s.wantFollow(t, ticket, s.bo, true)
	s.makePrivate(t, s.app)
	other := s.create(t, s.ana, "Hidden")
	if _, err := s.Change(ctx, s.acme, other.ID, s.ana, tickets.Changes{AssigneeID: &s.bo}); !errors.Is(err, tickets.ErrInvalidAssignee) {
		t.Errorf("hidden assignment: %v", err)
	}
	var count int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM thread_followers WHERE workspace_id=$1 AND user_id=$2 AND following", s.acme, s.bo).Scan(&count); err != nil || count != 0 {
		t.Errorf("following %d hidden threads, %v", count, err)
	}
}

func TestTicketFollowersKeepEarlierChoices(t *testing.T) {
	s := setUp(t)
	ctx := t.Context()
	channel := s.general(t)
	thread := s.say(t, channel, s.ana, "Start")
	if err := s.messages.Follow(ctx, s.acme, channel, thread.MessageID, s.bo, false); err != nil {
		t.Fatal(err)
	}
	ticket, err := s.from(t, s.bo, s.web, thread)
	if err != nil {
		t.Fatal(err)
	}
	s.wantFollow(t, ticket, s.bo, false)

	other := s.create(t, s.ana, "Another")
	for range 3 {
		if _, err := s.messages.SendReply(ctx, s.acme, s.app, s.ana, other.ThreadID, newID(), "Earlier", false); err != nil {
			t.Fatal(err)
		}
	}
	s.give(t, s.ana, other.ID, s.bo)
	s.give(t, s.ana, other.ID, "")
	s.wantFollow(t, other, s.bo, true)
	reply, err := s.messages.SendReply(ctx, s.acme, s.app, s.ana, other.ThreadID, newID(), "New", false)
	if err != nil {
		t.Fatal(err)
	}
	news, err := unread.Load(ctx, s.pool, s.acme, s.bo)
	if err != nil {
		t.Fatal(err)
	}
	for _, place := range news {
		if place.ThreadID == other.ThreadID {
			if place.First != reply.Number {
				t.Errorf("first new reply = %d, want %d", place.First, reply.Number)
			}
			return
		}
	}
	t.Fatal("missing the first reply after assignment")
}
