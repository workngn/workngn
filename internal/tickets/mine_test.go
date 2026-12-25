package tickets_test

import (
	"strings"
	"testing"

	"workbench/internal/tickets"
)

func (s setup) mine(t *testing.T, person string) string {
	t.Helper()
	list, err := s.Mine(t.Context(), s.acme, person)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, ticket := range list {
		if ticket.AssigneeID != person || ticket.Description != "" {
			t.Errorf("%+v", ticket)
		}
		titles = append(titles, ticket.Title)
	}
	return strings.Join(titles, ", ")
}

func TestMyTickets(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	if got := s.mine(t, s.bo); got != "" {
		t.Errorf("at the start: %s", got)
	}
	give := func(id string, priority tickets.Priority, status tickets.Status) {
		t.Helper()
		s.change(t, s.ana, id, tickets.Changes{AssigneeID: &s.bo, Priority: &priority, Status: &status})
	}
	give(s.create(t, s.ana, "none").ID, tickets.None, tickets.Todo)
	give(s.create(t, s.ana, "low").ID, tickets.Low, tickets.InReview)
	give(s.create(t, s.ana, "medium").ID, tickets.Medium, tickets.Todo)
	give(s.create(t, s.ana, "old high").ID, tickets.High, tickets.Backlog)
	give(s.create(t, s.ana, "done").ID, tickets.Urgent, tickets.Done)
	give(s.create(t, s.ana, "cancelled").ID, tickets.Urgent, tickets.Cancelled)
	s.create(t, s.bo, "nobody's")
	anas := s.create(t, s.bo, "ana's").ID
	s.change(t, s.bo, anas, tickets.Changes{AssigneeID: &s.ana})

	// Another project, in another channel.
	general := s.general(t)
	shop, err := s.projects.Create(t.Context(), s.acme, s.ana, newID(), "Shop", "SHOP", general)
	if err != nil {
		t.Fatal(err)
	}
	for title, priority := range map[string]tickets.Priority{"new high": tickets.High, "urgent": tickets.Urgent} {
		created, err := s.Create(t.Context(), s.acme, s.ana, shop.ID, newID(), title, "a text", "")
		if err != nil {
			t.Fatal(err)
		}
		give(created.ID, priority, tickets.InProgress)
	}
	if got := s.mine(t, s.bo); got != "urgent, new high, low, medium, none, old high" {
		t.Errorf("Bo's: %s", got)
	}
	if got := s.mine(t, s.ana); got != "ana's" {
		t.Errorf("Ana's: %s", got)
	}

	// Nobody can work in an archived channel.
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if got := s.mine(t, s.bo); got != "urgent, new high" {
		t.Errorf("without #app: %s", got)
	}
}
