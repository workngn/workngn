//go:build darwin || linux

package runner

import (
	"errors"
	"fmt"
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

// The app asks in its own window. Its person reads the same as in the terminal, and the server hears that there is a key.
func TestTheAppEntersTheKeyForKimi(t *testing.T) {
	t.Parallel()
	const kimiKey = "sk-ms-made-up_KEY-0123456789"
	w := withPlace(t, &pretend.Place{})
	kimis := &pretend.Place{}
	w.runner.kimiKeys, w.runner.kimiOn = kimis, true
	state := func() any {
		t.Helper()
		w.startApp(t, "check")
		<-w.done
		all := w.lines()
		return all[len(all)-2]["kimiKey"]
	}
	if got := state(); got != "missing" {
		t.Errorf("before: %v", got)
	}
	enter := func(answer, saved string) map[string]any {
		t.Helper()
		before := len(w.lines())
		w.startApp(t, "kimi", "key")
		for start := time.Now(); len(w.lines()) == before; time.Sleep(5 * time.Millisecond) {
			if time.Since(start) > patient {
				t.Fatal("no question")
			}
		}
		io.WriteString(w.keyboard, answer+"\n")
		<-w.done
		all := w.lines()
		text := fmt.Sprint(all[before]["text"])
		if all[before]["kind"] != "keyQuestion" || all[before]["saved"] != saved || len(text) > 1000 { // the app shows no longer one
			t.Errorf("%v", all[before])
		}
		for _, part := range []string{kimi.Training, "Kimi Open Platform", "Every run costs money", "except to Moonshot AI"} {
			if !strings.Contains(text, part) {
				t.Errorf("%q is missing: %s", part, text)
			}
		}
		return all[len(all)-1]
	}
	for _, wrong := range []string{"sk-kimi-made-up-0123456789", openAIKey, pretendKey} {
		if end := enter(`{"kind":"key","key":"`+wrong+`"}`, "missing"); end["reason"] != "badKey" || strings.Contains(fmt.Sprint(end), "0123456789") {
			t.Errorf("%v", end)
		}
	}
	if end := enter(`{"kind":"key","key":""}`, "missing"); end["reason"] != "refused" || end["text"] != "Nothing was changed." {
		t.Errorf("%v", end)
	}
	if end := enter(`{"kind":"stop"}`, "missing"); end["reason"] != "stopped" {
		t.Errorf("%v", end)
	}
	if got := state(); got != "missing" {
		t.Errorf("something was saved: %v", got)
	}
	told := len(w.server.answers())
	if end := enter(`{"kind":"key","key":"`+kimiKey+`"}`, "missing"); end["reason"] != "done" {
		t.Errorf("%v", end)
	}
	if len(w.server.answers()) == told {
		t.Error("the server heard nothing of it")
	}
	if got, err := w.runner.kimiKey(t.Context()); got != kimiKey || state() != "there" {
		t.Errorf("not saved: %v", err)
	}
	if there := w.runner.hasKey(t.Context()); there != api.KeyMissing {
		t.Errorf("Claude Code got it: %v", there)
	}
	if end := enter(`{"kind":"key","key":""}`, "there"); end["reason"] != "refused" {
		t.Errorf("%v", end)
	}
	w.startApp(t, "kimi", "key", "--delete")
	<-w.done
	all := w.lines()
	if end := all[len(all)-1]; end["reason"] != "done" || !strings.Contains(fmt.Sprint(end["text"]), "still works at Moonshot AI") || state() != "missing" {
		t.Errorf("%v", end)
	}
	kimis.Broken = errors.New("locked")
	if got := state(); got != "unknown" {
		t.Errorf("locked: %v", got)
	}
	w.runner.kimiKeys = nil
	if got := state(); got != "unsupported" {
		t.Errorf("without a place: %v", got)
	}
	w.runner.kimiOn = false
	if got := state(); got != nil {
		t.Errorf("a runner without Kimi says %v", got)
	}
	if all := fmt.Sprint(w.lines()); strings.Contains(all, kimiKey) || strings.Contains(w.text(), kimiKey) {
		t.Error("the key is in a message")
	}
	w.checkPrivate(t)
}
