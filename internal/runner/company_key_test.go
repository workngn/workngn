//go:build darwin || linux

package runner

import (
	"errors"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/prices"
	"workbench/internal/runner/apikey/pretend"
	"workbench/internal/runner/kimi"
)

const (
	openAIKey = "sk-proj-made-up_KEY-0123456789"
	googleKey = "AIzaMadeUp_KEY-0123456789012345678901-x"
)

// typesKey answers the question for the company's key in a terminal.
func (w *session) typesKey(t *testing.T, of prices.Company, typed string) error {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	w.runner.in = terminal
	done := make(chan error, 1)
	asked := strings.Count(w.text(), "invisible")
	go func() { done <- w.runner.EnterCompanyKey(t.Context(), of) }()
	for start := time.Now(); strings.Count(w.text(), "invisible") == asked; time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > patient {
			t.Fatal(w.text())
		}
	}
	io.WriteString(keyboard, typed+"\n")
	return <-done
}

// Someone enters a key of OpenAI, puts one of Google in its place, and deletes it. Their key for Claude Code stays.
func TestEnteringTheKeyOfACompany(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac hides what is typed so far")
	}
	claudes := &pretend.Place{}
	w := withPlace(t, claudes)
	if err := claudes.Save(t.Context(), pretendKey); err != nil {
		t.Fatal(err)
	}
	if err := w.runner.EnterCompanyKey(t.Context(), prices.OpenAI); !errors.Is(err, errNoPlace) {
		t.Errorf("without a place: %v", err)
	}
	w.runner.otherKeys = &pretend.Place{}
	if err := w.typesKey(t, prices.OpenAI, openAIKey); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", pretendKey, googleKey, "hunter2-0123456789"} {
		if err := w.typesKey(t, prices.OpenAI, wrong); err == nil || strings.Contains(err.Error(), "0123456789") {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	if key, err := w.runner.keyOf(t.Context(), prices.OpenAI); key != openAIKey || err != nil {
		t.Errorf("the old one is gone: %v", err)
	}
	if err := w.typesKey(t, prices.Google, googleKey); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.text(), "There is a key of OpenAI already") || !strings.Contains(w.text(), "except to Google. It lies in") {
		t.Error(w.text())
	}
	if key, err := w.runner.keyOf(t.Context(), prices.OpenAI); key != "" || err == nil {
		t.Errorf("OpenAI still has one: %v", err)
	}
	if err := w.runner.DeleteCompanyKey(t.Context()); err != nil || !strings.Contains(w.text(), "still works at Google") {
		t.Errorf("%v %s", err, w.text())
	}
	if err := w.runner.DeleteCompanyKey(t.Context()); err == nil {
		t.Error("it was deleted twice")
	}
	if key, err := w.runner.APIKey(t.Context()); key != pretendKey {
		t.Errorf("the key for Claude Code: %v", err)
	}
	w.checkPrivate(t)
}

