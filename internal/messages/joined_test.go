package messages_test

import (
	"testing"

	"workbench/internal/events"
	"workbench/internal/unread"
	"workbench/internal/workspaces"
)

// Everyone sees in #general who joined, but it's nobody's news: not unread, and not in the inbox.
func TestSomeoneJoins(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	places := workspaces.New(s.pool, events.New(s.pool))
	acme, err := places.Access(t.Context(), s.acme, s.ana)
	if err != nil {
		t.Fatal(err)
	}
	join := func() {
		t.Helper()
		_, code, err := places.Invite(t.Context(), acme, s.ana, "")
		must(t, err)
		_, err = places.Join(t.Context(), code, s.cy)
		must(t, err)
	}
	quiet := func(what string) {
		t.Helper()
		for _, person := range []string{s.ana, s.bo, s.cy} {
			if list, err := unread.Load(t.Context(), s.pool, s.acme, person); err != nil || len(list) != 0 {
				t.Errorf("%s: unread for %s: %+v %v", what, person, list, err)
			}
		}
		var items int
		must(t, s.pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox_items").Scan(&items))
		if items != 0 {
			t.Errorf("%s: %d inbox items", what, items)
		}
	}

	join()
	page := s.list(t, 0)
	if texts(page) != "cy joined" || !page.Messages[0].Notice || page.Messages[0].AuthorID != s.cy {
		t.Fatalf("%+v", page)
	}
	quiet("joined")
	join() // with another link, and already here
	if got := texts(s.list(t, 0)); got != "cy joined" {
		t.Errorf("joined twice: %s", got)
	}

	must(t, places.Remove(t.Context(), acme, s.ana, s.cy))
	join()
	if got := texts(s.list(t, 0)); got != "cy joined|cy joined" {
		t.Errorf("came back: %s", got)
	}
	quiet("came back")

	// A message above or below it is still new, and only that one counts.
	sent := s.send(t, s.ana, 1, "Welcome!")
	list, err := unread.Load(t.Context(), s.pool, s.acme, s.bo)
	if err != nil || len(list) != 1 || list[0].First != sent.Number || list[0].Newest != sent.Number {
		t.Errorf("%+v %v, want only %d", list, err, sent.Number)
	}
}
