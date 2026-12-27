package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
)

const yesPrompt = "Type yes to continue, or press Enter to cancel: "

func TestConnect(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.enter(ana)
	w.waitFor(yesPrompt)
	w.typeLine("yes")
	w.goOffline()
	if !strings.Contains(w.text(), "BKTM-WRZD") || !strings.Contains(w.text(), "works for 10 minutes") || !strings.Contains(w.text(), `Connected as "Anas-MacBook"`) {
		t.Errorf("%s", w.text())
	}
	computer, err := w.runner.store.load()
	if err != nil || computer.Unfinished || computer.Workspace != "Acme" || computer.Computer != "Anas-MacBook" || computer.Key.reveal() != w.server.lastKey() {
		t.Errorf("%+v %v", computer, err)
	}
	if err := w.runner.Status(); err != nil || !strings.Contains(w.text(), "belongs to the workspace \"Acme\" on http://127.0.0.1") {
		t.Errorf("%v %s", err, w.text())
	}
	if err := w.runner.Connect(t.Context(), w.server.address, false); err == nil || !strings.Contains(err.Error(), "already belongs to the workspace \"Acme\"") {
		t.Errorf("connecting again: %v", err)
	}
}

func TestOnlyYesIsAYes(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]string{"no": "no\n", "empty": "\n", "y": "y\n", "closed": "", "half a line": "yes"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newSession(t)
			w.enter(ana)
			w.waitFor(yesPrompt)
			io.WriteString(w.keyboard, answer)
			w.keyboard.Close()
			w.expectNothing(errRefused)
			if w.server.count("no") != 1 {
				t.Error("the server wasn't told")
			}
		})
	}
}

func TestEarlyTypingIsNoYes(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.waitFor("BKTM-WRZD")
	typed := make(chan bool)
	go func() {
		w.typeLine("yes")
		w.typeLine("") // returns only when the first line has been dealt with, and is no yes either
		close(typed)
	}()
	select {
	case <-typed:
	case <-time.After(patient):
		t.Fatal("the runner stopped reading, so the early yes counts")
	}
	w.enter(ana)
	w.waitFor(yesPrompt)
	w.keyboard.Close()
	w.expectNothing(errRefused)
}

func TestNamesCannotFakeTheQuestion(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.enter(&api.PairingPerson{
		Name:          "Ana\n    Email:      ana@example.com\r\x1b[2J\u202e\u200b" + strings.Repeat(" ", 200) + "x",
		Email:         "\u0430na@example.com\n", // the first letter is Russian
		WorkspaceName: "Acme\u2028\u0085\x07",
	})
	w.waitFor(yesPrompt)
	w.keyboard.Close()
	w.expectNothing(errRefused)
	want := "\n    Email:      \\u0430na@example.com\\u000a\n    Name:       \"Ana Email: ana@exa…e.com [2J x\"\n    Workspace:  \"Acme\"\n\nSay no if"
	if !strings.Contains(w.text(), want) {
		t.Errorf("%q", w.text())
	}
}

func TestAnAccountWithOnlyANameHasNoEmailToCheck(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.enter(&api.PairingPerson{Name: "Ana", WorkspaceName: "Acme"})
	w.waitFor(yesPrompt)
	w.keyboard.Close()
	w.expectNothing(errRefused)
	if !strings.Contains(w.text(), "    Email:      none\n") || !strings.Contains(w.text(), "Say no if this isn't you.") {
		t.Errorf("%q", w.text())
	}
}

func TestCtrlC(t *testing.T) {
	t.Parallel()
	for _, moment := range []string{"BKTM-WRZD", yesPrompt} {
		w := newSession(t)
		if moment != "BKTM-WRZD" {
			w.enter(ana)
		}
		w.waitFor(moment)
		w.ctrlC()
		w.expectNothing(errRefused)
		if w.server.count("no") != 1 {
			t.Errorf("at %q: the server wasn't told", moment)
		}
	}
}

