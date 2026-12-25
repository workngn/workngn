//go:build darwin || linux

package claude

import (
	"errors"
	"testing"
	"time"

	"workbench/internal/runner/tool"
)

// A message counts as heard only when Claude Code repeats it, and works with it.
func TestSay(t *testing.T) {
	t.Parallel()
	const id = "7c1d8a52-6c1b-4f7e-9d61-0a4a5b0f1c2d"
	for when, want := range map[string]struct {
		heard int
		last  string
		cost  float64
	}{"during": {1, "Second.", 2}, "after": {1, "Second.", 2}, "never": {0, "First.", 1}} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			job := pretendJob(t, "listens "+when)
			job.Time = time.Minute
			r := start(t, job)
			heard, got := 0, 0
			for e := range r.Events() {
				switch {
				case e.Kind == tool.Said && e.Text == "Working.":
					if err := r.Say(id, "Use blue."); err != nil {
						t.Error(err)
					}
				case e.Kind == tool.Heard && e.Text == id:
					heard++
				case e.Kind == tool.Said && e.Text == "Got: Use blue.":
					got++
				case e.Kind == tool.Said && e.Text != "First." && e.Text != "Second.":
					t.Errorf("it looks as if the agent said %q", e.Text)
				}
			}
			end := r.End()
			if heard != want.heard || got != want.heard || end.State != tool.Finished || end.Message != want.last || end.Cost != want.cost || !end.Known() {
				t.Errorf("heard %d, got %d, %+v", heard, got, end)
			}
			if err := r.Say(id, "Too late."); !errors.Is(err, tool.ErrOver) {
				t.Errorf("after the end: %v", err)
			}
		})
	}
}
