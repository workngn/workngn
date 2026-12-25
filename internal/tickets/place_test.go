package tickets_test

import (
	"cmp"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/tickets"
)

// column returns the titles in one column from the top, as a page shows them.
func (s setup) column(t *testing.T, person string, status tickets.Status) (titles []string) {
	t.Helper()
	list := slices.DeleteFunc(s.list(t, person), func(one tickets.Ticket) bool { return one.Status != status })
	slices.SortFunc(list, func(a, b tickets.Ticket) int { return cmp.Compare(a.Place, b.Place) })
	for _, one := range list {
		titles = append(titles, one.Title)
	}
	return titles
}

func (s setup) wantColumn(t *testing.T, status tickets.Status, want string) {
	t.Helper()
	if got := strings.Join(s.column(t, s.ana, status), " "); got != want {
		t.Errorf("%s: %q, want %q", status, got, want)
	}
}

func below(id string) *tickets.Place { return &tickets.Place{Below: id} }
func above(id string) *tickets.Place { return &tickets.Place{Above: id} }

func TestTheOrderInAColumn(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	a, b, c, d := s.create(t, s.ana, "a"), s.create(t, s.ana, "b"), s.create(t, s.ana, "c"), s.create(t, s.ana, "d")
	s.wantColumn(t, tickets.Todo, "d c b a") // a new one is at the top

	move := func(ticket tickets.Ticket, place *tickets.Place, want string) {
		t.Helper()
		s.change(t, s.bo, ticket.ID, tickets.Changes{Place: place})
		s.wantColumn(t, tickets.Todo, want)
	}
	move(d, below(a.ID), "c b a d")
	move(d, &tickets.Place{Below: c.ID, Above: b.ID}, "c d b a")
	move(a, above(c.ID), "a c d b")
	move(b, &tickets.Place{}, "b a c d")
	// Between two that are no longer beside each other, it goes below the first.
	move(d, &tickets.Place{Below: b.ID, Above: c.ID}, "b d a c")
	// What it was dropped beside is gone, or is the ticket itself.
	move(c, &tickets.Place{Below: missing, Above: a.ID}, "b d c a")
	move(c, &tickets.Place{Below: missing, Above: "7"}, "c b d a")
	move(d, &tickets.Place{Below: d.ID, Above: a.ID}, "c b d a")

	// Into another column.
	s.change(t, s.bo, b.ID, tickets.Changes{Status: to(tickets.Done)})
	s.change(t, s.bo, a.ID, tickets.Changes{Status: to(tickets.Done)})
	s.wantColumn(t, tickets.Done, "a b") // at the top, if nobody says where
	s.change(t, s.bo, d.ID, tickets.Changes{Status: to(tickets.Done), Place: below(a.ID)})
	s.wantColumn(t, tickets.Done, "a d b")
	s.wantColumn(t, tickets.Todo, "c")
	s.change(t, s.bo, c.ID, tickets.Changes{Status: to(tickets.Done), Place: below(b.ID)})
	s.wantColumn(t, tickets.Done, "a d b c")
	// b stands in another column by now, so this goes to the top.
	s.change(t, s.bo, a.ID, tickets.Changes{Status: to(tickets.Todo)})
	s.change(t, s.bo, c.ID, tickets.Changes{Status: to(tickets.Todo), Place: below(b.ID)})
	s.wantColumn(t, tickets.Todo, "c a")
}

func TestOnlyARealMoveCounts(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	a, b, c := s.create(t, s.ana, "a"), s.create(t, s.ana, "b"), s.create(t, s.ana, "c")
	before := s.recorded(t)
	for _, same := range []*tickets.Place{below(c.ID), above(a.ID), {Below: c.ID, Above: a.ID}} {
		if got := s.change(t, s.bo, b.ID, tickets.Changes{Place: same, Status: to(tickets.Todo)}); got != b {
			t.Errorf("%+v: %+v", *same, got)
		}
	}
	if got := s.change(t, s.bo, c.ID, tickets.Changes{Place: &tickets.Place{}}); got != c {
		t.Errorf("already at the top: %+v", got)
	}
	if s.recorded(t) != before {
		t.Error("the open pages were told about nothing")
	}
	// A move tells the open pages, but isn't in the history. That would hide what matters.
	got := s.change(t, s.bo, b.ID, tickets.Changes{Place: below(a.ID)})
	if got.Version != 2 || got.Place == b.Place || s.recorded(t) != before+1 || len(s.history(t, b.ID)) != 0 {
		t.Errorf("%+v", got)
	}
	// Other changes leave it where it is.
	if again := s.change(t, s.bo, b.ID, tickets.Changes{Title: to("B")}); again.Place != got.Place {
		t.Errorf("%+v", again)
	}
}

