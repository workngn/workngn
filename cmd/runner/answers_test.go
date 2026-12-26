//go:build darwin || linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/runner"
)

func terminalHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("PATH", home)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "workbench-runner") // the folder keeps the older name
}

var needsWorkspace = []string{"run", "allow APP .", "forbid APP", "folders", "rules APP", "rules APP --change", "tools", "tools add Notes notes", "tools show Notes", "tools set Notes read allowed", "tools remove Notes"}

func TestTerminalAnswers(t *testing.T) {
	terminalHome(t)
	check := func(command string, want int, words ...string) {
		t.Helper()
		var out, problems bytes.Buffer
		code := run(t.Context(), strings.Fields(command), strings.NewReader("ye"), &out, &problems)
		answer, other := out.String(), problems.String()
		if want != 0 {
			answer, other = other, answer
		}
		if code != want || other != "" && command != "rules --change" {
			t.Errorf("%s: code %d, other output %q", command, code, other)
		}
		for _, word := range words {
			if !strings.Contains(answer, word) {
				t.Errorf("%s: missing %q in %q", command, word, answer)
			}
		}
	}
	for _, command := range needsWorkspace {
		check(command, 1, "isn't connected", runner.ProgramName()+" connect <address>")
	}
	for _, command := range []string{"status", "disconnect"} {
		check(command, 0, "isn't connected", runner.ProgramName()+" connect <address>")
	}
	check("check", 0, "Git isn't installed", "Install it")
	check("copies", 0, "no copies")
	check("rules", 0, "rules --change")
	check("rules --change", 1, "Input ended", "Run the command again")
	check("coding-tools", 0, "wasn't found", "Install")
	check("coding-tools connect", 1, "no other coding tool", runner.ProgramName()+" coding-tools")
	check("coding-tools connect claude", 1, "connected already", runner.ProgramName()+" coding-tools")
	check("coding-tools disconnect codex", 1, "isn't connected", runner.ProgramName()+" coding-tools")
	check("coding-tools connect unknown", 1, "don't know", runner.ProgramName()+" coding-tools")
	check("tools set Notes read sometimes", 2, "allowed, approval or blocked")
	check("help extra", 2, "usage:")
}

func TestSettingsUnavailable(t *testing.T) {
	folder := terminalHome(t)
	if err := os.MkdirAll(filepath.Dir(folder), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(folder, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, command := range append(needsWorkspace, "status", "disconnect", "connect https://example.com", "rules", "rules --change", "copies", "coding-tools", "coding-tools connect", "coding-tools disconnect claude") {
		var out, problems bytes.Buffer
		code := run(t.Context(), strings.Fields(command), strings.NewReader(""), &out, &problems)
		if code != 1 || out.Len() != 0 || !strings.Contains(problems.String(), "settings folder") || !strings.Contains(problems.String(), "Check") || strings.Contains(problems.String(), ".json") {
			t.Errorf("%s: %d %q %q", command, code, out.String(), problems.String())
		}
	}
}
