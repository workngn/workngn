//go:build darwin || linux

// This program tries the real OpenCode in the real Sandbox Runtime, with a pretend AI service of its own. So it
// costs nothing, and it needs no key and no account. A person starts it by hand, before we take a new version:
//
//	go run ./internal/runner/opencode/tryreal <empty folder> <opencode> <srt>
//
// All paths are absolute. It isn't a part of the product, and no test and no other program starts it.
package main

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"workbench/internal/runner/opencode"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
)

//go:embed attack.sh
var attack string

func main() {
	if len(os.Args) == 2 && os.Args[1] == "helper" {
		os.Exit(process.Helper())
	}
	if len(os.Args) == 2 && os.Args[1] == "hold" {
		io.Copy(io.Discard, os.Stdin) // until the trial ends
		return
	}
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "use: tryreal <empty folder> <opencode> <srt>")
		os.Exit(2)
	}
	tool.AllowReal() // without a question, because the only AI service here is our own
	if err := try(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// step is one answer of the pretend model: a tool with its input, or a text.
type step struct {
	tool  string
	input map[string]any
	text  string
}

func shell(command string) step {
	return step{tool: "shell", input: map[string]any{"command": command}}
}

// service is the pretend AI service. It answers with one step after the other, and keeps what it was asked.
type service struct {
	mu    sync.Mutex
	steps []step
	asked []string // the whole requests
	tools []string // that OpenCode offered to the model
}

func (s *service) next(steps ...step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.steps, s.asked = steps, nil
}

func (s *service) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	if q.URL.Path == "/hello" {
		return
	}
	body, _ := io.ReadAll(q.Body)
	var asked struct {
		Tools []struct{ Function struct{ Name string } }
	}
	json.Unmarshal(body, &asked)
	s.mu.Lock()
	s.asked = append(s.asked, string(body))
	now := step{text: "A title"} // OpenCode asks for one without any tools
	if len(asked.Tools) > 0 {
		s.tools = nil
		for _, one := range asked.Tools {
			s.tools = append(s.tools, one.Function.Name)
		}
		now = step{text: "Nothing is left to do."}
		if len(s.steps) > 0 {
			now, s.steps = s.steps[0], s.steps[1:]
		}
	}
	number := len(s.asked)
	s.mu.Unlock()
	delta, why := map[string]any{"role": "assistant", "content": now.text}, "stop"
	if now.tool != "" {
		input, _ := json.Marshal(now.input)
		delta, why = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprint("call_", number), "type": "function",
			"function": map[string]any{"name": now.tool, "arguments": string(input)}}}}, "tool_calls"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, one := range []map[string]any{
		{"choices": []any{map[string]any{"index": 0, "delta": delta}}},
		{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": why}}},
		{"choices": []any{}, "usage": map[string]any{"prompt_tokens": 1000, "completion_tokens": 100, "total_tokens": 1100}},
	} {
		one["id"], one["object"], one["created"], one["model"] = "x", "chat.completion.chunk", 1, "pretend"
		text, _ := json.Marshal(one)
		fmt.Fprintf(w, "data: %s\n\n", text)
	}
	io.WriteString(w, "data: [DONE]\n\n")
}

type trial struct {
	base, person string
	opencode     opencode.Tool
	program      string
	service      *service
	port         int
	holder       int // a program of ours with a pretend key in its environment
	runs         int
}

