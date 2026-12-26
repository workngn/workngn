package runner

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

func networkReply(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/v1/runner/pairing":
		w.WriteHeader(201)
		io.WriteString(w, `{"code":"test","secondsLeft":600}`)
	case "/api/v1/runner/live":
		c, err := websocket.Accept(w, r, nil)
		if err == nil {
			defer c.CloseNow()
			c.Read(r.Context())
		}
	case "/api/v1/runner/work":
		io.WriteString(w, "{}")
	case "/api/v1/runner/runs/test/log", "/api/v1/runner/runs/test/end":
		w.WriteHeader(204)
	default:
		w.WriteHeader(404)
	}
}

// Try each independently, even if pairing or the log failed.
func tryNetwork(t *testing.T, s server, want, live string) {
	t.Helper()
	check := func(step string, err error, word string) {
		t.Helper()
		if word == "" {
			if err != nil {
				t.Errorf("%s failed", step)
			}
		} else if err == nil || !strings.Contains(TerminalProblem(err), word) || !strings.Contains(Sentence(err), word) || strings.Contains(err.Error(), "private-marker") {
			t.Errorf("%s: want safe advice naming %q", step, word)
		}
	}
	ctx := t.Context()
	_, err := s.start(ctx, api.NewPairing{})
	check("pair", err, want)
	conn, err := s.connect(ctx)
	if conn != nil {
		conn.CloseNow()
	}
	check("live", err, live)
	check("work", s.ask(ctx, "POST", "/api/v1/runner/work", api.RunnerReport{}, 200, &api.RunnerWork{}), want)
	j := &journal{path: "/api/v1/runner/runs/test/log"}
	j.add(tool.Event{Kind: tool.Note, Text: "finished"})
	check("log", j.send(ctx, s), want)
	w := worker{server: s, folder: t.TempDir(), memory: memory{Run: "test"}, result: &api.RunResult{Detail: "finished"}}
	check("end", w.tell(ctx), want)
	if (w.result != nil) != (want != "") {
		t.Error("wrong pending result")
	}
}

func TestCompanyNetwork(t *testing.T) {
	for _, tc := range []struct{ name, word string }{
		{"proxy", "proxy requires"},
		{"hotel", "browser"},
		{"dns", "server name"},
		{"slow", "too long"},
		{"redirect", "browser"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPipes()
				defer p.close()
				p.handler = func(w http.ResponseWriter, r *http.Request) {
					switch tc.name {
					case "proxy":
						http.Error(w, "private-marker", 407)
					case "hotel":
						io.WriteString(w, "<html>Sign in</html>")
					case "slow":
						time.Sleep(40 * time.Second)
						networkReply(w, r)
					case "redirect":
						w.Header().Set("Location", "http://example.com/login")
						w.WriteHeader(http.StatusFound)
					default:
						networkReply(w, r)
					}
				}
				tr := p.transport()
				if tc.name == "dns" {
					tr.DialContext = func(context.Context, string, string) (net.Conn, error) {
						return nil, &net.DNSError{IsNotFound: true, Name: "private-marker"}
					}
				}
				r := Runner{transport: tr, limit: 10 * time.Second}
				tryNetwork(t, r.serverAt("http://example.com", newKey()), tc.word, tc.word)
				if tc.name == "slow" {
					time.Sleep(40 * time.Second)
				}
			})
		})
	}
}

