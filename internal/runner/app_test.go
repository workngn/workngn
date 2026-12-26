package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"workbench/internal/api"
	"workbench/internal/runner/process"
)

// startApp starts a command as the desktop app does. typeLine then sends one message.
func (w *session) startApp(t *testing.T, command string, words ...string) {
	if command == "connect" {
		words = []string{w.server.address}
	}
	in, keyboard := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { cancel(); keyboard.Close() })
	w.runner.in, w.keyboard, w.ctrlC, w.done = in, keyboard, cancel, make(chan error, 1)
	done := w.done
	go func() { done <- w.runner.ForApp(ctx, command, words...) }()
}

// forApp returns a session without a connection, in which nothing runs yet.
func forApp(t *testing.T) *session {
	w := connected(t)
	if err := w.runner.store.remove(); err != nil {
		t.Fatal(err)
	}
	return w
}

// lines returns every message. Anything else that the runner writes is an error.
func (w *session) lines() (all []map[string]any) {
	w.t.Helper()
	for line := range strings.Lines(w.text()) {
		var message map[string]any
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			w.t.Fatalf("not a message: %q", line)
		}
		all = append(all, message)
	}
	return all
}

func (w *session) kinds() (all []string) {
	w.t.Helper()
	for _, message := range w.lines() {
		all = append(all, fmt.Sprint(message["kind"]))
	}
	return all
}

const (
	isQuestion = `"kind":"question"`
	isOnline   = `"kind":"online"`
	saysYes    = `{"kind":"answer","yes":true}`
)

func TestTheAppConnects(t *testing.T) {
	t.Parallel()
	w := forApp(t)
	w.startApp(t, "connect")
	w.waitFor(`"kind":"code"`)
	w.typeLine(`{"kind":"later","yes":true}`) // from a newer app
	w.typeLine("no message at all")
	w.enter(&api.PairingPerson{Name: "Ana\nx", Email: "\u0430na@example.com", WorkspaceName: "Acme"})
	w.waitFor(isQuestion)
	w.typeLine(saysYes)
	w.waitFor(isOnline)
	w.typeLine(`{"kind":"stop"}`)
	if err := w.end(); err != nil {
		t.Error(err)
	}
	want := []map[string]any{
		{"kind": "code", "code": "BKTM-WRZD", "secondsLeft": 600.0},
		{"kind": "question", "email": `\u0430na@example.com`, "name": "Ana x", "workspace": "Acme"},
		{"kind": "connected", "computer": "Anas-MacBook", "workspace": "Acme"},
		{"kind": "online"},
		{"kind": "ended", "reason": "stopped", "text": "The runner was stopped."},
	}
	if got := w.lines(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if strings.Contains(w.text(), w.server.lastKey()) {
		t.Error("the key is in a message")
	}
}

// Every way to end has its reason, and it is always the last line.
func TestTheAppHearsWhyItEnded(t *testing.T) {
	t.Parallel()
	atQuestion := func(do func(w *session)) func(*testing.T, *session) {
		return func(t *testing.T, w *session) {
			w.enter(ana)
			w.startApp(t, "connect")
			w.waitFor(isQuestion)
			do(w)
		}
	}
	closed := func(code websocket.StatusCode) func(*testing.T, *session) {
		return func(t *testing.T, w *session) {
			w.save(t, false)
			w.server.set(func(s *fakeServer) {
				s.live = welcome(func(conn *websocket.Conn) { conn.Close(code, "") })
			})
			w.startApp(t, "run")
		}
	}
	for name, one := range map[string]struct {
		reason string
		do     func(*testing.T, *session)
	}{
		"a no": {"refused", atQuestion(func(w *session) { w.typeLine(`{"kind":"answer","yes":false}`) })},
		"an early yes, then a no": {"refused", func(t *testing.T, w *session) {
			w.startApp(t, "connect")
			w.waitFor(`"kind":"code"`)
			w.typeLine(saysYes)
			w.typeLine("") // the pipe takes this only when the first line has been dealt with
			w.enter(ana)
			w.waitFor(isQuestion)
			w.typeLine(`{"kind":"answer","yes":false}`)
		}},
		"no word":         {"refused", atQuestion(func(w *session) { w.typeLine(`{"kind":"answer"}`) })},
		"stop":            {"stopped", atQuestion(func(w *session) { w.typeLine(`{"kind":"stop"}`) })},
		"the app is gone": {"stopped", atQuestion(func(w *session) { w.keyboard.Close() })},
		"half a message":  {"stopped", atQuestion(func(w *session) { io.WriteString(w.keyboard, saysYes); w.keyboard.Close() })},
		"too late": {"codeExpired", atQuestion(func(w *session) {
			w.server.set(func(s *fakeServer) { s.ended = true })
			w.typeLine(saysYes)
		})},
		"no reply to the yes": {"unfinished", atQuestion(func(w *session) {
			w.server.set(func(s *fakeServer) { s.broken = true })
			w.typeLine(saysYes)
		})},
		"code over": {"codeExpired", func(t *testing.T, w *session) {
			w.server.set(func(s *fakeServer) { s.ended = true })
			w.startApp(t, "connect")
		}},
		"connected before": {"alreadyConnected", func(t *testing.T, w *session) {
			w.save(t, false)
			w.startApp(t, "connect")
		}},
		"unfinished elsewhere": {"unfinished", func(t *testing.T, w *session) {
			w.save(t, true)
			w.server = newFakeServer(t)
			w.startApp(t, "connect")
		}},
		"run unfinished":  {"unfinished", func(t *testing.T, w *session) { w.save(t, true); w.startApp(t, "run") }},
		"run unconnected": {"notConnected", func(t *testing.T, w *session) { w.startApp(t, "run") }},
		"disconnected":    {"disconnected", closed(closeDisconnected)},
		"no member any more": {"notMember", func(t *testing.T, w *session) {
			w.save(t, false)
			w.server.set(func(s *fakeServer) {
				s.live = welcome(func(conn *websocket.Conn) { conn.Close(closeDisconnected, notMember) })
			})
			w.startApp(t, "run")
		}},
		"online elsewhere":   {"takenOver", closed(closeTakenOver)},
		"a different server": {"wrongVersion", closed(closeWrongVersion)},
		"open in a terminal": {"alreadyOpen", func(t *testing.T, w *session) {
			w.save(t, false)
			unlock, err := w.runner.store.lock()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(unlock)
			w.startApp(t, "run")
		}},
		"no https": {"error", func(t *testing.T, w *session) {
			w.server.set(func(s *fakeServer) { s.address = "http://chat.example.com" })
			w.startApp(t, "connect")
		}},
		"no server": {"error", func(t *testing.T, w *session) {
			w.runner.transport.(*http.Transport).DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("no server") }
			w.startApp(t, "connect")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := forApp(t)
			w.t = t
			one.do(t, w)
			if err := w.end(); (err == nil) != (one.reason == "stopped") {
				t.Errorf("err=%v", err)
			}
			all := w.lines()
			last := all[len(all)-1]
			text, _ := last["text"].(string)
			if last["kind"] != "ended" || last["reason"] != one.reason || text == "" {
				t.Errorf("%v", all)
			}
			if strings.Contains(text, "workngn-runner") || strings.Contains(text, "--") || strings.Contains(text, "window") {
				t.Errorf("this is for a terminal: %s", text)
			}
			if computer, _ := w.runner.store.load(); one.reason == "unfinished" && !strings.Contains(text, computer.Server) {
				t.Errorf("which server? %s", text)
			}
			if one.reason == "refused" || one.reason == "stopped" {
				if w.server.count("yes") != 0 || w.server.count("no") != 1 {
					t.Error("the server didn't hear the no")
				}
			}
		})
	}
}

func TestTheAppHearsOfALostConnection(t *testing.T) {
	t.Parallel()
	w := connected(t)
	w.server.set(func(s *fakeServer) {
		s.live = func(w http.ResponseWriter, _ *http.Request) { problem(w, 500, api.ServerError, "No.") }
	})
	w.startApp(t, "run")
	w.waitFor(`"kind":"offline"`)
	w.server.set(func(s *fakeServer) { s.live = nil })
	w.waitFor(isOnline)
	w.keyboard.Close()
	if err := w.end(); err != nil {
		t.Error(err)
	}
	if got := w.kinds(); !slices.Equal(got, []string{"offline", "online", "ended"}) {
		t.Error(got)
	}
}

func TestTheAppAsksForTheStatus(t *testing.T) {
	t.Parallel()
	for name, unfinished := range map[string]bool{"connected": false, "unfinished": true} {
		w := connected(t)
		w.save(t, unfinished)
		w.startApp(t, "status")
		if err := w.end(); err != nil {
			t.Error(err)
		}
		want := []map[string]any{{"kind": "status", "connected": !unfinished, "unfinished": unfinished, "server": w.server.address, "computer": "Anas-MacBook", "workspace": "Acme"}}
		if got := w.lines(); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	w := forApp(t)
	w.startApp(t, "status")
	if err := w.end(); err != nil {
		t.Error(err)
	}
	want := []map[string]any{{"kind": "status", "connected": false, "unfinished": false, "server": "", "computer": "", "workspace": ""}}
	if got := w.lines(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Error(got)
	}
}

// The app shows this instead of connecting a computer where no agent can work, such as one with Windows.
func TestAppHearsThatAgentsCantWorkHere(t *testing.T) {
	for _, command := range []string{"status", "run", "connect", "folders", "key"} {
		var known ending
		if err := notHere(command, process.ErrNotHere); !errors.As(err, &known) || known.reason != "unsupported" {
			t.Errorf("%s: %v", command, err)
		}
	}
	if err := notHere("check", process.ErrNotHere); err != nil {
		t.Errorf("the check has an answer of its own: %v", err)
	}
	if err := notHere("connect", errors.New("a package is missing")); err != nil {
		t.Errorf("a missing package can be installed: %v", err)
	}
}
