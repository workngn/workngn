package runner

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
)

// The runner stops when the server ends the connection for good, and only then.
func TestTheServerEndsIt(t *testing.T) {
	t.Parallel()
	closing := func(code websocket.StatusCode) http.HandlerFunc {
		return welcome(func(conn *websocket.Conn) { conn.Close(code, "") })
	}
	refusing := func(status int, code api.ProblemCode) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { problem(w, status, code, "No.") }
	}
	for name, test := range map[string]struct {
		live  http.HandlerFunc
		want  string // empty means that it connects again
		keeps bool   // the key
	}{
		"disconnected":          {closing(closeDisconnected), "this computer was disconnected.", false},
		"no member any more":    {welcome(func(conn *websocket.Conn) { conn.Close(closeDisconnected, notMember) }), "you aren't in the workspace", false},
		"no member earlier":     {func(w http.ResponseWriter, _ *http.Request) { problem(w, 403, api.ComputerDisconnected, notMember) }, "you aren't in the workspace", false},
		"disconnected earlier":  {refusing(403, api.ComputerDisconnected), "this computer was disconnected.", false},
		"another one took over": {closing(closeTakenOver), "went online somewhere else", true},
		"another protocol":      {closing(closeWrongVersion), "Update the older one", true},
		"unknown key":           {refusing(401, api.UnknownKey), "doesn't know this computer", true},
		"the server stops":      {closing(websocket.StatusGoingAway), "", true},
		"a problem":             {closing(websocket.StatusInternalError), "", true},
		"a problem at the door": {refusing(500, api.ServerError), "", true},
		"cut":                   {welcome(func(conn *websocket.Conn) { conn.CloseNow() }), "", true},
		"another program":       {func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<html>") }, "", true},
		"nonsense":              {welcome(func(conn *websocket.Conn) { conn.Write(context.Background(), websocket.MessageText, []byte("?")) }), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := connected(t)
			w.server.set(func(s *fakeServer) { s.live = test.live })
			w.run(t)
			if test.want == "" {
				for start := time.Now(); w.server.count("live") < 4; time.Sleep(time.Millisecond) {
					if time.Since(start) > patient {
						t.Fatal("it doesn't connect again")
					}
				}
				w.server.set(func(s *fakeServer) { s.live = nil })
				w.waitFor("No connection to the server. Trying again")
				w.waitFor("Online")
				w.ctrlC()
				if err := <-w.done; err != nil {
					t.Error(err)
				}
			} else if err := w.end(); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("%v, want %q", err, test.want)
			}
			if computer, err := w.runner.store.load(); err != nil || (computer != nil) != test.keeps {
				t.Errorf("the key: %+v %v", computer, err)
			}
		})
	}
}

func TestOneRunnerPerPerson(t *testing.T) {
	t.Parallel()
	w := connected(t)
	second := *w.runner // before the first one works, because then it changes
	w.run(t)
	w.waitFor("Online. Keep")
	short, cancel := context.WithTimeout(t.Context(), patient)
	defer cancel()
	if err := second.Run(short); err != errBusy {
		t.Errorf("run: %v", err)
	}
	if err := second.Connect(t.Context(), w.server.address, false); err != errBusy {
		t.Errorf("connect: %v", err)
	}
	if w.server.count("live") != 1 {
		t.Error("the second one went online")
	}
	w.goOffline()
	w.run(t)
	w.goOffline()
}

func TestRunNeedsAComputer(t *testing.T) {
	t.Parallel()
	w := connected(t)
	if err := w.runner.store.remove(); err != nil {
		t.Fatal(err)
	}
	if err := w.runner.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "isn't connected") {
		t.Error(err)
	}
	if err := w.runner.Disconnect(t.Context()); err != nil || !strings.Contains(w.text(), "isn't connected") {
		t.Error(err)
	}
	w.save(t, true)
	if err := w.runner.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "isn't finished") {
		t.Error(err)
	}
	if err := w.runner.Disconnect(t.Context()); err != nil || w.server.count("no") != 1 {
		t.Errorf("%v, and %d times no", err, w.server.count("no"))
	}
	if computer, _ := w.runner.store.load(); computer != nil {
		t.Error("the key is still there")
	}
}

