//go:build darwin || linux

package runner

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
	"workbench/internal/runner/claude"
	"workbench/internal/runner/codex/codextest"
	"workbench/internal/runner/kimi/kimitest"
	"workbench/internal/runner/opencode/opencodetest"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/testenv"
)

// The test program also plays the helper, Git and Claude Code. The name says which, and how it behaves.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == HelperCommand {
		os.Exit(Helper())
	}
	if codextest.Is(os.Args) {
		codextest.Main(pretendCodex)
		os.Exit(0)
	}
	if kimitest.Is(os.Args) {
		os.Exit(kimitest.Main(pretendKimi))
	}
	if opencodetest.Is(os.Args) {
		os.Exit(opencodetest.Main(pretendOpenCode))
	}
	switch filepath.Base(os.Args[0]) {
	case "srt":
		fmt.Println(srt.Version)
	case "node": // becomes the program that our script would start in the area, see srt.Beside
		if strings.Contains(strings.Join(append(os.Environ(), os.Args...), "\n"), madeUpKey) {
			fmt.Fprintln(os.Stderr, "a key is in the start settings")
			os.Exit(97)
		}
		fmt.Fprintln(os.Stderr, syscall.Exec(os.Args[6], os.Args[6:], os.Environ()))
		os.Exit(1)
	case "git":
		fmt.Println("git version 2.50.1")
	case "old-git":
		fmt.Println("git version 2.30.0")
	case "claude":
		fmt.Println("2.1.400 (Claude Code)")
	case "old-claude":
		fmt.Println("2.1.99 (Claude Code)")
	case "talking-git", "talking-claude":
		fmt.Println("signed in as ana@example.com in /Users/ana")
		fmt.Fprintln(os.Stderr, "sk-ant-secret")
		os.Exit(1)
	default:
		chooseHalf()
		os.Exit(testenv.Run(m))
	}
	os.Exit(0)
}

