package tool

import (
	"testing"

	"workbench/internal/runner/process"
)

func TestWhoseWordsTheseAre(t *testing.T) {
	t.Parallel()
	r := &Working{Job: Job{Budget: 10}, Hide: NewHider("/home/ana"), name: Codex}
	for _, test := range []struct {
		seen     Seen
		problems string
		want     string
	}{
		{Seen{Ended: true, Result: "Ask the owner for more."}, "", "Codex said: Ask the owner for more."},
		{Seen{Ended: true, Result: "Sign in.", Why: SignedOut}, "", "Codex said: Sign in."},
		{Seen{}, "Trust this.", "Codex said: Trust this."},
		{Seen{Ended: true, Result: "Try another.", Own: "Ours."}, "", "Ours."},
		{Seen{Ended: true}, "", "Codex ended with an error."},
		{Seen{}, " \n", "Codex ended without a result."},
		{Seen{Wrong: "it loaded skills"}, "", "Codex didn't start as we asked: it loaded skills."},
		{Seen{Wrong: "it used a tool", Worked: true}, "", "Codex didn't work as we asked: it used a tool."},
	} {
		if end := r.judge(test.seen, process.End{Code: 1}, test.problems); end.State != Failed || end.Detail != test.want {
			t.Errorf("%+v: %q, want %q", test.seen, end.Detail, test.want)
		}
	}
}

func TestOneLineForNewEvents(t *testing.T) {
	t.Parallel()
	r := &Working{name: Codex, events: make(chan Event, 10)}
	for range 3 {
		r.Tell(Codex.UnknownEvent())
		r.Tell(Event{Kind: Note, Text: "Another."})
	}
	if len(r.events) != 4 {
		t.Errorf("%d events", len(r.events))
	}
}
