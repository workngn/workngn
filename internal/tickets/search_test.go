package tickets_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"workbench/internal/messages"
	"workbench/internal/tickets"
)

// finds returns the titles that a person finds, in order.
func (s setup) finds(t *testing.T, person string, search messages.Search) string {
	t.Helper()
	page, err := s.Search(t.Context(), s.acme, person, search, "")
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, ticket := range page.Tickets {
		all = append(all, ticket.Title)
	}
	return strings.Join(all, "|")
}

func TestTicketNumberWithoutHyphenComesFirst(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.create(t, s.ana, "Refund fails")
	s.create(t, s.bo, "See WEB1")
	for _, words := range []string{"WEB1", "web1"} {
		if got := s.finds(t, s.bo, messages.Search{Words: words}); got != "Refund fails|See WEB1" {
			t.Errorf("%q finds %q", words, got)
		}
	}
}

func TestSearchFindsTickets(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first := s.create(t, s.ana, "Login fails")
	s.create(t, s.bo, "Über den Wolken")
	s.change(t, s.ana, first.ID, tickets.Changes{Description: to("Only in **Safari**, for <@person:" + s.bo + ">"), DescriptionVersion: 1})
	s.create(t, s.bo, "Like WEB-1, but slower")
	shop := s.project(t, "SHOP")
	if _, err := s.Create(t.Context(), s.acme, s.ana, shop, newID(), "Login twice", "", ""); err != nil {
		t.Fatal(err)
	}
	for words, want := range map[string]string{
		"login":                    "Login twice|Login fails", // newest first
		"LOG":                      "Login twice|Login fails",
		"safari":                   "Login fails",
		"login safari":             "Login fails", // one word in the title, the other in the description
		"über":                     "Über den Wolken",
		"WEB-1":                    "Login fails|Like WEB-1, but slower", // its own number comes first
		" web-1 ":                  "Login fails|Like WEB-1, but slower",
		"SHOP-1":                   "Login twice",
		"WEB-9":                    "",
		"NONE-1":                   "",
		"WEB-99999999999999999999": "",
		"person":                   "",
		"!!!":                      "",
		"":                         "",
	} {
		if got := s.finds(t, s.bo, messages.Search{Words: words}); got != want {
			t.Errorf("%q finds %q, want %q", words, got, want)
		}
	}
	// Only the text as it is now.
	s.change(t, s.ana, first.ID, tickets.Changes{Title: to("Sign-in fails"), Description: to(""), DescriptionVersion: 2})
	for words, want := range map[string]string{"login": "Login twice", "safari": "", "sign": "Sign-in fails"} {
		if got := s.finds(t, s.bo, messages.Search{Words: words}); got != want {
			t.Errorf("after the change, %q finds %q, want %q", words, got, want)
		}
	}
	if _, err := s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: strings.Repeat("ä", 201)}, ""); !errors.Is(err, messages.ErrLongSearch) {
		t.Error(err)
	}
	for _, bad := range []messages.Search{{PersonID: "ana"}, {ChannelID: "app"}} {
		if _, err := s.Search(t.Context(), s.acme, s.bo, bad, ""); !errors.Is(err, messages.ErrInvalidID) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: "login"}, "x"); !errors.Is(err, messages.ErrInvalidID) {
		t.Error(err)
	}
}

func TestSearchTicketsByPersonChannelAndDate(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, general := s.open(t)
	s.create(t, s.ana, "Plan one")
	s.create(t, s.bo, "Plan two")
	if _, err := s.from(t, s.bo, open, s.say(t, s.app, s.ana, "talk")); err != nil { // at home in #general, talked about in #app
		t.Fatal(err)
	}
	for n, title := range []string{"Plan one", "Plan two", "From a thread"} {
		s.exec(t, fmt.Sprintf("UPDATE tickets SET created_at = '2026-05-0%dT00:00:00Z' WHERE title = '%s'", n+1, title))
	}
	day := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	for want, search := range map[string]messages.Search{
		"Plan one":                        {PersonID: s.ana},
		"From a thread|Plan two|Plan one": {ChannelID: s.app},
		"From a thread":                   {ChannelID: general},
		"Plan two":                        {PersonID: s.bo, Words: "plan"},
		"From a thread|Plan two":          {From: day(2)},
		"Plan two|Plan one":               {Until: day(3)},
		"":                                {Words: "WEB-1", PersonID: s.bo}, // all of it must fit
	} {
		if got := s.finds(t, s.bo, search); got != want {
			t.Errorf("%+v finds %q, want %q", search, got, want)
		}
	}
}