// Each company gets only a key of its own, and a program on this computer gets none.
func TestWhoGetsWhichKey(t *testing.T) {
	t.Parallel()
	claudes, theirs := &pretend.Place{}, &pretend.Place{}
	w := withPlace(t, claudes)
	w.runner.otherKeys = theirs
	if err := claudes.Save(t.Context(), pretendKey); err != nil {
		t.Fatal(err)
	}
	openAI := aiService{Address: "https://api.openai.com/v1", Model: "gpt-6.1-sol"}
	google := aiService{Address: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-4-neon"}
	gets := func(service aiService, want, why string) {
		t.Helper()
		key, err := w.runner.keyFor(t.Context(), w.runner.openCode(service))
		got := ""
		if key != nil {
			got = key()
		}
		if got != want || (why == "") != (err == nil) || err != nil && (key != nil || !strings.Contains(err.Error(), why) || strings.Contains(err.Error(), "0123456789")) {
			t.Errorf("%s: %q %v", service.Address, got, err)
		}
	}
	gets(openAI, "", "opencode key openai")
	if err := theirs.Save(t.Context(), "openai "+openAIKey); err != nil {
		t.Fatal(err)
	}
	gets(openAI, openAIKey, "")
	gets(google, "", "opencode key google")
	for _, other := range []string{"http://127.0.0.1:11434/v1", "https://api.openai.com.example.com/v1", "https://api.openai.com/v2", "http://api.openai.com/v1", ""} {
		gets(aiService{Address: other, Model: "x"}, "", "")
	}
	if key, err := w.runner.keyFor(t.Context(), w.runner.claude()); key != nil || err != nil {
		t.Errorf("Claude Code: %v", err)
	}
	if key, err := w.runner.keyFor(t.Context(), w.runner.codex()); err != nil || key() != madeUpKey {
		t.Errorf("Codex: %v", err)
	}
	theirs.Broken = errors.New("can't open " + openAIKey)
	gets(openAI, "", "didn't answer")
}

// A new runner looks for the key in the files of an old run too. If it can't read it, nothing is saved.
func TestTheCompanysKeyIsLookedForEverywhere(t *testing.T) {
	t.Parallel()
	theirs := &pretend.Place{}
	w := withPlace(t, &pretend.Place{})
	w.runner.otherKeys = theirs
	values := w.runner.values(newKey())
	if _, err := values(t.Context(), nil); err != nil {
		t.Errorf("without a key: %v", err)
	}
	if err := theirs.Save(t.Context(), "openai "+openAIKey); err != nil {
		t.Fatal(err)
	}
	if known, err := values(t.Context(), nil); err != nil || !slices.Contains(known, openAIKey) {
		t.Errorf("%d %v", len(known), err)
	}
	theirs.Broken = errors.New("locked")
	if _, err := values(t.Context(), nil); err == nil {
		t.Error("nobody knows the key, and it goes on")
	}
	if found := w.runner.lookForOpenCode(t.Context()); found.Key != api.KeyUnsupported {
		t.Errorf("%+v", found)
	}
}

// Kimi's key lies apart. The person reads what happens with what they send, and no other tool gets the key.
func TestTheKeyForKimi(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac hides what is typed so far")
	}
	const kimiKey = "sk-ms-made-up_KEY-0123456789"
	theirs, kimis := &pretend.Place{}, &pretend.Place{}
	w := withPlace(t, &pretend.Place{})
	w.runner.otherKeys = theirs
	if err := w.runner.EnterKimiKey(t.Context()); !errors.Is(err, errNoPlace) {
		t.Errorf("without a place: %v", err)
	}
	w.runner.kimiKeys = kimis
	if err := theirs.Save(t.Context(), "openai "+openAIKey); err != nil {
		t.Fatal(err)
	}
	types := func(typed string) error {
		t.Helper()
		keyboard, terminal := openTerminal(t)
		w.runner.in = terminal
		done := make(chan error, 1)
		asked := strings.Count(w.text(), "invisible")
		go func() { done <- w.runner.EnterKimiKey(t.Context()) }()
		for start := time.Now(); strings.Count(w.text(), "invisible") == asked; time.Sleep(5 * time.Millisecond) {
			if time.Since(start) > patient {
				t.Fatal(w.text())
			}
		}
		io.WriteString(keyboard, typed+"\n")
		return <-done
	}
	for _, wrong := range []string{"", openAIKey, "sk-kimi-made-up-0123456789"} {
		if err := types(wrong); err == nil || strings.Contains(err.Error(), "0123456789") {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	if err := types(kimiKey); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{kimi.Training, "not one of a Kimi subscription", "Agents with Kimi on this computer", "except to Moonshot AI", "kimi key --delete"} {
		if !strings.Contains(w.text(), part) {
			t.Errorf("%q is missing: %s", part, w.text())
		}
	}
	if err := w.runner.EnterCompanyKey(t.Context(), prices.Moonshot); err == nil {
		t.Error("OpenCode took it")
	}
	if got, err := w.runner.kimiKey(t.Context()); got != kimiKey || err != nil {
		t.Errorf("Kimi's key: %v", err)
	}
	if got, err := w.runner.keyOf(t.Context(), prices.OpenAI); got != openAIKey || err != nil {
		t.Errorf("OpenCode's key: %v", err)
	}
	if known, err := w.runner.values(newKey())(t.Context(), nil); err != nil || !slices.Contains(known, kimiKey) {
		t.Errorf("nobody looks for it: %v", err)
	}
	kimis.Broken = errors.New("locked")
	if _, err := w.runner.values(newKey())(t.Context(), nil); err == nil {
		t.Error("nobody knows the key, and it goes on")
	}
	kimis.Broken = nil
	if err := w.runner.DeleteKimiKey(t.Context()); err != nil || !strings.Contains(w.text(), "still works at Moonshot AI") {
		t.Errorf("%v %s", err, w.text())
	}
	if err := kimis.Save(t.Context(), "openai "+openAIKey); err != nil {
		t.Fatal(err)
	}
	if got, err := w.runner.kimiKey(t.Context()); got != "" || err == nil {
		t.Errorf("it took a key of OpenAI: %v", err)
	}
	if got, err := w.runner.keyOf(t.Context(), prices.OpenAI); got != openAIKey || err != nil {
		t.Errorf("OpenCode's key went too: %v", err)
	}
	w.checkPrivate(t)
}