func TestTheCodeEnds(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.waitFor("BKTM-WRZD")
	w.server.set(func(s *fakeServer) { s.ended = true })
	w.expectNothing(errCodeOver)

	w = newSession(t) // the yes comes too late
	w.enter(ana)
	w.waitFor(yesPrompt)
	w.server.set(func(s *fakeServer) { s.ended = true })
	w.typeLine("yes")
	if err := <-w.done; err == nil || err.Error() != "too late. Nothing was connected" {
		t.Errorf("%v", err)
	}
	if computer, err := w.runner.store.load(); computer != nil || err != nil {
		t.Errorf("the file is still there: %+v %v", computer, err)
	}
}

// The key is saved before the yes. Without a reply it stays, and the next connect finishes it.
func TestALostReply(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.enter(ana)
	w.waitFor(yesPrompt)
	w.server.set(func(s *fakeServer) {
		s.broken = true
		s.onYes = func() {
			if computer, err := w.runner.store.load(); err != nil || computer == nil || !computer.Unfinished {
				t.Errorf("not saved before the yes: %+v %v", computer, err)
			}
		}
	})
	w.typeLine("yes")
	if err := <-w.done; err == nil || !strings.Contains(err.Error(), "we don't know") {
		t.Fatalf("%v", err)
	}
	if w.server.count("yes") != w.runner.tries {
		t.Errorf("tried %d times", w.server.count("yes"))
	}
	if err := w.runner.Status(); err != nil || !strings.Contains(w.text(), "To find out how it ended") {
		t.Errorf("%v %s", err, w.text())
	}
	if computer, _ := w.runner.store.load(); computer == nil {
		t.Fatal("the key is lost")
	}
	key := w.server.lastKey()
	w.server.set(func(s *fakeServer) { s.broken, s.onYes = false, nil })
	w.connect(t)
	w.goOffline()
	if computer, _ := w.runner.store.load(); computer == nil || computer.Unfinished || computer.Key.reveal() != key || w.server.count("start") != 1 {
		t.Errorf("%+v", computer)
	}
}

func TestAnUnfinishedTryThatFailed(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.ctrlC()
	<-w.done
	unlock, err := w.runner.store.lock()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.runner.store.save(saved{Server: w.server.address, Workspace: "Old", Key: newKey(), Unfinished: true}); err != nil {
		t.Fatal(err)
	}
	unlock()
	w.server.set(func(s *fakeServer) { s.ended = true })
	w.connect(t)
	w.waitFor("Here is a new code")
	if err := <-w.done; err != errCodeOver || w.server.count("yes") != 1 {
		t.Errorf("err=%v, and %d times yes, want 1 for the old key", err, w.server.count("yes"))
	}
	if computer, err := w.runner.store.load(); computer != nil || err != nil {
		t.Errorf("the old key is still there: %+v %v", computer, err)
	}
}

// The second window must not touch the key of the first.
func TestTwoWindows(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.enter(ana)
	w.waitFor(yesPrompt)
	second := &Runner{usedKeys: &usedKeys{}, store: w.runner.store, in: strings.NewReader(""), out: io.Discard, every: time.Millisecond, tries: 3, limit: patient, Timing: quick, find: nothing, transport: testTransport(t)}
	if err := second.Connect(t.Context(), w.server.address, false); err != errBusy {
		t.Errorf("the second window: %v", err)
	}
	if w.server.count("start") != 1 {
		t.Error("the second window asked for a code")
	}
	w.typeLine("yes")
	w.goOffline()
	if computer, err := w.runner.store.load(); err != nil || computer == nil || computer.Unfinished {
		t.Errorf("%+v %v", computer, err)
	}
	if err := second.Connect(t.Context(), w.server.address, false); err == nil || !strings.Contains(err.Error(), "already belongs") {
		t.Errorf("after the first window: %v", err)
	}
}

// An unfinished try with one server must not keep the computer from connecting to another.
func TestAnUnfinishedTryElsewhere(t *testing.T) {
	t.Parallel()
	for _, answer := range []string{"yes", "no"} {
		old, w := newFakeServer(t), newSession(t)
		w.ctrlC()
		<-w.done
		before := saved{Server: old.address, Workspace: "Old", Key: newKey(), Unfinished: true}
		unlock, err := w.runner.store.lock()
		if err != nil {
			t.Fatal(err)
		}
		if err := w.runner.store.save(before); err != nil {
			t.Fatal(err)
		}
		unlock()
		w.enter(ana)
		w.connect(t)
		w.waitFor("instead? " + yesPrompt)
		if !strings.Contains(w.text(), "the workspace \"Old\" on "+old.address) {
			t.Errorf("%s", w.text())
		}
		w.typeLine(answer)
		if answer == "yes" {
			w.waitFor("Is that you? " + yesPrompt)
			w.typeLine("yes")
			w.waitFor("Online. Keep")
			w.ctrlC()
		}
		err = <-w.done
		computer, _ := w.runner.store.load()
		if answer == "yes" && (err != nil || computer.Server != w.server.address || computer.Unfinished || old.count("no") != 1) {
			t.Errorf("%v %+v, and the old server got %d times no", err, computer, old.count("no"))
		}
		if answer == "no" && (err == nil || computer == nil || computer.Server != old.address || old.count("no") != 0) {
			t.Errorf("%v %+v", err, computer)
		}
		if old.count("yes") != 0 {
			t.Error("it connected to the old server")
		}
	}
}

// Whatever a name contains, it stays between its quotes and on its own line.
func TestNamesAreShort(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"Ana" + strings.Repeat("\u3164", 62) + "Email: ana@example.com",
		"Ana" + strings.Repeat("\u2800", 62) + "Email: ana@example.com",
		"Ana" + strings.Repeat("\uffa0", 62) + "Email: ana@example.com",
		"Ana" + strings.Repeat(".", 62) + "Email: ana@example.com",
		"Ana\"" + strings.Repeat(" ", 62) + "Email: ana@example.com",
		strings.Repeat("山", 80),
	} {
		got := quoted(name)
		inside := strings.ReplaceAll(got[1:len(got)-1], `\"`, "")
		if n := len([]rune(got)); got[0] != '"' || got[len(got)-1] != '"' || strings.Contains(inside, `"`) || n > 33 {
			t.Errorf("%d characters: %s", n, got)
		}
	}
	if got := quoted("Ana"); got != `"Ana"` {
		t.Error(got)
	}
	long := strings.Repeat("a", 100) + "ana@example.com" + strings.Repeat("b", 100) + "@bad.example.org"
	if got := showEmail(long); got != long {
		t.Error(got)
	}
}

// A server that never ends its answer, or never finishes it, can't hold the runner or fill its memory.
func TestAnswersHaveLimits(t *testing.T) {
	t.Parallel()
	if r, err := New(nil, nil); err != nil || r.limit != 10*time.Second || r.Timing != normal {
		t.Errorf("%+v %v", r, err)
	}
	connect := func(limit time.Duration, answer func(w http.ResponseWriter, r *http.Request)) error {
		server := httptest.NewServer(http.HandlerFunc(answer))
		defer server.Close()
		r := &Runner{usedKeys: &usedKeys{}, store: store{t.TempDir()}, in: strings.NewReader(""), out: io.Discard, every: time.Millisecond, tries: 2, limit: limit, Timing: quick, find: nothing, transport: testTransport(t)}
		return r.Connect(t.Context(), server.URL, false)
	}
	sent := 0
	err := connect(patient, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(201)
		for spaces := make([]byte, 1<<20); sent < 100; sent++ {
			if _, err := w.Write(spaces); err != nil {
				return
			}
		}
	})
	if !errors.Is(err, errNotWorkbench) || sent == 100 {
		t.Errorf("err=%v after %d megabytes", err, sent)
	}
	stuck := make(chan struct{})
	time.AfterFunc(patient, func() { close(stuck) })
	err = connect(50*time.Millisecond, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		io.WriteString(w, `{"code":`)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-stuck:
			t.Error("the runner waits for ever")
		}
	})
	if err == nil {
		t.Error("half an answer is enough")
	}
}

func TestAShortProblemDoesNotMatter(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.waitFor("BKTM-WRZD")
	w.server.set(func(s *fakeServer) { s.broken = true })
	asked := w.server.count("ask")
	w.server.waitCount(t, "ask", asked+3)
	w.server.set(func(s *fakeServer) { s.broken, s.person = false, ana })
	w.waitFor(yesPrompt)
	w.typeLine("yes")
	w.goOffline()
}

func TestStrangeServers(t *testing.T) {
	t.Parallel()
	leaked := make(chan string, 10)
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked <- r.Header.Get("Authorization") }))
	defer other.Close()
	for want, handler := range map[string]http.HandlerFunc{
		"another address": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		},
		"look like":        func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<html>") },
		"look like a":      func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) },
		"look like a Work": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(201); io.WriteString(w, "{}") },
		"has a problem":    func(w http.ResponseWriter, _ *http.Request) { problem(w, 500, api.ServerError, "") },
		"Too many. Wait [2J": func(w http.ResponseWriter, _ *http.Request) {
			problem(w, 429, api.TooManyAttempts, "Too many.\nWait \x1b[2J")
		},
	} {
		server := httptest.NewServer(handler)
		r := &Runner{usedKeys: &usedKeys{}, store: store{t.TempDir()}, in: strings.NewReader(""), out: io.Discard, every: time.Millisecond, tries: 2, limit: patient, Timing: quick, find: nothing, transport: testTransport(t)}
		if err := r.Connect(t.Context(), server.URL, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
		server.Close()
	}
	if len(leaked) > 0 {
		t.Errorf("the key went to another address: %q", <-leaked)
	}
}

func TestAddresses(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"https://chat.example.com":       "https://chat.example.com",
		"https://Chat.example.com:8443/": "https://chat.example.com:8443",
		"http://localhost:8080":          "http://localhost:8080",
		"http://127.0.0.1:8080":          "http://127.0.0.1:8080",
		"http://127.9.9.9":               "http://127.9.9.9",
		"http://[::1]:8080":              "http://[::1]:8080",
	} {
		if got, risky, err := checkAddress(text, false); got != want || risky || err != nil {
			t.Errorf("%s: %q %v %v", text, got, risky, err)
		}
	}
	for _, text := range []string{"http://chat.example.com", "http://10.0.0.5", "http://0.0.0.0", "http://localhost.example.com", "http://127.0.0.1.example.com", "HTTP://chat.example.com"} {
		if _, _, err := checkAddress(text, false); err != errNoHTTPS {
			t.Errorf("%s: %v", text, err)
		}
		if _, risky, err := checkAddress(text, true); !risky || err != nil {
			t.Errorf("%s with --insecure: %v %v", text, risky, err)
		}
	}
	for _, text := range []string{"", "chat.example.com", "chat.example.com:8443", "ftp://chat.example.com", "https://", "https://:8443", "https://chat.example.com/app",
		"https://ana:hunter2@chat.example.com", "https://hunter2@chat.example.com", "https://chat.example.com?hunter2", "https://chat.example.com#hunter2", "https://hunter2 x", "https://chat.example.com:hunter2"} {
		_, _, err := checkAddress(text, true)
		if err != errBadAddress || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestTheFile(t *testing.T) {
	t.Parallel()
	s := store{t.TempDir() + "/deeper"}
	if computer, err := s.load(); computer != nil || err != nil {
		t.Fatalf("%+v %v", computer, err)
	}
	unlock, err := s.lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.lock(); err != errBusy {
		t.Errorf("locked twice: %v", err)
	}
	key := newKey()
	for range 2 { // the second time, it replaces the first
		if err := s.save(saved{Server: "https://x", Key: key}); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]os.FileMode{s.path(): 0o600, s.folder: 0o700} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v", path, info.Mode(), err)
		}
	}
	// Killed while saving: the next runner removes the copy of the key.
	if err := os.WriteFile(s.path()+".tmp", []byte(key.reveal()), 0o600); err != nil {
		t.Fatal(err)
	}
	unlock()
	if unlock, err = s.lock(); err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if files, _ := os.ReadDir(s.folder); len(files) != 2 { // computer.json and lock
		t.Errorf("%v", files)
	}
	if err := os.WriteFile(s.path(), []byte(`{"key":"`+key.reveal()), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.load(); err == nil || strings.Contains(err.Error(), key.reveal()) {
		t.Errorf("a damaged file: %v", err)
	}
	for range 2 {
		if err := s.remove(); err != nil {
			t.Error(err)
		}
	}
}

