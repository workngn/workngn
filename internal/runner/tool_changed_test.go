//go:build darwin || linux

package runner

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
)

func TestCheckAfterAnUpdate(t *testing.T) {
	needSystem(t)
	w := connected(t)
	for _, step := range []struct {
		program string
		state   api.ToolState
		version string
	}{
		{"claude", api.ToolReady, "2.1.400"},
		{"old-claude", api.ToolTooOld, "2.1.99"},
		{"", api.ToolMissing, ""},
		{"talking-claude", api.ToolUnknown, ""},
		{"claude", api.ToolReady, "2.1.400"},
	} {
		w.install(t, "git", step.program)
		got := claudeIn(w.runner.toolsForServer(t.Context()))
		if got.State != step.state || got.Version != step.version {
			t.Errorf("after installing %q: %+v", step.program, got)
		}
	}
}

// Nobody asks for a check here, and nothing connects again.
func TestARunShowsTheVersionOfToday(t *testing.T) {
	t.Parallel()
	needSystem(t)
	w := connected(t)
	w.runner.begins = make(chan struct{}, 1)
	w.install(t, "git", "claude")
	after := w.runner.find
	w.install(t, "git", "old-claude")
	before := w.runner.find
	var updated atomic.Bool
	w.runner.find = func(name string) (string, error) {
		if updated.Load() {
			return after(name)
		}
		return before(name)
	}
	w.server.set(func(s *fakeServer) {
		s.live = welcome(func(conn *websocket.Conn) {
			for {
				if _, _, err := conn.Read(t.Context()); err != nil {
					return
				}
				conn.Write(t.Context(), websocket.MessageText, []byte(`{"kind":"beat"}`))
			}
		})
	})
	last := func(count int) api.ToolOnComputer {
		t.Helper()
		for start := time.Now(); len(w.server.answers()) < count; time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > patient {
				t.Fatalf("waiting for report %d, got %v", count, w.server.answers())
			}
		}
		all := w.server.answers()
		return claudeIn(all[len(all)-1])
	}
	w.run(t)
	if got := last(1); got.State != api.ToolTooOld {
		t.Errorf("before: %+v", got)
	}
	updated.Store(true) // by itself, overnight
	w.runner.runBegins()
	if got := last(2); got.State != api.ToolReady || got.Version != "2.1.400" {
		t.Errorf("after: %+v", got)
	}
	w.goOffline()
}
