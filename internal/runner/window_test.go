//go:build !windows

package runner

import (
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// An answer counts only if all of it was typed after the question. A terminal keeps a line until
// Enter is pressed, so the runner can't see that "yes" is already waiting there.
func TestEnterAfterTheQuestion(t *testing.T) {
	t.Parallel()
	t.Run("pipe", func(t *testing.T) {
		t.Parallel()
		in, keyboard := io.Pipe()
		defer keyboard.Close()
		w := openWindow(in, io.Discard)
		io.WriteString(keyboard, "yes")
		io.WriteString(keyboard, "") // returns once the window has come back for more
		w.checkEarlyYes(t, keyboard)
	})
	t.Run("terminal", func(t *testing.T) {
		t.Parallel()
		keyboard, terminal := openTerminal(t)
		w := openWindow(terminal, io.Discard)
		io.WriteString(keyboard, "yes")
		echo := make([]byte, 3) // the terminal shows what it has received
		keyboard.SetReadDeadline(time.Now().Add(patient))
		if _, err := io.ReadFull(keyboard, echo); err != nil || string(echo) != "yes" {
			t.Fatalf("%q %v", echo, err)
		}
		w.checkEarlyYes(t, keyboard)
	})
}

// A key press may still be on its way when the question appears.
func TestAYesOnItsWay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		in, keyboard := io.Pipe()
		w := openWindow(in, io.Discard)
		w.out = writer(func(text []byte) {
			if strings.Contains(string(text), "Is that you?") {
				time.AfterFunc(40*time.Millisecond, func() { io.WriteString(keyboard, "yes\n") })
			} else {
				time.AfterFunc(time.Second, func() { io.WriteString(keyboard, "no\n") })
			}
		})
		if w.isYes(t.Context(), "Is that you?") {
			t.Error("it counts")
		}
		keyboard.Close()
	})
}

// Ctrl+D passes on a line without Enter, and that is no answer.
func TestCtrlDIsNoYes(t *testing.T) {
	t.Parallel()
	keyboard, terminal := openTerminal(t)
	w := openWindow(terminal, io.Discard)
	w.out = whenAsked(func() { io.WriteString(keyboard, "yes\x04") })
	if w.isYes(t.Context(), "Is that you?") {
		t.Error("it counts")
	}
}

func (w *window) checkEarlyYes(t *testing.T, keyboard io.Writer) {
	t.Helper()
	ask := func(typed string) bool {
		w.out = whenAsked(func() { io.WriteString(keyboard, typed) })
		return w.isYes(t.Context(), "Is that you?")
	}
	if ask("\n") {
		t.Error("the early yes counts")
	}
	if !ask("yes\n") {
		t.Error("a real yes doesn't count")
	}
}

// whenAsked answers once the question is there.
type whenAsked func()

func (answer whenAsked) Write(text []byte) (int, error) {
	if strings.Contains(string(text), "Type yes: ") {
		go answer()
	}
	return len(text), nil
}

// Someone types yes and Enter at the very moment of the question. If the runner already held that
// line, emptying the terminal couldn't reach it.
func TestYesJustBeforeTheQuestion(t *testing.T) {
	t.Parallel()
	var early, rounds atomic.Int32
	var all sync.WaitGroup
	for range 16 {
		keyboard, terminal := openTerminal(t)
		go io.Copy(io.Discard, keyboard) // what the terminal shows
		w := openWindow(terminal, io.Discard)
		all.Go(func() {
			for n := range 60 {
				yes := func() {
					io.WriteString(keyboard, "yes\n")
					for start := time.Now(); time.Since(start) < time.Duration(n*5)*time.Microsecond; {
					}
				}
				answer := whenAsked(func() { io.WriteString(keyboard, "no\n") })
				w.out = answer
				if n%2 == 0 {
					yes()
				} else { // a moment later: the question is on its way, but not there yet
					w.out = writer(func(text []byte) {
						if strings.Contains(string(text), "Is that you?") {
							yes()
						}
						answer.Write(text)
					})
				}
				if w.isYes(t.Context(), "Is that you?") {
					early.Add(1)
				}
				rounds.Add(1)
			}
		})
	}
	all.Wait()
	if early.Load() > 0 {
		t.Errorf("an early yes counted %d times in %d", early.Load(), rounds.Load())
	}
}

type writer func(text []byte)

func (write writer) Write(text []byte) (int, error) {
	write(text)
	return len(text), nil
}
