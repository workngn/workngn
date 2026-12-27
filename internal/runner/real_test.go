//go:build darwin || linux

package runner

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/apikey/pretend"
	"workbench/internal/runner/tool"
)

// realOne is a runner that takes the way of the real Claude Code. What it finds as "claude" is this test program, and a
// test can start nothing else.
func realOne(t *testing.T) (w *session, place *pretend.Place, git func(...string) string) {
	t.Helper()
	w, project, git := aProject(t)
	w.install(t, "git", "claude")
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	place = &pretend.Place{}
	w.runner.real, w.runner.keys = true, place
	return w, place, git
}

func (w *session) refusal(run api.RunForRunner) string {
	w.t.Helper()
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		w.t.Fatal(err)
	}
	_, err = w.runner.beginner("", server{key: newKey()}, d)(w.t.Context(), d.home(run.Id), run, nil)
	if err == nil {
		w.t.Fatal("it started")
	}
	if copies, _ := os.ReadDir(filepath.Join(w.runner.home, "workbench-runs")); len(copies) > 0 {
		w.t.Errorf("there is a copy already: %v", copies)
	}
	return err.Error() + " " + string(notStarted(err, false).Reason)
}

// Everything is looked at right before a run. What is missing costs nothing, and its owner reads what to do.
func TestTheRealOneNeedsEverything(t *testing.T) {
	w, place, git := realOne(t)
	if got := w.refusal(aRun); !strings.Contains(got, "To save one, run: workngn-runner key") || !strings.HasSuffix(got, " no-key") {
		t.Errorf("without a key: %s", got)
	}
	if err := place.Save(t.Context(), pretendKey); err != nil {
		t.Fatal(err)
	}
	place.Broken = os.ErrPermission
	if got := w.refusal(aRun); !strings.Contains(got, "didn't answer") {
		t.Errorf("a locked place: %s", got)
	}
	place.Broken = nil
	for plays, want := range map[string]string{"": "isn't installed", "old-claude": "is too old. Update it", "talking-claude": "doesn't start"} {
		w.install(t, "git", plays)
		if got := w.refusal(aRun); !strings.Contains(got, want) || strings.Contains(got, "ana@") {
			t.Errorf("%q: %s", plays, got)
		}
	}
	w.install(t, "git", "claude")

	// With everything, it works. The run says that it uses the workspace, but nobody has tried that with the real one.
	run := aRun
	run.Workspace = new(true)
	a, d := w.begin(run)
	if end, log := ends(t, a); end.State != tool.Finished {
		t.Fatalf("%+v %v %s", end, log, w.text())
	}
	if work := d.keep(run.Id); work == nil || !work.Saved {
		t.Fatalf("%+v", work)
	}
	if files := git("show", "--name-only", "--format=", "agent/APP-1-1"); strings.Contains(files, "started.txt") {
		t.Errorf("it got the tools for the workspace: %s", files)
	}
	filepath.WalkDir(w.runner.home, func(path string, file fs.DirEntry, err error) error {
		if err == nil && file.Type().IsRegular() {
			if text, _ := os.ReadFile(path); strings.Contains(string(text), pretendKey) {
				t.Errorf("the key is in %s", path)
			}
		}
		return nil
	})
	if strings.Contains(w.text(), "0123456789") {
		t.Errorf("it shows the key: %s", w.text())
	}
}

// Without a place for a key, such as on Linux, the page learns it before anybody starts an agent.
func TestTheRealOneWithoutAPlace(t *testing.T) {
	w, _, _ := realOne(t)
	w.runner.keys = nil
	found := w.runner.lookForTools(t.Context())
	if one := claudeIn(found); one.State != api.ToolFound || one.Key != api.KeyUnsupported {
		t.Errorf("%+v", one)
	}
	if words := strings.Join(w.runner.whatToDo(found), " "); !strings.Contains(words, "can't keep an API key") {
		t.Errorf("it says %q", words)
	}
	if got := w.refusal(aRun); !strings.HasSuffix(got, " no-key") {
		t.Error(got)
	}
}

// What no real run has tried yet stays closed, also if somebody said yes to it before.
func TestTheRealOneStaysClosed(t *testing.T) {
	a, _, _ := canAnswer(t)
	a.install(t, "git", "claude")
	place := &pretend.Place{}
	if err := place.Save(t.Context(), pretendKey); err != nil {
		t.Fatal(err)
	}
	a.runner.real, a.runner.keys = true, place
	if ids, err := a.runner.answerProjects(); len(ids) > 0 || err != nil {
		t.Errorf("it takes questions from %v, %v", ids, err)
	}
	if got, err := a.ask(t.Context(), oneRun, said{}); err == nil || !got.Known || got.Cost != 0 {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestTheRealOneBesideAWorkngn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	w, place, _ := realOne(t)
	if err := place.Save(t.Context(), pretendKey); err != nil {
		t.Fatal(err)
	}
	ownWorkngn(t, w.runner.home)
	found := w.runner.lookForTools(t.Context())
	if one := claudeIn(found); one.State != api.ToolFound || slices.Contains(w.runner.startsHere(), api.ToolClaude) {
		t.Errorf("beside a Workngn: %+v", one)
	}
	if words := strings.Join(w.runner.whatToDo(found), " "); !strings.Contains(words, "it has a Workngn of its own") {
		t.Errorf("it says %q", words)
	}
	if got := w.refusal(aRun); !strings.HasSuffix(got, " own-workngn") {
		t.Error(got)
	}
}