func TestCreateInAColumn(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.create(t, s.ana, "todo")
	for _, title := range []string{"first", "second"} {
		if _, err := s.Create(t.Context(), s.acme, s.bo, s.web, newID(), title, "", tickets.Done); err != nil {
			t.Fatal(err)
		}
	}
	s.wantColumn(t, tickets.Done, "second first")
	s.wantColumn(t, tickets.Todo, "todo")
	var finished int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM tickets WHERE finished_at IS NOT NULL").Scan(&finished); err != nil || finished != 2 {
		t.Errorf("%d are finished, %v", finished, err)
	}
	if _, err := s.Create(t.Context(), s.acme, s.bo, s.web, newID(), "x", "", "later"); !errors.Is(err, tickets.ErrInvalidStatus) {
		t.Errorf("err=%v", err)
	}
}

// Moves at random, and compares each step with a simple list.
func TestManyMoves(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	random := rand.New(rand.NewPCG(1, 2))
	want := map[tickets.Status][]string{}
	where, ids := map[string]tickets.Status{}, map[string]string{}
	var names []string
	for _, name := range strings.Split("a b c d e f g h", " ") {
		ids[name] = s.create(t, s.ana, name).ID
		names = append(names, name)
		where[name] = tickets.Todo
		want[tickets.Todo] = slices.Insert(want[tickets.Todo], 0, name)
	}
	for range 150 {
		name := names[random.IntN(len(names))]
		status := []tickets.Status{tickets.Todo, tickets.Done}[random.IntN(2)]
		old := want[where[name]]
		want[where[name]] = slices.DeleteFunc(old, func(one string) bool { return one == name })
		at := random.IntN(len(want[status]) + 1)
		var place tickets.Place
		if at > 0 {
			place.Below = ids[want[status][at-1]]
		}
		if at < len(want[status]) {
			place.Above = ids[want[status][at]]
		}
		want[status] = slices.Insert(want[status], at, name)
		where[name] = status
		s.change(t, s.bo, ids[name], tickets.Changes{Status: &status, Place: &place})
		s.wantColumn(t, tickets.Todo, strings.Join(want[tickets.Todo], " "))
		s.wantColumn(t, tickets.Done, strings.Join(want[tickets.Done], " "))
		if t.Failed() {
			return
		}
	}
}

func TestTenPeopleDragInOneColumn(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	var ids []string
	for _, name := range strings.Split("a b c d e f g h i j", " ") {
		ids = append(ids, s.create(t, s.ana, name).ID)
	}
	var all sync.WaitGroup
	for person := range uint64(10) {
		all.Go(func() {
			random := rand.New(rand.NewPCG(person, 0))
			for range 10 {
				place := &tickets.Place{Below: ids[random.IntN(10)], Above: ids[random.IntN(10)]}
				if _, err := s.Change(t.Context(), s.acme, ids[random.IntN(10)], []string{s.ana, s.bo}[person%2], tickets.Changes{Place: place}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	all.Wait()
	// Sorted by the database, and by a page.
	var stored string
	if err := s.pool.QueryRow(t.Context(), "SELECT string_agg(title, ' ' ORDER BY place) FROM tickets").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, person := range []string{s.ana, s.bo} {
		titles := s.column(t, person, tickets.Todo)
		if got := strings.Join(titles, " "); got != stored {
			t.Errorf("a page shows %q, but the database has %q", got, stored)
		}
		if slices.Sort(titles); strings.Join(titles, " ") != "a b c d e f g h i j" {
			t.Errorf("not every ticket once: %q", titles)
		}
	}
}

// Bo knows the ID of a ticket that Bo can't see. Moving another one beside it must look as if it didn't exist.
func TestAHiddenTicketIsNoPlace(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	hidden := s.create(t, s.ana, "hidden")
	mine, top := s.create(t, s.ana, "mine"), s.create(t, s.ana, "top")
	general := s.general(t)
	if _, err := s.messages.Send(t.Context(), s.acme, general, s.ana, newID(), "elsewhere"); err != nil {
		t.Fatal(err)
	}
	s.exec(t, "UPDATE tickets SET thread_id = (SELECT id FROM messages WHERE text = 'elsewhere') WHERE id = '"+hidden.ID+"'")
	s.exec(t, "CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid) LANGUAGE sql STABLE AS "+
		"$$ SELECT id FROM channels WHERE workspace_id = workspace AND (name <> 'general' OR person = '"+s.ana+"') $$")
	s.change(t, s.bo, top.ID, tickets.Changes{Place: below(mine.ID)}) // next to the hidden one, which stays below
	s.wantColumn(t, tickets.Todo, "mine top hidden")
	s.change(t, s.bo, top.ID, tickets.Changes{Place: below(hidden.ID)})
	s.wantColumn(t, tickets.Todo, "top mine hidden") // at the top, as for a ticket that doesn't exist
	if _, err := s.Change(t.Context(), s.acme, hidden.ID, s.bo, tickets.Changes{Place: &tickets.Place{}}); !errors.Is(err, tickets.ErrNotFound) {
		t.Errorf("err=%v", err)
	}
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(t.Context(), s.acme, mine.ID, s.bo, tickets.Changes{Place: &tickets.Place{}}); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("in an archived channel: %v", err)
	}
}
