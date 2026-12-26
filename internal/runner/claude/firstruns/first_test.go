//go:build darwin || linux

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/runner/claude"
	"workbench/internal/runner/srt"
)

// Each thing that is missing or in the way has a sentence of its own, before anybody is asked for a yes or a key.
func TestCheckFirst(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	folder := filepath.Join(home, "programs")
	t.Setenv("PATH", folder+":/usr/bin:/bin")
	program := func(name, says string) string {
		t.Helper()
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\ntest -z \"$ANTHROPIC_API_KEY\" && test \"$HOME\" != '"+home+"' && echo '"+says+"'\n"), 0o700); err != nil { //nolint:gosec // a program
			t.Fatal(err)
		}
		return path
	}
	t.Setenv("ANTHROPIC_API_KEY", "nobody may see it")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var ports []int
	says := func(beside bool, words string) {
		t.Helper()
		err := checkFirst(beside, filepath.Join(folder, "claude"), []string{self, "helper"}, ports)
		if words == "" && err != nil || words != "" && (err == nil || !strings.Contains(err.Error(), words)) {
			t.Errorf("beside %v: %v, not %q", beside, err, words)
		}
	}
	says(false, "wasn't found")
	says(true, "wasn't found")
	program("claude", "hello")
	says(false, "doesn't say its version")
	program("claude", "2.1.1 (Claude Code)")
	says(false, "too old")
	says(true, "too old")
	program("claude", claude.OldestVersion+" (Claude Code)")
	says(false, "")

	// The trial version runs. That stops only the ten.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ports = []int{listener.Addr().(*net.TCPAddr).Port}
	says(false, "Stop Workngn")
	says(true, "the program Node")
	program("node", "v26.0.0")
	says(true, "Sandbox Runtime "+srt.Version+", and it wasn't found")
	program("srt", "0.0.1")
	says(true, "has another one")
	program("srt", srt.Version)
	says(true, "")
	listener.Close()
	says(false, "")
}
