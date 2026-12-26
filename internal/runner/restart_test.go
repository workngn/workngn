//go:build darwin || linux

package runner

import (
	"bytes"
	"errors"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func afterRestart(t *testing.T, unfinished bool) (*Runner, *bytes.Buffer) {
	t.Helper()
	home := t.TempDir()
	config := filepath.Join(home, "my settings")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", config)
	var out bytes.Buffer
	start := func() *Runner {
		t.Helper()
		r, err := New(strings.NewReader(""), &out)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := start()
	if runtime.GOOS == "darwin" {
		config = filepath.Join(home, "Library", "Application Support")
	}
	if first.store.folder != filepath.Join(config, "workbench-runner") {
		t.Fatalf("unexpected settings folder: %s", first.store.folder)
	}
	unlock, err := first.store.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := first.store.save(saved{Server: "https://chat.example.com", Workspace: "Shop", Key: newKey(), Unfinished: unfinished}); err != nil {
		t.Fatal(err)
	}
	next := start()
	next.transport = roundTrip(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected server request after restart")
		return nil, errors.New("offline")
	})
	return next, &out
}

func TestStatusAfterRestartWithoutServer(t *testing.T) {
	r, out := afterRestart(t, false)
	if err := r.Status(); err != nil || !strings.Contains(out.String(), "Shop") || !strings.Contains(out.String(), "https://chat.example.com") {
		t.Fatalf("status after restart: %v, %s", err, out)
	}
}

func TestRestartWithUnansweredConfirmation(t *testing.T) {
	r, out := afterRestart(t, true)
	if err := r.Status(); err != nil || !strings.Contains(out.String(), "connect https://chat.example.com") {
		t.Fatalf("status: %v, %s", err, out)
	}
	var end ending
	if err := r.Run(t.Context()); !errors.As(err, &end) || end.reason != "unfinished" {
		t.Fatalf("run: %v", err)
	}
}

func TestRestartKeepsLimitsAfterForgettingComputer(t *testing.T) {
	r, _ := afterRestart(t, false)
	want := limits{Minutes: 15, Cost: 2, Day: 7}
	setLimits(t, r.store.folder, want)
	if err := r.store.remove(); err != nil {
		t.Fatal(err)
	}
	next, err := New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := next.spending().limits(); err != nil || got != want {
		t.Fatalf("limits after restart: %+v, %v", got, err)
	}
}