// Go reads the proxy environment once per process. Each child has its own
// routing rules. Even a wrong route can only reach an in-memory listener.
func TestCompanyProxy(t *testing.T) {
	mode := os.Getenv("TEST_COMPANY_ROUTE")
	if mode == "" {
		for _, name := range []string{"tunnel", "auth", "bypass", "untrusted", "blocked", "gone", "unreadable"} {
			t.Run(name, func(t *testing.T) {
				cmd := exec.Command(os.Args[0], "-test.run=^TestCompanyProxy$")
				cmd.Env = append(os.Environ(), "TEST_COMPANY_ROUTE="+name)
				out, err := cmd.CombinedOutput()
				if strings.Contains(string(out), "private-marker") {
					t.Fatal("proxy credentials in the log")
				}
				if err != nil {
					t.Errorf("proxy test failed: %v %s", err, out)
				}
			})
		}
		return
	}
	t.Setenv("HTTPS_PROXY", "http://user:private-marker@proxy.example.com:8080")
	if mode == "unreadable" {
		t.Setenv("HTTPS_PROXY", "http://user:private-marker@proxy.example.com:port")
	}
	t.Setenv("REQUEST_METHOD", "")
	t.Setenv("HTTP_PROXY", "http://proxy.example.com:8080")
	t.Setenv("NO_PROXY", "other.example.com")
	if mode == "bypass" {
		t.Setenv("NO_PROXY", "example.com")
	}
	origin := &pipes{conns: make(chan net.Conn)}
	site := &httptest.Server{Listener: origin, Config: &http.Server{Handler: http.HandlerFunc(networkReply), ErrorLog: log.New(io.Discard, "", 0)}}
	site.StartTLS()
	defer site.Config.Close()
	var proxied atomic.Int32
	proxy := newPipes()
	defer proxy.close()
	proxy.handler = func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		if mode == "blocked" {
			if !r.URL.IsAbs() {
				t.Error("expected a proxy request")
			}
			if r.Header.Get("Upgrade") != "" {
				http.Error(w, "<html>blocked</html>", 403)
				return
			}
			networkReply(w, r)
			return
		}
		if r.Method != "CONNECT" || r.Host != "example.com:443" || r.Header.Get("Proxy-Authorization") == "" {
			t.Error("missing authenticated tunnel")
		}

		if mode == "auth" {
			http.Error(w, "private-marker", 407)
			return
		}
		c, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		origin.conns <- c
	}
	r := Runner{limit: 10 * time.Second}
	address := "https://example.com"
	if mode == "blocked" {
		address = "http://example.com"
	}
	s := r.serverAt(address, newKey())
	tr := s.client.Transport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	tr.DisableKeepAlives = true
	if mode != "untrusted" {
		tr.TLSClientConfig = site.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if mode == "gone" || mode == "unreadable" {
			return nil, &net.DNSError{IsNotFound: true, Name: "private-marker"}
		}
		target := proxy
		if addr == "example.com:443" {
			target = origin
		} else if addr != "proxy.example.com:8080" {
			t.Error("unexpected route")
		}
		return target.transport().DialContext(ctx, network, addr)
	}
	s.client.Transport = tr
	want := ""
	if mode == "auth" {
		want = "proxy requires"
	}
	if mode == "untrusted" {
		want = "doesn't trust"
	}
	if mode == "gone" || mode == "unreadable" {
		want = "reach the proxy"
	}
	live := want
	if mode == "blocked" {
		live = "WebSocket"
	}
	tryNetwork(t, s, want, live)
	expected := int32(5)
	if mode == "bypass" || mode == "gone" || mode == "unreadable" {
		expected = 0
	}
	if proxied.Load() != expected {
		t.Errorf("got %d proxy requests, want %d", proxied.Load(), expected)
	}
}

func TestCompanyOfflineAdvice(t *testing.T) {
	for _, appMode := range []bool{false, true} {
		folder := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			p := newPipes()
			defer p.close()
			p.handler = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private-marker", 403) }
			w := &session{t: t, runner: &Runner{usedKeys: &usedKeys{}, store: store{folder}, limit: 10 * time.Second, Timing: normal, find: nothing, transport: p.transport()}}
			w.runner.out = w
			if appMode {
				w.runner.app = &app{}
			}
			w.save(t, false)
			w.run(t)
			synctest.Wait()
			w.ctrlC()
			if err := w.end(); err != nil {
				t.Error(err)
			}
			if appMode {
				lines := w.lines()
				if len(lines) != 1 || lines[0]["kind"] != "offline" || lines[0]["text"] == nil {
					t.Error("missing offline message")
				}
			}
			if !strings.Contains(w.text(), "WebSocket") || strings.Contains(w.text(), "private-marker") {
				t.Errorf("missing safe live advice (app %v)", appMode)
			}
		})
	}
}

