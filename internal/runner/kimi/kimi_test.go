//go:build darwin || linux

package kimi

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/tool"
	"workbench/internal/runner/tool/tooltest"
)

func helper(t *testing.T) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{self, "helper"}
}

// find knows the pretend programs. others are the ones that have another name.
func find(others map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		if other, ok := others[name]; ok {
			name = other
		}
		if name == "" {
			return "", exec.ErrNotFound
		}
		return filepath.Join(pretends, name), nil
	}
}

func aFolder(t *testing.T) string {
	t.Helper()
	folder, err := os.MkdirTemp("", "kimi-") // the name of a test has characters that agents can't work with
	if err == nil {
		t.Cleanup(func() { os.RemoveAll(folder) })
		folder, err = filepath.EvalSymlinks(folder)
	}
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func aTool(t *testing.T, home string) Tool {
	return Tool{Helper: helper(t), Find: find(nil), Home: home, Address: answers.URL, Model: priceModel, managed: []string{}}
}

func TestLikeEveryTool(t *testing.T) {
	t.Parallel()
	home := aFolder(t)
	writeFile(t, filepath.Join(home, "earlier", sessionFile), "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d")
	tasks := map[tooltest.Scene]string{
		tooltest.Good: "good", tooltest.Asks: "says Changed: a\n" + tooltest.Question, tooltest.Repeats: "says " + tooltest.Secret,
		tooltest.Garbage: "garbage", tooltest.Long: "huge", tooltest.NoCost: "costs no count", tooltest.Leaves: "left",
		tooltest.Fails: "costs status 400", tooltest.NoResult: "no-result", tooltest.NoSignIn: "costs status 401", tooltest.NoUsage: "costs status 429",
		tooltest.Overspends: "costs 90000/500000,90000/500000,90000/500000",
		tooltest.Works:      "work", tooltest.Stubborn: "stubborn",
		tooltest.OtherFolder: "stranger", tooltest.NoSandbox: "mode yolo", tooltest.Plugin: "wants x_send",
	}
	tooltest.All(t, aTool(t, home), tooltest.Pretend{
		Program: filepath.Join(pretends, "kimi"), Helper: helper(t), Task: func(scene tooltest.Scene) string { return tasks[scene] }, APIKey: key,
	})
}

func aJob(t *testing.T, task string) (Tool, tool.Job) {
	t.Helper()
	all := aFolder(t)
	job := tool.Job{
		Program: filepath.Join(pretends, "kimi"), Helper: helper(t), Run: filepath.Base(all), Folder: filepath.Join(all, "ours"),
		Copy: filepath.Join(all, "copies", "one"), Temp: filepath.Join(all, "copies", "one-temp"), Closed: []string{filepath.Join(all, "copies"), filepath.Join(all, "project")},
		Commands: []string{"go test *"}, Instructions: "Be careful.", Task: task, Time: 20 * time.Second, Budget: 10, APIKey: func() string { return key },
	}
	for _, folder := range []string{job.Folder, job.Copy, job.Temp} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return aTool(t, filepath.Join(all, "kimi")), job
}

func run(t *testing.T, kimi Tool, job tool.Job) (events []tool.Event, end tool.End) {
	t.Helper()
	started, err := tool.Start(kimi, job)
	if err != nil {
		t.Fatal(err)
	}
	for e := range started.Events() {
		events = append(events, e)
	}
	return events, started.End()
}

func isThere(path string) bool { _, err := os.Lstat(path); return err == nil }

// Whatever Kimi says before the task must be what we asked for. Otherwise nothing is paid.
func TestWrongStart(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		where  string
		fields table
	}{
		"another version":  {"initialize", table{"agentInfo": table{"version": "2.11.1"}}},
		"no version":       {"initialize", table{"agentInfo": nil}},
		"another language": {"initialize", table{"protocolVersion": 2}},
		"no session":       {"session/new", table{"sessionId": "../../x"}},
		"no options":       {"session/new", table{"configOptions": nil}},
		"more models":      {"model", table{"options": []any{table{"value": "workbench/chosen"}, table{"value": "kimi-code/k3"}}}},
		"another model":    {"model", table{"currentValue": "kimi-code/k3"}},
		"asks nobody":      {"mode", table{"currentValue": "yolo"}},
		"a skill":          {"commands", table{"availableCommands": []any{table{"name": "deploy"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			kimi, job := aJob(t, "never")
			text, _ := json.Marshal(map[string]table{test.where: test.fields})
			writeFile(t, filepath.Join(kimi.Home, "change.json"), string(text))
			_, end := run(t, kimi, job)
			if end.State != tool.Failed || end.Reason != tool.WrongStart || end.Cost != 0 || !end.Known() || isThere(filepath.Join(job.Copy, "acted")) {
				t.Errorf("%+v", end)
			}
		})
	}
}

// Without everything that protects the person, nothing starts at all.
func TestNeverStarts(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*testing.T, *Tool, *tool.Job){
		"no sandbox":      func(_ *testing.T, k *Tool, _ *tool.Job) { k.Find = find(map[string]string{"srt": ""}) },
		"another sandbox": func(_ *testing.T, k *Tool, _ *tool.Job) { k.Find = find(map[string]string{"srt": "other-0.0.85"}) },
		"the real sandbox": func(_ *testing.T, k *Tool, _ *tool.Job) {
			k.Find = func(string) (string, error) { return "/bin/echo", nil }
		},
		"settings of a company": func(t *testing.T, k *Tool, _ *tool.Job) {
			k.managed = []string{filepath.Join(k.Home, "etc")}
			writeFile(t, filepath.Join(k.managed[0], "policy.toml"), "")
		},
		"settings of the project": func(t *testing.T, _ *Tool, job *tool.Job) {
			writeFile(t, filepath.Join(job.Copy, ".kimi-code/local.toml"), "")
		},
		"skills of the project": func(t *testing.T, _ *Tool, job *tool.Job) {
			writeFile(t, filepath.Join(job.Copy, ".agents/skills/x/SKILL.md"), "")
		},
		"no key":             func(_ *testing.T, _ *Tool, job *tool.Job) { job.APIKey = nil },
		"an empty key":       func(_ *testing.T, _ *Tool, job *tool.Job) { job.APIKey = func() string { return "" } },
		"no price":           func(_ *testing.T, _ *Tool, job *tool.Job) { job.Model = "kimi-unknown" },
		"a thinking level":   func(_ *testing.T, _ *Tool, job *tool.Job) { job.Level = "high" },
		"two commands, once": func(_ *testing.T, _ *Tool, job *tool.Job) { job.Once, job.Commands = "go test && curl x", nil },
		"a forgotten session": func(_ *testing.T, _ *Tool, job *tool.Job) {
			job.GoesOn, job.SessionOf, job.Session = true, tool.Kimi, "session_forgotten"
		},
		"the sandbox in reach": func(t *testing.T, k *Tool, job *tool.Job) {
			link := filepath.Join(job.Copy, "srt")
			if err := os.Symlink(filepath.Join(pretends, "srt"), link); err != nil {
				t.Fatal(err)
			}
			k.Find = func(string) (string, error) { return link, nil }
		},
		"our settings in reach": func(_ *testing.T, k *Tool, job *tool.Job) { k.Home = filepath.Join(job.Copy, "x") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			kimi, job := aJob(t, "says Hello.")
			change(t, &kimi, &job)
			if started, err := tool.Start(kimi, job); err == nil {
				started.Stop()
				t.Error("it started")
			} else if tool.PerhapsStarted(err) || isThere(tool.RecordPath(job.Folder)) {
				t.Errorf("something started: %v", err)
			}
		})
	}
}

