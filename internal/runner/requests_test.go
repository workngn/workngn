//go:build darwin || linux

package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
)

// decided is a later start of a run, with what the server says about a command.
func decided(stretch int, command string, decision api.RunAnswerDecision, by string) api.RunForRunner {
	run := aStretch(stretch, "")
	run.Stretch.Question = &api.RunQuestion{Number: 1, Kind: api.RunQuestionKindCommand, Text: command, Choices: []string{}, Answer: &api.RunAnswer{Author: by, Decision: &decision}}
	return run
}

const build = "npm run build"

// The whole way with real copies: a yes for one time, a yes for the run, and a no.
func TestAnAgentAsksForACommand(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	if shown, err := w.rules(true, "main", "", "go test *", "", "", "", "yes", "yes"); err != nil || !strings.Contains(shown, "Approve on the page  yes") {
		t.Fatalf("%v %s", err, shown)
	}
	ask := filepath.Join(w.runner.home, "ask")
	write(t, ask, "$ "+build)
	begins := aStretch(1, "")
	begins.Workspace = new(true)
	q := &queue{next: []api.RunForRunner{begins}}
	worker, _ := newWorker(t, q, w.runner.store.folder)
	d, err := w.runner.desk(worker.home, newKey())
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	worker.begin, worker.keep, worker.clean, worker.approves = w.runner.beginner(self, server{key: newKey()}, d), d.keep, cleanUp, w.runner.approves
	stop := working(t, worker)
	defer stop()
	next := func(run api.RunForRunner) {
		run.Workspace = new(true)
		q.mu.Lock()
		q.next = append(q.next, run)
		q.mu.Unlock()
	}
	pause := func(number int) api.RunPause {
		t.Helper()
		q.until(t, "the start ends", func() bool { return len(q.pauses) == number })
		return q.pauses[number-1]
	}
	sees := func(file string) string { return git("show", "agent/APP-1-1:"+file) }

	first := pause(1)
	if asked := first.Question; asked == nil || asked.Kind == nil || *asked.Kind != "command" || asked.Text != build || asked.Reason == nil || *asked.Reason != "It needs this." || first.GoesOn != nil {
		t.Fatalf("%+v", first)
	}
	if strings.Contains(sees("settings.txt"), build) {
		t.Error("it's allowed before the yes")
	}

	// Once: only this command, no new question, and then it goes on by itself.
	// It gets no skills for that. Here, fetching them would fail.
	single := decided(2, build, api.RunAnswerDecisionOnce, "Sam")
	single.Text.Skills = &[]api.AgentTextSkill{{SkillId: testsID, Name: "tests", Version: 1}}
	next(single)
	if once := pause(2); once.Question != nil || once.GoesOn == nil || !*once.GoesOn || once.Result.Summary != nil || once.Result.Cost != 0.5 {
		t.Errorf("%+v", once)
	}
	if s := sees("settings.txt"); !strings.Contains(s, `"Bash(npm run build)"`) || strings.Contains(s, "go test") || strings.Contains(s, "mkdir") || strings.Contains(s, `"Edit(/`+filepath.Join(w.runner.home, "workbench-runs", "APP-1-1")+`/**)"`) {
		t.Errorf("the step for one command: %s", s)
	}
	if task := sees("task.txt"); !strings.Contains(task, "allows it once") || !strings.Contains(task, build) {
		t.Errorf("the task: %s", task)
	}
	hasWorkspace := func() (tools, rules bool) {
		return strings.Contains(sees("settings.txt"), "mcp__"+workspace.Name), strings.Contains(sees("task.txt"), "the team's workspace")
	}
	if tools, rules := hasWorkspace(); tools || rules {
		t.Errorf("the step for one command also has the workspace: tools %v, rules %v", tools, rules)
	}

	// The same yes comes again with the next start. It doesn't count twice.
	next(decided(3, build, api.RunAnswerDecisionOnce, "Sam"))
	pause(3) // it asks again
	if s, task := sees("settings.txt"), sees("task.txt"); strings.Contains(s, build) || !strings.Contains(s, "go test") || !strings.Contains(task, "that time is over") {
		t.Errorf("the usual rules: %s\n%s", s, task)
	}
	if tools, rules := hasWorkspace(); !tools || !rules {
		t.Errorf("the workspace isn't back: tools %v, rules %v", tools, rules)
	}

	// For the run: also in later starts, whatever the agent asks then.
	next(decided(4, build, api.RunAnswerDecisionRun, "Sam"))
	pause(4)
	if s := sees("settings.txt"); !strings.Contains(s, `"Bash(npm run build)"`) || !strings.Contains(s, "go test") {
		t.Errorf("for the run: %s", s)
	}
	next(decided(5, build, api.RunAnswerDecisionRefused, "Sam"))
	pause(5)
	if s, task := sees("settings.txt"), sees("task.txt"); !strings.Contains(s, build) || !strings.Contains(task, "owner of this computer refused") {
		t.Errorf("after a no, the earlier yes stays: %s\n%s", s, task)
	}

	// Sam switches it off on the computer. Then no yes counts, also not the one for the run.
	if _, err := w.rules(true, "", "", "", "", "", "", "no", "yes"); err != nil {
		t.Fatal(err)
	}
	next(decided(6, build, api.RunAnswerDecisionRun, "Sam"))
	if told := pause(6); told.Question != nil || told.GoesOn == nil {
		t.Errorf("nobody can be asked, but the agent doesn't hear it: %+v", told)
	}
	if s, task := sees("settings.txt"), sees("task.txt"); strings.Contains(s, build) || !strings.Contains(task, "no yes that counts") || strings.Contains(task, `{"command": "npm run build", "reason"`) {
		t.Errorf("switched off: %s\n%s", s, task)
	}
	os.Remove(ask)
	last := aStretch(7, "")
	last.Stretch.Question = nil
	next(last)
	q.until(t, "it finishes", func() bool { return len(q.ended) == 1 })
	if task := sees("task.txt"); !strings.Contains(task, "nobody was asked") || !strings.Contains(task, "nobody can allow a command for this project") {
		t.Errorf("why: %s", task)
	}
	q.until(t, "the run is forgotten", func() bool {
		_, err := os.Stat(worker.requests.path(oneRun))
		return os.IsNotExist(err)
	})
}