func TestDisconnectClearsPendingSignIns(t *testing.T) {
	for name, live := range map[string]http.HandlerFunc{
		"connection revoked": welcome(func(conn *websocket.Conn) { conn.Close(closeDisconnected, "") }),
		"membership ended":   func(w http.ResponseWriter, _ *http.Request) { problem(w, 403, api.ComputerDisconnected, notMember) },
	} {
		t.Run(name, func(t *testing.T) {
			w := connected(t)
			r := w.runner
			r.real, r.codexOn = true, true
			id, err := r.loginFor("APP-1")
			if err != nil {
				t.Fatal(err)
			}
			pending := filepath.Join(r.codexFolder(), "pending", id)
			session := filepath.Join(r.codexFolder(), "active")
			for _, path := range []string{pending, session} {
				if err := os.MkdirAll(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			w.server.set(func(s *fakeServer) { s.live = live })
			w.run(t)
			if err := w.end(); err == nil || !strings.Contains(err.Error(), "disconnected") {
				t.Fatal(err)
			}
			if _, err := os.Stat(pending); !os.IsNotExist(err) {
				t.Error("an unused sign-in remains")
			}
			if _, err := os.Stat(session); err != nil {
				t.Error("a running session was removed")
			}
		})
	}
}

func TestDisconnectLeavesNewSignInsAlone(t *testing.T) {
	w := connected(t)
	r := w.runner
	r.real, r.codexOn = true, true
	pending := filepath.Join(r.codexFolder(), "pending", "sign-in-new")
	w.server.set(func(s *fakeServer) {
		s.live = func(writer http.ResponseWriter, _ *http.Request) {
			// A different connection now owns the folder.
			if err := r.store.save(saved{Server: w.server.address, Key: newKey()}); err != nil {
				t.Error(err)
			}
			if err := os.MkdirAll(pending, 0700); err != nil {
				t.Error(err)
			}
			problem(writer, 403, api.ComputerDisconnected, "No.")
		}
	})
	if err := r.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pending); err != nil {
		t.Fatal("the earlier disconnect removed a newer sign-in")
	}
}

func TestDisconnectWithBrokenSignIns(t *testing.T) {
	w := connected(t)
	r := w.runner
	r.real, r.codexOn = true, true
	// A file instead of a folder, even when the tests can read every folder.
	if err := os.WriteFile(r.codexFolder(), nil, 0600); err != nil {
		t.Fatal(err)
	}
	w.server.set(func(s *fakeServer) {
		s.live = func(w http.ResponseWriter, _ *http.Request) { problem(w, 403, api.ComputerDisconnected, "No.") }
	})
	if err := r.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if computer, err := r.store.load(); computer != nil || err != nil || w.server.count("live") != 1 {
		t.Fatal("cleanup blocked disconnect")
	}
	if !strings.Contains(w.text(), "unused Codex sign-ins") || strings.Contains(w.text(), r.codexFolder()) {
		t.Error("missing warning or local path exposed")
	}
}

func TestDisconnect(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		live http.HandlerFunc
		want string
	}{
		"works": {func(w http.ResponseWriter, r *http.Request) {
			conn, _ := websocket.Accept(w, r, nil)
			if _, text, err := conn.Read(r.Context()); err == nil && strings.Contains(string(text), `"disconnect"`) {
				conn.Close(closeDisconnected, "")
			}
		}, "Disconnected from"},
		"was already":     {func(w http.ResponseWriter, _ *http.Request) { problem(w, 403, api.ComputerDisconnected, "No.") }, "Disconnected from"},
		"without a reply": {func(w http.ResponseWriter, _ *http.Request) { problem(w, 500, api.ServerError, "No.") }, "If it still lists this computer, disconnect it there"},
	} {
		w := connected(t)
		w.run(t) // another window is online
		w.waitFor("Online. Keep")
		w.server.waitCount(t, "beat", 3)
		w.server.set(func(s *fakeServer) { s.live = test.live })
		if err := w.runner.Disconnect(t.Context()); err != nil || !strings.Contains(w.text(), test.want) {
			t.Errorf("%s: %v %s", name, err, w.text())
		}
		if computer, err := w.runner.store.load(); computer != nil || err != nil {
			t.Errorf("%s: the key is still there: %v", name, err)
		}
		// The server says nothing to the open window here, so it has to look by itself.
		if err := w.end(); err == nil || !strings.Contains(err.Error(), "in another window") {
			t.Errorf("%s: the open window: %v", name, err)
		}
		if strings.Contains(w.text(), "No connection") {
			t.Errorf("%s: %s", name, w.text())
		}
	}
}