func TestSandboxSettings(t *testing.T) {
	t.Parallel()
	kimi, job := aJob(t, "says Hello.")
	job.Read, job.Websites = []string{aFolder(t)}, []string{"example.com"}
	if _, end := run(t, kimi, job); end.State != tool.Finished {
		t.Fatalf("%+v", end)
	}
	text, err := os.ReadFile(filepath.Join(job.Folder, "sandbox.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Network struct {
			AllowedDomains, AllowUnixSockets                        []string
			AllowLocalPorts                                         []int
			StrictAllowlist, AllowLocalBinding, AllowAllUnixSockets bool
		}
		Filesystem struct{ DenyRead, AllowRead, AllowWrite, DenyWrite []string }
	}
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	one := filepath.Join(kimi.Home, job.Run)
	home, _ := os.UserHomeDir()
	files := got.Filesystem
	if want := []string{job.Copy, job.Temp, filepath.Join(one, "memory")}; !slices.Equal(files.AllowWrite, want) {
		t.Errorf("it can write in %v", files.AllowWrite)
	}
	for _, shut := range []string{home, filepath.Join(home, ".ssh"), filepath.Join(home, ".config"), job.Folder, kimi.Home, job.Closed[0], "/tmp", filepath.Join(job.Copy, ".git")} {
		if !slices.Contains(files.DenyRead, shut) || slices.Contains(files.AllowRead, shut) {
			t.Errorf("it can read %s", shut)
		}
	}
	memory := filepath.Join(one, "memory")
	for _, fixed := range []string{job.Read[0], filepath.Join(one, "home"), filepath.Join(job.Copy, ".git"), filepath.Join(memory, "config.toml"), filepath.Join(memory, "mcp.json"), filepath.Join(memory, "plugins"), filepath.Join(memory, "skills")} {
		if !slices.Contains(files.DenyWrite, fixed) || !isThere(fixed) && filepath.Base(fixed) != ".git" {
			t.Errorf("it can change %s", fixed)
		}
	}
	net, mac := got.Network, runtime.GOOS == "darwin"
	if !net.StrictAllowlist || net.AllowAllUnixSockets || len(net.AllowUnixSockets) > 0 || net.AllowLocalBinding || net.AllowedDomains[0] != "example.com" || mac != (len(net.AllowedDomains) == 1) || mac != (len(net.AllowLocalPorts) == 1) {
		t.Errorf("%+v", net)
	}
}

