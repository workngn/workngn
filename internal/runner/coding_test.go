//go:build darwin || linux

package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/codex/codextest"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/tool"
)

// pretendCodex is the agent in these tests. It writes down what it got.
func pretendCodex(t *codextest.Turn) {
	name := "first.txt"
	if t.GoesOn {
		name = "second.txt"
	}
	t.Writes(name, t.Rules+"\n"+t.Task)
	t.Runs("go test ./...", "ok "+madeUpKey, 0)
	if word := regexp.MustCompile("question-[a-z0-9]{12}").FindString(t.Rules); word != "" && !t.GoesOn {
		t.Says("I need to know.\n" + word + ` {"question":"Blue or red?","choices":["Blue","Red"]}`)
		return
	}
	if strings.Contains(t.Task, "leak") {
		t.Writes("leak.txt", madeUpKey) // it never gets the key, but whoever finds it must not publish it
	}
	t.Says("Changed: a file.")
}

func withCodex(run api.RunForRunner) api.RunForRunner {
	run.Tool = new(api.ToolCodex)
	return run
}

func codexProject(t *testing.T) (w *session, git func(args ...string) string) {
	w, project, git := aProject(t)
	w.runner.codexOn = true
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	if err := w.runner.changeConnected(t.Context(), func(now *connectedTools) error {
		now.Tools = append(now.Tools, api.ToolCodex)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return w, git
}

// The question names everything that can't be closed, before the yes counts.
func TestAllowingCodex(t *testing.T) {
	w, _ := codexProject(t)
	shown, err := w.rules(true, "main", "", "", "", "", "", "", "yes", "yes")
	if err != nil {
		t.Fatal(err)
	}
	for _, needed := range []string{"start settings (environment variables) of your other programs", "every command, not only those in your list", "to OpenAI", "past its cost limit", "less tightly than Claude Code"} {
		if !strings.Contains(shown, needed) {
			t.Errorf("%q isn't in %s", needed, shown)
		}
	}
	if chosen, err := w.runner.rulesFor(appID); err != nil || !chosen.Codex {
		t.Errorf("%+v %v", chosen, err)
	}
	if !strings.Contains(strings.Join(w.runner.limitRisks(), " "), "past its cost limit") {
		t.Error("the limits don't say it")
	}
	w.runner.codexOn = false
	if shown, err := w.rules(true, "main", "", "", "", "", "", "", "yes"); err != nil || strings.Contains(shown, "May agents work here with Codex") {
		t.Errorf("it's switched off: %v %s", err, shown)
	}
}

// Without both, the switch and the owner's yes, no program starts and no copy is made.
func TestCodexNeedsAYes(t *testing.T) {
	w, _ := codexProject(t)
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	refused := func(why string, tool api.CodingTool) {
		t.Helper()
		run := aRun
		run.Tool = &tool
		_, err := w.runner.beginner("/this/must/never/start", server{key: newKey()}, d)(context.Background(), d.home(run.Id), run, nil)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
	refused("hasn't allowed Codex", api.ToolCodex) // no rules at all
	if _, err := w.rules(true, "main", "", "go test *", "", "", "", "", "no", "yes"); err != nil {
		t.Fatal(err)
	}
	refused("workbench-runner rules APP --change", api.ToolCodex)
	if _, err := w.rules(true, "", "", "", "", "", "", "", "yes", "yes"); err != nil {
		t.Fatal(err)
	}
	refused("can't work with", api.ToolOpenCode)
	w.runner.codexOn = false
	refused("can't work with", api.ToolCodex)
	if copies, _ := filepath.Glob(filepath.Join(w.runner.home, "workbench-runs", "*")); len(copies) > 0 {
		t.Error(copies)
	}
}

// A ticket's whole way on the computer: a question, its answer, people's comments, and at the end another tool.
func TestATicketWithCodex(t *testing.T) {
	w, git := codexProject(t)
	if _, err := w.rules(true, "main", "", "", "", "", "", "", "yes", "yes"); err != nil {
		t.Fatal(err)
	}
	first := withCodex(aStretch(1, ""))
	first.Text.Skills = &[]api.AgentTextSkill{{SkillId: secondRun, Name: "look", Version: 1}}
	end, log, _ := w.whole(first)
	if end.State != tool.Finished || end.Asked == nil || end.Asked.Text != "Blue or red?" || end.How != tool.Estimated || end.Cost < 0.19 || end.Cost > 0.21 {
		t.Fatalf("%+v %s", end, log)
	}
	if strings.Contains(log, madeUpKey) || !strings.Contains(log, "can't use the skills") {
		t.Errorf("the log: %s", log)
	}

	back := withCodex(followUp())
	back.Text.Parts = []api.AgentTextPart{{Kind: api.AgentTextPartKindComment, Text: "Please leak nothing."}}
	end, log, work := w.whole(back)
	if end.State != tool.Finished || !end.Known() || end.Cost > 0.21 || end.Spent < 0.39 || end.Spent > 0.41 || strings.Contains(log, "memory of the earlier run is gone") {
		t.Fatalf("%+v %s", end, log)
	}
	if work == nil || !work.Saved || work.Secret == nil || !slices.Contains(*work.Secret, "leak.txt") {
		t.Errorf("%+v", work)
	}
	if text := git("show", "agent/APP-1-1:second.txt"); !strings.Contains(text, "commentsOnYourWork") || !strings.Contains(text, "leak nothing") {
		t.Errorf("the second task: %s", text)
	}
	if all := git("log", "-p", "agent/APP-1-1"); strings.Contains(all, madeUpKey) {
		t.Error("the key is on the branch")
	}
	filepath.WalkDir(w.runner.store.folder, func(path string, one os.DirEntry, err error) error {
		if err == nil && one.Type().IsRegular() {
			if text, _ := os.ReadFile(path); strings.Contains(string(text), madeUpKey) {
				t.Errorf("the key is in %s", path)
			}
		}
		return nil
	})

	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(d.codex, localName(first))
	write(t, filepath.Join(d.codex, thirdRun, "config.toml"), "") // its copy is gone
	write(t, filepath.Join(d.codex, "mine", "x"), "")
	d.tidyMemory(d.codex)
	if !there(memory) || there(filepath.Join(d.codex, thirdRun)) || !there(filepath.Join(d.codex, "mine")) {
		t.Error("only what no copy needs may go, and only what is ours")
	}

	// Another tool can't read this memory. It begins with the summary.
	third := followUp()
	third.Id, third.Number = thirdRun, 3
	end, log, _ = w.whole(third)
	if end.State != tool.Finished || !strings.Contains(log, "memory of the earlier run is gone") {
		t.Errorf("%+v %s", end, log)
	}
	mine, err := d.copies.List()
	if err != nil || len(mine) != 1 {
		t.Fatal(mine, err)
	}
	asks, ok := errors.AsType[*copies.ChangedError](d.copies.RemoveAnyway(t.Context(), mine[0].Entry(), "")) // leak.txt is on no branch
	if !ok {
		t.Fatal("it doesn't ask")
	}
	if err := d.copies.RemoveAnyway(t.Context(), mine[0].Entry(), asks.Seen); err != nil {
		t.Fatal(err)
	}
	if d.tidyMemory(d.codex); there(memory) {
		t.Error("Codex still remembers a run without a copy")
	}
}

// If the list of copies can't be read, nobody knows which session is still needed.
func TestCodexKeepsItsMemoryInDoubt(t *testing.T) {
	w, _ := codexProject(t)
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(d.codex, aRun.Id)
	write(t, filepath.Join(memory, "x"), "")
	write(t, filepath.Join(w.runner.store.folder, "copies", "APP-9-1", "copy.json"), "broken")
	if d.tidyMemory(d.codex); !there(memory) {
		t.Error("it's gone")
	}
}

// What was said with Codex stays when nobody can tell what is old. The person hears about it, once.
func TestCodexSaysWhatItCouldNotRemove(t *testing.T) {
	w, _ := codexProject(t)
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	d.say = func(format string, args ...any) { said++; t.Logf(format, args...) }
	tidy := d.memoryTidier()
	expect := func(what string, times int) {
		t.Helper()
		tidy()
		tidy()
		if said != times {
			t.Errorf("%s: it spoke %d times, not %d", what, said, times)
		}
	}
	expect("no folder yet", 0)
	write(t, d.codex, "not a folder")
	expect("the folder can't be read", 1)
	os.Remove(d.codex)
	expect("no folder again", 1)
	memory := filepath.Join(d.codex, aRun.Id)
	write(t, filepath.Join(memory, "x"), "")
	broken := filepath.Join(w.runner.store.folder, "copies", "APP-9-1")
	write(t, filepath.Join(broken, "copy.json"), "broken")
	expect("the copies can't be read", 2)
	os.RemoveAll(broken)
	if expect("all is well", 2); there(memory) {
		t.Error("it stays without a copy")
	}
}

// The server hears about Codex only from a runner that may start it. That is what switches it on there.
func TestWhatTheServerHearsAboutCodex(t *testing.T) {
	w, _ := codexProject(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w.runner.Helper = []string{self, HelperCommand}
	w.runner.find = func(string) (string, error) { return self, nil }
	if found := w.runner.lookForCodex(t.Context()); found.State != api.ToolReady || found.Version != "0.180.0" || !slices.Contains(w.runner.codingTools(), api.ToolCodex) {
		t.Errorf("%+v", found)
	}
	w.runner.codexOn = false
	if found := w.runner.lookForCodex(t.Context()); found.State != api.ToolFound || found.Version != "" || slices.Contains(w.runner.codingTools(), api.ToolCodex) {
		t.Errorf("%+v", found)
	}
	if tool.CodexIsOn() {
		t.Error("an ordinary program has it on")
	}
}