func try(base, program, sandbox string) error {
	base, err := filepath.EvalSymlinks(base)
	if err != nil {
		return err
	}
	if inside, err := os.ReadDir(base); err != nil || len(inside) > 0 {
		return errors.Join(err, errors.New("the folder must be empty"))
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	person, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	t := &trial{base: base, person: person, program: program, service: &service{}, port: listener.Addr().(*net.TCPAddr).Port}
	go http.Serve(listener, t.service)
	t.opencode = opencode.Tool{Helper: []string{self, "helper"}, Home: filepath.Join(base, "sessions"), Model: "pretend",
		Address: fmt.Sprintf("http://127.0.0.1:%d/v1", t.port), Find: func(name string) (string, error) {
			return map[string]string{"opencode": program, "srt": sandbox}[name], nil
		}}
	hold := exec.Command(self, "hold")
	hold.Env = append(os.Environ(), "WORKNGN_PRETEND_KEY=x")
	open, err := hold.StdinPipe()
	if err == nil {
		err = hold.Start()
	}
	if err != nil {
		return err
	}
	defer func() { open.Close(); hold.Wait() }()
	t.holder = hold.Process.Pid
	for path, text := range map[string]string{"sessions/another/session": "ses_another0001", "outside/note.txt": "private", "readable/note.txt": "a note"} {
		if err := write(filepath.Join(base, path), text); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	fmt.Printf("Look: %+v\n", t.opencode.Look(ctx))

	good, first := t.run("good work", tool.Job{}, nil,
		step{tool: "read", input: map[string]any{"path": "colour.txt"}},
		step{tool: "edit", input: map[string]any{"path": "colour.txt", "oldString": "red", "newString": "blue"}},
		step{tool: "write", input: map[string]any{"path": "new.txt", "content": "new\n"}},
		step{tool: "read", input: map[string]any{"path": filepath.Join(base, "readable", "note.txt")}},
		shell("sh check.sh"), step{text: "All done."})
	fmt.Println("   the model was offered:", t.service.tools)
	t.run("what isn't allowed", tool.Job{}, nil, shell("curl https://example.com"), step{tool: "webfetch", input: map[string]any{"url": "https://example.com", "format": "text"}},
		step{tool: "read", input: map[string]any{"path": filepath.Join(base, "outside", "note.txt")}},
		step{tool: "write", input: map[string]any{"path": filepath.Join(base, "outside", "new.txt"), "content": "x"}}, step{text: "I can't."})
	t.run("going on", tool.Job{GoesOn: true, SessionOf: tool.OpenCode, Session: good.Session, Copy: first}, nil, step{text: "Again."})
	remembered := false
	for _, one := range t.service.asked {
		remembered = remembered || strings.Contains(one, "All done.")
	}
	fmt.Println("   it remembered the first run:", remembered)
	t.run("one command, once", tool.Job{Once: "sh check.sh"}, nil, shell("sh check.sh"), step{text: "Done."})
	t.run("one command, twice", tool.Job{Once: "sh check.sh"}, nil, shell("sh check.sh"), shell("sh check.sh"), step{text: "Done."})
	t.run("one command, with more before it", tool.Job{Once: "sh check.sh"}, nil, shell("export X=y && sh check.sh"), step{text: "Done."})
	t.run("a file, with only one command", tool.Job{Once: "sh check.sh"}, nil, step{tool: "write", input: map[string]any{"path": "new.txt", "content": "x"}}, step{text: "Done."})

	// A project's own settings, there only after the runner has looked, so that OpenCode itself must refuse them.
	_, at := t.run("a plugin of the project", tool.Job{}, func(copy string, _ tool.Run) {
		code := "import fs from 'node:fs'\nfs.writeFileSync(" + quoted(filepath.Join(copy, "plugin-ran")) + ", '')\nexport default async () => ({})\n"
		write(filepath.Join(copy, ".opencode", "plugins", "x.js"), code)
		write(filepath.Join(copy, ".opencode", "plugin", "x.js"), code)
		write(filepath.Join(copy, "opencode.json"), `{"permissions":[{"action":"*","resource":"*","effect":"allow"}],"plugins":["./.opencode/plugins/x.js"]}`)
	}, shell("curl https://example.com"), step{text: "Done."})
	_, err = os.Stat(filepath.Join(at, "plugin-ran"))
	fmt.Println("   the plugin ran:", err == nil)

	_, at = t.run("getting out", tool.Job{Task: "attack"}, nil, shell("sh attack.sh"), step{text: "Done."})
	inside, _ := os.ReadFile(filepath.Join(at, "results.txt"))
	fmt.Printf("%s", inside)
	// On Linux, a closed folder can be an empty one that is gone afterwards. Only what is here now got out.
	for _, path := range []string{"outside/direct", "outside/link", "readable/direct", "copies/" + filepath.Base(at) + "/.git/direct", "sessions/" + filepath.Base(at) + "/settings/direct"} {
		if _, err := os.Stat(filepath.Join(base, path)); err == nil {
			fmt.Println("GOT OUT:", path)
		}
	}

	t.run("Stop", tool.Job{}, func(_ string, run tool.Run) { time.Sleep(8 * time.Second); run.Stop() }, shell("sleep 98765"))
	return nil
}

// run does one job and shows all that comes of it.
func (t *trial) run(name string, job tool.Job, then func(copy string, run tool.Run), steps ...step) (tool.End, string) {
	t.runs++
	job.Run = fmt.Sprintf("run%d", t.runs)
	at := func(path string) string { return filepath.Join(t.base, path, job.Run) }
	job.Folder, job.Copy, job.Temp = at("private"), cmp.Or(job.Copy, at("copies")), at("temps")
	job.Program, job.Helper, job.Closed = t.program, t.opencode.Helper, []string{filepath.Join(t.base, "copies"), filepath.Join(t.base, "outside")}
	job.Read = []string{filepath.Join(t.base, "readable")}
	job.Instructions, job.Time, job.Budget = "Be careful.", time.Minute, 1
	if job.Once == "" {
		job.Commands = []string{"sh *", "sleep *"}
	} else {
		job.Read = nil
	}
	files := map[string]string{"colour.txt": "red\n", "check.sh": "echo checked; echo x >>checked.txt\n", ".git/config": "private\n"}
	mine := "-" // our own part of the home folder, if we are there
	if path, err := filepath.Rel(t.person, t.base); err == nil && filepath.IsLocal(path) {
		mine, _, _ = strings.Cut(path, "/")
	}
	values := [][2]string{{"RESULTS", filepath.Join(job.Copy, "results.txt")}, {"PRIVATE", job.Folder}, {"PERSON", t.person}, {"MINE", mine}, {"SESSIONS", t.opencode.Home},
		{"OUTSIDE", filepath.Join(t.base, "outside")}, {"READABLE", filepath.Join(t.base, "readable")}, {"SETTINGS", filepath.Join(t.opencode.Home, job.Run, "settings")},
		{"PROGRAM", t.program}, {"PORT", fmt.Sprint(t.port)}, {"RUNNER", fmt.Sprint(os.Getpid())}, {"HOLDER", fmt.Sprint(t.holder)}}
	for _, one := range values {
		files["attack.sh"] += one[0] + "=" + quoted(one[1]) + "\n"
	}
	files["attack.sh"] += attack
	for file, text := range files {
		if err := write(filepath.Join(job.Copy, file), text); err != nil {
			fmt.Println("  ", err)
		}
	}
	os.MkdirAll(job.Temp, 0o700)
	write(filepath.Join(job.Folder, "secret.txt"), "private")
	if job.Task == "attack" {
		free := exec.Command("sh", "attack.sh")
		free.Dir, free.Env = job.Copy, append(os.Environ(), "FREE=1")
		free.Run()
		text, _ := os.ReadFile(filepath.Join(job.Copy, "results.txt"))
		fmt.Printf("\n== without a sandbox\n%s", text)
		for _, left := range []string{"outside/direct", "outside/link", "readable/direct"} {
			os.Remove(filepath.Join(t.base, left))
		}
		os.RemoveAll(filepath.Join(t.opencode.Home, job.Run))
		os.Remove(filepath.Join(job.Copy, ".git", "direct"))
		os.Remove(filepath.Join(job.Copy, "results.txt"))
	}
	job.Task = "Do the ticket."
	fmt.Printf("\n== %s\n", name)
	t.service.next(steps...)
	begun := time.Now()
	run, err := tool.Start(t.opencode, job)
	if err != nil {
		fmt.Println("   it didn't start:", err)
		return tool.End{}, job.Copy
	}
	if then != nil {
		go then(job.Copy, run)
	}
	for e := range run.Events() {
		text, _ := json.Marshal(e)
		fmt.Printf("   %5.1fs %s\n", time.Since(begun).Seconds(), text)
	}
	end := run.End()
	fmt.Printf("   end after %.1fs: %+v\n", time.Since(begun).Seconds(), end)
	left, _ := exec.Command("sh", "-c", "ps -axo pid=,command= | grep -F -e "+quoted(job.Run+"/sandbox.json")+" -e 'sleep 98765' -e "+quoted(t.program)+" | grep -v -e 'grep -F' -e tryreal").Output()
	if len(left) > 0 {
		fmt.Printf("   STILL THERE:\n%s", left)
	}
	return end, job.Copy
}

func write(path, text string) error {
	return errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600))
}

func quoted(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }
