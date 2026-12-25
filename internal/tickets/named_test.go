package tickets_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"workbench/internal/tickets"
)

func (s setup) named(t *testing.T, person string, names ...string) string {
	t.Helper()
	list, err := s.Named(t.Context(), s.acme, person, names)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, ticket := range list {
		if ticket.Description != "" {
			t.Errorf("%+v", ticket)
		}
		titles = append(titles, ticket.Title)
	}
	return strings.Join(titles, ", ")
}

func TestTicketsByName(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.create(t, s.ana, "first")
	s.create(t, s.ana, "second")
	if _, err := s.Create(t.Context(), s.acme, s.ana, s.project(t, "SHOP"), newID(), "in the shop", "a text", ""); err != nil {
		t.Fatal(err)
	}
	for names, want := range map[string]string{
		"WEB-2 SHOP-1 WEB-1 WEB-1": "in the shop, first, second",
		"WEB-3 NONE-1 SHOP-2":      "",
		"web-1 WEB-01 WEB-0 WEB1 WEB-1x WEB-99999999999999999999 WEB-999999999": "",
		"": "",
	} {
		if got := s.named(t, s.bo, strings.Fields(names)...); got != want {
			t.Errorf("%s: %s", names, got)
		}
	}
	if _, err := s.Named(t.Context(), s.acme, s.ana, slices.Repeat([]string{"WEB-1"}, 101)); !errors.Is(err, tickets.ErrTooManyNames) {
		t.Error(err)
	}
}

// Bo sees the project, but not the channel of the ticket's thread. For him it's a number that nobody used.
func TestTicketsByNameWithAHiddenThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, _ := s.open(t)
	if _, err := s.from(t, s.ana, open, s.say(t, s.app, s.ana, "Login fails")); err != nil {
		t.Fatal(err)
	}
	if got := s.named(t, s.bo, "OPEN-1"); got != "From a thread" {
		t.Errorf("before: %q", got)
	}
	s.makePrivate(t, s.app)
	if got := s.named(t, s.bo, "OPEN-1"); got != "" {
		t.Errorf("Bo: %q", got)
	}
	if got := s.named(t, s.ana, "OPEN-1"); got != "From a thread" {
		t.Errorf("Ana: %q", got)
	}
}
