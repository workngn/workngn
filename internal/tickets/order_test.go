package tickets_test

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"workbench/internal/projects"
	"workbench/internal/tickets"
)

func TestPlaceAcrossAWideGap(t *testing.T) {
	first := tickets.Between("", "")
	last := first
	for range 52 {
		last = tickets.Between(last, "")
	}
	// The tickets in between have left the column.
	got := tickets.Between(first, last)
	if len(got) < 8 || got <= first || got >= last {
		t.Fatalf("between %q and %q got %q", first, last, got)
	}
}

func TestPlaceAtCounterLimits(t *testing.T) {
	top, bottom := "aaaaaaab", "zzzzzzzy"
	for range 100 {
		nextTop, nextBottom := tickets.Between("", top), tickets.Between(bottom, "")
		if nextTop >= top || nextBottom <= bottom {
			t.Fatalf("top %q became %q, bottom %q became %q", top, nextTop, bottom, nextBottom)
		}
		top, bottom = nextTop, nextBottom
	}
}

func TestThousandMoves(t *testing.T) {
	for _, mode := range []string{"narrowest", "top", "bottom", "random"} {
		t.Run(mode, func(t *testing.T) {
			random := rand.New(rand.NewPCG(1041, 1))
			var column []string
			for range 64 {
				first := ""
				if len(column) > 0 {
					first = column[0]
				}
				column = slices.Insert(column, 0, tickets.Between("", first))
			}
			longest := 0
			for move := 1; move <= 1000; move++ {
				from, at := len(column)-1, 0
				switch mode {
				case "narrowest":
					// The first two start one step apart. Keep splitting the lower half.
					at = 1
				case "bottom":
					from, at = 0, len(column)-1
				case "random":
					from = random.IntN(len(column))
					at = random.IntN(len(column) - 1)
					if at >= from {
						at++
					}
				}
				column = slices.Delete(column, from, from+1)
				above, below := "", ""
				if at > 0 {
					above = column[at-1]
				}
				if at < len(column) {
					below = column[at]
				}
				place := tickets.Between(above, below)
				column = slices.Insert(column, at, place)
				if len(place) < 8 || place <= above || below != "" && place >= below || !slices.IsSorted(column) {
					t.Fatalf("move %d: %q between %q and %q", move, place, above, below)
				}
				longest = max(longest, len(place))
			}
			t.Logf("longest place: %d letters", longest)
		})
	}
}

func TestSharedColumnOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		orders []string
	}{
		{"same gap", []string{"a b d e c", "a b e d c"}},
		{"same ticket", []string{"a b e c d", "e a b c d"}},
		{"finished", []string{"a e c d"}},
		{"other project", []string{"a c e d"}},
		{"deleted", []string{"a c e d"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := setUp(t)
			ctx := t.Context()
			e := s.create(t, s.ana, "e")
			d := s.create(t, s.ana, "d")
			c := s.create(t, s.ana, "c")
			b := s.create(t, s.ana, "b")
			s.create(t, s.ana, "a")
			if e.Place != tickets.Between("", "") {
				t.Fatalf("empty column: %q", e.Place)
			}
			s.wantColumn(t, tickets.Todo, "a b c d e")
			gap := tickets.Changes{Place: &tickets.Place{Below: b.ID, Above: c.ID}}
			move := func(person, id string, changes tickets.Changes) error {
				_, err := s.Change(ctx, s.acme, id, person, changes)
				return err
			}
			// Project transfers and deletion have no ticket command. Hold the same
			// project lock while changing the fixture so the pending move sees it.
			if tc.name == "other project" || tc.name == "deleted" {
				// C has entered the gap since Ana chose it. Once B leaves,
				// E must go above D, not where B was.
				gap.Place.Above = d.ID
				other := s.project(t, "SHOP")
				tx, err := s.pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				if err := projects.Lock(ctx, tx, s.acme, s.web); err != nil {
					t.Fatal(err)
				}
				result := make(chan error, 1)
				go func() { result <- move(s.ana, e.ID, gap) }()
				s.someoneWaits(t)
				if tc.name == "deleted" {
					_, err = tx.Exec(ctx, "DELETE FROM tickets WHERE id = $1", b.ID)
				} else {
					_, err = tx.Exec(ctx, "UPDATE tickets SET project_id = $2 WHERE id = $1", b.ID, other)
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
				if err := <-result; err != nil {
					t.Fatal(err)
				}
			} else {
				id, change := d.ID, gap
				switch tc.name {
				case "same ticket":
					id, change = e.ID, tickets.Changes{Place: &tickets.Place{}}
				case "finished":
					id, change = b.ID, tickets.Changes{Status: to(tickets.Done)}
				}
				result := make(chan error, 1)
				go func() { result <- move(s.ana, e.ID, gap) }()
				err := move(s.bo, id, change)
				if err := errors.Join(err, <-result); err != nil {
					t.Fatal(err)
				}
			}

			var stored, collation string
			err := s.pool.QueryRow(ctx, `
				SELECT string_agg(title, ' ' ORDER BY place), pg_collation_for(place)
				FROM tickets WHERE project_id = $1 AND status = 'todo'
				GROUP BY pg_collation_for(place)`, s.web).Scan(&stored, &collation)
			if err != nil {
				t.Fatal(err)
			}
			// C compares bytes like Go for every possible place, including prefixes.
			if collation != `"C"` || !slices.Contains(tc.orders, stored) {
				t.Fatalf("stored %q with collation %s", stored, collation)
			}
			for range 2 {
				for _, person := range []string{s.ana, s.bo} {
					if got := strings.Join(s.column(t, person, tickets.Todo), " "); got != stored {
						t.Errorf("read %q, stored %q", got, stored)
					}
					if tc.name == "finished" && !slices.Equal(s.column(t, person, tickets.Done), []string{"b"}) {
						t.Error("missing finished neighbor")
					}
				}
			}
		})
	}
}

func TestVisibleColumnOrder(t *testing.T) {
	s := setUp(t)
	s.web, _ = s.open(t)
	last := s.create(t, s.ana, "last")
	next := s.create(t, s.ana, "next")
	hidden, err := s.from(t, s.ana, s.web, s.say(t, s.app, s.ana, "private later"))
	if err != nil {
		t.Fatal(err)
	}
	first := s.create(t, s.ana, "first")
	s.makePrivate(t, s.app)
	for _, id := range []string{hidden.ID, missing} {
		s.change(t, s.bo, last.ID, tickets.Changes{Place: &tickets.Place{Below: id, Above: next.ID}})
		if got := strings.Join(s.column(t, s.bo, tickets.Todo), " "); got != "first last next" {
			t.Errorf("visible order %q", got)
		}
		s.wantColumn(t, tickets.Todo, "first From a thread last next")
		s.change(t, s.bo, last.ID, tickets.Changes{Place: below(next.ID)})
	}
	s.change(t, s.bo, last.ID, tickets.Changes{Place: below(first.ID)})
	s.wantColumn(t, tickets.Todo, "first last From a thread next")
	if got := strings.Join(s.column(t, s.bo, tickets.Todo), " "); got != "first last next" {
		t.Errorf("visible order %q", got)
	}
}