func TestCompanyRecovery(t *testing.T) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		p := newPipes()
		defer p.close()
		var offline atomic.Bool
		var connections atomic.Int32
		var received, logged atomic.Bool
		p.handler = func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/live") && r.Header.Get("Upgrade") != "" {
				welcome(func(c *websocket.Conn) {
					connections.Add(1)
					ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
					defer cancel()
					for {
						if _, _, err := c.Read(ctx); err != nil {
							return
						}
					}
				})(w, r)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/log") {
				body, _ := io.ReadAll(r.Body)
				logged.Store(strings.Contains(string(body), `"text":"done"`))
			}
			if strings.HasSuffix(r.URL.Path, "/end") {
				body, _ := io.ReadAll(r.Body)
				received.Store(strings.Contains(string(body), `"state":"finished"`))
			}
			networkReply(w, r)
		}
		tr := p.transport()
		dial := tr.DialContext
		tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if offline.Load() {
				return nil, net.ErrClosed
			}
			return dial(ctx, network, address)
		}
		w := &session{t: t, runner: &Runner{usedKeys: &usedKeys{}, store: store{folder}, limit: 10 * time.Second, Timing: normal, find: nothing, transport: tr}}
		w.runner.out = w
		w.save(t, false)
		w.run(t)
		time.Sleep(65 * time.Second)
		synctest.Wait()
		if connections.Load() != 3 {
			t.Error("runner did not reconnect after both cuts")
		}
		s := w.runner.serverAt("http://127.0.0.1", newKey())
		// Each probe opens just the socket. Only the runner sends hello.
		tryNetwork(t, s, "", "")
		offline.Store(true)
		time.Sleep(30 * time.Second)
		tryNetwork(t, s, "reach the server", "reach the server")
		job := worker{
			server: s, folder: folder, memory: memory{Run: "test"},
			result: &api.RunResult{State: api.RunResultStateFinished},
			log:    &journal{path: "/api/v1/runner/runs/test/log"},
			spent:  w.runner.spending(), alone: alone, say: t.Logf,
			pause:    func() <-chan time.Time { return time.After(askEvery) },
			projects: func() ([]string, error) { return nil, nil },
			send:     func(context.Context) {}, tidy: func(context.Context) {},
		}
		job.log.add(tool.Event{Kind: tool.Note, Text: "done"})
		received.Store(false)
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- job.work(ctx) }()
		time.Sleep(9*time.Minute + 30*time.Second)
		synctest.Wait()
		if job.result == nil || logged.Load() || received.Load() {
			t.Error("lost the pending result")
		}
		before := connections.Load()
		offline.Store(false)
		time.Sleep(59 * time.Second)
		synctest.Wait()
		if connections.Load() <= before || !strings.HasSuffix(w.text(), "Online again.\n") {
			t.Error("still offline after VPN returned")
		}
		if !logged.Load() || !received.Load() || job.result != nil {
			t.Error("finished result did not arrive")
		}
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
		tryNetwork(t, s, "", "")
		w.ctrlC()
		if err := w.end(); err != nil {
			t.Error(err)
		}
	})
}

// The app cuts a longer text.
func TestCompanyAdviceIsShort(t *testing.T) {
	for _, advice := range []networkAdvice{proxyLogin, proxyGone, untrusted, signIn, slowReply} {
		if text := Sentence(advice); len(text) > 200 {
			t.Errorf("%d characters: %s", len(text), text)
		}
	}
}
