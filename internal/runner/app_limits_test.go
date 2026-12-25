//go:build !windows

package runner

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

const (
	isLimits      = `"kind":"limits"`
	isLimitsAgain = `"kind":"limitsAgain"`
)

func typeLimits(minutes, cost, day string) string {
	return fmt.Sprintf(`{"kind":"limits","limits":{"minutes":%q,"cost":%q,"day":%q}}`, minutes, cost, day)
}

func TestTheAppChoosesLimits(t *testing.T) {
	t.Parallel()
	w := connected(t)
	w.startApp(t, "rules")
	w.waitFor(isLimits)
	if form, _ := w.last("limits"); fmt.Sprint(form["limits"]) != "map[cost:10 day:50 minutes:60]" || fmt.Sprint(form["most"]) != "map[cost:50 day:200 minutes:240]" ||
		!strings.Contains(fmt.Sprint(form["risks"]), "every project") || !strings.Contains(fmt.Sprint(form["risks"]), "bill from Anthropic") {
		t.Errorf("%v", form)
	}
	w.typeLine(saysYes) // nobody asked for a yes
	w.typeLine(`{"kind":"limits"}`)
	for i, one := range [][4]string{{"241", "5", "9", "minutes for a run"}, {"30", "1.5", "9", "US$ for a run"}, {"30", "5", "", "US$ a day"}, {"30", "9", "8", "less than one run"}} {
		w.typeLine(typeLimits(one[0], one[1], one[2]))
		for {
			again, count := w.last("limitsAgain")
			if count > i {
				if !strings.Contains(fmt.Sprint(again["text"]), one[3]) {
					t.Errorf("%v: %v", one, again)
				}
				break
			}
			w.waitFor(isLimitsAgain)
		}
	}
	if now, err := w.runner.spending().limits(); err != nil || now != usualLimits {
		t.Fatalf("changed too early: %v %v", now, err)
	}
	w.typeLine(typeLimits(" 30 ", "5", "20"))
	if reason, text := w.ending(); reason != "done" || text != "Done. The limits count from the next run on." {
		t.Error(reason, text)
	}
	if now, err := w.runner.spending().limits(); err != nil || now != (limits{30, 5, 20}) {
		t.Errorf("%v %v", now, err)
	}
}

func TestTheAppChangesNoLimits(t *testing.T) {
	t.Parallel()
	w := connected(t)
	w.startApp(t, "rules")
	w.waitFor(isLimits)
	w.typeLine(`{"kind":"stop"}`)
	if reason, _ := w.ending(); reason != "stopped" {
		t.Error(reason)
	}
	if _, err := os.Stat(w.runner.spending().limitsPath()); err == nil {
		t.Error("there is a file")
	}
	// A broken file is said, and never replaced silently.
	write(t, w.runner.spending().limitsPath(), "{")
	w.shown.Reset()
	w.startApp(t, "rules")
	if reason, text := w.ending(); reason != "error" || !strings.Contains(text, "limits.json can't be read") {
		t.Error(reason, text)
	}
}
