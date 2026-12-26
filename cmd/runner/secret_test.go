package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/answers"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/httpapi"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runner/testenv"
	"workbench/internal/runs"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

// The real runner talks to the real server: first a no, then a yes, then a server that breaks.
// Afterwards the key must be in no log, no output and no list of running programs. The code may
// only be in the runner's own window. It isn't parallel, because there is only one log.
func TestTheKeyAndTheCodeStaySecret(t *testing.T) {
	testenv.Need(t, "go", "ps")
	var log safeBuffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	changes, people := events.New(pool), accounts.New(pool, true)
	places, machines := workspaces.New(pool, changes), computers.New(pool, changes, people)
	queue := runs.New(pool, changes, tickets.Rights{})
	server := httptest.NewServer(httpapi.New(pool, people, places, channels.New(pool, changes), messages.New(pool, changes), nil, nil, projects.New(pool, changes), tickets.New(pool, changes, queue), queue, answers.New(pool, changes), machines, agents.New(pool, changes, machines), nil, nil, nil, changes, "test", "", nil))
	t.Cleanup(server.Close)
	ana, session, err := people.SignUp(t.Context(), "Ana", "ana@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	acme, err := places.Create(t.Context(), ana.ID, "Acme")
	if err != nil {
		t.Fatal(err)
	}

	program := filepath.Join(t.TempDir(), "workngn-runner")
	if text, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s", text)
	}
	home := t.TempDir()
	var codes []string
	var programs, windows strings.Builder
	tools := t.TempDir()
	for _, name := range []string{"git", "claude", "opencode", "kimi", "codex"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// connect runs the program until its question, answers, and returns its exit code.
	connect := func(answer string, beforeAnswer func()) int {
		var window safeBuffer
		runner := exec.Command(program, "connect", server.URL)
		runner.Env = []string{"HOME=" + home, "PATH=" + tools}
		runner.Stdout, runner.Stderr = &window, &window
		keyboard, err := runner.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := runner.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if runner.ProcessState == nil {
				runner.Process.Kill()
				runner.Wait()
			}
		}()
		waitFor := func(pattern string) string {
			for start := time.Now(); time.Since(start) < 20*time.Second; time.Sleep(10 * time.Millisecond) {
				if found := regexp.MustCompile(pattern).FindString(window.String()); found != "" {
					return found
				}
			}
			t.Fatalf("%s never appeared: %s", pattern, window.String())
			return ""
		}
		code := waitFor(`[A-Z]{4}-[A-Z]{4}`)
		codes = append(codes, code)
		if _, err := machines.Claim(t.Context(), session, acme.ID, ana.ID, code); err != nil {
			t.Fatal(err)
		}
		waitFor(`Type yes to continue, or press Enter to cancel: `)
		list, err := exec.Command("ps", "eww", "-p", strconv.Itoa(runner.Process.Pid), "-o", "command").Output() // only this runner, including its environment
		if err != nil || !bytes.Contains(list, []byte(program)) {
			t.Fatalf("the runner isn't in the list of programs: %v", err)
		}
		programs.Write(list)
		beforeAnswer()
		io.WriteString(keyboard, answer+"\n")
		if answer == "yes" {
			waitFor(`Online\. Keep`)
			runner.Process.Signal(os.Interrupt)
		}
		runner.Wait()
		windows.WriteString(window.String())
		return runner.ProcessState.ExitCode()
	}

	if code := connect("no", func() {}); code != 1 {
		t.Errorf("after a no: exit code %d", code)
	}
	if code := connect("yes", func() {}); code != 0 {
		t.Fatalf("after a yes: exit code %d: %s", code, windows.String())
	}
	files, _ := filepath.Glob(filepath.Join(home, "*", "*", "workbench-runner", "computer.json"))
	if more, _ := filepath.Glob(filepath.Join(home, ".config", "workbench-runner", "computer.json")); len(files) == 0 {
		files = more
	}
	if len(files) != 1 {
		t.Fatalf("no file: %v", files)
	}
	text, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var file struct{ Key string }
	if err := json.Unmarshal(text, &file); err != nil || len(file.Key) != 26 {
		t.Fatalf("no key in the file: %v", err)
	}
	// It ends the connection for good, which deletes the file.
	end := exec.Command(program, "disconnect")
	end.Env = []string{"HOME=" + home}
	text, err = end.CombinedOutput()
	windows.Write(text)
	if err != nil || !strings.Contains(string(text), "Disconnected from") {
		t.Fatalf("%v %s", err, text)
	}
	if _, err := os.Stat(files[0]); !os.IsNotExist(err) {
		t.Fatalf("the file is still there: %v", err)
	}
	// Now the server breaks before the yes.
	if code := connect("no", pool.Close); code != 1 {
		t.Errorf("a broken server: exit code %d", code)
	}
	if !strings.Contains(log.String(), "request failed") {
		t.Error("the server never failed, so the log was hardly tested")
	}
	if strings.Contains(log.String(), "http: panic serving") {
		t.Error("the test server panicked")
	}

	for name, where := range map[string]string{"the server's log": log.String(), "a window": windows.String(), "the list of programs": programs.String()} {
		if strings.Contains(where, file.Key) {
			t.Errorf("%s shows the key", name)
		}
		for _, code := range codes {
			if name != "a window" && (strings.Contains(where, code) || strings.Contains(where, strings.ReplaceAll(code, "-", ""))) {
				t.Errorf("%s shows a code", name)
			}
		}
	}
}

// safeBuffer can be written and read at the same time.
type safeBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *safeBuffer) Write(text []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(text)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}
