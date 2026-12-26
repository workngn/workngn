package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/tool"
)

// Beside a Workngn on the same computer, Claude Code needs more programs. Without them, the page learns it before anybody
// starts an agent, and everything is as before when that Workngn is gone.
func TestBesideAnOwnWorkngn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	w := connected(t)
	w.install(t, "git", "claude")
	w.runner.home = t.TempDir()
	t.Setenv("HOME", w.runner.home)

	free := w.runner.lookForClaude(t.Context())
	if free.State != api.ToolReady || free.Version == "" || !slices.Contains(w.runner.startsHere(), api.ToolClaude) {
		t.Fatalf("without one: %+v", free)
	}
	place := ownWorkngn(t, w.runner.home)
	if beside := w.runner.lookForClaude(t.Context()); beside != free || !slices.Contains(w.runner.startsHere(), api.ToolClaude) {
		t.Errorf("beside one: %+v", beside)
	}
	all := w.runner.find
	w.runner.find = func(name string) (string, error) {
		if name == "srt" {
			return "", exec.ErrNotFound
		}
		return all(name)
	}
	found := w.runner.lookForTools(t.Context())
	if one := claudeIn(found); one.State != api.ToolNeedsPackages || one.Version != "" {
		t.Errorf("without Sandbox Runtime: %+v", one)
	}
	if words := strings.Join(w.runner.whatToDo(found), " "); !strings.Contains(words, "Node and the program Sandbox Runtime") {
		t.Errorf("it says %q", words)
	}
	if err := os.RemoveAll(place); err != nil {
		t.Fatal(err)
	}
	if again := w.runner.lookForClaude(t.Context()); again != free {
		t.Errorf("after it: %+v", again)
	}
}

// A ticket's way on the computer beside a Workngn: work, and people's comments with the same memory. Then an answer in a
// channel. Claude Code has its memory and its settings in a folder of ours, and no key.
func TestATicketBesideAnOwnWorkngn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	w, project, git := aProject(t)
	w.install(t, "git", "claude")
	place := ownWorkngn(t, w.runner.home)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.rules(true, "main", "", "", "", "", "", "", "yes"); err != nil {
		t.Fatal(err)
	}
	end, log, work := w.whole(aStretch(1, ""))
	if end.State != tool.Finished || !end.Known() || end.How != tool.Estimated || work == nil || !work.Saved {
		t.Fatalf("%+v %s %+v", end, log, work)
	}
	settings := git("show", "agent/APP-1-1:settings.txt")
	if !strings.Contains(settings, `"enabled": false`) || !strings.Contains(settings, place) || strings.Contains(settings, madeUpKey) {
		t.Errorf("its settings: %s", settings)
	}
	sessions, _ := filepath.Glob(filepath.Join(w.runner.store.folder, "claude", "*", "memory", "projects", "*", "*.jsonl"))
	if len(sessions) != 1 || there(filepath.Join(w.runner.home, ".claude")) {
		t.Errorf("its memory: %v", sessions)
	}
	if end, log, _ = w.whole(followUp()); end.State != tool.Finished || strings.Contains(log, "memory of the earlier run is gone") {
		t.Errorf("%+v %s", end, log)
	}
}

// Kimi works there too: a ticket, and going on with the same memory. Without its programs or its key, the person reads why not.
func TestKimiBesideAnOwnWorkngn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	w, git, keys := kimiProject(t)
	place := ownWorkngn(t, w.runner.home)
	if _, err := w.asks(func() error { return w.runner.ConnectCodingTools(t.Context(), "kimi") }, "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.rules(true, "main", "", "", "", "", "", "", "yes", "yes"); err != nil {
		t.Fatal(err)
	}
	says := func(state api.ToolState, words string) {
		t.Helper()
		found := w.runner.lookForKimi(t.Context())
		if problem := w.runner.toolProblem(t.Context(), found); found.State != state || !strings.Contains(problem, words) || words == "" && problem != "" {
			t.Errorf("%+v: %q", found, problem)
		}
	}
	says(api.ToolReady, "")
	if !slices.Contains(w.runner.startsHere(), api.ToolKimi) {
		t.Error("the runner takes no run for it")
	}
	end, log, work := w.whole(withKimi(aStretch(1, "")))
	if end.State != tool.Finished || !end.Known() || work == nil || !work.Saved || git("show", "agent/APP-1-1:first.txt") == "" {
		t.Fatalf("%+v %s %+v", end, log, work)
	}
	settings, _ := filepath.Glob(filepath.Join(w.runner.store.folder, "kimi", "*", "session"))
	if len(settings) != 1 {
		t.Errorf("its memory: %v", settings)
	}
	if end, log, _ = w.whole(withKimi(followUp())); end.State != tool.Finished || strings.Contains(log, "memory of the earlier run is gone") {
		t.Errorf("%+v %s", end, log)
	}
	all := w.runner.find
	w.runner.find = func(name string) (string, error) {
		if name == "srt" {
			return "", exec.ErrNotFound
		}
		return all(name)
	}
	says(api.ToolNeedsPackages, "Kimi needs Node and the program Sandbox Runtime")
	w.runner.find = all
	if err := keys.Delete(t.Context()); err != nil {
		t.Fatal(err)
	}
	says(api.ToolFound, "key")
	if err := os.RemoveAll(place); err != nil {
		t.Fatal(err)
	}
	says(api.ToolFound, "key")
}

// Nothing keeps Codex away from the messages there yet, so it doesn't start, and the person reads why.
func TestCodexNotBesideAnOwnWorkngn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	w := connected(t)
	w.runner.home, w.runner.codexOn = t.TempDir(), true
	ownWorkngn(t, w.runner.home)
	found := w.runner.unlessBeside(api.ToolOnComputer{Tool: api.ToolCodex, State: api.ToolReady, Version: "1"})
	if problem := w.runner.toolProblem(t.Context(), found); found.State != api.ToolFound || found.Version != "" || !strings.Contains(problem, "it has a Workngn of its own") {
		t.Errorf("%+v: %q", found, problem)
	}
	if slices.Contains(w.runner.startsHere(), api.ToolCodex) {
		t.Error("the runner would take a run for it")
	}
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
