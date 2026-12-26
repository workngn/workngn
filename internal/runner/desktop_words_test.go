//go:build !windows

package runner

import (
	"strings"
	"testing"
)

func TestDesktopRuleFields(t *testing.T) {
	r := &Runner{}
	for label, invalid := range map[string]rules{
		"Starts from":           {From: "bad branch"},
		"Prepare with":          {Prepare: strings.Repeat("x", 501)},
		"Commands":              {Commands: []string{"*"}},
		"May also read":         {Read: []string{"relative"}},
		"Websites":              {Websites: []string{"localhost"}},
		"Commands (count)":      {Commands: make([]string, mostRules+1)},
		"May also read (count)": {Read: make([]string, mostRules+1)},
		"Websites (count)":      {Websites: make([]string, mostRules+1)},
	} {
		field := strings.TrimSuffix(label, " (count)")
		if err := r.checkRules(t.TempDir(), &invalid); err == nil || !strings.HasPrefix(Sentence(err), field+": ") {
			t.Errorf("%s: %v", label, err)
		}
	}
}

func TestDesktopWarningsInTerminal(t *testing.T) {
	w := &session{t: t}
	w.runner = &Runner{out: w, store: store{folder: t.TempDir()}}
	shown, err := w.asks(func() error {
		_, err := w.runner.chooseRules(t.Context(), openWindow(w.runner.in, w), w.runner.store.folder, rules{})
		return err
	}, "", "", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shown, "It runs with all your rights, outside the sandbox.") {
		t.Error("missing prepare warning")
	}
	if !strings.Contains(whoElse([]string{"Bo"}), "work with this folder") {
		t.Error("missing folder warning")
	}
	shown, _ = w.asks(func() error { return w.runner.Limits(t.Context(), true) }, "241", "60", "51", "10", "201", "9", "50", "no")
	for _, reason := range []string{"The minutes for a run must be a whole number from 1 to 240.", "The US$ for a run must be a whole number from 1 to 50.", "The US$ a day must be a whole number from 1 to 200.", "A day can't have less than one run. Otherwise, no agent could ever start."} {
		if !strings.Contains(shown, reason) {
			t.Error(reason)
		}
	}
}

func TestDesktopUnreadableLimitsWarning(t *testing.T) {
	r := &Runner{store: store{folder: t.TempDir()}}
	write(t, r.spending().limitsPath(), "{")
	terminal := r.limitsLine()
	r.app = &app{}
	if warning := r.limitsLine(); !strings.Contains(terminal, warning) || !strings.Contains(warning, "No agent starts") {
		t.Errorf("terminal %q, app %q", terminal, warning)
	}
}