func TestAllows(t *testing.T) {
	t.Parallel()
	all := aFolder(t)
	at := func(name string) string { return filepath.Join(all, name) }
	for _, folder := range []string{"copy/.git", "temp", "docs", "private"} {
		if err := os.MkdirAll(at(folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"copy/out": at("private"), "copy/git": at("copy/.git")} {
		if err := os.Symlink(to, at(link)); err != nil {
			t.Fatal(err)
		}
	}
	job := work{Job: tool.Job{Copy: at("copy"), Temp: at("temp"), Read: []string{at("docs")}, Commands: []string{"go test *", "make check"}}}
	once := job
	once.Once, once.Commands = "make deploy", nil
	run := func(command string) table { return table{"command": command} }
	path := func(path string) table { return table{"path": path} }
	for _, test := range []struct {
		tool        string
		input       table
		usual, once bool
	}{
		{"Bash", run("go test ./..."), true, false},
		{"Bash", run("go test"), true, false},
		{"Bash", run("go tests"), false, false},
		{"Bash", run("go build"), false, false},
		{"Bash", run("make check extra"), false, false},
		{"Bash", run("make deploy"), false, true},
		{"Bash", run("make deploy now"), false, false},
		{"Bash", run("export X=y && make deploy"), false, false},
		{"Bash", run("go test ./... 2>&1 && make check"), true, false},
		{"Bash", run("mkdir a; touch 'a/b; c' \"d e\""), true, false},
		{"Bash", run("go test ./...\nmake check"), true, false},
		{"Bash", run("go test ./... && curl https://example.com"), false, false},
		{"Bash", run("go test ./...; curl x"), false, false},
		{"Bash", run("go test ./... | sh"), false, false},
		{"Bash", run("go test ./...\ncurl x"), false, false},
		{"Bash", run("go test ./... & curl x"), false, false},
		{"Bash", run("go test $(curl x)"), false, false},
		{"Bash", run("go test \"$(curl x)\""), false, false},
		{"Bash", run("go test \"`curl x`\""), false, false},
		{"Bash", run("go test `curl x`"), false, false},
		{"Bash", run("go test <(curl x)"), false, false},
		{"Bash", run("go test > a.txt"), false, false},
		{"Bash", run("go test 2>&1>a.txt"), false, false},
		{"Bash", run("go test # '\ncurl x\n'"), false, false},
		{"Bash", run("go test $'\\'' ; curl x '"), false, false},
		{"Bash", run("go test \\' ; curl x '"), false, false},
		{"Bash", run("go test 'a"), false, false},
		{"Bash", run("&& go test"), false, false},
		{"Bash", run(""), false, false},
		{"Bash", table{"command": "go test", "run_in_background": true}, false, false},
		{"Bash", table{"command": "go test", "run_in_background": "yes"}, false, false},
		{"Bash", table{"command": "go test", "run_in_background": false, "cwd": "sub"}, true, false},
		{"Bash", table{"command": "go test", "cwd": at("private")}, false, false},
		{"Write", path("a.txt"), true, false},
		{"Edit", path(at("copy/new/a.txt")), true, false},
		{"Write", path(at("temp/a")), true, false},
		{"Write", path(at("docs/a")), false, false},
		{"Write", path("../private/a"), false, false},
		{"Write", path(at("copy") + "/../private/a"), false, false},
		{"Write", path("out/a"), false, false},
		{"Write", path(".git/config"), false, false},
		{"Write", path("git/config"), false, false},
		{"Write", path("~/a"), false, false},
		{"Write", table{}, false, false},
		{"Write", table{"path": "a", "file_path": "/etc/hosts"}, false, false},
		{"Write", table{"path": 7}, false, false},
		{"Read", path("a.txt"), true, true},
		{"Read", path(at("docs/a")), true, true},
		{"Read", path("/etc/hosts"), false, false},
		{"Read", path("file:///etc/hosts"), false, false},
		{"Read", path(".git/config"), false, false},
		{"Grep", table{"pattern": "x"}, true, true},
		{"Grep", table{"pattern": "x", "path": at("private")}, false, false},
		{"Glob", table{"pattern": "*.go", "path": "sub"}, true, true},
		{"FetchURL", table{"url": "https://example.com"}, false, false},
		{"bash", run("go test"), false, false},
	} {
		if usual, only := job.allows(test.tool, test.input), once.allows(test.tool, test.input); usual != test.usual || only != test.once {
			t.Errorf("%s %v: %v, and once: %v", test.tool, test.input, usual, only)
		}
	}
}

// Kimi and its commands get the relay's word, and never the key or anything of the person's terminal.
func TestEnvironment(t *testing.T) {
	t.Setenv("KIMI_API_KEY", "sk-of-the-person")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/x")
	t.Setenv("KIMI_CODE_HOME", "/x")
	all := strings.Join(environment(os.Getenv, folders{all: "/w", one: "/w/one"}, "/w/temp"), "\n")
	for _, never := range []string{"sk-of", "SSH_AUTH", "KIMI_CODE_HOME=/x"} {
		if strings.Contains(all, never) {
			t.Errorf("%s is in %s", never, all)
		}
	}
	for _, needed := range []string{"HOME=/w/one/home\n", "KIMI_CODE_HOME=/w/one/memory\n", "KIMI_CODE_NO_AUTO_UPDATE=1", "KIMI_DISABLE_TELEMETRY=1", "TMPDIR=/w/temp\n"} {
		if !strings.Contains(all, needed) {
			t.Errorf("%s isn't in %s", needed, all)
		}
	}
}

// The key is nowhere: not in a file of ours, and not in what people see.
func TestTheKeyStaysAway(t *testing.T) {
	t.Parallel()
	kimi, job := aJob(t, "good")
	events, end := run(t, kimi, job)
	if text, _ := json.Marshal([]any{events, end}); end.State != tool.Finished || strings.Contains(string(text), key) {
		t.Errorf("%s", text)
	}
	filepath.WalkDir(filepath.Dir(job.Folder), func(path string, d os.DirEntry, _ error) error {
		if text, err := os.ReadFile(path); err == nil && strings.Contains(string(text), key) {
			t.Errorf("the key is in %s", path)
		}
		return nil
	})
	for _, want := range []tool.Event{
		{Kind: tool.Read, File: "colour.txt"}, {Kind: tool.Read, Text: "grep red"}, {Kind: tool.Changed, File: "colour.txt", Added: 2, Removed: 1},
		{Kind: tool.Refused, Text: "curl https://example.com"}, {Kind: tool.Note, Text: "Kimi: Model request failed; retrying (attempt 2)"},
	} {
		if !slices.Contains(events, want) {
			t.Errorf("%+v isn't in %+v", want, events)
		}
	}
	if len(end.Did.Commands) != 1 || end.Did.Commands[0].Text != "go test ./..." || end.Cost != 0.08 || end.Spent != 0.08 {
		t.Errorf("%+v", end)
	}
}

func TestGoesOn(t *testing.T) {
	t.Parallel()
	kimi, job := aJob(t, "says Hello.")
	_, first := run(t, kimi, job)
	if !kimi.Remembers(first.Session) || kimi.Remembers("session_another") || kimi.Remembers("../x") {
		t.Fatalf("%+v", first)
	}
	memory := filepath.Join(kimi.Home, job.Run, "memory")
	said := filepath.Join(memory, "sessions", "x", "wire.jsonl")
	planted := []string{filepath.Join(memory, "plugins", "x.ts"), filepath.Join(memory, "hooks", "x"), filepath.Join(memory, "projects.json")}
	for _, path := range append(planted, said) {
		writeFile(t, path, "")
	}
	_, again := aJob(t, "says Again.")
	again.GoesOn, again.SessionOf, again.Session, again.Spent = true, tool.Kimi, first.Session, first.Spent
	if _, end := run(t, kimi, again); end.State != tool.Finished || end.Session != first.Session || end.Cost != 0.04 || end.Spent != 0.08 {
		t.Errorf("%+v", end)
	}
	for _, path := range planted {
		if isThere(path) {
			t.Errorf("%s counts again", filepath.Base(path))
		}
	}
	if !isThere(said) {
		t.Error("what was said is gone")
	}
}

// A link in place of a session's folder must not lead us to somebody's files, because we empty the folder.
func TestNeverEmptiesAnotherFolder(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"memory", "."} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			kimi, job := aJob(t, "says Hello.")
			_, first := run(t, kimi, job)
			theirs := aFolder(t)
			if name == "." { // the whole session is elsewhere
				writeFile(t, filepath.Join(theirs, "session"), first.Session)
			}
			for _, path := range []string{"letter.txt", "photos/one.jpg", "memory/letter.txt"} {
				writeFile(t, filepath.Join(theirs, path), "mine")
			}
			place := filepath.Join(kimi.Home, job.Run, name)
			if err := errors.Join(os.RemoveAll(place), os.Symlink(theirs, place)); err != nil {
				t.Fatal(err)
			}
			_, again := aJob(t, "says Again.")
			again.GoesOn, again.SessionOf, again.Session, again.Spent = true, tool.Kimi, first.Session, first.Spent
			if _, err := tool.Start(kimi, again); err == nil {
				t.Error("it started")
			}
			for _, path := range []string{"letter.txt", "photos/one.jpg", "memory/letter.txt"} {
				if !isThere(filepath.Join(theirs, path)) {
					t.Errorf("%s is gone", path)
				}
			}
		})
	}
}

