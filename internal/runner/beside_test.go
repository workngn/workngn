package runner

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/keyplaces"
)

// Beside a Workngn on the same computer, Claude Code can't start. So the page learns it before anybody starts an agent,
// the runner takes no run for it, and everything is as before when that Workngn is gone.
func TestBesideAnOwnWorkngn(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	w := connected(t)
	w.install(t, "git", "claude")
	w.runner.home = t.TempDir()
	q := &queue{}
	work, started := newWorker(t, q, t.TempDir())
	work.tools = w.runner.startsHere

	free := w.runner.lookForClaude(t.Context())
	if free.State != api.ToolReady || free.Version == "" || !slices.Contains(w.runner.startsHere(), api.ToolClaude) {
		t.Fatalf("without one: %+v", free)
	}
	place := ownWorkngn(t, w.runner.home)
	found := w.runner.lookForTools(t.Context())
	if one := claudeIn(found); one.State != api.ToolFound || one.Version != "" {
		t.Errorf("beside one: %+v", one)
	}
	if words := strings.Join(w.runner.whatToDo(found), " "); !strings.Contains(words, "it has a Workngn of its own") {
		t.Errorf("it says %q", words)
	}
	if err := work.take(t.Context()); err != nil || len(q.claims) != 0 || len(started) != 0 {
		t.Errorf("it asked for work: %v, %v", err, q.claims)
	}
	if err := os.RemoveAll(place); err != nil {
		t.Fatal(err)
	}
	if again := w.runner.lookForClaude(t.Context()); again != free {
		t.Errorf("after it: %+v", again)
	}
}

// Kimi can't start there either. A key is only missing if one would help.
func TestKimiBesideAnOwnWorkngn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	w, _, keys := kimiProject(t)
	w.runner.home = t.TempDir()
	says := func(state api.ToolState, words string) {
		t.Helper()
		found := w.runner.lookForKimi(t.Context())
		if problem := w.runner.toolProblem(t.Context(), found); found.State != state || !strings.Contains(problem, words) || words == "" && problem != "" {
			t.Errorf("%+v: %q", found, problem)
		}
	}
	says(api.ToolReady, "")
	place := ownWorkngn(t, w.runner.home)
	says(api.ToolFound, "it has a Workngn of its own")
	if slices.Contains(w.runner.startsHere(), api.ToolKimi) {
		t.Error("the runner would take a run for it")
	}
	if err := keys.Delete(t.Context()); err != nil {
		t.Fatal(err)
	}
	says(api.ToolFound, "it has a Workngn of its own")
	if err := os.RemoveAll(place); err != nil {
		t.Fatal(err)
	}
	says(api.ToolFound, "key")
}

// ownWorkngn puts the folder of one into this home, as its first start does.
func ownWorkngn(t *testing.T, home string) string {
	t.Helper()
	place := keyplaces.Locals(home)[0]
	if err := os.MkdirAll(place.Folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(place.Folder, "port"), []byte("8470\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return place.Folder
}