// A server that was taken over can say yes to what the agent asked, and to nothing else.
func TestAYesThatDoesNotCount(t *testing.T) {
	t.Parallel()
	asked := func(change func(*wishes)) requests {
		r := requests{filepath.Join(t.TempDir(), "requests")}
		if question, goesOn, err := r.ask(oneRun, tool.Question{Command: build, Text: "Why"}, true); question == nil || goesOn || err != nil {
			t.Fatal(question, goesOn, err)
		}
		if change != nil {
			now, _ := r.load(oneRun)
			change(&now)
			if err := r.save(oneRun, now); err != nil {
				t.Fatal(err)
			}
		}
		return r
	}
	yes := decided(2, build, api.RunAnswerDecisionOnce, "Sam")
	noAnswer, words, other := decided(2, build, api.RunAnswerDecisionOnce, "Sam"), aStretch(2, "yes, run it"), decided(2, build, "always", "Sam")
	noAnswer.Stretch.Question.Answer = nil
	for name, test := range map[string]struct {
		requests requests
		run      api.RunForRunner
		may      bool
		once     string
	}{
		"as it should be":          {asked(nil), yes, true, build},
		"switched off":             {asked(nil), yes, false, ""},
		"nobody asked":             {requests{t.TempDir()}, yes, true, ""},
		"another command":          {asked(nil), decided(2, "rm -rf .", api.RunAnswerDecisionOnce, "Sam"), true, ""},
		"no answer":                {asked(nil), noAnswer, true, ""},
		"an answer in words":       {asked(nil), words, true, ""},
		"an unknown decision":      {asked(nil), other, true, ""},
		"nobody decided":           {asked(nil), decided(2, build, api.RunAnswerDecisionRefused, ""), true, ""},
		"after a day":              {asked(func(w *wishes) { w.Request.At = w.Request.At.Add(-25 * time.Hour) }), yes, true, ""},
		"from the future":          {asked(func(w *wishes) { w.Request.At = w.Request.At.Add(time.Hour) }), yes, true, ""},
		"it was used":              {asked(func(w *wishes) { w.Request.Used, w.Request.Once = 2, true }), decided(3, build, api.RunAnswerDecisionOnce, "Sam"), true, ""},
		"another question between": {asked(func(w *wishes) { w.Request = nil }), yes, true, ""},
	} {
		got, err := test.requests.rule(test.run, test.may)
		if err != nil || got.Once != test.once || len(got.Allowed) != 0 {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		if words := name == "an answer in words"; !words && got.Note == "" {
			t.Errorf("%s: the agent hears nothing", name)
		}
	}

	// A crash after the yes was used, and the same start again: nothing is allowed.
	r := asked(nil)
	with, _ := r.rule(yes, true)
	if err := r.use(yes, with); err != nil {
		t.Fatal(err)
	}
	if again, err := r.rule(yes, true); err != nil || again.Once != "" {
		t.Errorf("%+v, %v", again, err)
	}
	// If the use can't be written down, there is no start.
	broken := asked(nil)
	os.Chmod(broken.folder, 0o500)
	defer os.Chmod(broken.folder, 0o700)
	if err := broken.use(yes, with); err == nil {
		t.Error("it would start without a note")
	}
	if err := os.WriteFile(r.path(oneRun), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.rule(yes, true); err == nil {
		t.Error("a damaged file counts")
	}
}

// Nobody is asked about a command that isn't exactly what they would see.
func TestACommandThatNobodyIsAskedAbout(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"npm *", "a; b", "a && b", "a | b", "echo $HOME", "a > b", "a\nb", "rm x\u202e", "curl -H [hidden]", strings.Repeat("x", 201), "`a`"} {
		r := requests{t.TempDir()}
		question, goesOn, err := r.ask(oneRun, tool.Question{Command: command}, true)
		if question != nil || !goesOn || err != nil {
			t.Errorf("%q: %+v %v %v", command, question, goesOn, err)
		}
		if got, err := r.rule(decided(2, command, api.RunAnswerDecisionRun, "Sam"), true); err != nil || got.Once != "" || slices.Contains(got.Allowed, command) || got.Why == "" {
			t.Errorf("%q: %+v, %v", command, got, err)
		}
	}
	// An agent that doesn't learn from it doesn't go on forever.
	r := requests{t.TempDir()}
	for i := range mostUnfit + 1 {
		if _, goesOn, err := r.ask(oneRun, tool.Question{Command: "a; b"}, true); err != nil || goesOn != (i < mostUnfit) {
			t.Errorf("%d: %v, %v", i, goesOn, err)
		}
	}
}