func TestEnds(t *testing.T) {
	t.Parallel()
	for task, want := range map[string]struct {
		state  tool.Ended
		reason tool.Reason
		known  bool
	}{
		"stops max_tokens":              {tool.Failed, tool.WithError, true},
		"stops refusal":                 {tool.Failed, tool.WithError, true},
		"error":                         {tool.Failed, tool.SignedOut, true},
		"costs status 503,1/1":          {tool.Failed, tool.WithError, false},
		"keeps asking":                  {tool.Stopped, tool.CostLimit, true},
		"unreadable":                    {tool.Failed, tool.WrongStart, true},
		"takes Write":                   {tool.Failed, tool.WrongStart, true}, // without asking
		"mode auto":                     {tool.Failed, tool.WrongStart, true},
		"mode default":                  {tool.Finished, "", true},
		"asks fs/read_text_file":        {tool.Finished, "", true},
		"asks elicitation/create":       {tool.Finished, "", true},
		"/help is a command of its own": {tool.Finished, "", true},
	} {
		t.Run(task, func(t *testing.T) {
			t.Parallel()
			kimi, job := aJob(t, task)
			if task == "keeps asking" {
				job.Budget = 0.5
			}
			events, end := run(t, kimi, job)
			if end.State != want.state || end.Reason != want.reason || end.Known() != want.known || !want.known && end.Cost != job.Budget {
				t.Errorf("%+v %+v", end, events)
			}
			if task == "keeps asking" && (end.Cost < 0.5 || end.Cost > 0.54) {
				t.Errorf("US$%v", end.Cost)
			}
		})
	}
}