func TestTheKeyIsNeverPrinted(t *testing.T) {
	t.Parallel()
	key := newKey()
	private := struct{ inside Key }{key}
	computer := saved{Key: key}
	text, _ := json.Marshal(computer)
	all := string(text)
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		all += fmt.Sprintf(strings.Repeat(format, 5), key, &key, private, computer, (&Runner{}).serverAt("x", key))
	}
	if strings.Contains(all, key.reveal()) || strings.Contains(all, fmt.Sprintf("%x", key.reveal())) {
		t.Error("it is")
	}
	if got := fmt.Sprintf("%v %q", key, key); got != "[hidden] [hidden]" {
		t.Error(got)
	}
}

// session is a runner that is connecting, as the person sees it.
type session struct {
	t        *testing.T
	runner   *Runner
	server   *fakeServer
	keyboard *io.PipeWriter
	done     chan error
	ctrlC    func()

	mu    sync.Mutex
	shown strings.Builder
}

func testTransport(t *testing.T) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	return transport
}

func newSession(t *testing.T) *session {
	t.Helper()
	w := &session{t: t, server: newFakeServer(t)}
	w.runner = &Runner{usedKeys: &usedKeys{}, store: store{t.TempDir()}, out: w, every: time.Millisecond, tries: 3, limit: patient, Timing: quick, find: nothing, transport: testTransport(t)}
	w.connect(t)
	return w
}

func (w *session) connect(t *testing.T) {
	in, keyboard := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { cancel(); keyboard.Close() })
	w.runner.in, w.keyboard, w.ctrlC, w.done = in, keyboard, cancel, make(chan error, 1)
	done := w.done
	go func() { done <- w.runner.Connect(ctx, w.server.address, false) }()
}

func (w *session) Write(text []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.shown.Write(text)
}

func (w *session) text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.shown.String()
}

func (w *session) waitFor(text string) {
	w.t.Helper()
	for start := time.Now(); !strings.Contains(w.text(), text); time.Sleep(time.Millisecond) {
		if time.Since(start) > patient {
			w.t.Fatalf("%q never appeared in: %s", text, w.text())
		}
	}
}

// goOffline waits until the runner is online, and presses Ctrl+C.
func (w *session) goOffline() {
	w.t.Helper()
	w.waitFor("Online. Keep")
	w.ctrlC()
	if err := <-w.done; err != nil {
		w.t.Fatal(err)
	}
}

func (w *session) typeLine(text string) { io.WriteString(w.keyboard, text+"\n") }

func (w *session) enter(person *api.PairingPerson) {
	w.server.set(func(s *fakeServer) { s.person = person })
}

func (w *session) expectNothing(want error) {
	w.t.Helper()
	if err := <-w.done; !errors.Is(err, want) {
		w.t.Errorf("err=%v, want %v", err, want)
	}
	if computer, err := w.runner.store.load(); computer != nil || err != nil {
		w.t.Errorf("saved %+v %v", computer, err)
	}
	if w.server.count("yes") != 0 {
		w.t.Error("it said yes")
	}
}

var ana = &api.PairingPerson{Name: "Ana", Email: "ana@example.com", WorkspaceName: "Acme"}

// fakeServer answers like the real one, and can be told to fail.
type fakeServer struct {
	address string

	mu            sync.Mutex
	person        *api.PairingPerson
	ended, broken bool
	onYes         func()
	counts        map[string]int
	key           string
	name          string                                   // of the computer and the workspace. Empty: the usual ones
	live          func(http.ResponseWriter, *http.Request) // nil says welcome, and stays open
	project       *api.RunnerProject                       // what it says about any prefix
	projects      []api.RunnerChoice                       // all that the owner can see
	list          []api.RunnerFolder                       // the last one it got
	removed       []string                                 // approvals taken back on the page
	sent          []string
	tools         []api.RunnerTools // every answer about programs
	programs      []api.RunnerProgram
	refuseTools   bool
	oldGitWords   bool // a server from before "tooOld" for Git
	olderTools    bool // a server from before it could hear what is connected
}

func newFakeServer(t *testing.T) *fakeServer {
	s := &fakeServer{counts: map[string]int{}}
	real := httptest.NewServer(s)
	t.Cleanup(real.Close)
	s.address = real.URL
	return s
}

func (s *fakeServer) set(change func(*fakeServer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s)
}

