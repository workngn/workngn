//go:build darwin || linux

package runner

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/coder/websocket"

	"workbench/internal/api"
	"workbench/internal/connectedtest"
	"workbench/internal/mcp"
	"workbench/internal/runner/localtools"
)

// Use the pairing and folder handlers without opening a port.
func terminalSession(t *testing.T) (*Runner, *fakeServer) {
	t.Helper()
	s := &fakeServer{counts: map[string]int{}, address: "https://example.com", person: ana}
	r := &Runner{store: store{t.TempDir()}, home: t.TempDir(), in: strings.NewReader("ye"), out: new(bytes.Buffer), find: nothing, Timing: quick, tries: 1, limit: patient, usedKeys: &usedKeys{}}
	r.transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		reply := httptest.NewRecorder()
		s.ServeHTTP(reply, req)
		return reply.Result(), nil
	})
	return r, s
}

func wantAdvice(t *testing.T, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("command succeeded")
	}
	for _, word := range words {
		if !strings.Contains(TerminalProblem(err), word) {
			t.Errorf("missing %q in %q", word, TerminalProblem(err))
		}
	}
}

func TestTerminalProjects(t *testing.T) {
	r, s := terminalSession(t)
	ctx := t.Context()
	computer := saved{Server: s.address, Key: newKey(), Workspace: "Acme"}
	if err := r.store.save(computer); err != nil {
		t.Fatal(err)
	}
	project := gitProject(t, filepath.Join(r.home, "code"))
	wantAdvice(t, r.Allow(ctx, "APP", project), "no project", "Check the prefix")
	wantAdvice(t, r.Forbid(ctx, "APP"), "No folder", ProgramName()+" folders")
	wantAdvice(t, r.Rules(ctx, "APP", true), "No folder", ProgramName()+" allow")
	wantAdvice(t, r.Allow(ctx, "APP", filepath.Join(r.home, "gone")), "doesn't exist", "Check the path")
	wantAdvice(t, r.Allow(ctx, "APP", t.TempDir()), "no .git", "top folder")
	s.project = &api.RunnerProject{Id: appID, Prefix: "APP"}
	wantAdvice(t, r.Allow(ctx, "APP", project), "Input ended", "Run the command again")
	if len(s.list) != 0 {
		t.Error("partial answer approved the folder")
	}
	folder, err := r.look(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.store.saveFolders(computer, []approval{{Folder: folder, Prefix: "APP", ProjectID: appID}}); err != nil {
		t.Fatal(err)
	}
	wantAdvice(t, r.Rules(ctx, "APP", true), "Input ended", "Run the command again")
	if err := os.Rename(project, project+"-old"); err != nil {
		t.Fatal(err)
	}
	for _, problem := range []string{"doesn't exist", "no .git", "moved or replaced"} {
		wantAdvice(t, r.Rules(ctx, "APP", false), problem, ProgramName()+" allow APP")
		out, problems := new(bytes.Buffer), new(bytes.Buffer)
		r.out, r.Diagnostics = out, problems
		if err := r.Folders(ctx); err != nil || !strings.Contains(problems.String(), problem) || !strings.Contains(problems.String(), ProgramName()+" allow APP") || strings.Contains(out.String(), "Not used") || !strings.Contains(out.String(), project) {
			t.Errorf("%v %s %s", err, out, problems)
		}
		if problem == "doesn't exist" {
			if err := os.Mkdir(project, 0700); err != nil {
				t.Fatal(err)
			}
		} else {
			gitProject(t, project)
		}
	}
}

func TestTerminalConnection(t *testing.T) {
	r, s := terminalSession(t)
	ctx := t.Context()
	wantAdvice(t, r.Connect(ctx, s.address, false), "Input ended", "Run the command again")
	if s.count("no") != 1 || s.count("yes") != 0 {
		t.Error("incomplete yes wasn't refused")
	}
	r.transport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("inner name") })
	err := r.Connect(ctx, s.address, false)
	wantAdvice(t, err, "reach the server", "Check")
	if strings.Contains(err.Error(), "/api/") || strings.Contains(err.Error(), "inner name") {
		t.Error("showed the request")
	}
	if err := r.store.save(saved{Server: s.address, Key: newKey()}); err != nil {
		t.Fatal(err)
	}
	project := gitProject(t, filepath.Join(r.home, "code"))
	wantAdvice(t, r.Allow(ctx, "APP", project), "reach the server", "Check")
	unlock, err := r.store.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	wantAdvice(t, r.Run(ctx), "another window", "Ctrl+C")
	wantAdvice(t, r.Connect(ctx, s.address, false), "another window", "Ctrl+C")
}

