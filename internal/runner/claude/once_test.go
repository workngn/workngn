//go:build darwin || linux

package claude

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

// After a yes to one command, the agent has nothing else.
func TestOneCommand(t *testing.T) {
	t.Parallel()
	job := pretendJob(t, "commands npm run build")
	job.Commands, job.Once = nil, "npm run build"
	s := work{Job: job}.settings("/Users/ana").Permissions
	for _, rule := range s.Allow {
		if rule != "Bash(npm run build)" && !strings.HasPrefix(rule, "Read(") {
			t.Errorf("it also allows %s", rule)
		}
	}
	if !slices.Contains(s.Allow, "Bash(npm run build)") || !slices.Contains(s.Deny, "Edit") || !slices.Contains(s.Deny, "Write") || !slices.Contains(s.Deny, "Bash(cd *)") {
		t.Errorf("%+v", s)
	}
	if reads, writes := toolsLet(work{Job: job}.settings("/Users/ana"), filepath.Join(job.Copy, "x")); !reads || writes {
		t.Errorf("reads %v, writes %v", reads, writes)
	}
	if _, end := play(t, job); end.State != tool.Finished || !end.Known() {
		t.Errorf("%+v", end)
	}
	twice := pretendJob(t, "commands npm run build|npm run build")
	twice.Commands, twice.Once = nil, "npm run build"
	if _, end := play(t, twice); end.State != tool.Failed || !strings.Contains(end.Detail, "allowed once") {
		t.Errorf("the second time: %+v", end)
	}
	for _, other := range []string{"npm run build && npm run build", "cd other && npm run build", "NODE_ENV=production npm run build", "timeout 600 npm run build", "npm run build|ls"} {
		job := pretendJob(t, "commands "+other)
		job.Commands, job.Once = nil, "npm run build"
		if _, end := play(t, job); end.State != tool.Failed || !strings.Contains(end.Detail, "something else") {
			t.Errorf("%s: %+v", other, end)
		}
	}
	// Without such a command, a run doesn't end because of two empty ones.
	if _, end := play(t, pretendJob(t, "commands |")); end.State != tool.Finished {
		t.Errorf("two empty commands in a normal run: %+v", end)
	}
	writes := pretendJob(t, "uses Write")
	writes.Commands, writes.Once = nil, "npm run build"
	if _, end := play(t, writes); end.State != tool.Failed {
		t.Errorf("it changes files: %+v", end)
	}
	for _, more := range []string{"npm *", "npm run:*", "npm test; rm x", "npm test && rm x", "npm test\nrm x", " npm test", "npm test)", "echo $HOME"} {
		job := pretendJob(t, "good")
		job.Commands, job.Once = nil, more
		if _, err := tool.Start(Tool{}, job); err == nil {
			t.Errorf("accepted: %q", more)
		}
	}
}