// Disconnected in another window while the server is away: the open window must not go on with the old key.
func TestDisconnectedInAnotherWindow(t *testing.T) {
	t.Parallel()
	w := connected(t)
	w.server.set(func(s *fakeServer) {
		s.live = func(w http.ResponseWriter, _ *http.Request) { problem(w, 500, api.ServerError, "No.") }
	})
	w.run(t)
	w.waitFor("No connection")
	if err := w.runner.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := w.end(); err == nil || !strings.Contains(err.Error(), "in another window") {
		t.Error(err)
	}
}

// forget must not delete a newer key.
func TestForgetOnlyTheOldKey(t *testing.T) {
	t.Parallel()
	w := connected(t)
	if err := w.runner.store.forget(newKey()); err != nil {
		t.Fatal(err)
	}
	if computer, _ := w.runner.store.load(); computer == nil {
		t.Error("it deleted another key")
	}
}

// With Go's test clock, 60 seconds of silence take no time.
func TestSilenceAndBeats(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		pipes := newPipes()
		var answers atomic.Bool
		var beats []time.Duration
		pipes.handler = welcome(func(conn *websocket.Conn) {
			opened := time.Now()
			for {
				_, text, err := conn.Read(context.Background())
				if err != nil {
					return
				}
				if strings.Contains(string(text), `"beat"`) {
					beats = append(beats, time.Since(opened).Round(time.Second))
				}
				if answers.Load() {
					conn.Write(context.Background(), websocket.MessageText, []byte(`{"kind":"beat"}`))
				}
			}
		})
		w := &session{t: t, runner: &Runner{usedKeys: &usedKeys{}, store: store{folder}, limit: 10 * time.Second, Timing: normal, find: nothing, transport: pipes.transport()}}
		w.runner.out = w
		w.save(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		start := time.Now()
		go func() { done <- w.runner.Run(ctx) }()

		time.Sleep(59 * time.Second)
		synctest.Wait()
		if !slices.Equal(beats, []time.Duration{25 * time.Second, 50 * time.Second}) || strings.Contains(w.text(), "No connection") {
			t.Errorf("after 59 seconds: %v %s", beats, w.text())
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !strings.Contains(w.text(), "No connection") {
			t.Errorf("after %v of silence: %s", time.Since(start), w.text())
		}
		answers.Store(true)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if pipes.count() != 2 || !strings.HasSuffix(w.text(), "Online again.\n") {
			t.Errorf("%d connections: %s", pipes.count(), w.text())
		}
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		pipes.close()
	})
}

func TestPausesGrow(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		pipes := newPipes()
		var tries, cuts []time.Time
		var works atomic.Bool
		pipes.handler = func(w http.ResponseWriter, r *http.Request) {
			if works.Load() { // for 20 seconds each time
				if len(cuts) > 0 {
					if pause := time.Since(cuts[len(cuts)-1]); pause > time.Second {
						t.Errorf("after a connection that worked, the pause took %v", pause)
					}
				}
				welcome(func(conn *websocket.Conn) {
					select {
					case <-conn.CloseRead(context.Background()).Done(): // the test is over
					case <-time.After(20 * time.Second):
					}
					cuts = append(cuts, time.Now())
					conn.CloseNow()
				})(w, r)
				return
			}
			tries = append(tries, time.Now())
			problem(w, 500, api.ServerError, "No.")
		}
		w := &session{t: t, runner: &Runner{usedKeys: &usedKeys{}, store: store{folder}, limit: 10 * time.Second, Timing: normal, find: nothing, transport: pipes.transport()}}
		w.runner.out = w
		w.save(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- w.runner.Run(ctx) }()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if strings.Count(w.text(), "No connection") != 1 {
			t.Errorf("it says more than once: %s", w.text())
		}
		works.Store(true)
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if len(cuts) < 10 {
			t.Errorf("only %d connections", len(cuts))
		}
		cancel()
		<-done
		pipes.close()
		for i := range tries[1:] {
			longest := min(time.Second<<min(i, 10), 10*time.Second)
			if pause := tries[i+1].Sub(tries[i]); pause < longest/2 || pause > longest {
				t.Errorf("pause %d took %v, want %v to %v", i+1, pause, longest/2, longest)
			}
		}
		if len(tries) < 30 {
			t.Errorf("only %d tries", len(tries))
		}
	})
}

