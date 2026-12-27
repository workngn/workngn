//go:build darwin || linux

package claude

import (
	"testing"

	"workbench/internal/runner/tool"
	"workbench/internal/runner/tool/tooltest"
)

func TestChangedTool(t *testing.T) {
	_, end := play(t, pretendJob(t, `result {"future":7,"total_cost_usd":null,"modelUsage":{"new":{"outputTokens":12}}}`))
	if end.State != tool.Finished || end.Known() || end.Tokens != nil {
		t.Errorf("%+v", end)
	}
	_, end = play(t, pretendJob(t, `result {"subtype":"future","result":"Unknown end"}`))
	if end.State != tool.Failed || end.Reason != tool.WithError {
		t.Errorf("%+v", end)
	}
	job := pretendJob(t, "retired")
	job.Model = "claude-retired"
	_, end = play(t, job)
	if end.State != tool.Failed || end.Detail != "Claude Code couldn't use claude-retired. Whoever starts the run can choose another model on the ticket." {
		t.Errorf("%+v", end)
	}
}

func TestProgramReplaced(t *testing.T) {
	tooltest.Update(t, Tool{}, pretendJob(t, "good"), pretendJob(t, "good"), pretendJob(t, "good"))
}
