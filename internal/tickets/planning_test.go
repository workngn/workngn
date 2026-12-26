package tickets_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func TestSixPeoplePlanTogether(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	places := workspaces.New(s.pool, s.log)
	people := []string{s.ana, s.bo}
	for _, name := range []string{"cem", "dan", "eva", "fay"} {
		var id string
		if err := s.pool.QueryRow(ctx, "INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id::text", name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		_, invite, err := places.Invite(ctx, workspaces.Workspace{ID: s.acme}, s.ana, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = places.Join(ctx, invite, id); err != nil {
			t.Fatal(err)
		}
		people = append(people, id)
	}
	var ids []string
	for i := range 80 {
		ids = append(ids, s.create(t, s.ana, fmt.Sprint(i)).ID)
	}
	columns := []tickets.Status{tickets.Backlog, tickets.Todo, tickets.InProgress, tickets.InReview, tickets.Done, tickets.Cancelled}
	var group sync.WaitGroup
	for i, person := range people {
		group.Go(func() {
			for n := i; n < 200; n += len(people) {
				// Start each group on the same ticket, then cross paths at different neighbours.
				index := (n * 37) % len(ids)
				if n < 6 {
					index = 0
				}
				change := tickets.Changes{Status: to(columns[(n+n/6)%len(columns)]), Place: &tickets.Place{}}
				if n%2 == 1 {
					change.Place = below(ids[(n+1)%len(ids)])
				}
				if n%5 == 0 {
					change.Title = to(fmt.Sprintf("Edit-%d", n))
				}
				if n%7 == 0 {
					change.Priority = to(tickets.High)
				}
				if _, err := s.Change(ctx, s.acme, ids[index], person, change); err != nil {
					t.Errorf("change %d: %v", n, err)
					return
				}
			}
		})
	}
	group.Wait()
	for _, person := range people {
		got := s.list(t, person)
		if len(got) != len(ids) {
			t.Fatalf("saw %d tickets, want %d", len(got), len(ids))
		}
		if !slices.IsSortedFunc(got, func(a, b tickets.Ticket) int { return b.Number - a.Number }) {
			t.Error("list out of order")
		}
	}
	for _, status := range columns {
		var stored string
		if err := s.pool.QueryRow(ctx, "SELECT coalesce(string_agg(title, ' ' ORDER BY place), '') FROM tickets WHERE project_id=$1 AND status=$2", s.web, status).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		for _, person := range people {
			if got := strings.Join(s.column(t, person, status), " "); got != stored {
				t.Errorf("%s: saw %q, stored %q", status, got, stored)
			}
		}
	}
}
