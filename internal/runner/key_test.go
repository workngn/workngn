//go:build darwin || linux

package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/apikey"
	"workbench/internal/runner/apikey/pretend"
)

const pretendKey = "sk-ant-api03-made-up_KEY-0123456789"

func withPlace(t *testing.T, place *pretend.Place) *session {
	t.Helper()
	w := connected(t)
	w.install(t, "git", "claude")
	w.runner.keys = place
	return w
}

// checkPrivate fails if the key, or its end, got to the window, the app or the server.
func (w *session) checkPrivate(t *testing.T) {
	t.Helper()
	heard, _ := json.Marshal(w.server.answers())
	for _, text := range []string{w.text(), string(heard)} {
		if strings.Contains(text, "0123456789") {
			t.Errorf("it shows the key: %s", text)
		}
	}
}

func (w *session) lastAnswer(t *testing.T) api.RunnerTools {
	t.Helper()
	all := w.server.answers()
	if len(all) == 0 {
		t.Fatal("the server heard nothing")
	}
	return all[len(all)-1]
}

// Someone types a key in a terminal. It is invisible there, and a run gets it. Later they delete it.
// The public page promises this: the key for the coding tool never goes to the server.
func TestTypingTheKey(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac hides what is typed so far")
	}
	w := withPlace(t, &pretend.Place{})
	if _, err := w.runner.APIKey(t.Context()); !errors.Is(err, apikey.ErrNoKey) {
		t.Error(err)
	}
	enter := func(typed string) (echo string, err error) {
		keyboard, terminal := openTerminal(t)
		w.runner.in = terminal
		done := make(chan error, 1)
		asked := strings.Count(w.text(), "invisible")
		go func() { done <- w.runner.EnterKey(t.Context()) }()
		for start := time.Now(); strings.Count(w.text(), "invisible") == asked; time.Sleep(5 * time.Millisecond) {
			if time.Since(start) > patient {
				t.Fatal(w.text())
			}
		}
		io.WriteString(keyboard, typed+"\n")
		err = <-done
		io.WriteString(keyboard, "seen again")
		keyboard.SetReadDeadline(time.Now().Add(patient))
		shown := make([]byte, 200)
		n, _ := keyboard.Read(shown)
		return string(shown[:n]), err
	}
	echo, err := enter(pretendKey)
	if err != nil || strings.Contains(echo, "sk-ant") || !strings.Contains(echo, "seen") {
		t.Errorf("%v, the terminal shows %q", err, echo)
	}
	if key, err := w.runner.APIKey(t.Context()); key != pretendKey || err != nil {
		t.Errorf("%v", err)
	}
	if !strings.Contains(w.text(), "The key is saved. It lies in") {
		t.Errorf("it doesn't say where the key lies: %s", w.text())
	}
	if found := claudeIn(w.lastAnswer(t)); found.Key != api.KeyThere {
		t.Errorf("%+v", found)
	}
	for _, typed := range []string{"", "hunter2-0123456789"} { // changed their mind, and a wrong paste
		if _, err := enter(typed); err == nil {
			t.Errorf("%q was taken", typed)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Error(err)
		}
	}
	if key, _ := w.runner.APIKey(t.Context()); key != pretendKey {
		t.Error("the old key is gone")
	}
	if err := w.runner.DeleteKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.runner.APIKey(t.Context()); !errors.Is(err, apikey.ErrNoKey) || claudeIn(w.lastAnswer(t)).Key != api.KeyMissing {
		t.Errorf("%v", err)
	}
	w.checkPrivate(t)
}

// A key from another program would stand in that command, and so in the shell's history.
func TestNoKeyFromAPipe(t *testing.T) {
	t.Parallel()
	w := withPlace(t, &pretend.Place{})
	w.runner.in = strings.NewReader(pretendKey + "\n")
	if err := w.runner.EnterKey(t.Context()); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Error(err)
	}
	if found := w.runner.hasKey(t.Context()); found != api.KeyMissing {
		t.Error(found)
	}
}

// A key counts only after the question.
func TestAKeyThatNobodyAskedFor(t *testing.T) {
	t.Parallel()
	a := &app{asking: make(chan struct{}, 1), answers: make(chan bool, 1), askingKey: make(chan struct{}, 1), keys: make(chan string, 1)}
	a.listen(strings.NewReader(`{"kind":"key","key":"`+pretendKey+`"}`+"\n"), func() {})
	if len(a.keys) != 0 {
		t.Error("it counts")
	}
}

