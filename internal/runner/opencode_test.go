//go:build darwin || linux

package runner

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/opencode/opencodetest"
	"workbench/internal/runner/tool"
)

// pretendOpenCode is the agent in these tests. It writes down what it got.
func pretendOpenCode(t *opencodetest.Turn) {
	name := "first.txt"
	if t.GoesOn {
		name = "second.txt"
	}
	t.Writes(name, t.Rules+"\n"+t.Task)
	t.Runs("go test ./...", "ok", 0)
	t.Says("Changed: a file.")
}

const localModel = "pretend-coder:7b"

func withOpenCode(run api.RunForRunner) api.RunForRunner {
	run.Tool = new(api.ToolOpenCode)
	return run
}

// openCodeProject has everything that OpenCode needs, except the owner's yes for the project.
func openCodeProject(t *testing.T) (w *session, git func(args ...string) string) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	programs := t.TempDir()
	for _, name := range []string{"opencode", "srt"} {
		if err := os.Symlink(self, filepath.Join(programs, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(programs, "rg"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { // for Linux
		t.Fatal(err)
	}
	t.Setenv("PATH", programs+string(filepath.ListSeparator)+os.Getenv("PATH"))
	model := httptest.NewServer(opencodetest.Model(localModel))
	t.Cleanup(model.Close)
	w.runner.Helper = []string{self, HelperCommand}
	w.runner.find = exec.LookPath
	w.runner.openCodeOn = true
	if _, err := w.asks(func() error { return w.runner.ChooseOpenCodeAI(t.Context(), model.URL+"/v1/", localModel) }, "yes"); err != nil {
		t.Fatal(err)
	}
	return w, git
}

// allowOpenCode is the owner's yes in the terminal.
func (w *session) allowOpenCode() string {
	w.t.Helper()
	shown, err := w.rules(true, "main", "", "", "", "", "", "", "yes", "yes")
	if err != nil {
		w.t.Fatal(err)
	}
	return shown
}

// The question names everything that can't be closed, before the yes counts.
func TestAllowingOpenCode(t *testing.T) {
	w, _ := openCodeProject(t)
	shown := w.allowOpenCode()
	for _, needed := range []string{"every program that listens on this computer", "change what OpenCode remembers", "less tightly than Claude Code"} {
		if !strings.Contains(shown, needed) {
			t.Errorf("%q isn't in %s", needed, shown)
		}
	}
	if chosen, err := w.runner.rulesFor(appID); err != nil || !chosen.OpenCode || chosen.Codex {
		t.Errorf("%+v %v", chosen, err)
	}
	w.runner.openCodeOn = false
	if shown, err := w.rules(true, "main", "", "", "", "", "", "", "yes"); err != nil || strings.Contains(shown, "May agents work here with OpenCode") {
		t.Errorf("it's switched off: %v %s", err, shown)
	}
}

// Without all three, the switch, the owner's yes and an AI service, no program starts and no copy is made.
func TestOpenCodeNeedsAYes(t *testing.T) {
	w, _ := openCodeProject(t)
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	refused := func(why string) {
		t.Helper()
		run := withOpenCode(aRun)
		_, err := w.runner.beginner("/this/must/never/start", server{key: newKey()}, d)(context.Background(), d.home(run.Id), run, nil)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
	refused("hasn't allowed OpenCode") // no rules at all
	w.runner.codexOn = true
	if _, err := w.rules(true, "main", "", "", "", "", "", "", "yes", "no", "yes"); err != nil { // Codex, and not OpenCode
		t.Fatal(err)
	}
	refused("workbench-runner rules APP --change")
	w.runner.codexOn = false
	w.allowOpenCode()
	w.runner.openCodeOn = false
	refused("can't work with")
	w.runner.openCodeOn = true
	if err := w.runner.ForgetOpenCodeAI(t.Context()); err != nil {
		t.Fatal(err)
	}
	refused("workbench-runner opencode <address> <model>")
	if copies, _ := filepath.Glob(filepath.Join(w.runner.home, "workbench-runs", "*")); len(copies) > 0 {
		t.Error(copies)
	}
}

// A ticket's whole way on the computer: work, people's comments with the same memory, another tool, and the end of
// the memory with the copy.
func TestATicketWithOpenCode(t *testing.T) {
	w, git := openCodeProject(t)
	w.allowOpenCode()
	end, log, work := w.whole(withOpenCode(aStretch(1, "")))
	if end.State != tool.Finished || end.Cost != 0 || !end.Known() || end.Model != localModel || work == nil || !work.Saved {
		t.Fatalf("%+v %s %+v", end, log, work)
	}
	back := withOpenCode(followUp())
	back.Text.Parts = []api.AgentTextPart{{Kind: api.AgentTextPartKindComment, Text: "Please add a test."}}
	end, log, _ = w.whole(back)
	if end.State != tool.Finished || strings.Contains(log, "memory of the earlier run is gone") {
		t.Fatalf("%+v %s", end, log)
	}
	if text := git("show", "agent/APP-1-1:second.txt"); !strings.Contains(text, "commentsOnYourWork") || !strings.Contains(text, "add a test") {
		t.Errorf("the second task: %s", text)
	}

	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(d.openCode, localName(aRun))
	write(t, filepath.Join(d.openCode, thirdRun, "session"), "") // its copy is gone
	write(t, filepath.Join(d.openCode, "mine", "x"), "")
	d.memoryTidier()()
	if !there(memory) || there(filepath.Join(d.openCode, thirdRun)) || !there(filepath.Join(d.openCode, "mine")) {
		t.Error("only what no copy needs may go, and only what is ours")
	}

	// Another tool can't read this memory. It begins with the summary.
	third := followUp()
	third.Id, third.Number = thirdRun, 3
	if end, log, _ = w.whole(third); end.State != tool.Finished || !strings.Contains(log, "memory of the earlier run is gone") {
		t.Errorf("%+v %s", end, log)
	}
	mine, err := d.copies.List()
	if err != nil || len(mine) != 1 {
		t.Fatal(mine, err)
	}
	if err := d.copies.RemoveAnyway(t.Context(), mine[0].Entry(), ""); err != nil {
		t.Fatal(err)
	}
	if d.memoryTidier()(); there(memory) {
		t.Error("OpenCode still remembers a run without a copy")
	}
}

// Neither the person's key nor one for Codex reaches OpenCode, so a company as the AI service is refused.
func TestOpenCodeGetsNoKey(t *testing.T) {
	w, _ := openCodeProject(t)
	w.allowOpenCode()
	company := aiService{Address: "https://api.openai.com/v1", Model: "gpt-6.1-sol"}
	if w.runner.keyFor(w.runner.openCode(company)) != nil {
		t.Error("it gets a key")
	}
	write(t, w.runner.openCodeAIPath(), `{"address":"https://api.openai.com/v1","model":"gpt-6.1-sol"}`) // by hand
	if _, err := w.runner.codingFor(withOpenCode(aRun), rules{OpenCode: true}); err == nil || !strings.Contains(err.Error(), "a program on this computer") {
		t.Error(err)
	}
	if found := w.runner.lookForOpenCode(t.Context()); found.State != api.ToolFound {
		t.Errorf("%+v", found)
	}
}

// The server hears about OpenCode only from a runner that may start it and has somebody who answers.
func TestWhatTheServerHearsAboutOpenCode(t *testing.T) {
	w, _ := openCodeProject(t)
	hears := func(state api.ToolState, version string, offers bool) {
		t.Helper()
		if found := w.runner.lookForOpenCode(t.Context()); found.State != state || found.Version != version || slices.Contains(w.runner.codingTools(), api.ToolOpenCode) != offers {
			t.Errorf("%+v", found)
		}
	}
	hears(api.ToolReady, "2.6.7", true)
	w.runner.openCodeOn = false
	hears(api.ToolFound, "", false)
	w.runner.openCodeOn = true
	if err := w.runner.ForgetOpenCodeAI(t.Context()); err != nil {
		t.Fatal(err)
	}
	hears(api.ToolFound, "", true)
	if tool.OpenCodeIsOn() {
		t.Error("an ordinary program has it on")
	}
}

// Only a program on this computer can be chosen, and only after a yes.
func TestChoosingAnAIServiceForOpenCode(t *testing.T) {
	t.Parallel()
	w := connected(t)
	choose := func(address, model string, answers ...string) (string, error) {
		return w.asks(func() error { return w.runner.ChooseOpenCodeAI(t.Context(), address, model) }, answers...)
	}
	const local = "http://127.0.0.1:11434/v1"
	for _, address := range []string{"https://api.openai.com/v1", "http://ana:hunter2@127.0.0.1/v1", "http://192.168.1.7:11434/v1", "https://example.com/v1", "http://127.0.0.1.example.com/v1", ""} {
		if _, err := choose(address, "coder"); err == nil || !strings.Contains(err.Error(), "a program on this computer") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", address, err)
		}
	}
	if _, err := choose(local, "--two words"); err == nil {
		t.Error("this is no model")
	}
	if _, err := choose(local, "coder", "no"); err == nil || there(w.runner.openCodeAIPath()) {
		t.Error("the no doesn't count")
	}
	if shown, err := choose("http://localhost:11434/v1/", "coder:7b", "yes"); err != nil || !strings.Contains(shown, "one that you trust") {
		t.Fatal(err, shown)
	}
	if now, err := w.runner.openCodeAI(); err != nil || now != (aiService{local, "coder:7b"}) {
		t.Errorf("%+v %v", now, err)
	}
	if shown, err := w.asks(w.runner.ShowOpenCodeAI); err != nil || !strings.Contains(shown, "coder:7b at "+local) {
		t.Error(err, shown)
	}
	if err := w.runner.ForgetOpenCodeAI(t.Context()); err != nil {
		t.Fatal(err)
	}
	if shown, err := w.asks(w.runner.ShowOpenCodeAI); err != nil || !strings.Contains(shown, "No AI service") {
		t.Error(err, shown)
	}
}