// welcome answers hello, and then goes on with next.
func welcome(next func(conn *websocket.Conn)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, text, err := conn.Read(r.Context())
		var hello api.RunnerMessage
		if err != nil || json.Unmarshal(text, &hello) != nil || hello.Kind != api.Hello || hello.Protocol == nil || *hello.Protocol != 1 || hello.Computer == nil || hello.Computer.Name == "" {
			conn.Close(websocket.StatusPolicyViolation, "no hello")
			return
		}
		if conn.Write(r.Context(), websocket.MessageText, []byte(`{"kind":"welcome"}`)) == nil {
			next(conn)
		}
	}
}

// connected returns a session whose computer already belongs to a workspace. Nothing runs yet.
func connected(t *testing.T) *session {
	t.Helper()
	w := &session{t: t, server: newFakeServer(t)}
	w.runner = &Runner{usedKeys: &usedKeys{}, store: store{t.TempDir()}, in: strings.NewReader(""), out: w, every: time.Millisecond, tries: 3, limit: patient, Timing: quick, find: nothing, transport: testTransport(t)}
	w.save(t, false)
	return w
}

func (w *session) save(t *testing.T, unfinished bool) {
	t.Helper()
	unlock, err := w.runner.store.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	address := "http://127.0.0.1"
	if w.server != nil {
		address = w.server.address
	}
	if err := w.runner.store.save(saved{Server: address, Workspace: "Acme", Computer: "Anas-MacBook", Key: newKey(), Unfinished: unfinished}); err != nil {
		t.Fatal(err)
	}
}

// end returns how the runner ended, which must be soon.
func (w *session) end() error {
	w.t.Helper()
	select {
	case err := <-w.done:
		return err
	case <-time.After(patient):
		w.t.Fatalf("it goes on: %s", w.text())
		return nil
	}
}

func (w *session) run(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	w.ctrlC, w.done = cancel, make(chan error, 1)
	done := w.done
	go func() { done <- w.runner.Run(ctx) }()
}

// pipes is a server without a network, because the test clock can't see a real one.
type pipes struct {
	handler http.HandlerFunc
	conns   chan net.Conn
	server  *http.Server
	opened  int
	lists   atomic.Int64 // of approved folders, and answers about programs. They have connections of their own
}

func newPipes() *pipes {
	p := &pipes{conns: make(chan net.Conn)}
	p.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/runner/folders" {
			p.lists.Add(1)
			io.WriteString(w, `{"removed":[]}`)
			return
		}
		if r.URL.Path == "/api/v1/runner/tools" || r.URL.Path == "/api/v1/runner/programs" {
			p.lists.Add(1)
			w.WriteHeader(204)
			return
		}
		p.handler(w, r)
	})}
	go p.server.Serve(p)
	return p
}

func (p *pipes) transport() *http.Transport {
	return &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) {
		here, there := net.Pipe()
		p.conns <- there
		return here, nil
	}}
}

func (p *pipes) Accept() (net.Conn, error) {
	conn, open := <-p.conns
	if !open {
		return nil, net.ErrClosed
	}
	p.opened++
	return conn, nil
}

func (p *pipes) count() int     { return p.opened - int(p.lists.Load()) }
func (p *pipes) close()         { p.server.Close() }
func (p *pipes) Close() error   { close(p.conns); return nil }
func (p *pipes) Addr() net.Addr { return &net.TCPAddr{} }
