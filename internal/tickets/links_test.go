package tickets_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/tickets"
)

func (s setup) link(t *testing.T, person, ticket string, kind tickets.LinkKind, other string) {
	t.Helper()
	if _, err := s.AddLink(t.Context(), s.acme, ticket, person, kind, other); err != nil {
		t.Fatalf("%s %s %s: %v", ticket, kind, other, err)
	}
}

// links describes what a person sees, such as "blocks Login fails|hidden".
func (s setup) links(t *testing.T, person, ticket string) string {
	t.Helper()
	found, err := s.Links(t.Context(), s.acme, ticket, person)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, link := range found.List {
		all = append(all, string(link.Kind)+" "+link.Ticket.Title)
	}
	if found.UnseenBlocks {
		all = append(all, "hidden")
	}
	return strings.Join(all, "|")
}

// blocked returns whether the ticket has the mark, which must be the same everywhere.
func (s setup) blocked(t *testing.T, person, ticket string) bool {
	t.Helper()
	got, err := s.Get(t.Context(), s.acme, ticket, person)
	if err != nil {
		t.Fatal(err)
	}
	asked, err := tickets.Blocked(t.Context(), s.pool, s.acme, ticket)
	if err != nil || asked != got.Blocked {
		t.Errorf("Blocked says %v, %v, but the ticket %v", asked, err, got.Blocked)
	}
	return got.Blocked
}

func TestLinksHaveTwoSides(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	one, two, three := s.create(t, s.ana, "one"), s.create(t, s.ana, "two"), s.create(t, s.ana, "three")
	for _, kind := range []struct{ here, there tickets.LinkKind }{
		{tickets.Blocks, tickets.BlockedBy}, {tickets.BlockedBy, tickets.Blocks}, {tickets.RelatesTo, tickets.RelatesTo},
		{tickets.Parent, tickets.SubTicket}, {tickets.SubTicket, tickets.Parent},
	} {
		s.link(t, s.ana, one.ID, kind.here, two.ID)
		s.link(t, s.bo, two.ID, kind.there, one.ID) // it's there already, so this changes nothing
		if a, b := s.links(t, s.bo, one.ID), s.links(t, s.bo, two.ID); a != string(kind.here)+" two" || b != string(kind.there)+" one" {
			t.Errorf("%s: %q and %q", kind.here, a, b)
		}
		for range 2 { // from the other side, and once more after a lost answer
			if _, err := s.RemoveLink(t.Context(), s.acme, two.ID, s.bo, kind.there, one.ID); err != nil {
				t.Error(err)
			}
		}
		if a, b := s.links(t, s.bo, one.ID), s.links(t, s.bo, two.ID); a+b != "" {
			t.Errorf("%s stays: %q and %q", kind.here, a, b)
		}
	}
	history := s.history(t, one.ID)
	if len(history) != 10 || history[0] != "1 ana blocks >WEB-2" || history[1] != "2 bo blocks WEB-2>" || history[6] != "7 ana parent >WEB-2" {
		t.Errorf("%q", history)
	}
	if got := s.history(t, two.ID); len(got) != 10 || got[0] != "1 ana blocked_by >WEB-1" {
		t.Errorf("%q", got)
	}
	if got := s.history(t, three.ID); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

func TestATicketIsBlockedWhileAnOpenOneBlocksIt(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	blocked, first := s.create(t, s.ana, "blocked"), s.create(t, s.ana, "first")
	project, _ := s.open(t)
	second, err := s.Create(t.Context(), s.acme, s.ana, project, newID(), "second", "", "") // in a project of another channel
	if err != nil {
		t.Fatal(err)
	}
	want := func(step string, want bool) {
		t.Helper()
		if got := s.blocked(t, s.bo, blocked.ID); got != want {
			t.Errorf("%s: %v", step, got)
		}
		if s.blocked(t, s.bo, first.ID) || s.blocked(t, s.bo, second.ID) {
			t.Errorf("%s: one that blocks is marked", step)
		}
		for _, ticket := range s.list(t, s.bo) {
			if ticket.Blocked != (want && ticket.ID == blocked.ID) {
				t.Errorf("%s: the list says %v for %s", step, ticket.Blocked, ticket.Title)
			}
		}
	}
	s.link(t, s.ana, blocked.ID, tickets.RelatesTo, first.ID)
	want("only related", false)
	s.link(t, s.ana, blocked.ID, tickets.BlockedBy, first.ID)
	s.link(t, s.ana, second.ID, tickets.Blocks, blocked.ID)
	want("two block it", true)
	s.change(t, s.ana, first.ID, tickets.Changes{Status: to(tickets.Cancelled)})
	want("one is cancelled", true)

	// The project of the blocked ticket hears about the other one, so that its open board changes.
	before := s.recorded(t)
	s.change(t, s.ana, second.ID, tickets.Changes{Status: to(tickets.InReview)})
	if got := s.recorded(t) - before; got != 1 {
		t.Errorf("a status that changes nothing for others: %d events", got)
	}
	s.change(t, s.ana, second.ID, tickets.Changes{Status: to(tickets.Done)})
	if got := s.recorded(t) - before; got != 3 {
		t.Errorf("after the last one is done: %d events", got)
	}
	want("both are finished", false)
	s.change(t, s.ana, second.ID, tickets.Changes{Status: to(tickets.Todo)})
	want("one is open again", true)
}

func TestLinksThatAreRefused(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	a, b, c, d := s.create(t, s.ana, "a"), s.create(t, s.ana, "b"), s.create(t, s.ana, "c"), s.create(t, s.ana, "d")
	shop, err := s.Create(t.Context(), s.acme, s.ana, s.project(t, "SHOP"), newID(), "shop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.link(t, s.ana, a.ID, tickets.Blocks, b.ID)
	s.link(t, s.ana, b.ID, tickets.Blocks, shop.ID)
	s.link(t, s.ana, shop.ID, tickets.Blocks, c.ID)
	s.link(t, s.ana, a.ID, tickets.SubTicket, b.ID)
	s.change(t, s.ana, shop.ID, tickets.Changes{Status: to(tickets.Done)}) // somebody may open it again
	before := s.recorded(t)
	for _, try := range []struct {
		ticket string
		kind   tickets.LinkKind
		other  string
		want   error
	}{
		{a.ID, tickets.Blocks, a.ID, tickets.ErrSameTicket},
		{a.ID, tickets.RelatesTo, strings.ToUpper(a.ID), tickets.ErrSameTicket},
		{b.ID, tickets.Blocks, a.ID, tickets.ErrLoop},
		{c.ID, tickets.Blocks, a.ID, tickets.ErrLoop},
		{a.ID, tickets.BlockedBy, c.ID, tickets.ErrLoop},
		{a.ID, tickets.Parent, b.ID, tickets.ErrOneLevel},
		{b.ID, tickets.SubTicket, c.ID, tickets.ErrOneLevel}, // b is one itself
		{c.ID, tickets.SubTicket, a.ID, tickets.ErrOneLevel}, // a has one
		{c.ID, tickets.SubTicket, b.ID, tickets.ErrOneLevel}, // b has a parent already
		{d.ID, tickets.SubTicket, shop.ID, tickets.ErrOtherProject},
		{a.ID, "copies", d.ID, tickets.ErrInvalidLink},
		{a.ID, tickets.Blocks, missing, tickets.ErrNotFound},
		{a.ID, tickets.Blocks, "7", tickets.ErrNotFound},
		{missing, tickets.Blocks, a.ID, tickets.ErrNotFound},
	} {
		if _, err := s.AddLink(t.Context(), s.acme, try.ticket, s.bo, try.kind, try.other); !errors.Is(err, try.want) {
			t.Errorf("%+v: %v", try, err)
		}
	}
	if got := s.recorded(t); got != before {
		t.Errorf("%d events for nothing", got-before)
	}
	if got := s.links(t, s.ana, a.ID); got != "sub_ticket b|blocks b" {
		t.Errorf("a has %q", got)
	}
}

// Each half is fine by itself. If two people add both at the same moment, one of them must be refused.
func TestTwoHalvesOfALoopAtOnce(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	other, _ := s.open(t)
	for range 100 {
		// Four tickets in a ring. The two halves have no project and no channel in common. Otherwise a lock on
		// that would already keep them apart.
		var ring [4]string
		for i := range ring {
			ticket, err := s.Create(t.Context(), s.acme, s.ana, []string{s.web, other}[i/2], newID(), "x", "", "")
			if err != nil {
				t.Fatal(err)
			}
			ring[i] = ticket.ID
		}
		s.link(t, s.ana, ring[1], tickets.Blocks, ring[2])
		s.link(t, s.ana, ring[3], tickets.Blocks, ring[0])
		var both sync.WaitGroup
		var first, second error
		both.Go(func() { _, first = s.AddLink(t.Context(), s.acme, ring[0], s.ana, tickets.Blocks, ring[1]) })
		both.Go(func() { _, second = s.AddLink(t.Context(), s.acme, ring[3], s.bo, tickets.BlockedBy, ring[2]) })
		both.Wait()
		if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), tickets.ErrLoop) {
			t.Fatalf("%v and %v", first, second)
		}
	}
}