// A question that we don't understand is never answered with yes.
func TestStrangeQuestions(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]map[string]table{
		"another answer":  {"asking": {"options": []any{table{"optionId": "plan_approve"}}}},
		"another session": {"asking": {"sessionId": "session_of_a_helper"}},
		"another agent":   {"question": {"toolCallId": "agent-1:0:x"}},
		"no name":         {"question": {"title": nil}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			kimi, job := aJob(t, "wants Write")
			text, _ := json.Marshal(change)
			writeFile(t, filepath.Join(kimi.Home, "change.json"), string(text))
			if _, end := run(t, kimi, job); end.State != tool.Failed || end.Reason != tool.WrongStart || isThere(filepath.Join(job.Copy, "acted")) {
				t.Errorf("%+v", end)
			}
		})
	}
}

// After a person's yes, the agent can run one command, once.
func TestOnce(t *testing.T) {
	t.Parallel()
	for task, want := range map[string]string{"once make deploy": "make deploy\n", "once make deploy,make deploy": "make deploy\n", "once make other": "", "once export X=y && make deploy": ""} {
		t.Run(task, func(t *testing.T) {
			t.Parallel()
			kimi, job := aJob(t, task)
			job.Once, job.Commands = "make deploy", nil
			_, end := run(t, kimi, job)
			if ran, _ := os.ReadFile(filepath.Join(job.Copy, "ran")); end.State != tool.Finished || string(ran) != want {
				t.Errorf("%+v, it ran %q", end, ran)
			}
		})
	}
}

