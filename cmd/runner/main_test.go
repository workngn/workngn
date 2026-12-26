package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"workbench/internal/runner"
	"workbench/internal/runner/testenv"
)

// The runner starts its own program as a helper. In a test that is the test program, which must not
// start all tests again.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == runner.HelperCommand {
		main() // as in the real program, also what it does before
	}
	if os.Getenv("AS_RUNNER") != "" { // so that a test can send it a signal
		main()
	}
	os.Exit(testenv.Run(m))
}

func TestVersionCommand(t *testing.T) {
	var out bytes.Buffer
	code := run(t.Context(), []string{"version"}, nil, &out, io.Discard)
	if code != 0 || out.String() != "workngn-runner dev\n" {
		t.Fatalf("code=%d out=%q", code, out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var errOut bytes.Buffer
	code := run(t.Context(), []string{"nope"}, nil, io.Discard, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "unknown command\nusage") {
		t.Fatalf("code=%d err=%q", code, errOut.String())
	}
}

func TestHelp(t *testing.T) {
	for _, word := range []string{"help", "--help", "-h"} {
		var out, errOut bytes.Buffer
		if code := run(t.Context(), []string{word}, nil, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "usage: workngn-runner") || errOut.Len() > 0 {
			t.Errorf("%s: code=%d out=%q err=%q", word, code, out.String(), errOut.String())
		}
	}
}

func TestNoCommand(t *testing.T) {
	var errOut bytes.Buffer
	code := run(t.Context(), nil, nil, io.Discard, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "usage: workngn-runner") {
		t.Fatalf("code=%d err=%q", code, errOut.String())
	}
}

func TestAddressHelp(t *testing.T) {
	var out bytes.Buffer
	run(t.Context(), nil, nil, io.Discard, &out)
	for _, part := range []string{"localhost", "127.0.0.1", "[::1]", "--insecure"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("missing %q in help", part)
		}
	}
}

func TestWrongUse(t *testing.T) {
	for _, args := range [][]string{{"connect"}, {"connect", "a", "b"}, {"connect", "--hunter2"}, {"status", "x"}, {"version", "x"}, {"run", "x"}, {"disconnect", "x"}, {"allow", "APP"}, {"forbid"}, {"folders", "x"}, {"copies", "x"}, {"copies", "--remove"}, {"coding-tools", "x"}, {"coding-tools", "disconnect"}, {"coding-tools", "disconnect", "--app"}, {"coding-tools", "connect", "codex", "hunter2"}, {"tools", "x"}, {"tools", "add", "Notes"}, {"tools", "set", "Notes", "read"}, {"tools", "--app"}, {"copies", "--app", "--remove", "x"}, {"check", "x"}, {"disconnect", "--app"}, {"rules", "--change", "x"}, {"rules", "--change", "--app"}, {"rules", "APP", "x"}, {"rules", "APP", "--change", "--app"}, {"rules", "APP", "--change", "x"}, {"key", "hunter2"}, {"key", "--app", "hunter2"}, {"key", "--delete", "hunter2"}, {"allow", "--app", "APP"}, {"forbid", "--app"}, {"folders", "--app", "x"}, {"version", "--app"}, {"connect", "--app"}, {"status", "--app", "x"}, {"connect", "--app", "--insecure", "http://hunter2"}, {"https://ana:hunter2@chat.example.com"}} {
		var errOut bytes.Buffer
		if code := run(t.Context(), args, nil, io.Discard, &errOut); code != 2 || strings.Contains(errOut.String(), "hunter2") {
			t.Errorf("%v: code=%d err=%q", args, code, errOut.String())
		}
	}
}

func TestABadAddress(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // never the real settings folder
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, args := range [][]string{{"connect", "https://ana:hunter2@chat.example.com"}, {"connect", "--insecure", "https://chat.example.com/?hunter2"}} {
		var errOut bytes.Buffer
		if code := run(t.Context(), args, nil, io.Discard, &errOut); code != 1 || strings.Contains(errOut.String(), "hunter2") || !strings.HasPrefix(errOut.String(), "This address") || !strings.Contains(errOut.String(), "server name") {
			t.Errorf("code=%d err=%q", code, errOut.String())
		}
	}
}

// No released runner can start OpenCode or Kimi, so none may talk of them.
func TestNothingAboutWhatIsOff(t *testing.T) {
	var out, errOut bytes.Buffer
	if run(t.Context(), []string{"help"}, nil, &out, io.Discard); strings.Contains(strings.ToLower(out.String()), "opencode") || strings.Contains(strings.ToLower(out.String()), "kimi") {
		t.Error("the help names it")
	}
	for _, words := range [][]string{{"opencode"}, {"opencode", "--app"}, {"opencode", "--app", "--delete"}, {"opencode", "key", "openai", "--app"}, {"opencode", "key", "--app", "--delete"}, {"kimi"}, {"kimi", "key"}, {"kimi", "key", "--app"}, {"kimi", "key", "--delete"}} {
		errOut.Reset()
		if code := run(t.Context(), words, nil, io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), "unknown command") {
			t.Errorf("%v: code=%d err=%q", words, code, errOut.String())
		}
	}
}

// Whatever stands after "opencode key" could be a key, so only three words go on.
func TestNoCompanyKeyInACommand(t *testing.T) {
	for _, args := range [][]string{{"key"}, {"key", "hunter2"}, {"key", "openai", "hunter2"}, {"key", "anthropic"}, {"key", "--delete", "openai"}} {
		if goodOpenCodeKey(args) {
			t.Errorf("%v goes on", args)
		}
	}
	for _, word := range []string{"openai", "google", "--delete"} {
		if !goodOpenCodeKey([]string{"key", word}) {
			t.Errorf("%s is refused", word)
		}
	}
}

// The app may ask for a key, but chooses the AI service only in its form.
func TestWhatTheAppMayAskOfOpenCode(t *testing.T) {
	for _, args := range [][]string{{}, {"--delete"}, {"key", "openai"}, {"key", "--delete"}} {
		if !goodOpenCode(args, true) {
			t.Errorf("%v is refused", args)
		}
	}
	if address := []string{"http://127.0.0.1:1/v1", "coder"}; goodOpenCode(address, true) || !goodOpenCode(address, false) {
		t.Error("an address belongs in a terminal, or in the form")
	}
}

func TestHelpOmitsUnavailableKey(t *testing.T) {
	for line := range strings.Lines(help()) {
		if strings.HasPrefix(strings.TrimSpace(line), "key ") {
			t.Errorf("help offers an unavailable command: %s", line)
		}
	}
}
