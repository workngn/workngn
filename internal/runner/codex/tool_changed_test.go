//go:build darwin || linux

package codex

import (
	"slices"
	"testing"

	"workbench/internal/runner/tool"
	"workbench/internal/runner/tool/tooltest"
)

func TestChangedTool(t *testing.T) {
	c, j := aJob(t, "notice")
	changes(t, c.Home, "initialize", object{"userAgent": "runner/0.181.0", "future": true})
	events, end := run(t, c, j)
	if end.State != tool.Finished || end.Message != "Done." || end.Version != "0.181.0" || !slices.Contains(events, tool.Event{Kind: tool.Note, Text: "Codex sent something new that Workngn doesn't know. It isn't shown here."}) {
		t.Errorf("%+v %+v", events, end)
	}
	c, j = aJob(t, "says Done.")
	changes(t, c.Home, "turn/completed", object{"turn": object{"status": "future"}})
	_, end = run(t, c, j)
	if end.State != tool.Failed || end.Reason != tool.WithError {
		t.Errorf("%+v", end)
	}
	c, j = aJob(t, "fails modelNotFound")
	j.Model = "gpt-6-luna"
	_, end = run(t, c, j)
	if end.State != tool.Failed || end.Detail != "Codex couldn't use gpt-6-luna. Whoever starts the run can choose another model on the ticket." {
		t.Errorf("%+v", end)
	}
}

func TestMissingCount(t *testing.T) {
	for _, field := range []string{"inputTokens", "outputTokens", "cacheWriteInputTokens", "cachedInputTokens"} {
		t.Run(field, func(t *testing.T) {
			c, j := aJob(t, "says Done.")
			count := object{"inputTokens": 100, "outputTokens": 50, "cacheWriteInputTokens": 0, "cachedInputTokens": 0}
			delete(count, field)
			changes(t, c.Home, "thread/tokenUsage/updated", object{"tokenUsage": object{"total": count, "last": count}})
			_, end := run(t, c, j)
			if end.State != tool.Failed || end.Reason != tool.WrongStart || end.Known() || end.Tokens != nil || end.Cost != j.Budget {
				t.Errorf("%+v", end)
			}
		})
	}
}

func TestProgramReplaced(t *testing.T) {
	one, first := aJob(t, "good")
	_, broken := aJob(t, "good")
	_, retry := aJob(t, "good")
	tooltest.Update(t, one, first, broken, retry)
}
