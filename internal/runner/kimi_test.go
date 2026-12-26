//go:build darwin || linux

package runner

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/prices"
	"workbench/internal/runner/apikey/pretend"
	"workbench/internal/runner/kimi"
	"workbench/internal/runner/kimi/kimitest"
	"workbench/internal/runner/tool"
)

const keyOfKimi = "sk-ms-made-up_KEY-0123456789"

// pretendKimi is the agent in these tests. It writes down what it got.
func pretendKimi(t *kimitest.Turn) {
	name := "first.txt"
	if t.GoesOn {
		name = "second.txt"
	}
	if err := t.Asks(); err != nil {
		t.Says(err.Error())
		return
	}
	t.Writes(name, t.Rules+"\n"+t.Task)
	t.Says("Changed: a file.")
}

func withKimi(run api.RunForRunner) api.RunForRunner {
	run.Tool = new(api.ToolKimi)
	return run
}

// kimiProject has everything that Kimi needs, except the owner's two yeses, for the computer and for the project.
func kimiProject(t *testing.T) (w *session, git func(args ...string) string, keys *pretend.Place) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	programs := t.TempDir()
	for _, name := range []string{"kimi", "node"} {
		if err := os.Symlink(self, filepath.Join(programs, name)); err != nil {
			t.Fatal(err)
		}
	}
	// Not a symbolic link, because its library is looked for where the program really lies.
	if err := errors.Join(os.Link(self, filepath.Join(programs, "srt")), os.WriteFile(filepath.Join(programs, "index.js"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(programs, "rg"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { // for Linux
		t.Fatal(err)
	}
	t.Setenv("PATH", programs+string(filepath.ListSeparator)+os.Getenv("PATH"))
	company := httptest.NewServer(kimitest.Company(kimi.Model, keyOfKimi))
	t.Cleanup(company.Close)
	keys = &pretend.Place{}
	if err := keys.Save(t.Context(), string(prices.Moonshot)+" "+keyOfKimi); err != nil {
		t.Fatal(err)
	}
	w.runner.Helper = []string{self, HelperCommand}
	w.runner.find = exec.LookPath
	w.runner.kimiOn, w.runner.kimiKeys, w.runner.kimiAddress = true, keys, company.URL+"/v1"
	return w, git, keys
}

// The question before the first use says what happens with what an agent reads, and what it costs. So does the one for a
// project. Without both yeses, nothing starts.
func TestKimiNeedsTwoYeses(t *testing.T) {
	w, _, keys := kimiProject(t)
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	refused := func(why string) {
		t.Helper()
		run := withKimi(aRun)
		_, err := w.runner.beginner("/this/must/never/start", server{key: newKey()}, d)(context.Background(), d.home(run.Id), run, nil)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
	refused("hasn't connected Kimi")
	shown, err := w.asks(func() error { return w.runner.ConnectCodingTools(t.Context(), "kimi") }, "yes")
	if err != nil {
		t.Fatal(err)
	}
	for _, needed := range []string{kimi.Training, "goes to Moonshot AI", "cost US$2.00 to US$4.00 to read and US$10.00 to US$20.00 to write", "US$50 a day for all runs", "opens no project"} {
		if !strings.Contains(shown, needed) {
			t.Errorf("%q isn't in %s", needed, shown)
		}
	}
	refused("hasn't allowed Kimi for this project")
	shown, err = w.rules(true, "main", "", "", "", "", "", "", "yes", "yes")
	if err != nil {
		t.Fatal(err)
	}
	question, risks, _ := strings.Cut(shown, "The new rules for")
	for _, text := range []string{question, risks} {
		if !strings.Contains(text, kimi.Training) || !strings.Contains(text, "less tightly than Claude Code") {
			t.Errorf("the rules don't say it: %s", text)
		}
	}
	if chosen, err := w.runner.rulesFor(appID); err != nil || !chosen.Kimi || chosen.OpenCode || chosen.Codex {
		t.Errorf("%+v %v", chosen, err)
	}
	if err := keys.Delete(t.Context()); err != nil {
		t.Fatal(err)
	}
	refused("workbench-runner kimi key")
	if found := w.runner.lookForKimi(t.Context()); found.State != api.ToolFound {
		t.Errorf("without a key: %+v", found)
	}
	if err := w.runner.CodingTools(t.Context()); err != nil || !strings.Contains(w.text(), "no API key of Moonshot AI for Kimi") {
		t.Errorf("the list: %v %s", err, w.text())
	}
	w.runner.kimiOn = false
	refused("can't work with")
	if copies, _ := filepath.Glob(filepath.Join(w.runner.home, "workbench-runs", "*")); len(copies) > 0 {
		t.Error(copies)
	}
}

// Without the switch, the server hears nothing of Kimi, and nobody is asked about it.
func TestWithoutKimi(t *testing.T) {
	w, _, _ := kimiProject(t)
	found := w.runner.lookForTools(t.Context())
	if last := found.Tools[len(found.Tools)-1]; last.Tool != api.ToolKimi || last.State != api.ToolReady || last.Version != kimi.Version {
		t.Fatalf("%+v", found)
	}
	w.runner.kimiOn = false
	found = w.runner.lookForTools(t.Context())
	for _, one := range found.Tools {
		if one.Tool == api.ToolKimi {
			t.Error("the server hears of it")
		}
	}
	if others := w.runner.otherPrograms(found); len(others) == 0 || others[len(others)-1].Text != "Found Kimi, but agents in Workngn can't use it yet." && !strings.Contains(others[0].Text, "Found Kimi") {
		t.Errorf("%+v", others)
	}
	if shown, err := w.rules(true, "main", "", "", "", "", "", "", "yes"); err != nil || strings.Contains(shown, "Kimi") {
		t.Errorf("%v %s", err, shown)
	}
}

// A ticket's whole way on the computer: work with its cost, people's comments with the same memory, and the end of the
// memory with the copy.
func TestATicketWithKimi(t *testing.T) {
	w, git, _ := kimiProject(t)
	w.connectTool(api.ToolKimi)
	if _, err := w.rules(true, "main", "", "", "", "", "", "", "yes", "yes"); err != nil {
		t.Fatal(err)
	}
	const once = 0.04 // US$: 10,000 tokens to read and 2,000 to write
	end, log, work := w.whole(withKimi(aStretch(1, "")))
	if end.State != tool.Finished || end.Cost != once || !end.Known() || end.Model != kimi.Model || work == nil || !work.Saved || strings.Contains(log, keyOfKimi) {
		t.Fatalf("%+v %s %+v", end, log, work)
	}
	back := withKimi(followUp())
	back.Text.Parts = []api.AgentTextPart{{Kind: api.AgentTextPartKindComment, Text: "Please add a test."}}
	end, log, _ = w.whole(back)
	if end.State != tool.Finished || strings.Contains(log, "memory of the earlier run is gone") {
		t.Fatalf("%+v %s", end, log)
	}
	if text := git("show", "agent/APP-1-1:second.txt"); !strings.Contains(text, "add a test") {
		t.Errorf("the second task: %s", text)
	}
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(d.kimi, localName(aRun))
	if d.memoryTidier()(); !there(memory) {
		t.Error("a run with a copy can still go on")
	}
	mine, err := d.copies.List()
	if err != nil || len(mine) != 1 {
		t.Fatal(mine, err)
	}
	if err := d.copies.RemoveAnyway(t.Context(), mine[0].Entry(), ""); err != nil {
		t.Fatal(err)
	}
	if d.memoryTidier()(); there(memory) {
		t.Error("Kimi still remembers a run without a copy")
	}
}