// Two tickets with other people around them can't be linked. Otherwise one of them would show up, as a
// name in the history or as a mark, where its people don't expect it.
func TestOnlyTicketsForTheSamePeopleAreLinked(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open := s.create(t, s.ana, "open")
	private := func(name string) tickets.Ticket {
		channel, err1 := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, name)
		project, err2 := s.projects.Create(t.Context(), s.acme, s.ana, newID(), name, strings.ToUpper(name), channel.ID)
		ticket, err3 := s.Create(t.Context(), s.acme, s.ana, project.ID, newID(), name, "", "")
		if err := errors.Join(err1, err2, err3); err != nil {
			t.Fatal(err)
		}
		return ticket
	}
	secret, other := private("sec"), private("oth")
	for _, pair := range [][2]string{{open.ID, secret.ID}, {secret.ID, open.ID}, {secret.ID, other.ID}} {
		if _, err := s.AddLink(t.Context(), s.acme, pair[0], s.ana, tickets.RelatesTo, pair[1]); !errors.Is(err, tickets.ErrOtherReaders) {
			t.Error(err)
		}
	}
	// Bo learns nothing about it.
	if _, err := s.AddLink(t.Context(), s.acme, open.ID, s.bo, tickets.RelatesTo, secret.ID); !errors.Is(err, tickets.ErrNotFound) {
		t.Error(err)
	}
	twin, err := s.Create(t.Context(), s.acme, s.ana, secret.ProjectID, newID(), "twin", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.link(t, s.ana, secret.ID, tickets.Blocks, twin.ID)
}

// The other ticket's channel becomes private later. For people outside it, everything about it goes, except
// that something blocks their own ticket.
func TestAHiddenTicketDisappearsFromLinks(t *testing.T) {
	t.Parallel()
	for _, kind := range []tickets.LinkKind{tickets.Blocks, tickets.BlockedBy, tickets.RelatesTo, tickets.Parent, tickets.SubTicket} {
		for _, homeIsHidden := range []bool{true, false} {
			t.Run(fmt.Sprint(kind, homeIsHidden), func(t *testing.T) {
				t.Parallel()
				s := setUp(t)
				project, general := s.open(t)
				mine, err := s.from(t, s.bo, project, s.say(t, general, s.ana, "x"))
				if err != nil {
					t.Fatal(err)
				}
				var hidden tickets.Ticket
				if homeIsHidden && kind != tickets.Parent && kind != tickets.SubTicket { // those are always in the same project
					hidden = s.create(t, s.ana, "Treasure")
				} else if hidden, err = s.from(t, s.ana, project, s.say(t, s.app, s.ana, "y")); err != nil {
					t.Fatal(err)
				}
				s.change(t, s.ana, mine.ID, tickets.Changes{Priority: to(tickets.High)})
				s.link(t, s.ana, mine.ID, kind, hidden.ID)
				s.change(t, s.ana, mine.ID, tickets.Changes{Priority: to(tickets.Low)})
				if len(s.history(t, mine.ID)) != 3 {
					t.Fatal("the link isn't in the history")
				}
				s.makePrivate(t, s.app)

				want := ""
				if kind == tickets.BlockedBy {
					want = "hidden"
				}
				if got := s.links(t, s.bo, mine.ID); got != want {
					t.Errorf("Bo sees %q", got)
				}
				if got := s.blocked(t, s.bo, mine.ID); got != (want != "") {
					t.Errorf("the mark is %v", got)
				}
				lines, earlier, err := s.History(t.Context(), s.acme, mine.ID, s.bo, 0)
				if err != nil || earlier || len(lines) != 2 || lines[0].Number != 2 || lines[1].Number != 1 || lines[0].Field != "priority" { // no gap
					t.Errorf("history: %+v %v %v", lines, earlier, err)
				}
				// Bo can't touch the link either, and can't tell the ticket from one that doesn't exist.
				for _, id := range []string{hidden.ID, missing} {
					_, add := s.AddLink(t.Context(), s.acme, mine.ID, s.bo, kind, id)
					_, remove := s.RemoveLink(t.Context(), s.acme, mine.ID, s.bo, kind, id)
					_, from := s.Links(t.Context(), s.acme, id, s.bo)
					if !errors.Is(add, tickets.ErrNotFound) || !errors.Is(remove, tickets.ErrNotFound) || !errors.Is(from, tickets.ErrNotFound) {
						t.Errorf("%v, %v, %v", add, remove, from)
					}
				}
				if got := s.links(t, s.ana, mine.ID); got == "" || got == "hidden" {
					t.Errorf("Ana sees %q", got)
				}
				s.change(t, s.ana, hidden.ID, tickets.Changes{Status: to(tickets.Done)})
				if s.links(t, s.bo, mine.ID) != "" || s.blocked(t, s.bo, mine.ID) {
					t.Error("it still blocks after it's done")
				}
			})
		}
	}
}

