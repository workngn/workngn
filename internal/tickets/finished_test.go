package tickets_test

import (
	"sync"
	"testing"

	"workbench/internal/inbox"
	"workbench/internal/tickets"
)

func (s setup) completion(t *testing.T, person string, done bool, want string) inbox.Item {
	t.Helper()
	page, err := s.messages.Inbox(t.Context(), s.acme, person, done, "")
	if err != nil {
		t.Fatal(err)
	}
	if want == "" && len(page.Items) == 0 {
		return inbox.Item{}
	}
	if len(page.Items) != 1 || page.Items[0].Kind != "ticket_finished" || page.Items[0].Text != want {
		t.Fatalf("want %q, got %+v", want, page.Items)
	}
	return page.Items[0].Item
}

func TestTicketFinished(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	ticket := s.create(t, s.ana, "First")
	move := func(by string, status tickets.Status) {
		s.change(t, by, ticket.ID, tickets.Changes{Status: &status})
	}
	move(s.bo, tickets.InReview)
	s.completion(t, s.ana, false, "")
	move(s.bo, tickets.Done)
	const finished = "bo finished WEB-1"
	item := s.completion(t, s.ana, false, finished)
	s.completion(t, s.bo, false, "")
	s.change(t, s.ana, ticket.ID, tickets.Changes{Title: to("Second")})
	if err := s.WithTitles(ctx, s.acme, s.ana, []*inbox.Item{&item}); err != nil || item.Text != finished+": Second" || item.About != s.web+"/"+ticket.ID {
		t.Fatalf("%+v, %v", item, err)
	}
	for _, done := range []bool{true, false, true} {
		if err := s.messages.SetDone(ctx, s.acme, s.ana, item.ID, done); err != nil {
			t.Fatal(err)
		}
		s.completion(t, s.ana, done, finished)
		s.completion(t, s.ana, !done, "")
	}
	move(s.bo, tickets.Cancelled)
	s.completion(t, s.ana, true, "")
	s.completion(t, s.ana, false, "bo cancelled WEB-1")
	move(s.bo, tickets.Done)
	again := s.completion(t, s.ana, false, finished)
	move(s.bo, tickets.Todo)
	s.completion(t, s.ana, false, "")
	move(s.bo, tickets.Done)
	if s.completion(t, s.ana, false, finished).ID == again.ID {
		t.Fatal("reused the previous item")
	}
	move(s.ana, tickets.Cancelled)
	s.completion(t, s.ana, false, "")
	move(s.ana, tickets.Done)
	s.completion(t, s.ana, false, "")
}

func TestFinishAndReopenTogether(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "First").ID
	for range 10 {
		var both sync.WaitGroup
		for by, status := range map[string]tickets.Status{s.bo: tickets.Done, s.ana: tickets.Todo} {
			both.Go(func() {
				if _, err := s.Change(t.Context(), s.acme, id, by, tickets.Changes{Status: &status}); err != nil {
					t.Error(err)
				}
			})
		}
		both.Wait()
		ticket, err := s.Get(t.Context(), s.acme, id, s.ana)
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if ticket.Status == tickets.Done {
			want = "bo finished WEB-1"
		}
		s.completion(t, s.ana, false, want)
	}
}

func TestCompletionNeedsBothChannels(t *testing.T) {
	t.Parallel()
	for _, home := range []bool{false, true} {
		s := setUp(t)
		project, general := s.open(t)
		channel, prefix := s.app, "OPEN"
		if home {
			project, channel, prefix = s.web, general, "WEB"
		}
		ticket, err := s.from(t, s.bo, project, s.say(t, channel, s.ana, "x"))
		if err != nil {
			t.Fatal(err)
		}
		s.change(t, s.ana, ticket.ID, tickets.Changes{Status: to(tickets.Done)})
		line := "ana finished " + prefix + "-1"
		item := s.completion(t, s.bo, false, line)
		s.makePrivate(t, s.app)
		if err := s.WithTitles(t.Context(), s.acme, s.bo, []*inbox.Item{&item}); err != nil || item.Text != line {
			t.Fatalf("hidden ticket: %q, %v", item.Text, err)
		}
		s.completion(t, s.bo, false, "")
		s.change(t, s.ana, ticket.ID, tickets.Changes{Status: to(tickets.Cancelled)})
		if err := s.messages.AddPerson(t.Context(), s.acme, s.app, s.ana, s.bo); err != nil {
			t.Fatal(err)
		}
		s.completion(t, s.bo, false, "")
	}
}

func TestFormerMemberGetsNoCompletion(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ticket := s.create(t, s.bo, "First")
	s.exec(t, "UPDATE members SET removed_at = now() WHERE user_id = '"+s.bo+"'")
	s.change(t, s.ana, ticket.ID, tickets.Changes{Status: to(tickets.Done)})
	var count int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox_items WHERE user_id = $1", s.bo).Scan(&count); err != nil || count != 0 {
		t.Fatalf("Bo has %d items, %v", count, err)
	}
}