func TestTheAppEntersAKey(t *testing.T) {
	t.Parallel()
	w := withPlace(t, &pretend.Place{})
	enter := func(answer string) map[string]any {
		t.Helper()
		before := len(w.lines())
		w.startApp(t, "key")
		for start := time.Now(); len(w.lines()) == before; time.Sleep(5 * time.Millisecond) {
			if time.Since(start) > patient {
				t.Fatal("no question")
			}
		}
		io.WriteString(w.keyboard, answer+"\n")
		<-w.done
		all := w.lines()
		if question := all[before]; question["kind"] != "keyQuestion" || !strings.Contains(fmt.Sprint(question["text"]), "costs money") || !strings.Contains(fmt.Sprint(question["text"]), "backups") {
			t.Errorf("%v", question)
		}
		return all[len(all)-1]
	}
	if end := enter(`{"kind":"key","key":"hunter2-0123456789"}`); end["reason"] != "badKey" {
		t.Errorf("%v", end)
	}
	if end := enter(`{"kind":"key","key":""}`); end["reason"] != "refused" || end["text"] != "Nothing was changed." {
		t.Errorf("%v", end)
	}
	if end := enter(`{"kind":"stop"}`); end["reason"] != "stopped" {
		t.Errorf("%v", end)
	}
	if found := w.runner.hasKey(t.Context()); found != api.KeyMissing {
		t.Error(found)
	}
	if end := enter(`{"kind":"key","key":"` + pretendKey + `"}`); end["reason"] != "done" {
		t.Errorf("%v", end)
	}
	if key, err := w.runner.APIKey(t.Context()); key != pretendKey {
		t.Error(err)
	}
	w.startApp(t, "key", "--delete")
	<-w.done
	all := w.lines()
	if end := all[len(all)-1]; end["reason"] != "done" || !strings.Contains(fmt.Sprint(end["text"]), "still works at Anthropic") || claudeIn(w.lastAnswer(t)).Key != api.KeyMissing {
		t.Errorf("%v", end)
	}
	w.checkPrivate(t)
}

// A place that can't be read is unknown, and not the same as no key.
func TestALockedPlace(t *testing.T) {
	t.Parallel()
	w := withPlace(t, &pretend.Place{Broken: errors.New("locked")})
	if key, err := w.runner.APIKey(t.Context()); key != "" || !errors.Is(err, apikey.ErrUnread) || errors.Is(err, apikey.ErrNoKey) {
		t.Errorf("%q, %v", key, err)
	}
	if found := claudeIn(w.runner.lookForTools(t.Context())); found.Key != api.KeyUnknown {
		t.Errorf("%+v", found)
	}
}

// No normal runner has a place yet, so nobody can save a key.
func TestNoPlaceYet(t *testing.T) {
	t.Parallel()
	w := connected(t)
	for _, err := range []error{w.runner.EnterKey(t.Context()), w.runner.DeleteKey(t.Context())} {
		if err != errNoPlace {
			t.Error(err)
		}
	}
	if strings.Contains(w.text(), "API key") {
		t.Errorf("%s", w.text())
	}
}

// A key that is pasted in two lines is refused, although its first line can look like a whole key. The
// shell must not get the rest, because it would run it as a command and remember it.
func TestAKeyInTwoLines(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac hides what is typed so far")
	}
	for name, pasted := range map[string]string{
		"half a key":            "sk-ant-api03-made\n-up_KEY-0123456789\n",
		"it looks whole":        pretendKey + "\n-and_the_REST\n",
		"no Enter after a rest": pretendKey + "\n-and_the_REST",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			place := &pretend.Place{}
			w := withPlace(t, place)
			keyboard, terminal := openTerminal(t)
			w.runner.in = terminal
			done := make(chan error, 1)
			go func() { done <- w.runner.EnterKey(t.Context()) }()
			for start := time.Now(); !strings.Contains(w.text(), "invisible"); time.Sleep(5 * time.Millisecond) {
				if time.Since(start) > patient {
					t.Fatal(w.text())
				}
			}
			io.WriteString(keyboard, pasted)
			if err := <-done; err == nil || strings.Contains(err.Error(), "made-up") {
				t.Errorf("a part of a key was taken: %v", err)
			}
			if there, _ := place.Has(t.Context()); there {
				t.Error("a part of a key was saved")
			}
			io.WriteString(keyboard, "ls\n")
			next := make([]byte, 100)
			if n, err := terminal.Read(next); string(next[:n]) != "ls\n" {
				t.Errorf("the shell gets %q, %v", next[:n], err)
			}
		})
	}
}
