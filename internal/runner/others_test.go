//go:build darwin || linux

package runner

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/api"
)

// People read which AI programs are there. Looking starts none and opens no file, and the server hears nothing.
func TestOtherPrograms(t *testing.T) {
	t.Parallel()
	w := connected(t)
	w.install(t, "git", "")
	place := t.TempDir()
	w.runner.home = t.TempDir()
	w.runner.apps = []string{filepath.Join(place, "none"), place}
	if others := w.runner.otherPrograms(w.runner.lookForTools(t.Context())); len(others) != 0 {
		t.Errorf("nothing is there: %+v", others)
	}

	started := filepath.Join(place, "started")
	write := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho \"$0\" >> '"+started+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// Whoever opens one of these waits for ever.
	pipe := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, private := range []string{".kimi-code/config.toml", ".codex/auth.json", ".codex/config.toml", ".config/opencode/opencode.json", ".local/share/opencode/auth.json"} {
		pipe(filepath.Join(w.runner.home, private))
	}
	pipe(filepath.Join(place, "ChatGPT.app/Contents/Info.plist"))
	pipe(filepath.Join(place, "Claude.app/Contents/Info.plist"))
	git, paths := w.runner.find, map[string]string{"codex": write(filepath.Join(place, "codex")), "opencode": write(filepath.Join(place, "opencode"))}
	pipe(filepath.Join(w.runner.home, ".kimi-code/bin/kimi")) // where its installer puts it, on no $PATH
	w.runner.find = func(name string) (string, error) {
		if paths[name] != "" {
			return paths[name], nil
		}
		return git(name)
	}

	done := make(chan error, 1)
	go func() { done <- w.runner.Check(t.Context()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("it opened a file of another program")
	}
	if who, err := os.ReadFile(started); err == nil {
		t.Errorf("it started %s", who)
	}
	for _, needed := range []string{"Found Codex, but agents in Workngn can't use it yet.", "Found OpenCode, but", "Found Kimi, but",
		"Found the app ChatGPT. It's for chats, so agents can't use it.\n", "For agents, install Claude Code."} {
		if !strings.Contains(w.text(), needed) {
			t.Errorf("%q isn't in %s", needed, w.text())
		}
	}
	for _, one := range w.runner.lookForTools(t.Context()).Tools {
		if one.Tool != api.ToolClaude && one.Tool != api.ToolCodex && one.Tool != api.ToolOpenCode {
			t.Errorf("the server would hear of %s", one.Tool)
		}
	}
}

func TestCheckOpenCodeAdvice(t *testing.T) {
	for _, tc := range []struct {
		name, service, want string
		on                  bool
	}{
		{"no service", "", "Found OpenCode. Choose an AI service for it: workbench-runner opencode <address> <model>", true},
		{"no company key", `{"address":"https://api.openai.com/v1","model":"gpt-6.1-sol"}`, "Found OpenCode. Enter the API key for OpenAI: workbench-runner opencode key openai", true},
		{"off", "", "Found OpenCode, but agents in Workngn can't use it yet.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			r := Runner{store: store{t.TempDir()}, home: t.TempDir(), out: &out, openCodeOn: tc.on}
			r.find = func(name string) (string, error) {
				if name == "opencode" {
					return name, nil
				}
				return nothing(name)
			}
			if tc.service != "" {
				write(t, r.openCodeAIPath(), tc.service)
			}
			if err := r.Check(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), tc.want+"\n") {
				t.Errorf("wanted %q in %q", tc.want, out.String())
			}
		})
	}
}
