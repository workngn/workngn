//go:build darwin || linux

package opencode

import (
	"path/filepath"
	"slices"
	"testing"

	"workbench/internal/runner/tool"
	"workbench/internal/runner/tool/tooltest"
)

func TestChangedTool(t *testing.T) {
	c, j := aJob(t, "good")
	writeFile(t, filepath.Join(c.Home, "change.json"), `{"initialize":{"future":true}}`)
	events, end := run(t, c, j)
	if end.State != tool.Finished || end.Message != "All done." || !slices.Contains(events, tool.Event{Kind: tool.Note, Text: "OpenCode sent something new that Workngn doesn't know. It isn't shown here."}) {
		t.Errorf("%+v %+v", events, end)
	}
	c, j = aJob(t, "costs partial count")
	_, end = run(t, c, j)
	if end.State != tool.Finished || end.Known() || end.Tokens != nil {
		t.Errorf("%+v", end)
	}
	c, j = aJob(t, "stops future")
	_, end = run(t, c, j)
	if end.State != tool.Failed || end.Reason != tool.WithError {
		t.Errorf("%+v", end)
	}
	c, j = aJob(t, "never")
	writeFile(t, filepath.Join(c.Home, "change.json"), `{"model":{"options":[]}}`)
	_, end = run(t, c, j)
	if end.State != tool.Failed || end.Detail != "OpenCode didn't start as we asked: it doesn't offer "+priceModel+". The computer's owner can choose another model in the runner." {
		t.Errorf("%+v", end)
	}
}

func TestProgramReplaced(t *testing.T) {
	one, first := aJob(t, "good")
	_, broken := aJob(t, "good")
	_, retry := aJob(t, "good")
	tooltest.Update(t, one, first, broken, retry)
}
