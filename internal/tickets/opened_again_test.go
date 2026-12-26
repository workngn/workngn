package tickets_test

import (
	"errors"
	"slices"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/messages"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func TestOpenedAgainAfterAMonth(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	repair := s.create(t, s.ana, "Repair checkout")
	waiting := s.create(t, s.bo, "Ship")
	finished := s.create(t, s.bo, "Pack")
	for _, other := range []tickets.Ticket{waiting, finished} {
		s.link(t, s.ana, repair.ID, tickets.Blocks, other.ID)
	}
	s.change(t, s.bo, finished.ID, tickets.Changes{Status: to(tickets.Done)})
	s.give(t, s.ana, repair.ID, s.bo)
	s.change(t, s.bo, repair.ID, tickets.Changes{Status: to(tickets.Done)})
	s.exec(t, "UPDATE tickets SET finished_at = now() - interval '31 days' WHERE title = 'Repair checkout'")
	recent := func(status tickets.Status, hidden int) {
		t.Helper()
		list, older, err := s.Recent(ctx, s.acme, s.web, s.bo)
		found := slices.ContainsFunc(list, func(one tickets.Ticket) bool {
			return one.ID == repair.ID && one.Status == status
		})
		if err != nil || older[tickets.Done] != hidden || found != (hidden == 0) || len(list) != 3-hidden {
			t.Fatalf("recent %v, older %v, error %v", list, older, err)
		}
	}
	recent(tickets.Done, 1)
	if len(s.list(t, s.ana)) != 3 || s.finds(t, s.ana, messages.Search{Words: "web1"}) != repair.Title {
		t.Fatal("the full list and search should still find the repair")
	}
	if s.mine(t, s.bo) != "" || s.blocked(t, s.bo, waiting.ID) {
		t.Fatal("the finished repair still needs work")
	}
	s.change(t, s.ana, repair.ID, tickets.Changes{Status: to(tickets.Todo)})
	recent(tickets.Todo, 0)
	s.completion(t, s.ana, false, "")
	if s.mine(t, s.bo) != repair.Title || !s.blocked(t, s.bo, waiting.ID) || s.blocked(t, s.bo, finished.ID) {
		t.Fatal("Bo should see the repair and only Ship should be blocked")
	}
	s.change(t, s.bo, repair.ID, tickets.Changes{Status: to(tickets.Done)})
	recent(tickets.Done, 0)
	if s.mine(t, s.bo) != "" || s.blocked(t, s.bo, waiting.ID) {
		t.Fatal("the second finish should release Ship")
	}
	s.exec(t, "UPDATE tickets SET finished_at = now() - interval '15 days' WHERE title = 'Repair checkout'")
	recent(tickets.Done, 1)
}

func TestOpenedAgainAfterBoLeft(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	id := s.create(t, s.ana, "Repair checkout").ID
	label := s.label(t, "Repair")
	s.give(t, s.ana, id, s.bo)
	s.change(t, s.ana, id, tickets.Changes{Status: to(tickets.Done), AddLabels: []string{label}})
	if err := workspaces.New(s.pool, s.log).Remove(ctx, workspaces.Workspace{ID: s.acme}, s.bo, s.bo); err != nil {
		t.Fatal(err)
	}
	if err := s.projects.DeleteLabel(ctx, s.acme, s.web, s.ana, label); err != nil {
		t.Fatal(err)
	}
	if _, err := s.channels.Archive(ctx, s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	open := tickets.Changes{Status: to(tickets.Todo)}
	if _, err := s.Change(ctx, s.acme, id, s.ana, open); !errors.Is(err, channels.ErrArchived) {
		t.Fatalf("archived project: %v", err)
	}
	if _, err := s.channels.Restore(ctx, s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if got := s.change(t, s.ana, id, open); !got.AssigneeLeft || got.AssigneeID != s.bo || got.LabelIDs != "" {
		t.Fatalf("after restoring: %+v", got)
	}
	s.give(t, s.ana, id, s.ana)
	if got := s.mine(t, s.ana); got != "Repair checkout" {
		t.Fatalf("Ana's work: %q", got)
	}
}