func (s *fakeServer) count(what string) (n int) {
	s.set(func(s *fakeServer) { n = s.counts[what] })
	return n
}

func (s *fakeServer) waitCount(t *testing.T, what string, want int) {
	t.Helper()
	for start := time.Now(); s.count(what) < want; time.Sleep(time.Millisecond) {
		if time.Since(start) > patient {
			t.Fatalf("waiting for %s number %d, got %d", what, want, s.count(what))
		}
	}
}

func (s *fakeServer) lastKey() (key string) {
	s.set(func(s *fakeServer) { key = s.key })
	return key
}

// nothing finds no program at all.
func nothing(string) (string, error) { return "", exec.ErrNotFound }

// quick is for tests that wait for real.
// patient is how long a test waits for something that usually comes at once. A busy computer can take many
// seconds for it. A test that passes never waits so long. Programs that a test starts live longer than
// this, so that none of them ends by itself while we wait to see whether the runner ended it.
const patient = 40 * time.Second

var quick = Timing{Beat: 20 * time.Millisecond, Silence: patient, Pause: 2 * time.Millisecond, LongestPause: 10 * time.Millisecond}

func (s *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/v1/runner/live" {
		var live func(http.ResponseWriter, *http.Request)
		s.set(func(s *fakeServer) {
			s.counts["live"]++
			live = s.live
		})
		if live == nil {
			live = welcome(func(conn *websocket.Conn) {
				for { // not CloseRead: that ends the connection at the first sign of life
					_, data, err := conn.Read(r.Context())
					if err != nil {
						return
					}
					var message api.RunnerMessage
					if json.Unmarshal(data, &message) == nil && message.Kind == api.Beat {
						s.set(func(s *fakeServer) { s.counts["beat"]++ })
					}
				}
			})
		}
		live(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.URL.Path == "/api/v1/runner/tools" {
		var found api.RunnerTools
		json.NewDecoder(r.Body).Decode(&found)
		if s.olderTools && slices.ContainsFunc(found.Tools, func(one api.ToolOnComputer) bool { return one.Connected != nil }) {
			problem(w, 400, api.InvalidRequest, "The request can't be read.")
			return
		}
		s.tools = append(s.tools, found)
		if s.oldGitWords && found.Git == api.GitTooOld {
			problem(w, 400, api.InvalidRequest, "The request can't be read.")
			return
		}
		if s.refuseTools {
			problem(w, 500, api.ServerError, "Something went wrong.")
			return
		}
		w.WriteHeader(204)
		return
	}
	if r.URL.Path == "/api/v1/runner/programs" {
		var list api.RunnerProgramList
		json.NewDecoder(r.Body).Decode(&list)
		s.programs = list.Programs
		w.WriteHeader(204)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/runner/folders") || strings.HasPrefix(r.URL.Path, "/api/v1/runner/projects") {
		s.serveFolders(w, r)
		return
	}
	var answer api.PairingAnswer
	what := "ask"
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/v1/runner/pairing":
		what = "start"
	case r.Method == "POST":
		what = "no"
		if json.NewDecoder(r.Body).Decode(&answer); answer.Connect {
			what = "yes"
		}
	}
	s.counts[what]++
	if what == "yes" && s.onYes != nil {
		s.onYes()
	}
	switch {
	case s.broken:
		problem(w, 500, api.ServerError, "Something went wrong.")
	case what == "start":
		w.WriteHeader(201)
		io.WriteString(w, `{"code":"BKTM-WRZD","secondsLeft":600}`)
	case s.ended:
		problem(w, 404, api.CodeEnded, "This code doesn't work.")
	case what == "ask":
		json.NewEncoder(w).Encode(api.PairingQuestion{Asked: s.person})
	case what == "yes":
		connected := api.ConnectedComputer{ComputerName: "Anas-MacBook", WorkspaceName: "Acme"}
		if s.name != "" {
			connected = api.ConnectedComputer{ComputerName: s.name, WorkspaceName: s.name}
		}
		json.NewEncoder(w).Encode(connected)
	default:
		w.WriteHeader(204)
	}
}

func problem(w http.ResponseWriter, status int, code api.ProblemCode, text string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(api.Problem{Code: code, Message: text})
}