func TestTerminalToolQuestions(t *testing.T) {
	ctx := t.Context()
	r, s := terminalSession(t)
	w := &session{t: t, runner: r, server: s}
	r.out = w
	w.save(t, false)
	t.Setenv("HOME", r.home)
	pretendPackages(t)
	w.install(t, "", "claude")
	program, log := filepath.Join(r.home, "notes"), filepath.Join(r.home, "log")
	if err := os.Link(r.Helper[0], program); err != nil {
		t.Fatal(err)
	}
	r.in = strings.NewReader("ye")
	wantAdvice(t, r.AddTool(ctx, "Notes", program, []string{connectedtest.ProgramCommand, "newest", log}), "Input ended", "Run the command again")
	t.Run("set", func(t *testing.T) {
		w.t = t
		if _, err := w.addNotes("yes", program, "newest", log); err != nil {
			t.Fatal(err)
		}
		r.in = strings.NewReader("ye")
		wantAdvice(t, r.SetTool(ctx, "Notes", "read_note", "allowed"), "Input ended", "Run the command again")
		wantAdvice(t, r.SetTool(ctx, "Notes", "unknown", "allowed"), "no action", ProgramName()+" tools show")
	})
}

func TestTerminalCodingQuestion(t *testing.T) {
	ctx := t.Context()
	r, s := terminalSession(t)
	w := &session{t: t, runner: r, server: s}
	t.Setenv("HOME", r.home)
	pretendPackages(t)
	w.install(t, "", "claude")
	if err := r.DisconnectCodingTool(ctx, "claude"); err != nil {
		t.Fatal(err)
	}
	w.runner.in = strings.NewReader("ye")
	err := w.runner.ConnectCodingTools(ctx)
	wantAdvice(t, err, "Input ended", "Run the command again")
	if w.chosenTools() != "[]" {
		t.Error("partial answer connected a tool")
	}
}

func TestTerminalServerEndsConnection(t *testing.T) {
	for code, advice := range map[websocket.StatusCode]string{closeWrongVersion: "Update the older one", closeDisconnected: ProgramName() + " connect <address>"} {
		r, _ := terminalSession(t)
		w := &session{t: t, runner: r}
		w.save(t, false)
		p := newPipes()
		p.handler = welcome(func(c *websocket.Conn) { c.Close(code, "") })
		r.transport = p.transport()
		w.run(t)
		wantAdvice(t, w.end(), advice)
		p.close()
	}
}

