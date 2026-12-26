package models

import (
	"strings"
	"testing"
	"time"

	"workbench/internal/prices"
)

func TestNames(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"": true, "opus": true, "sonnet": true, "haiku": true, "fable": true, "claude-opus-5-6": true, "claude-haiku-4-5-20251001": true,
		"default": false, "best": false, "opusplan": false, "gpt-6.2-sol": false, "claude-": false, "--settings": false, "claude-x --y": false,
		"claude-opus\n": false, "Claude-Opus": false, "claude-" + strings.Repeat("a", 100): false,
	} {
		if Good("claude", name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
	for level, want := range map[string]bool{"": true, "low": true, "max": true, "ultracode": false, "HIGH": false} {
		if GoodLevel("claude", level) != want {
			t.Errorf("%q: %v", level, !want)
		}
	}
}

func TestCodex(t *testing.T) {
	t.Parallel()
	for _, name := range forCodex {
		if _, known := prices.Listed(prices.OpenAI, name, time.Now()); !known || !Good("codex", name) || Good("claude", name) {
			t.Errorf("%s: without a price, no run with it would start", name)
		}
	}
	for _, name := range []string{"opus", "claude-opus-5-6", "gpt-unknown"} {
		if Good("codex", name) {
			t.Error(name)
		}
	}
	if !Good("codex", "") || !GoodLevel("codex", "xhigh") || GoodLevel("codex", "max") {
		t.Error("the levels or the tool's own choice")
	}
}

func TestOpenCode(t *testing.T) {
	t.Parallel()
	if !Good("opencode", "") || !GoodLevel("opencode", "") {
		t.Error("the computer's own choice")
	}
	if Good("opencode", "opus") || Good("opencode", "claude-opus-5-6") || Good("opencode", "gpt-6.2-sol") || GoodLevel("opencode", "low") {
		t.Error("it has nothing else")
	}
}

func TestKimi(t *testing.T) {
	t.Parallel()
	for _, name := range forKimi {
		if _, known := prices.Listed(prices.Moonshot, name, time.Now()); !known || !Good("kimi", name) || Good("codex", name) {
			t.Errorf("%s: without a price, no run with it would start", name)
		}
	}
	if !Good("kimi", "") || Good("kimi", "opus") || Good("kimi", "kimi-k3.2-flash") || !GoodLevel("kimi", "") || GoodLevel("kimi", "low") {
		t.Error("the tool's own choice, and nothing else")
	}
}

func TestIs(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		asked, used string
		want        bool
	}{
		{"", "claude-opus-5-6", true}, {"opus", "claude-opus-5-6", true}, {"opus", "claude-sonnet-5-6", false}, {"opus", "", false},
		{"haiku", "claude-3-5-haiku-20241022", true}, {"claude-opus-5-6", "claude-opus-5-6", true}, {"claude-opus-5-6", "claude-opus-5-6[1m]", true},
		{"claude-opus-5", "claude-opus-5-20260101", true}, {"claude-opus-5", "claude-opus-5-6", false}, {"claude-opus-4-1", "claude-opus-5-6", false},
	} {
		if Is(test.asked, test.used) != test.want {
			t.Errorf("%q and %q: %v", test.asked, test.used, !test.want)
		}
	}
}
