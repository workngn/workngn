//go:build darwin || linux

package localtools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/connectedtest"
	"workbench/internal/mcp"
	"workbench/internal/runner/process"
	"workbench/internal/runner/testenv"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "helper" {
		os.Exit(process.Helper())
	}
	if len(os.Args) > 1 && os.Args[1] == connectedtest.ProgramCommand {
		connectedtest.Program(os.Args[2:])
		os.Exit(0)
	}
	os.Exit(testenv.Run(m))
}

func self(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func write(t *testing.T, path, text string, mode os.FileMode) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func start(t *testing.T, how string) (running *Running, log string) {
	t.Helper()
	log = filepath.Join(t.TempDir(), "log")
	program, err := Look("Notes", self(t), []string{connectedtest.ProgramCommand, how, log})
	if err != nil {
		t.Fatal(err)
	}
	running, err = Start(Place{Helper: []string{self(t), "helper"}, Run: "test-" + strconv.Itoa(int(time.Now().UnixNano())), Record: filepath.Join(t.TempDir(), "r.json"), Longest: time.Minute}, program)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(running.Close)
	return running, log
}

func TestTalkingToAProgram(t *testing.T) {
	before := probeLimit
	probeLimit = 2 * time.Second
	defer func() { probeLimit = before }()
	t.Setenv("PRETEND_SECRET", "recognizable")
	for _, how := range []string{"newest", "older", "silent"} {
		t.Run(how, func(t *testing.T) {
			running, log := start(t, how)
			actions, leftOut, err := running.Actions(t.Context())
			if err != nil || leftOut != 0 || len(actions) != 3 || actions[2].Name != "write_note" {
				t.Fatal(actions, leftOut, err)
			}
			state, text := running.Call(t.Context(), "write_note", `{"id":"a\nb"}`)
			if state != api.ToolCallDone || !strings.HasPrefix(text, "did write_note") || strings.Contains(text, "recognizable") {
				t.Error(state, text)
			}
			if got, _ := os.ReadFile(log); string(got) != `write_note {"id":"a\nb"}`+"\n" {
				t.Errorf("%q", got)
			}
		})
	}
	running, _ := start(t, "key")
	if _, _, err := running.Actions(t.Context()); !errors.Is(err, ErrNeedsKey) {
		t.Error(err)
	}
}

// Whatever a program started ends with it, and a call that was at work counts as unknown.
func TestTheEndOfAProgram(t *testing.T) {
	running, log := start(t, "child")
	if _, _, err := running.Actions(t.Context()); err != nil {
		t.Fatal(err)
	}
	states := make(chan api.ToolCallState, 1)
	go func() {
		state, _ := running.Call(context.Background(), "hang", `{}`)
		states <- state
	}()
	var text []byte
	for start := time.Now(); !strings.Contains(string(text), "hang"); time.Sleep(5 * time.Millisecond) {
		if text, _ = os.ReadFile(log); time.Since(start) > 20*time.Second {
			t.Fatalf("%s", text)
		}
	}
	running.Close()
	if state := <-states; state != api.ToolCallUnknown {
		t.Error(state)
	}
	child, err := strconv.Atoi(strings.Fields(string(text))[1])
	if err != nil || child < 2 {
		t.Fatalf("%s", text)
	}
	if err := syscall.Kill(child, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the other program still works: %v", err)
	}
	if state, _ := running.Call(t.Context(), "read_note", `{}`); state != api.ToolCallFailed {
		t.Error(state)
	}
}

func TestWhatIsRefused(t *testing.T) {
	folder := t.TempDir()
	node := write(t, filepath.Join(folder, "node"), "#!/bin/sh\n", 0o700)
	npx := write(t, filepath.Join(folder, "npx-cli.js"), "#!/bin/sh\n", 0o700)
	hidden := filepath.Join(folder, "my-tool")
	if err := os.Symlink(npx, hidden); err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		program string
		args    []string
		want    string
	}{
		{hidden, nil, "fetches or starts other programs"},
		{"/bin/sh", []string{"-c", "x"}, "fetches or starts other programs"},
		{"/usr/bin/env", []string{"node"}, "fetches or starts other programs"},
		{node, []string{"https://example.com/x.js"}, "from the internet"},
		{node, []string{folder}, "the script itself"},
		{node, []string{"--api-key", "x"}, "can't keep a key"},
		{node, []string{"NOTES_TOKEN=x"}, "can't keep a key"},
		{node, []string{"--password=x"}, "can't keep a key"},
		{node, []string{"x\u200by"}, "can't be shown"},
		{filepath.Join(folder, "nothing"), nil, "doesn't exist"},
		{folder, nil, "doesn't exist"},
	} {
		if _, err := Look("Notes", one.program, one.args); err == nil || !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s %q: %v", one.program, one.args, err)
		}
	}
	for _, name := range []string{" ", strings.Repeat("x", 41), "a\u202eb"} {
		if _, err := Look(name, node, nil); err == nil {
			t.Errorf("%q", name)
		}
	}
}

func TestAChangeTakesTheYesAway(t *testing.T) {
	folder := t.TempDir()
	t.Chdir(folder)
	node := write(t, filepath.Join(folder, "node"), "#!/bin/sh\n", 0o700)
	write(t, "notes.js", "1", 0o600)
	write(t, "word", "1", 0o600)
	data := write(t, filepath.Join(folder, "notes.db"), "1", 0o600)
	yes, err := Look("Notes", node, []string{"notes.js", "word", ".", "notes.db"})
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(folder)
	if len(yes.Files) != 2 || yes.Files[1].Path != filepath.Join(real, "notes.js") || !filepath.IsAbs(yes.Args[0]) || yes.Args[1] != "word" || !filepath.IsAbs(yes.Args[2]) {
		t.Fatalf("%+v", yes)
	}
	t.Chdir("/")
	if others := yes.Unchecked(); len(others) != 1 || filepath.Base(others[0]) != "notes.db" {
		t.Error(others)
	}
	write(t, data, "2", 0o600) // the program keeps its notes there
	if changes := yes.Changed(); len(changes) > 0 {
		t.Error(changes)
	}
	write(t, filepath.Join(folder, "notes.js"), "2", 0o600)
	if changes := yes.Changed(); len(changes) != 1 || !strings.HasPrefix(changes[0], "changed: ") {
		t.Error(changes)
	}
	var changed *ChangedError
	if _, err := Start(Place{}, yes); !errors.As(err, &changed) {
		t.Error(err)
	}
	os.Remove(filepath.Join(folder, "notes.js"))
	if changes := yes.Changed(); len(changes) == 0 {
		t.Error("the script is gone")
	}
}

func TestLevels(t *testing.T) {
	p := Program{Levels: map[string]Choice{"a": {mcp.Allowed, "1"}, "b": {mcp.Blocked, "1"}}}
	for _, one := range []struct {
		name, print string
		want        mcp.Level
	}{{"a", "1", mcp.Allowed}, {"a", "2", mcp.NeedsApproval}, {"b", "2", mcp.Blocked}, {"c", "1", mcp.NeedsApproval}} {
		if got := p.Level(mcp.Action{Name: one.name, Print: one.print}); got != one.want {
			t.Errorf("%+v: %s", one, got)
		}
	}
}