func TestTerminalWarnings(t *testing.T) {
	for _, gone := range []bool{false, true} {
		r, s := terminalSession(t)
		ctx := t.Context()
		c := saved{Server: s.address, Key: newKey(), Workspace: "Acme"}
		if err := r.store.save(c); err != nil {
			t.Fatal(err)
		}
		if err := r.store.saveFolders(c, []approval{{Prefix: "APP"}}); err != nil {
			t.Fatal(err)
		}
		r.transport = roundTrip(func(*http.Request) (*http.Response, error) {
			if !gone {
				return nil, errors.New("network failure")
			}
			reply := httptest.NewRecorder()
			problem(reply, 403, api.ComputerDisconnected, "inner name")
			return reply.Result(), nil
		})
		var out, problems bytes.Buffer
		r.out, r.Diagnostics = &out, &problems
		next := "Check the address"
		if gone {
			next = ProgramName() + " disconnect"
		}
		err := r.Allow(ctx, "APP", gitProject(t, filepath.Join(r.home, "project")))
		if err == nil || !strings.Contains(TerminalProblem(err), next) {
			t.Fatalf("allow: %v", err)
		}
		if err := r.Forbid(ctx, "APP"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "No new work") || strings.Contains(out.String(), "older list") || !strings.Contains(problems.String(), next) {
			t.Errorf("forbid: %q %q", out.String(), problems.String())
		}
		for _, list := range []func(){func() {
			if err := r.Folders(ctx); err != nil {
				t.Fatal(err)
			}
		}, func() { r.tellPrograms(ctx, c) }} {
			problems.Reset()
			list()
			if !strings.Contains(problems.String(), next) || strings.Contains(problems.String(), "inner name") {
				t.Error(problems.String())
			}
		}
		out.Reset()
		problems.Reset()
		if err := r.Disconnect(ctx); err != nil {
			t.Fatal(err)
		}
		if gone {
			if !strings.Contains(out.String(), "Disconnected from") || problems.Len() != 0 {
				t.Errorf("disconnect: %q %q", out.String(), problems.String())
			}
		} else if !strings.Contains(problems.String(), "disconnect it there") || !strings.Contains(out.String(), "this computer") {
			t.Errorf("disconnect: %q %q", out.String(), problems.String())
		}
	}
}

