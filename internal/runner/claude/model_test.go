//go:build darwin || linux

package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

// Whoever chose a model gets that one, or the run fails and says so.
func TestTheChosenModel(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		model, task, instead string
	}{
		"a short name": {"opus", "good", ""}, "a full name": {"claude-opus-5-6", "good", ""}, "the tool's own": {"", "switches claude-haiku-5-5", ""},
		"another from the start": {"opus", `first {"model": "claude-sonnet-5-6"}`, "claude-sonnet-5-6"},
		"another in the middle":  {"claude-opus-5-6", "switches claude-haiku-5-5", "claude-haiku-5-5"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := pretendJob(t, test.task)
			job.Model = test.model
			_, end := play(t, job)
			if test.instead == "" {
				if end.State != tool.Finished {
					t.Errorf("%+v", end)
				}
				return
			}
			if end.State != tool.Failed || end.Reason != tool.WrongStart || !strings.Contains(end.Detail, test.instead+" instead of "+test.model) {
				t.Errorf("%+v", end)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); err == nil {
				t.Error("the agent went on")
			}
		})
	}
}

func TestTheThinkingLevel(t *testing.T) {
	t.Parallel()
	for level, want := range map[string]string{"high": "The level is high.", "": "The level is ."} {
		job := pretendJob(t, "level")
		job.Level = level
		if _, end := play(t, job); end.Message != want {
			t.Errorf("%q: %+v", level, end)
		}
	}
}