func TestFoundTicketsComeInPages(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for n := 1; n <= 23; n++ {
		s.create(t, s.ana, fmt.Sprintf("Like WEB-3, number %d", n))
	}
	s.exec(t, "UPDATE tickets SET created_at = now()") // the same moment for all, so the order needs the ID
	seen, before := map[string]bool{}, ""
	for _, want := range []int{10, 10, 3} {
		page, err := s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: "WEB-3"}, before)
		if err != nil || len(page.Tickets) != want || page.Earlier != (want == 10) {
			t.Fatalf("%d tickets, earlier: %v, %v", len(page.Tickets), page.Earlier, err)
		}
		if before == "" && page.Tickets[0].Number != 3 {
			t.Errorf("first comes %d", page.Tickets[0].Number)
		}
		for _, ticket := range page.Tickets {
			if seen[ticket.ID] {
				t.Errorf("%d came twice", ticket.Number)
			}
			seen[ticket.ID], before = true, ticket.ID
		}
	}
}

// The most important test here: a ticket is only found by people who see both of its channels.
func TestSearchShowsOnlyTicketsThatThePersonMaySee(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open, general := s.open(t)
	s.create(t, s.bo, "treasure at home in #app") // WEB-1
	talked, err := s.from(t, s.bo, open, s.say(t, s.app, s.ana, "x"))
	if err != nil {
		t.Fatal(err)
	}
	s.change(t, s.bo, talked.ID, tickets.Changes{Title: to("treasure with its thread in #app")}) // OPEN-1
	public, err := s.Create(t.Context(), s.acme, s.bo, open, newID(), "treasure for all", "", "")
	if err != nil {
		t.Fatal(err)
	}
	all := "treasure for all|treasure with its thread in #app|treasure at home in #app"
	want := func(person, all string) {
		t.Helper()
		for _, search := range []messages.Search{{Words: "treasure"}, {PersonID: s.bo}, {From: time.Unix(0, 0)}} {
			if got := s.finds(t, person, search); got != all {
				t.Errorf("%+v finds %q, want %q", search, got, all)
			}
		}
	}
	want(s.bo, all)
	s.makePrivate(t, s.app) // Bo isn't in it
	want(s.ana, all)
	want(s.bo, "treasure for all")
	// Asking by number, for the hidden channel, or for what comes below a hidden ticket tells nothing either.
	for _, search := range []messages.Search{{Words: "WEB-1"}, {Words: "OPEN-1"}, {ChannelID: s.app}} {
		if got := s.finds(t, s.bo, search); got != "" {
			t.Errorf("%+v finds %q", search, got)
		}
	}
	s.exec(t, "UPDATE tickets SET created_at = '2020-01-01' WHERE id = '"+public.ID+"'")
	if page, err := s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: "treasure"}, talked.ID); err != nil || len(page.Tickets) != 0 || page.Earlier {
		t.Errorf("below a hidden ticket: %+v %v", page, err)
	}
	if got := s.finds(t, s.bo, messages.Search{ChannelID: general}); got != "treasure for all" {
		t.Errorf("in #general: %q", got)
	}
	if page, err := s.Search(t.Context(), s.other, s.cy, messages.Search{Words: "treasure"}, ""); err != nil || len(page.Tickets) != 0 {
		t.Errorf("from another workspace: %+v %v", page, err)
	}
}

func TestSearchLongFinishedTicket(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ticket := s.create(t, s.ana, "Move checkout")
	s.change(t, s.ana, ticket.ID, tickets.Changes{Status: to(tickets.Done)})
	s.exec(t, "UPDATE tickets SET finished_at = now() - interval '6 months' WHERE title = 'Move checkout'")
	if got := s.finds(t, s.bo, messages.Search{Words: "checkout"}); got != "Move checkout" {
		t.Errorf("found %q", got)
	}
}