func TestTerminalAdvice(t *testing.T) {
	r, s := terminalSession(t)
	ctx := t.Context()
	for _, err := range []error{errRefused, errCodeOver, ending{"codeExpired", "too late. Nothing was connected"}} {
		if !strings.Contains(TerminalProblem(err), ProgramName()+" connect <address>") {
			t.Error(TerminalProblem(err))
		}
	}
	for _, one := range []api.ToolOnComputer{{Tool: api.ToolClaude, State: api.ToolUnknown}, {Tool: api.ToolCodex, State: api.ToolFound}, {Tool: api.ToolClaude, State: api.ToolNeedsPackages}} {
		if got := r.toolProblem(ctx, one); !strings.Contains(got, ". ") {
			t.Error(got)
		}
	}
	if err := r.store.save(saved{Server: s.address, Key: newKey(), Workspace: "Acme"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Status(); err != nil || !strings.Contains(r.out.(*bytes.Buffer).String(), "saved") {
		t.Error("status must describe the saved connection")
	}
	wantAdvice(t, r.Connect(ctx, s.address, false), "already belongs", ProgramName()+" run")
	wantAdvice(t, r.AddTool(ctx, "Notes", filepath.Join(r.home, "missing"), nil), "doesn't exist", "Check")
	for _, err := range []error{r.ShowTool(ctx, "Notes"), r.RemoveTool(ctx, "Notes"), r.SetTool(ctx, "Notes", "read", "allowed")} {
		wantAdvice(t, err, "no program", ProgramName()+" tools")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	for _, err := range []error{r.Check(stopped), r.CodingTools(stopped), r.ConnectCodingTools(stopped)} {
		wantAdvice(t, err, "stopped", "Run the command again")
	}
}

func TestTerminalOpenCode(t *testing.T) {
	r, _ := terminalSession(t)
	r.openCodeOn = true
	ctx := t.Context()
	if err := r.ShowOpenCodeAI(ctx); err != nil || !strings.Contains(r.out.(*bytes.Buffer).String(), ProgramName()+" opencode") {
		t.Fatal(err)
	}
	wantAdvice(t, r.ChooseOpenCodeAI(ctx, "http://127.0.0.1:1", "coder"), "Input ended", "Run the command again")
	if err := r.ForgetOpenCodeAI(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.store.folder, "opencode.json"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.ShowOpenCodeAI(ctx); err == nil || !strings.Contains(TerminalProblem(err), "Choose it again") || strings.Contains(TerminalProblem(err), "JSON") {
		t.Errorf("damaged service: %v", err)
	}
}

func TestTerminalQuestionsWithoutPrograms(t *testing.T) {
	r, _ := terminalSession(t)
	ctx := t.Context()
	actions := []mcp.Action{{Name: "read"}}
	program := localtools.Program{Name: "Notes"}
	wantAdvice(t, r.setAction(ctx, saved{}, program, actions, "read", mcp.Allowed), "Input ended", "Run the command again")
	wantAdvice(t, r.setAction(ctx, saved{}, program, actions, "unknown", mcp.Allowed), "no action", ProgramName()+" tools show")
	r.codexOn = true
	ask := []api.ToolOnComputer{{Tool: api.ToolCodex, State: api.ToolReady}}
	wantAdvice(t, r.askCodingTools(ctx, ask), "Input ended", "Run the command again")
	now, err := r.connectedTools()
	if err != nil || now.has(api.ToolCodex) {
		t.Fatal("a partial answer must not connect Codex")
	}
}

func TestTerminalRetry(t *testing.T) {
	r, s := terminalSession(t)
	w := &session{runner: r, t: t, server: s}
	w.save(t, false)
	r.Diagnostics = w
	r.transport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("inner name") })
	w.run(t)
	w.waitFor("Check your network connection")
	w.ctrlC()
	if err := w.end(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.out.(*bytes.Buffer).String(), "No connection") || !strings.Contains(w.text(), "Trying again") {
		t.Error(w.text())
	}
}

func TestTerminalEarlierTry(t *testing.T) {
	r, s := terminalSession(t)
	c := saved{Server: s.address, Key: newKey(), Unfinished: true}
	if err := r.store.save(c); err != nil {
		t.Fatal(err)
	}
	wantAdvice(t, r.Connect(t.Context(), "https://other.example.com", false), "Input ended", "Run the command again")
	s.broken = true
	wantAdvice(t, r.Connect(t.Context(), s.address, false), "we don't know", ProgramName()+" connect "+s.address)
	s.broken = false
	s.ended = true
	err := r.Connect(t.Context(), s.address, false)
	shown := r.out.(*bytes.Buffer).String()
	if !errors.Is(err, errCodeOver) || !strings.Contains(shown, "Asking for a new code") || !strings.Contains(shown, "Here is a new code") {
		t.Errorf("expired code: %v", err)
	}
}

func TestTerminalSettingsAndFolders(t *testing.T) {
	r, _ := terminalSession(t)
	ctx := t.Context()
	for _, path := range []string{r.connectedPath(), r.spending().limitsPath()} {
		if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{r.Limits(ctx, false), r.CodingTools(ctx)} {
		if err == nil || strings.Contains(TerminalProblem(err), "JSON") || !strings.Contains(TerminalProblem(err), "settings") {
			t.Errorf("damaged settings: %v", err)
		}
	}
	var problems bytes.Buffer
	r.Diagnostics = &problems
	r.readable([]string{filepath.Join(r.home, "gone")}, r.home)
	if !strings.Contains(problems.String(), "can't read") || !strings.Contains(problems.String(), "Check") {
		t.Error(problems.String())
	}
	if !strings.Contains(TerminalProblem(errOtherWindow), ProgramName()+" status") {
		t.Error(TerminalProblem(errOtherWindow))
	}
}

func TestTerminalNoAnswer(t *testing.T) {
	r, s := terminalSession(t)
	w := &session{t: t, runner: r, server: s}
	r.out = w
	_, err := w.asks(func() error { return r.Limits(t.Context(), true) }, "", "", "", "no")
	wantAdvice(t, err, "Nothing was changed", "Run the command again")
	_, err = w.asks(func() error { return r.Limits(t.Context(), true) }, "bad", "bad", "bad")
	wantAdvice(t, err, "whole number", "Run the command again")
	r.codexOn = true
	_, err = w.asks(func() error {
		return r.askCodingTools(t.Context(), []api.ToolOnComputer{{Tool: api.ToolCodex, State: api.ToolReady}})
	}, "no")
	wantAdvice(t, err, "Nothing was connected", ProgramName()+" coding-tools connect")
}

func TestTerminalFolderAccess(t *testing.T) {
	r, s := terminalSession(t)
	if err := r.store.save(saved{Server: s.address, Key: newKey()}); err != nil {
		t.Fatal(err)
	}
	loop := filepath.Join(r.home, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	err := r.Allow(t.Context(), "APP", loop)
	if err == nil || !strings.Contains(TerminalProblem(err), "Check the path") || strings.Contains(TerminalProblem(err), loop) {
		t.Errorf("inaccessible project: %v", err)
	}
}

func TestTerminalServerRefusals(t *testing.T) {
	r, s := terminalSession(t)
	if err := r.store.save(saved{Server: s.address, Key: newKey()}); err != nil {
		t.Fatal(err)
	}
	r.transport = roundTrip(func(*http.Request) (*http.Response, error) {
		reply := httptest.NewRecorder()
		problem(reply, 401, api.UnknownKey, "inner name")
		return reply.Result(), nil
	})
	wantAdvice(t, r.Run(t.Context()), "doesn't know", ProgramName()+" disconnect", ProgramName()+" connect")
	for _, test := range []struct {
		code api.ProblemCode
		want string
	}{
		{api.ComputerDisconnected, "was disconnected"}, {api.UnknownKey, "doesn't know"}, {api.InvalidRequest, "Check"},
	} {
		answer := TerminalProblem(refusal{test.code, "inner name"})
		if !strings.Contains(answer, test.want) || strings.Contains(answer, "inner name") {
			t.Error(answer)
		}
	}
}

func TestTheAppShowsNoCommands(t *testing.T) {
	for _, err := range []error{codingProblem("Codex is connected already"), unknownComputer()} {
		if strings.Contains(Sentence(err), ProgramName()) || !strings.Contains(TerminalProblem(err), ProgramName()) {
			t.Errorf("app %q, terminal %q", Sentence(err), TerminalProblem(err))
		}
	}
}

func TestTerminalNamesTheCause(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	r, _ := terminalSession(t)
	r.transport = nil
	wantAdvice(t, r.Connect(t.Context(), server.URL, false), "doesn't trust the server's certificate", "Check")
	_, err := os.ReadFile(filepath.Join(r.home, "gone"))
	wantAdvice(t, err, filepath.Join(r.home, "gone"), "Check")
	wantAdvice(t, &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, "is full", "Free some space")
}

func TestTerminalRuleMistakes(t *testing.T) {
	r, s := terminalSession(t)
	w := &session{t: t, runner: r, server: s}
	var problems bytes.Buffer
	r.out, r.Diagnostics = w, &problems
	project := gitProject(t, filepath.Join(r.home, "project"))
	_, err := w.asks(func() error {
		_, err := r.chooseRules(t.Context(), openWindow(r.in, r.out), project, rules{})
		return err
	}, "missing", "missing", "missing")
	wantAdvice(t, err, "no branch", "Run the command again")
	if !strings.Contains(problems.String(), "no branch") || strings.Contains(w.text(), "no branch") {
		t.Fatal("the problem belongs on the error output")
	}
	problems.Reset()
	var chosen bool
	_, err = w.asks(func() error {
		return r.chooseYes(t.Context(), openWindow(r.in, r.out), "Allow it?", &chosen)
	}, "bad", "bad", "bad")
	wantAdvice(t, err, "neither yes nor no", "Run the command again")
	if chosen || !strings.Contains(problems.String(), "Type yes or no") {
		t.Fatal("an invalid answer should ask again")
	}
}
