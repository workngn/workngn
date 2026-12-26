package agents_test

import (
	"errors"
	"testing"

	"workbench/internal/agents"
)

// A default is each person's own. It's only there while they may use the agent.
func TestTheDefaultAgent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	computer := w.computer(t, w.acme, w.bo)
	first, second := w.create(t, w.bo, "First", computer), w.create(t, w.bo, "Second", computer)
	want := func(when, personID, agentID string) {
		t.Helper()
		if got, err := w.agents.Default(t.Context(), w.acme, personID); err != nil || got != agentID {
			t.Errorf("%s: %q %v, want %q", when, got, err, agentID)
		}
	}
	set := func(personID, agentID string, refused error) {
		t.Helper()
		if err := w.agents.SetDefault(t.Context(), w.acme, personID, agentID); !errors.Is(err, refused) {
			t.Errorf("%v, want %v", err, refused)
		}
	}
	step := func(_ agents.Agent, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	want("before a choice", w.bo, "")
	set(w.bo, first.ID, nil)
	set(w.bo, second.ID, nil)
	want("after another choice", w.bo, second.ID)
	if err := w.agents.ForgetDefault(t.Context(), w.acme, w.bo, first.ID); err != nil {
		t.Fatal(err)
	}
	want("after an old page took back the one before", w.bo, second.ID)
	set(w.bo, "nonsense", agents.ErrNotFound)

	set(w.ana, second.ID, agents.ErrCantUse) // although she owns the workspace
	step(w.agents.Share(t.Context(), w.acme, w.bo, second.ID, w.ana))
	set(w.ana, second.ID, nil)
	want("shared", w.ana, second.ID)
	step(w.agents.Unshare(t.Context(), w.acme, w.bo, second.ID, w.ana))
	want("no longer shared", w.ana, "")
	want("still the owner's", w.bo, second.ID)
	step(w.agents.Archive(t.Context(), w.acme, w.bo, second.ID))
	want("archived", w.bo, "")
	set(w.bo, second.ID, agents.ErrCantUse)
	step(w.agents.Restore(t.Context(), w.acme, w.bo, second.ID))
	want("back in use", w.bo, second.ID)

	if err := w.agents.ForgetDefault(t.Context(), w.acme, w.bo, second.ID); err != nil {
		t.Fatal(err)
	}
	want("taken back", w.bo, "")
	set(w.bo, first.ID, nil)
	w.remove(t, w.bo)
	want("removed from the workspace", w.bo, "")
}