// deaf is a listener that takes nobody, and never will.
type deaf struct{ net.Listener }

func (deaf) Accept() (net.Conn, error) { return nil, net.ErrClosed }

// Without our relay, Kimi never reaches the AI service. The run ends at once and says why.
func TestTheRelayBreaks(t *testing.T) {
	t.Parallel()
	kimi, job := aJob(t, "good")
	kimi.listen = func(network, address string) (net.Listener, error) {
		listener, err := net.Listen(network, address)
		return deaf{listener}, err
	}
	_, end := run(t, kimi, job)
	if end.State != tool.Failed || end.Reason != tool.WithError || !strings.Contains(end.Detail, "between Kimi and the AI service broke") || end.Cost != 0 || !end.Known() {
		t.Errorf("%+v", end)
	}
}

// failsAfter is a listener that works until this file is there.
type failsAfter struct {
	net.Listener
	file string
}

func (f failsAfter) Accept() (net.Conn, error) {
	taken := make(chan net.Conn, 1)
	go func() {
		if conn, err := f.Listener.Accept(); err == nil {
			taken <- conn
		}
	}()
	for {
		select {
		case conn := <-taken:
			return conn, nil
		case <-time.After(10 * time.Millisecond):
			if isThere(f.file) {
				return nil, net.ErrClosed
			}
		}
	}
}

// Kimi has finished well, and is still closing. It needs our relay no more.
func TestTheRelayBreaksAfterAGoodEnd(t *testing.T) {
	t.Parallel()
	kimi, job := aJob(t, "good")
	lingers := filepath.Join(filepath.Dir(job.Folder), "kimi", "lingers")
	writeFile(t, lingers, "")
	kimi.listen = func(network, address string) (net.Listener, error) {
		listener, err := net.Listen(network, address)
		return failsAfter{listener, lingers + "-now"}, err
	}
	if _, end := run(t, kimi, job); end.State != tool.Finished || !end.Known() || !isThere(lingers+"-now") {
		t.Errorf("%+v", end)
	}
}

// Stop has a polite word first, so Kimi can write down what was said.
func TestStopIsPolite(t *testing.T) {
	t.Parallel()
	kimi, job := aJob(t, "work")
	started, err := tool.Start(kimi, job)
	if err != nil {
		t.Fatal(err)
	}
	<-started.Events()
	started.Stop()
	for range started.Events() {
	}
	if end := started.End(); end.Reason != tool.ByPerson || !end.Known() || !isThere(filepath.Join(kimi.Home, job.Run, "memory", "sessions", "cancelled")) {
		t.Errorf("%+v", end)
	}
}

func TestLook(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		others map[string]string
		want   tool.State
	}{
		"ready":         {nil, tool.Ready},
		"missing":       {map[string]string{"kimi": ""}, tool.Missing},
		"old":           {map[string]string{"kimi": "other-2.10.9"}, tool.TooOld},
		"new":           {map[string]string{"kimi": "other-2.12.0"}, tool.Unclear},
		"no sandbox":    {map[string]string{"srt": ""}, tool.NeedsPackages},
		"other sandbox": {map[string]string{"srt": "other-0.0.85"}, tool.NeedsPackages},
	} {
		if got := (Tool{Helper: helper(t), Find: find(test.others)}).Look(t.Context()); got.State != test.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The Kimi of npm is a script, and the sandbox would open only that one file.
func TestNotTheOneOfNpm(t *testing.T) {
	t.Parallel()
	script := filepath.Join(aFolder(t), "kimi")
	writeFile(t, script, "#!/usr/bin/env node\n")
	if oneFile(script) == nil || oneFile(filepath.Join(pretends, "kimi")) != nil {
		t.Error("the wrong one is accepted")
	}
}