// Many of these tests share a home folder and the numbers of their runs, so they can't run side by side in one program. GitHub
// runs two programs instead, on two computers. One takes the tests with these names and the other all that remain, so a
// new test is always in exactly one of them. Without the variable, one program runs them all.
func chooseHalf() {
	const first = "^Test(An|T[a-h])"
	flag.Parse()
	how, half := "", os.Getenv("WORKBENCH_RUNNER_TESTS")
	switch half {
	case "":
		return
	case "first half":
		how = "test.run"
	case "second half":
		how = "test.skip"
	default:
		fmt.Fprintf(os.Stderr, "WORKBENCH_RUNNER_TESTS is %q\n", half)
		os.Exit(1)
	}
	if err := flag.Set(how, first); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Only Git comes from PATH. An unrelated installed agent must never answer a check.
func projectPrograms(folder string) func(string) (string, error) {
	return func(name string) (string, error) {
		if name == "git" {
			return exec.LookPath(name)
		}
		path, err := exec.LookPath(filepath.Join(folder, name))
		if err != nil {
			return "", exec.ErrNotFound
		}
		return path, nil
	}
}

// install gives this runner pretend programs, by the names above. An empty name means that it's missing.
func (w *session) install(t *testing.T, git, claude string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	paths := map[string]string{}
	for name, plays := range map[string]string{"git": git, "claude": claude, "node": "node"} {
		if plays == "" {
			continue
		}
		paths[name] = filepath.Join(folder, plays)
		if err := os.Symlink(self, paths[name]); err != nil {
			t.Fatal(err)
		}
	}
	paths["srt"] = filepath.Join(folder, "srt") // Claude Code needs it and Node beside a Workngn
	// Not a symbolic link, because its library is looked for where the program really lies.
	if err := errors.Join(os.Link(self, paths["srt"]), os.WriteFile(filepath.Join(folder, "index.js"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	w.runner.Helper = []string{self, HelperCommand}
	w.runner.find = func(name string) (string, error) {
		if paths[name] == "" {
			return "", exec.ErrNotFound
		}
		return paths[name], nil
	}
}

func (s *fakeServer) answers() (all []api.RunnerTools) {
	s.set(func(s *fakeServer) { all = append(all, s.tools...) })
	return all
}

// needSystem skips a test where agents can't work, for example on Linux without the two packages.
func needSystem(t *testing.T) {
	t.Helper()
	if err := claude.System(); err != nil {
		t.Skip(err) // also at GitHub, whose computers for these tests have no bubblewrap
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	needSystem(t)
	for name, test := range map[string]struct {
		git, claude string
		wantGit     api.GitState
		want        api.ToolOnComputer
		text        string
	}{
		"ready":   {"git", "claude", api.GitReady, api.ToolOnComputer{Tool: api.ToolClaude, State: api.ToolReady, Version: "2.1.400", Key: api.KeyUnsupported}, "Git and Claude Code 2.1.400 are installed."},
		"missing": {"", "", api.GitMissing, api.ToolOnComputer{Tool: api.ToolClaude, State: api.ToolMissing, Key: api.KeyUnsupported}, "https://git-scm.com"},
		"too old": {"git", "old-claude", api.GitReady, api.ToolOnComputer{Tool: api.ToolClaude, State: api.ToolTooOld, Version: "2.1.99", Key: api.KeyUnsupported}, "2.1.99 is too old. Update it to " + claude.OldestVersion},
		"old Git": {"old-git", "claude", api.GitTooOld, api.ToolOnComputer{Tool: api.ToolClaude, State: api.ToolReady, Version: "2.1.400", Key: api.KeyUnsupported}, "Git 2.30.0 is too old. Update it to 2.34 or newer"},
		"unknown": {"talking-git", "talking-claude", api.GitUnknown, api.ToolOnComputer{Tool: api.ToolClaude, State: api.ToolUnknown, Key: api.KeyUnsupported}, "don't know whether it works"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := connected(t)
			w.install(t, test.git, test.claude)
			if found := w.runner.lookForTools(t.Context()); found.Git != test.wantGit || (found.GitVersion == "2.30.0") != (test.git == "old-git") || len(found.Tools) != 3 || found.Tools[0] != test.want {
				t.Errorf("%+v", found)
			}
			if err := w.runner.Check(t.Context()); err != nil || !strings.Contains(w.text(), test.text) {
				t.Errorf("%v: %s", err, w.text())
			}
			for _, private := range []string{"ana@", "/Users/ana", "sk-ant"} {
				if strings.Contains(w.text(), private) {
					t.Errorf("it shows %q: %s", private, w.text())
				}
			}
			if strings.Contains(w.text(), "are installed") != (name == "ready") {
				t.Errorf("%s", w.text())
			}
		})
	}
}

// An older server refuses the new word. It hears that we don't know, and never that Git is ready.
func TestAnOlderServerAndAnOldGit(t *testing.T) {
	t.Parallel()
	w := connected(t)
	w.install(t, "old-git", "claude")
	w.server.set(func(s *fakeServer) { s.oldGitWords = true })
	computer, err := w.runner.store.load()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.runner.serverAt(computer.Server, computer.Key).saveTools(t.Context(), w.runner.lookForTools(t.Context())); err != nil {
		t.Fatal(err)
	}
	all := w.server.answers()
	if len(all) != 2 || all[0].Git != api.GitTooOld || all[0].GitVersion != "2.30.0" || all[1].Git != api.GitUnknown || all[1].GitVersion != "" {
		t.Errorf("%+v", all)
	}

	// One that also doesn't know what is connected gets both as it understands them.
	w.server.set(func(s *fakeServer) { s.olderTools = true })
	if err := w.runner.serverAt(computer.Server, computer.Key).saveTools(t.Context(), w.runner.toolsForServer(t.Context())); err != nil {
		t.Fatal(err)
	}
	all = w.server.answers()
	last := all[len(all)-1]
	if last.Git != api.GitUnknown || last.GitVersion != "" || len(last.Tools) == 0 || last.Tools[0].Connected != nil {
		t.Errorf("%+v", last)
	}
}

// Codex and OpenCode are only looked for. Nothing starts them, so they also have no version.
func TestOtherToolsAreOnlyFound(t *testing.T) {
	t.Parallel()
	w := connected(t)
	w.install(t, "git", "claude")
	started := filepath.Join(t.TempDir(), "started")
	codex := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(codex, []byte("#!/bin/sh\n: > \""+started+"\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	others := w.runner.find
	w.runner.find = func(name string) (string, error) {
		if name == "codex" {
			return codex, nil
		}
		return others(name)
	}
	found := w.runner.lookForTools(t.Context()).Tools
	want := []api.ToolOnComputer{{Tool: api.ToolCodex, State: api.ToolFound, Key: api.KeyUnsupported}, {Tool: api.ToolOpenCode, State: api.ToolMissing, Key: api.KeyUnsupported}}
	if !slices.Equal(found[1:], want) {
		t.Errorf("%+v", found)
	}
	if _, err := os.Stat(started); err == nil {
		t.Error("it started Codex")
	}
}

// The app gets the same answer in one message, also before the computer is connected.
func TestTheAppChecks(t *testing.T) {
	t.Parallel()
	needSystem(t)
	w := forApp(t)
	if err := w.runner.store.remove(); err != nil {
		t.Fatal(err)
	}
	w.install(t, "", "claude")
	w.startApp(t, "check")
	if err := <-w.done; err != nil {
		t.Fatal(err)
	}
	all := w.lines()
	if len(all) != 2 || all[0]["kind"] != "tools" || all[0]["git"] != "missing" || all[0]["claude"] != "ready" || all[0]["version"] != "2.1.400" ||
		!strings.Contains(fmt.Sprint(all[0]["text"]), "Git isn't installed") || all[1]["reason"] != "done" {
		t.Errorf("%v", all)
	}
	if len(w.server.answers()) != 0 {
		t.Error("the server heard of it")
	}
}

// The server gets the answer when the computer goes online, and again when the owner asks. If it can't
// take one, only the sending is repeated.
func TestTheServerHearsWhatWasFound(t *testing.T) {
	t.Parallel()
	needSystem(t)
	w := connected(t)
	w.install(t, "git", "")
	ask := make(chan struct{})
	w.runner.Timing.Silence = 800 * time.Millisecond // with a beat every 50, also on a busy computer
	w.server.set(func(s *fakeServer) {
		s.refuseTools = true
		s.live = welcome(func(conn *websocket.Conn) {
			go func() {
				select {
				case <-ask:
				case <-t.Context().Done():
					return
				}
				conn.Write(t.Context(), websocket.MessageText, []byte(`{"kind":"check"}`))
			}()
			go func() {
				beats := time.NewTicker(50 * time.Millisecond)
				defer beats.Stop()
				for range beats.C {
					if conn.Write(t.Context(), websocket.MessageText, []byte(`{"kind":"beat"}`)) != nil {
						return
					}
				}
			}()
			for {
				if _, _, err := conn.Read(t.Context()); err != nil {
					return
				}
				s.set(func(s *fakeServer) { s.counts["beat"]++ })
			}
		})
	})
	wait := func(count int) api.RunnerTools {
		t.Helper()
		for start := time.Now(); len(w.server.answers()) < count; time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > patient {
				t.Fatalf("waiting for tool report %d, got %v", count, w.server.answers())
			}
		}
		all := w.server.answers()
		return all[len(all)-1]
	}
	w.run(t)
	if found := wait(2); found.Git != api.GitReady || claudeIn(found).State != api.ToolMissing {
		t.Errorf("%+v", found)
	}
	var before int
	w.server.set(func(s *fakeServer) {
		s.refuseTools = false
		before = len(s.tools) + 1
	})
	wait(before)
	// Observe a full retry interval of live traffic after each success.
	watch := func() {
		w.server.waitCount(t, "beat", w.server.count("beat")+int(w.runner.Timing.Silence/w.runner.Timing.Beat)+2)
	}
	watch()
	if got := len(w.server.answers()); got != before {
		t.Fatalf("after success got %d extra retries", got-before)
	}
	close(ask)
	wait(before + 1)
	watch()
	if after := len(w.server.answers()); after != before+1 {
		t.Errorf("one question, %d answers", after-before)
	}
	w.goOffline()
}
