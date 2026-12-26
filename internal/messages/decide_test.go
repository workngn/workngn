package messages_test

import (
	"strings"
	"testing"

	"workbench/internal/messages"
)

func TestEightDecideWithReactions(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	people := map[string]string{"bo": s.bo}
	for _, name := range strings.Fields("cal dee eli fay gus hal ivy") {
		people[name] = s.person(t, name)
	}
	s.send(t, s.ana, 1, "Friday or Monday?")
	results := make(chan error, 2)
	for _, name := range []string{"bo", "cal"} {
		go func() {
			results <- s.React(ctx, s.acme, s.general, id(1), people[name], "👍", true)
		}()
	}
	for range 2 {
		must(t, <-results)
	}
	question := func(page messages.Page) messages.Message {
		t.Helper()
		for _, m := range page.Messages {
			if m.ID == id(1) {
				return m
			}
		}
		t.Fatal("missing question")
		return messages.Message{}
	}
	first := reactions(question(s.list(t, 0)))
	if first != "👍 bo cal" && first != "👍 cal bo" {
		t.Fatalf("simultaneous answers: %q", first)
	}
	s.react(t, people["dee"], 1, "👀")
	s.react(t, people["eli"], 1, "👍🏽")
	s.react(t, people["fay"], 1, "👀")
	edited, err := s.Edit(ctx, s.acme, s.general, id(1), s.ana, "Release on Friday or Monday?")
	must(t, err)
	if got := reactions(edited); got != first+", 👀 dee fay, 👍🏽 eli" || edited.EditedAt == nil {
		t.Fatalf("after the edit: %q, edited %v", got, edited.EditedAt)
	}

	s.react(t, people["gus"], 1, "❤")
	s.react(t, people["gus"], 1, "❤️")
	s.react(t, people["hal"], 1, "❤️")
	s.react(t, people["ivy"], 1, "👀")
	s.react(t, people["fay"], 1, "👍")
	s.takeBack(t, people["fay"], 1, "👀")
	s.goAway(t, people["hal"])

	want := first + " fay, 👀 dee ivy, 👍🏽 eli, ❤️ gus hal"
	check := func(where string, m messages.Message) {
		t.Helper()
		if got := reactions(m); got != want || m.EditedAt == nil || m.Text != edited.Text {
			t.Errorf("%s: %q, edited %v, reactions %q, want %q", where, m.Text, m.EditedAt, got, want)
		}
	}
	for name, person := range people {
		if name == "hal" {
			continue
		}
		page, err := s.List(ctx, s.acme, s.general, person, 0)
		must(t, err)
		check(name, question(page))
	}
	check("Ana", question(s.list(t, 0)))
	check("thread", s.thread(t, 1, 0).First)
	found, err := s.Find(ctx, s.acme, []string{id(1)})
	must(t, err)
	check("live", found[id(1)])
}
