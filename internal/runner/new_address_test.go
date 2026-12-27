package runner

import (
	"net/http"
	"strings"
	"testing"
)

func TestOldServerAddress(t *testing.T) {
	w := connected(t)
	w.server.set(func(s *fakeServer) {
		s.live = func(out http.ResponseWriter, _ *http.Request) {
			http.Error(out, "Moved", http.StatusMisdirectedRequest)
		}
	})
	w.run(t)
	w.waitFor("No connection")
	w.ctrlC()
	if err := w.end(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"disconnect", "connect", "new address"} {
		if !strings.Contains(w.text(), want) {
			t.Error("missing advice:", want)
		}
	}
}

func TestWrongAddressAdvice(t *testing.T) {
	err := refused(http.StatusMisdirectedRequest, []byte("private detail"))
	if !strings.Contains(err.Error(), "new address") || !strings.Contains(err.Error(), "disconnect") || strings.Contains(err.Error(), "private detail") {
		t.Error("missing advice for an old connection")
	}
}

func TestMovedRunnerWindow(t *testing.T) {
	p := newPipes()
	defer p.close()
	p.handler = func(out http.ResponseWriter, _ *http.Request) {
		http.Error(out, "Moved", http.StatusMisdirectedRequest)
	}
	w := &session{t: t, runner: &Runner{usedKeys: &usedKeys{}, store: store{t.TempDir()}, limit: normal.Silence, Timing: normal, find: nothing, transport: p.transport()}}
	w.runner.out = w
	w.save(t, false)
	w.run(t)
	w.waitFor("No connection")
	w.ctrlC()
	if err := w.end(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.text(), "new address") {
		t.Error("missing new address advice")
	}
}
