//go:build !windows

package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	isForm          = `"kind":"rules"`
	isAgain         = `"kind":"rulesAgain"`
	isRulesQuestion = `"kind":"rulesQuestion"`
	good            = `{"kind":"rules","rules":{"from":" main ","prepare":"make","commands":"go test *, go vet *","read":"~/handbook","websites":"Example.com","show":true}}`
)

// last returns the newest message of a kind, and how many there were.
func (w *session) last(kind string) (last map[string]any, count int) {
	w.t.Helper()
	for _, message := range w.lines() {
		if message["kind"] == kind {
			last, count = message, count+1
		}
	}
	return last, count
}

// The app gets what the terminal shows, and nothing counts before the yes.
func TestTheAppChoosesRules(t *testing.T) {
	t.Parallel()
	w, project := withRules(t)
	handbook := filepath.Join(w.runner.home, "handbook")
	write(t, filepath.Join(handbook, "x"), "")
	write(t, filepath.Join(project, "go.mod"), "module x\n")
	requests := len(w.server.folders())
	w.shown.Reset()
	w.startApp(t, "rules", "app")
	w.waitFor(isForm)
	form, _ := w.last("rules")
	if form["prefix"] != "APP" || form["project"] != "Web app" || form["suggested"] != true || !strings.Contains(fmt.Sprint(form["rules"]), "commands:go test *") {
		t.Errorf("%v", form)
	}
	w.typeLine(saysYes) // too early
	w.typeLine(`{"kind":"rules"}`)
	w.typeLine(strings.Replace(good, "go vet *", "* x", 1))
	w.waitFor(isAgain)
	if again, _ := w.last("rulesAgain"); !strings.Contains(fmt.Sprint(again["text"]), "would allow too much") {
		t.Errorf("%v", again)
	}
	w.typeLine(good)
	w.waitFor(isRulesQuestion)
	if w.saved() != nil {
		t.Fatal("saved without a yes")
	}
	question, _ := w.last("rulesQuestion")
	shown := fmt.Sprint(question)
	if !strings.Contains(shown, "New rules count when a run starts, or goes on after a question. “Show changes” counts at once, also for a run that works now.") {
		t.Error("the question doesn't say when the rules count")
	}
	for _, text := range []string{"value:main", "value:go test *, go vet *", handbook, "value:example.com", "with all your rights", "can start any other", "a way out", "sends to Anthropic", "keeps it for 90 days", "Limits", "CLAUDE.md"} {
		if !strings.Contains(shown, text) {
			t.Errorf("no %q in %s", text, shown)
		}
	}
	if strings.Contains(shown, "allow commands in your name") {
		t.Error("it names the risk of something that wasn't chosen")
	}
	w.typeLine(saysYes)
	if reason, text := w.ending(); reason != "done" || text != "Done. New rules count when a run starts, or goes on after a question. “Show changes” counts at once, also for a run that works now." {
		t.Error(reason, text)
	}
	got := w.saved()
	if got == nil || got.From != "main" || got.Prepare != "make" || !slices.Equal(got.Commands, []string{"go test *", "go vet *"}) ||
		!slices.Equal(got.Read, []string{handbook}) || !slices.Equal(got.Websites, []string{"example.com"}) || !got.Show || got.Approve || got.Answers {
		t.Fatalf("%+v", got)
	}
	if sent := w.server.folders(); len(sent) != requests {
		t.Errorf("the server heard of it: %+v", sent)
	}
}

// Without a yes to the question, or if something changed meanwhile, the rules stay as they were.
func TestTheAppChangesNoRules(t *testing.T) {
	t.Parallel()
	ask := func(w *session) { w.typeLine(good); w.waitFor(isRulesQuestion) }
	for name, one := range map[string]struct {
		reason string
		do     func(w *session, project string)
	}{
		"back and closed": {"stopped", func(w *session, _ string) {
			ask(w)
			w.typeLine(saysNo)
			w.waitFor(isAgain)
			w.typeLine(saysYes) // nobody asks any more
			w.typeLine(`{"kind":"stop"}`)
		}},
		"closed at the form":     {"stopped", func(w *session, _ string) { w.keyboard.Close() }},
		"closed at the question": {"stopped", func(w *session, _ string) { ask(w); w.keyboard.Close() }},
		"the folder is allowed again": {"error", func(w *session, project string) {
			ask(w)
			computer, err := w.runner.connectedComputer()
			if err != nil {
				w.t.Fatal(err)
			}
			if err := w.runner.changeFolders(w.t.Context(), *computer, func(list []approval) ([]approval, error) {
				list[0].ID = "another"
				return list, nil
			}); err != nil {
				w.t.Fatal(err)
			}
			w.typeLine(saysYes)
		}},
		"a folder to read leads elsewhere": {"error", func(w *session, _ string) {
			ask(w)
			handbook, other := filepath.Join(w.runner.home, "handbook"), filepath.Join(w.runner.home, "other")
			write(w.t, filepath.Join(other, "x"), "")
			if err := os.RemoveAll(handbook); err != nil {
				w.t.Fatal(err)
			}
			if err := os.Symlink(other, handbook); err != nil {
				w.t.Fatal(err)
			}
			w.typeLine(saysYes)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, project := withRules(t)
			w.t = t
			write(t, filepath.Join(w.runner.home, "handbook", "x"), "")
			w.shown.Reset()
			w.startApp(t, "rules", "APP")
			w.waitFor(isForm)
			one.do(w, project)
			if reason, text := w.ending(); reason != one.reason {
				t.Error(reason, text)
			}
			if got := w.saved(); got != nil {
				t.Errorf("saved: %+v", got)
			}
		})
	}
}

// The app asks only for a tool that this program may start. A yes that nobody was asked for doesn't count.
func TestTheAppAsksForOtherTools(t *testing.T) {
	t.Parallel()
	for _, on := range []struct{ codex, openCode, kimi bool }{{true, false, false}, {false, true, false}, {true, true, false}, {false, false, true}, {false, false, false}} {
		w, _ := withRules(t)
		w.runner.codexOn, w.runner.openCodeOn, w.runner.kimiOn = on.codex, on.openCode, on.kimi
		write(t, filepath.Join(w.runner.home, "handbook", "x"), "")
		w.shown.Reset()
		w.startApp(t, "rules", "APP")
		w.waitFor(isForm)
		if form, _ := w.last("rules"); strings.Contains(fmt.Sprint(form["offers"]), "codex") != on.codex || strings.Contains(fmt.Sprint(form["offers"]), "openCode") != on.openCode || strings.Contains(fmt.Sprint(form["offers"]), "kimi") != on.kimi {
			t.Errorf("%+v: %v", on, form)
		}
		w.typeLine(strings.Replace(good, `"show":true`, `"codex":true,"openCode":true,"kimi":true`, 1))
		w.waitFor(isRulesQuestion)
		question, _ := w.last("rulesQuestion")
		if strings.Contains(fmt.Sprint(question), "sends what an agent reads to OpenAI") != on.codex || strings.Contains(fmt.Sprint(question), "Sandbox Runtime") != (on.openCode || on.kimi) || strings.Contains(fmt.Sprint(question), "improve and train the services of Moonshot AI") != on.kimi {
			t.Errorf("%+v: %v", on, question)
		}
		w.typeLine(saysYes)
		if reason, text := w.ending(); reason != "done" {
			t.Error(reason, text)
		}
		if got := w.saved(); got == nil || got.Codex != on.codex || got.OpenCode != on.openCode || got.Kimi != on.kimi {
			t.Errorf("%+v: %+v", on, got)
		}
	}
}