func TestLinksWithAnArchivedProject(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project, general := s.open(t)
	open, err := s.from(t, s.ana, project, s.say(t, general, s.ana, "x"))
	if err != nil {
		t.Fatal(err)
	}
	old, later := s.create(t, s.ana, "old"), s.create(t, s.ana, "later")
	s.link(t, s.ana, old.ID, tickets.Blocks, open.ID)
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddLink(t.Context(), s.acme, open.ID, s.ana, tickets.RelatesTo, later.ID); !errors.Is(err, channels.ErrArchived) {
		t.Error(err)
	}
	if _, err := s.RemoveLink(t.Context(), s.acme, old.ID, s.ana, tickets.Blocks, open.ID); !errors.Is(err, channels.ErrArchived) {
		t.Error(err)
	}
	// Nobody can finish the old one any more. So the open one must be able to get away from it.
	if _, err := s.RemoveLink(t.Context(), s.acme, open.ID, s.ana, tickets.BlockedBy, old.ID); err != nil || s.blocked(t, s.ana, open.ID) {
		t.Error(err)
	}
}

// Bo adds a link while the channel of the other ticket is hidden from Bo.
func TestLosingSightWhileLinking(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project, general := s.open(t)
	mine, err := s.from(t, s.bo, project, s.say(t, general, s.ana, "x"))
	if err != nil {
		t.Fatal(err)
	}
	other := s.create(t, s.ana, "Treasure")
	hiding, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer hiding.Rollback(t.Context())
	if _, err := hiding.Exec(t.Context(), "UPDATE channels SET private = true WHERE id = $1", s.app); err != nil {
		t.Fatal(err)
	}
	if _, err := hiding.Exec(t.Context(), "DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2", s.app, s.bo); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		_, err := s.AddLink(t.Context(), s.acme, mine.ID, s.bo, tickets.Blocks, other.ID)
		done <- err
	}()
	s.someoneWaits(t)
	if err := hiding.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, tickets.ErrNotFound) {
		t.Error(err)
	}
	if got := s.links(t, s.ana, mine.ID); got != "" || len(s.history(t, mine.ID)) != 0 {
		t.Errorf("saved %q", got)
	}
}

// Ana sees both tickets all the time. While her link waits, the channel of one of them becomes private.
func TestAChannelBecomesPrivateWhileLinking(t *testing.T) {
	t.Parallel()
	for _, homeIsHidden := range []bool{true, false} {
		s := setUp(t)
		project, general := s.open(t)
		mine, err := s.from(t, s.bo, project, s.say(t, general, s.ana, "x"))
		if err != nil {
			t.Fatal(err)
		}
		other := s.create(t, s.ana, "Treasure")
		if !homeIsHidden {
			if other, err = s.from(t, s.ana, project, s.say(t, s.app, s.ana, "y")); err != nil {
				t.Fatal(err)
			}
		}
		hiding, err := s.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := hiding.Exec(t.Context(), "SELECT 1 FROM channels WHERE id = $1 FOR UPDATE", s.app); err != nil {
			t.Fatal(err)
		}
		if _, err := hiding.Exec(t.Context(), "UPDATE channels SET private = true WHERE id = $1", s.app); err != nil {
			t.Fatal(err)
		}
		done := make(chan error)
		go func() {
			_, err := s.AddLink(t.Context(), s.acme, mine.ID, s.ana, tickets.BlockedBy, other.ID)
			done <- err
		}()
		s.someoneWaits(t)
		if err := hiding.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, tickets.ErrOtherReaders) {
			t.Errorf("home hidden %v: %v", homeIsHidden, err)
		}
		if s.blocked(t, s.bo, mine.ID) || len(s.history(t, mine.ID)) != 0 {
			t.Error("Bo sees something")
		}
	}
}

// More than a page of history with hidden lines in between: no gap, nothing twice, nothing lost.
func TestPagesOfHistoryWithHiddenLines(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project, general := s.open(t)
	mine, err := s.from(t, s.bo, project, s.say(t, general, s.ana, "x"))
	if err != nil {
		t.Fatal(err)
	}
	other := s.create(t, s.ana, "Treasure")
	for n := range 60 {
		s.change(t, s.ana, mine.ID, tickets.Changes{Priority: to([]tickets.Priority{tickets.High, tickets.Low}[n%2])})
		if n%2 == 0 {
			s.link(t, s.ana, mine.ID, tickets.RelatesTo, other.ID)
		} else if _, err := s.RemoveLink(t.Context(), s.acme, mine.ID, s.ana, tickets.RelatesTo, other.ID); err != nil {
			t.Fatal(err)
		}
	}
	s.makePrivate(t, s.app)
	next, before := 60, int64(0)
	for {
		lines, earlier, err := s.History(t.Context(), s.acme, mine.ID, s.bo, before)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range lines {
			if line.Number != next || line.Field != "priority" {
				t.Fatalf("want %d: %+v", next, line)
			}
			next--
		}
		if !earlier {
			break
		}
		before = int64(lines[len(lines)-1].Number)
	}
	if next != 0 {
		t.Errorf("%d are missing", next)
	}
}
