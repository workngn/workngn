//go:build !windows

package runner

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

// elsewhere changes the rules of the first folder, as another window does.
func (w *session) elsewhere(change func(now *rules)) {
	w.t.Helper()
	computer, err := w.runner.connectedComputer()
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.runner.changeFolders(w.t.Context(), *computer, func(list []approval) ([]approval, error) {
		if list[0].Rules == nil {
			list[0].Rules = &rules{}
		}
		change(list[0].Rules)
		return list, nil
	}); err != nil {
		w.t.Fatal(err)
	}
}

// A lower limit from another window never vanishes without a word.
func TestTheLimitsChangeWhileTheAppShowsThem(t *testing.T) {
	t.Parallel()
	w := connected(t)
	set := func(now limits) {
		t.Helper()
		if _, saved, err := w.runner.changeLimits(t.Context(), w.limitsNow(), now); err != nil || !saved {
			t.Fatal(saved, err)
		}
	}
	w.startApp(t, "rules")
	w.waitFor(isLimits)
	set(limits{60, 4, 8})
	w.typeLine(typeLimits("30", "10", "50")) // only the minutes are new
	form := w.waitForMore("limits", 2)
	if fmt.Sprint(form["limits"]) != "map[cost:4 day:8 minutes:30]" || !strings.Contains(fmt.Sprint(form["text"]), "60 minutes and US$4 for a run, US$8 a day") {
		t.Errorf("%v", form)
	}
	if now := w.limitsNow(); now != (limits{60, 4, 8}) {
		t.Fatalf("saved: %v", now)
	}
	set(limits{60, 3, 8}) // once more
	w.typeLine(typeLimits("30", "5", "8"))
	if form := w.waitForMore("limits", 3); fmt.Sprint(form["limits"]) != "map[cost:5 day:8 minutes:30]" { // what was typed stays
		t.Errorf("%v", form)
	}
	w.typeLine(typeLimits("30", "5", "8"))
	if reason, text := w.ending(); reason != "done" {
		t.Error(reason, text)
	}
	if now := w.limitsNow(); now != (limits{30, 5, 8}) {
		t.Errorf("%v", now)
	}
}

func (w *session) limitsNow() limits {
	w.t.Helper()
	now, err := w.runner.spending().limits()
	if err != nil {
		w.t.Fatal(err)
	}
	return now
}

func TestTheRulesChangeWhileTheAppShowsThem(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	w.elsewhere(func(now *rules) {
		*now = rules{From: "main", Prepare: "make", Commands: []string{"go test *", "go vet *"}, Show: true}
	})
	w.shown.Reset()
	w.startApp(t, "rules", "APP")
	w.waitFor(isForm)
	const typed = `{"kind":"rules","rules":{"from":"main","prepare":"make all","commands":"go test *, go vet *","show":true}}`
	w.typeLine(typed)
	w.waitFor(isRulesQuestion)
	w.elsewhere(func(now *rules) { now.Commands, now.Show = []string{"go test *"}, false })
	w.typeLine(saysYes)
	form := w.waitForMore("rules", 2)
	if got := fmt.Sprint(form["rules"]); !strings.Contains(got, "commands:go test * ") || !strings.Contains(got, "prepare:make all") || !strings.Contains(got, "show:false") {
		t.Errorf("%v", form)
	}
	if lines := fmt.Sprint(form["lines"]); lines != "[map[name:Commands risk: value:go test *] map[name:Show changes risk: value:no]]" || !strings.Contains(fmt.Sprint(form["text"]), "nothing was saved") {
		t.Errorf("%v", form)
	}
	if now := w.saved(); now.Prepare != "make" || !slices.Equal(now.Commands, []string{"go test *"}) || now.Show {
		t.Fatalf("saved: %+v", now)
	}
	w.typeLine(saysYes) // nobody asks any more
	w.typeLine(`{"kind":"rules","rules":{"from":"main","prepare":"make all","commands":"go test *"}}`)
	w.waitForMore("rulesQuestion", 2)
	w.typeLine(saysYes)
	if reason, text := w.ending(); reason != "done" {
		t.Error(reason, text)
	}
	if now := w.saved(); now.Prepare != "make all" || !slices.Equal(now.Commands, []string{"go test *"}) || now.Show {
		t.Errorf("%+v", now)
	}
}

