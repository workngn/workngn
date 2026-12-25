//go:build darwin || linux

package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

func followUp() api.RunForRunner {
	run := aRun
	run.Id, run.Number = secondRun, 2
	run.Continues = &api.RunToContinue{Folder: "APP-1-1", Summary: "I changed the login."}
	return run
}

// whole lets a pretend agent work until its end, and saves the work as the worker does.
func (w *session) whole(run api.RunForRunner) (end tool.End, log string, work *api.RunWork) {
	w.t.Helper()
	a, d := w.begin(run)
	var lines []string
	for event := range a.Events() {
		lines = append(lines, event.Text)
	}
	return a.End(), strings.Join(lines, "\n"), d.keep(run.Id)
}

// A follow-up run has the files, the branch and the memory of the first one, and only its own cost.
func TestAFollowUpRun(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(w.runner.home, "ran")
	if _, err := w.rules(true, "main", "echo x >>"+ran, "", "", "", "no", "", "yes"); err != nil {
		t.Fatal(err)
	}
	if end, log, work := w.whole(aRun); end.State != tool.Finished || end.Cost != 0.5 || !work.Saved {
		t.Fatalf("%+v %s %+v", end, log, work)
	}
	folder := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1")
	write(t, filepath.Join(folder, "sam.txt"), "from Sam\n")
	git("-C", folder, "add", "-A")
	git("-C", folder, "commit", "--quiet", "-m", "Sam's own")

	end, log, work := w.whole(followUp())
	if end.State != tool.Finished || !end.Known() || end.Cost != 0.5 || end.Spent != 1 {
		t.Errorf("%+v", end)
	}
	if !strings.Contains(log, "Goes on in the copy APP-1-1") || !strings.Contains(log, "Someone changed the branch") || strings.Contains(log, "memory") {
		t.Errorf("the log: %s", log)
	}
	if work == nil || !work.Saved || work.Folder != "APP-1-1" || work.Branch != "agent/APP-1-1" {
		t.Errorf("%+v", work)
	}
	if got := strings.ReplaceAll(git("log", "--format=%s", "agent/APP-1-1"), "\n", " < "); got != "APP-1, run 2 < Sam's own < APP-1, run 1 < First" {
		t.Errorf("the branch: %s", got)
	}
	task := git("show", "agent/APP-1-1:task.txt")
	if !strings.Contains(task, "These rules hold now") || !strings.Contains(task, "You can't commit") || strings.Contains(task, "I changed the login.") {
		t.Errorf("with its memory: %s", task)
	}
	if text, _ := os.ReadFile(ran); string(text) != "x\n" {
		t.Errorf("the prepare command ran on the agent's work: %q", text)
	}

	// Claude Code has deleted the memory, and Sam the copy.
	if err := os.RemoveAll(filepath.Join(w.runner.home, ".claude")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	third := followUp()
	third.Id, third.Number = thirdRun, 3
	end, log, work = w.whole(third)
	if end.State != tool.Finished || end.Cost != 0.5 || end.Spent != 0.5 || work == nil || !work.Saved {
		t.Errorf("%+v %+v", end, work)
	}
	if !strings.Contains(log, "The earlier copy is gone") || !strings.Contains(log, "prepare command didn't run") || !strings.Contains(log, "memory of the earlier run is gone") {
		t.Errorf("the log: %s", log)
	}
	if task := git("show", "agent/APP-1-1:task.txt"); strings.Contains(task, "These rules hold now") || !strings.Contains(task, "I changed the login.") {
		t.Errorf("without its memory: %s", task)
	}
	if text, _ := os.ReadFile(ran); string(text) != "x\n" {
		t.Errorf("the prepare command ran on the agent's work: %q", text)
	}
}

// When a follow-up run can't start, the page learns why, and the earlier copy stays as it is.
func TestAFollowUpRunThatCannotStart(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	w.whole(aRun)
	folder := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1")
	refused := func(id string, reason tool.Reason) {
		t.Helper()
		run := followUp()
		run.Id = id
		end, _, work := w.whole(run)
		if end.State != tool.Failed || end.Reason != reason || end.Detail != "" || !end.Known() || end.Cost != 0 || work != nil {
			t.Errorf("%s: %+v %+v", reason, end, work)
		}
	}
	write(t, filepath.Join(folder, "sam.txt"), "not in a commit")
	refused(secondRun, "copy-changed")
	if text, err := os.ReadFile(filepath.Join(folder, "sam.txt")); err != nil || string(text) != "not in a commit" || !strings.Contains(w.text(), "sam.txt") {
		t.Errorf("%q, %v: %s", text, err, w.text())
	}
	os.Remove(filepath.Join(folder, "sam.txt"))

	// Someone stops the run right after it got the copy: that must never delete it.
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(d.home(secondRun), "own"), 0o700); err != nil { // as beginner does
		t.Fatal(err)
	}
	copy, err := d.goOn(t.Context(), project, followUp(), rules{}, func(tool.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	d.leave(copy, followUp())
	if git("-C", folder, "status", "--porcelain") != "" {
		t.Error("the copy isn't as before")
	}

	os.RemoveAll(folder)
	git("worktree", "remove", "--force", "--force", folder)
	git("branch", "-D", "agent/APP-1-1")
	refused(thirdRun, "branch-gone")
}
