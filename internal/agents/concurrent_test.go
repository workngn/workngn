package agents_test

import (
	"testing"

	"workbench/internal/agents"
	"workbench/internal/dbtest"
)

// Only the owner can edit settings, here from two open pages.
func TestConcurrentInstructions(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	agent := w.create(t, w.bo, "Reviewer", w.computer(t, w.acme, w.bo))
	texts := [2]string{"Check spelling", "Check links"}
	answers := dbtest.Together(t, w.pool, func(i int) error {
		got, err := w.agents.Change(t.Context(), w.acme, w.bo, agent.ID, agents.Change{Instructions: &agents.Edit{From: agent.Instructions, To: texts[i]}})
		if err == nil && got.Instructions != texts[i] {
			t.Errorf("reply %d: %q", i, got.Instructions)
		}
		return err
	})
	i := dbtest.Winner(t, answers, agents.ErrChangedMeanwhile)
	agent.Instructions = texts[i]
	w.expectOne(t, agent)
	w.expectEvents(t, 2) // creation and one edit
}