// Somebody takes Kimi's yes back in a terminal, while the app still shows it. Saving something else doesn't give it again.
func TestKimisYesIsTakenBackWhileTheAppShowsIt(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	w.runner.kimiOn = true
	w.elsewhere(func(now *rules) { *now = rules{From: "main", Prepare: "make", Kimi: true} })
	w.shown.Reset()
	w.startApp(t, "rules", "APP")
	w.waitFor(isForm)
	w.typeLine(`{"kind":"rules","rules":{"from":"main","prepare":"make all","kimi":true}}`)
	w.waitFor(isRulesQuestion)
	w.elsewhere(func(now *rules) { now.Kimi = false })
	w.typeLine(saysYes)
	form := w.waitForMore("rules", 2)
	if got := fmt.Sprint(form["rules"]); !strings.Contains(got, "kimi:false") || !strings.Contains(got, "prepare:make all") || fmt.Sprint(form["lines"]) != "[map[name:Kimi risk: value:no]]" {
		t.Errorf("%v", form)
	}
	if now := w.saved(); now.Kimi || now.Prepare != "make" {
		t.Errorf("saved: %+v", now)
	}
}

// A suggestion counts for nothing. So the first rules of another window are newer, too.
func TestRulesAppearWhileTheAppSuggestsSome(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	w.shown.Reset()
	w.startApp(t, "rules", "APP")
	w.waitFor(isForm)
	w.typeLine(`{"kind":"rules","rules":{"from":"work/new"}}`)
	w.waitFor(isRulesQuestion)
	w.elsewhere(func(now *rules) { now.Websites = []string{"example.com"} })
	w.typeLine(saysYes)
	if form := w.waitForMore("rules", 2); form["suggested"] != false || !strings.Contains(fmt.Sprint(form["rules"]), "from:work/new") || !strings.Contains(fmt.Sprint(form["rules"]), "websites:example.com") {
		t.Errorf("%v", form)
	}
	w.typeLine(`{"kind":"stop"}`)
	if reason, _ := w.ending(); reason != "stopped" {
		t.Error(reason)
	}
}

// The terminal can stay open just as long.
func TestTheTerminalReplacesNothingNewer(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	out := w.runner.out
	w.runner.out = &atTheQuestion{out, "Save these limits?", func() {
		if _, _, err := w.runner.changeLimits(t.Context(), usualLimits, limits{60, 2, 4}); err != nil {
			t.Error(err)
		}
	}}
	_, err := w.asks(func() error { return w.runner.Limits(t.Context(), true) }, "30", "5", "20", "yes")
	if err == nil || !strings.Contains(err.Error(), "Now they are 60 minutes and US$2") || w.limitsNow() != (limits{60, 2, 4}) {
		t.Error(err, w.limitsNow())
	}
	w.runner.out = &atTheQuestion{out, "Save these rules?", func() { w.elsewhere(func(now *rules) { now.From = "work/new" }) }}
	_, err = w.rules(true, "main", "-", "-", "-", "-", "no", "no", "yes")
	if err == nil || !strings.Contains(err.Error(), "changed in the meantime") || w.saved().From != "work/new" {
		t.Error(err, w.saved())
	}
}

// atTheQuestion does something right before a question appears.
type atTheQuestion struct {
	io.Writer
	question string
	do       func()
}

func (a *atTheQuestion) Write(text []byte) (int, error) {
	if strings.Contains(string(text), a.question) {
		a.do()
	}
	return a.Writer.Write(text)
}
