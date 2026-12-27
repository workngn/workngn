//go:build darwin || linux

package codex

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/tool"
	"workbench/internal/runner/tool/tooltest"
)

const key = "sk-pretend-key-of-openai-0123456789"

func self(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func aFolder(t *testing.T) string {
	t.Helper()
	folder, err := os.MkdirTemp("", "codex-") // the name of a test has characters that agents can't work with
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

// aSession leaves what Codex keeps of an earlier run.
func aSession(t *testing.T, home, session string) {
	t.Helper()
	writeFile(t, filepath.Join(home, "earlier", "sessions", "2026", "12", "24", "rollout-2026-12-24T09-00-00-"+session+".jsonl"), "{}\n")
}

// changes makes the pretend Codex answer something else than usual, see pretend.changed.
func changes(t *testing.T, home, where string, fields object) {
	t.Helper()
	text, err := json.Marshal(map[string]object{where: fields})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, "change.json"), string(text))
}

// Codex passes the tests that every coding tool must pass. What it loads is another matter, see TestWrongStart:
// it says that before it gets the task.
func TestLikeEveryTool(t *testing.T) {
	t.Parallel()
	home := aFolder(t)
	aSession(t, home, "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d")
	tasks := map[tooltest.Scene]string{
		tooltest.Good: "good", tooltest.Asks: "says Changed: a\n" + tooltest.Question, tooltest.Repeats: "says " + tooltest.Secret,
		tooltest.Garbage: "garbage", tooltest.Long: "huge", tooltest.NoCost: "free", tooltest.Leaves: "left",
		tooltest.Fails: "fails other", tooltest.NoResult: "no-result", tooltest.NoSignIn: "fails unauthorized", tooltest.NoUsage: "fails usageLimitExceeded",
		tooltest.Overspends: "costs 90000/0/0/500000 90000/0/0/500000 90000/0/0/500000",
		tooltest.Works:      "work", tooltest.Stubborn: "stubborn", tooltest.Hears: "listens",
		tooltest.OtherFolder: "stranger", tooltest.NoSandbox: "item dynamicToolCall", tooltest.Plugin: "item mcpToolCall",
	}
	tooltest.All(t, Tool{Home: home, system: filepath.Join(home, "etc")}, tooltest.Pretend{
		Program: self(t), Helper: []string{self(t), "helper"}, Task: func(scene tooltest.Scene) string { return tasks[scene] }, APIKey: key,
	})
}

func aJob(t *testing.T, task string) (Tool, tool.Job) {
	t.Helper()
	all := aFolder(t)
	job := tool.Job{
		Program: self(t), Helper: []string{self(t), "helper"}, Run: filepath.Base(all), Folder: filepath.Join(all, "ours"),
		Copy: filepath.Join(all, "copies", "one"), Temp: filepath.Join(all, "copies", "one-temp"), Closed: []string{filepath.Join(all, "copies"), filepath.Join(all, "project")},
		Commands: []string{"go test *"}, Instructions: "Be careful.", Task: task, Time: 20 * time.Second, Budget: 10, APIKey: func() string { return key },
	}
	for _, folder := range []string{job.Folder, job.Copy, job.Temp} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return Tool{Home: filepath.Join(all, "codex"), system: filepath.Join(all, "etc")}, job
}

func run(t *testing.T, codex Tool, job tool.Job) (events []tool.Event, end tool.End) {
	t.Helper()
	started, err := tool.Start(codex, job)
	if err != nil {
		t.Fatal(err)
	}
	for e := range started.Events() {
		events = append(events, e)
	}
	return events, started.End()
}

// Whatever Codex says that it loaded must be what we asked for. Otherwise it ends before it gets the task, so
// nothing was paid for, and mostly before it gets the key.
func TestWrongStart(t *testing.T) {
	t.Parallel()
	yes := "yes"
	for name, test := range map[string]struct {
		where  string
		fields object
	}{
		"old":                 {"initialize", object{"userAgent": "x/0.179.9 (Mac OS)"}},
		"no version":          {"initialize", object{"userAgent": nil}},
		"the person's folder": {"initialize", object{"codexHome": "/Users/ana/.codex"}},
		"older sandbox":       {"config", object{"sandbox_mode": "workspace-write"}},
		"another profile":     {"config", object{"default_permissions": ":danger-full-access"}},
		"more permissions":    {"config", object{"permissions": object{"workbench": object{"filesystem": object{":root": "write"}}}}},
		"no permissions":      {"config", object{"permissions": nil}},
		"it asks":             {"config", object{"approval_policy": "on-request"}},
		"web search":          {"config", object{"web_search": "live"}},
		"no proxy":            {"config", object{"features": object{"network_proxy": false}}},
		"another tool":        {"config", object{"mcp_servers": object{"x": object{"command": "x"}}}},
		"a plugin":            {"config", object{"plugins": object{"x@y": object{"enabled": true}}}},
		"another address":     {"config", object{"openai_base_url": "https://example.com"}},
		"the key on the disk": {"config", object{"cli_auth_credentials_store": "file"}},
		"the project's own":   {"layer", object{"name": object{"type": "project", "dotCodexFolder": "/x"}, "config": object{"model": "x"}}},
		"a company's own":     {"layer", object{"name": object{"type": "mdm"}, "config": object{"model": "x"}, "disabledReason": nil}},
		"no layers":           {"config/read", object{"layers": nil}},
		"a company's limits":  {"configRequirements/read", object{"requirements": object{"allowedSandboxModes": nil}}},
		"unclear limits":      {"configRequirements/read", object{"requirements": nil}}, // the field is gone
		"another folder":      {"thread/start", object{"cwd": "/tmp"}},
		"no profile":          {"thread/start", object{"activePermissionProfile": nil}},
		"a wider profile":     {"thread/start", object{"activePermissionProfile": object{"id": "workbench", "extends": ":workspace"}}},
		"sandbox off":         {"thread/start", object{"sandbox": object{"type": "dangerFullAccess"}}},
		"another service":     {"thread/start", object{"modelProvider": "ollama"}},
		"other instructions":  {"thread/start", object{"instructionSources": []string{"/x/AGENTS.md"}}},
		"a faster tier":       {"thread/start", object{"serviceTier": "priority"}},
		"a tier in settings":  {"config", object{"service_tier": "fast"}},
		"no price":            {"thread/start", object{"model": "gpt-unknown"}},
		"no session":          {"thread/start", object{"thread": object{"id": "../../x"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			codex, job := aJob(t, "never")
			changes(t, codex.Home, test.where, test.fields)
			_, end := run(t, codex, job)
			if end.State != tool.Failed || end.Reason != tool.WrongStart || end.Cost != 0 || !end.Known() {
				t.Errorf("%+v", end)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); err == nil {
				t.Error("the agent went on")
			}
		})
	}
	t.Run("a layer that doesn't count", func(t *testing.T) {
		t.Parallel()
		codex, job := aJob(t, "says Hello.")
		changes(t, codex.Home, "layer", object{"name": object{"type": "project"}, "config": object{"model": "x"}, "disabledReason": yes})
		if _, end := run(t, codex, job); end.State != tool.Finished {
			t.Errorf("%+v", end)
		}
	})
}

// Codex gets the key only after our first look, so we look again at the end.
func TestAKeyOnTheDiskIsDeleted(t *testing.T) {
	t.Parallel()
	codex, job := aJob(t, "keeps the key")
	_, end := run(t, codex, job)
	if end.State != tool.Failed || end.Reason != tool.WrongStart || !strings.Contains(end.Detail, "wrote the API key") || strings.Contains(end.Detail, key) {
		t.Errorf("%+v", end)
	}
	if left, _ := filepath.Glob(filepath.Join(codex.Home, "*", "auth.json")); len(left) > 0 {
		t.Error(left)
	}
}

// Codex says nothing about rules in the computer's folder, and one of them can take a command out of the sandbox.
func TestSettingsOfTheComputer(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]tool.Ended{"rules/all.rules": tool.Failed, "requirements.toml": tool.Failed, "": tool.Finished} {
		codex, job := aJob(t, "says Hello.")
		if err := os.Mkdir(codex.system, 0o700); err != nil {
			t.Fatal(err)
		}
		if name != "" {
			writeFile(t, filepath.Join(codex.system, name), "x")
		}
		_, end := run(t, codex, job)
		_, err := os.Stat(filepath.Join(codex.Home, "signed-in"))
		if end.State != want || (err == nil) != (want == tool.Finished) || want == tool.Failed && (end.Reason != tool.WrongStart || end.Cost != 0) {
			t.Errorf("%q: %+v", name, end)
		}
	}
}

// After a turn that failed, nobody knows whether the last request cost something.
func TestTheCostOfAFailedTurn(t *testing.T) {
	t.Parallel()
	codex, job := aJob(t, "fails other")
	if _, end := run(t, codex, job); end.State != tool.Failed || end.Known() || end.Cost != job.Budget {
		t.Errorf("%+v", end)
	}
}

// The count from before is large. With a small limit, it must not stop the run.
func TestTheOldCountStopsNothing(t *testing.T) {
	t.Parallel()
	codex, job := aJob(t, "costs 10000/4000/1000/2000")
	job.GoesOn, job.SessionOf, job.Session, job.Spent, job.Budget = true, tool.Codex, "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d", 3, 0.1
	aSession(t, codex.Home, job.Session)
	if _, end := run(t, codex, job); end.State != tool.Finished || !end.Known() {
		t.Errorf("%+v", end)
	}
}

// While it works, it may do nothing that we didn't expect.
func TestStrangeThings(t *testing.T) {
	t.Parallel()
	for _, task := range []string{"item webSearch", "item collabAgentToolCall", "item somethingNew", "unreadable", "stranger"} {
		t.Run(task, func(t *testing.T) {
			t.Parallel()
			codex, job := aJob(t, task)
			_, end := run(t, codex, job)
			if end.State != tool.Failed || end.Reason != tool.WrongStart || end.Cost != job.Budget {
				t.Errorf("%+v", end)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); err == nil {
				t.Error("the agent went on")
			}
		})
	}
}

// If Codex asks for more after all, the answer is no.
func TestEveryQuestionIsRefused(t *testing.T) {
	t.Parallel()
	for method, want := range map[string]string{
		"item/commandExecution/requestApproval": `"decision":"decline"`, "item/fileChange/requestApproval": `"decision":"decline"`,
		"item/permissions/requestApproval": `"error"`, "item/tool/requestUserInput": `"error"`, "something/new": `"error"`,
	} {
		codex, job := aJob(t, "asks "+method)
		if _, end := run(t, codex, job); end.State != tool.Finished || !strings.Contains(end.Message, want) || !strings.Contains(end.Message, `"id":77`) || strings.Contains(end.Message, "accept") {
			t.Errorf("%s: %+v", method, end)
		}
	}
}

func TestCosts(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		task  string
		spent float64 // before, if it goes on
		cost  float64
		known bool
		all   float64
	}{
		"two requests":    {"costs 10000/4000/1000/2000 10000/4000/1000/2000", 0, 0.081, true, 0.081},
		"goes on":         {"costs 10000/4000/1000/2000", 3, 0.0405, true, 3.0405},
		"nobody knows":    {"costs 10000/4000/1000/2000", -1, 0.0405, true, -1},
		"a long request":  {"costs 100001/0/0/1", 0, 10, false, -1},
		"nothing counted": {"free", 0, 10, false, -1},
		// Codex's count may miss a request here, so nobody knows the cost.
		"tried again":      {"retries", 0, 10, false, -1},
		"a shorter memory": {"shortens", 0, 10, false, -1},
		"another turn":     {"foreign", 0, 10, false, -1}, // a new session has no count from before
		"rerouted":         {"reroutes gpt-6-luna", 0, 0.002025, true, 0.002025},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			codex, job := aJob(t, test.task)
			if test.spent != 0 {
				job.GoesOn, job.SessionOf, job.Session, job.Spent = true, tool.Codex, "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d", test.spent
				aSession(t, codex.Home, job.Session)
			}
			_, end := run(t, codex, job)
			want := map[string]*tool.Tokens{
				"two requests": {Input: 20_000, Cached: 8_000, Output: 4_000}, "goes on": {Input: 10_000, Cached: 4_000, Output: 2_000},
				"nobody knows": {Input: 10_000, Cached: 4_000, Output: 2_000}, "a long request": {Input: 100_001, Output: 1},
				"rerouted": {Input: 10_000, Cached: 4_000, Output: 2_000},
			}[name]
			if (end.Tokens == nil) != (want == nil) || want != nil && *end.Tokens != *want {
				t.Errorf("tokens: %+v", end.Tokens)
			}
			near := func(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }
			if end.State != tool.Finished || !near(end.Cost, test.cost) || end.Known() != test.known || !near(end.Spent, test.all) {
				t.Errorf("%+v", end)
			}
		})
	}
}

// Never silently another model.
func TestTheModel(t *testing.T) {
	t.Parallel()
	codex, job := aJob(t, "reroutes gpt-6-luna")
	job.Model, job.Level = "gpt-6.2-sol", "high"
	if _, end := run(t, codex, job); end.Reason != tool.WrongStart || !strings.Contains(end.Detail, "gpt-6-luna") {
		t.Errorf("%+v", end)
	}
	codex, job = aJob(t, "says Hello.")
	job.Model = "gpt-6.2-sol"
	changes(t, codex.Home, "thread/start", object{"model": "gpt-6-luna"})
	if _, end := run(t, codex, job); end.Reason != tool.WrongStart {
		t.Errorf("%+v", end)
	}
	codex, job = aJob(t, "reroutes gpt-unknown")
	if _, end := run(t, codex, job); end.Reason != tool.WrongStart || end.Cost != job.Budget {
		t.Errorf("%+v", end)
	}
	codex, job = aJob(t, "good")
	if job.Model = "gpt-unknown"; !refuses(codex, job) {
		t.Error("it started with a model that has no price")
	}
}

func refuses(codex Tool, job tool.Job) bool {
	_, err := tool.Start(codex, job)
	return err != nil && !tool.PerhapsStarted(err)
}

// The key goes only over the open connection. It's in no file, no argument and nothing that is set.
func TestTheKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-forgotten-in-the-terminal-0123456789")
	codex, job := aJob(t, "good")
	if _, end := run(t, codex, job); end.State != tool.Finished {
		t.Fatalf("%+v", end)
	}
	if _, err := os.Stat(filepath.Join(codex.Home, "signed-in")); err != nil {
		t.Error("it never got the key")
	}
	filepath.WalkDir(filepath.Dir(job.Folder), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if text, _ := os.ReadFile(path); strings.Contains(string(text), key) || strings.Contains(string(text), "forgotten") {
				t.Errorf("%s has the key", path)
			}
		}
		return nil
	})
	for _, one := range environment(os.Getenv, codex.Home, job.Temp) {
		if strings.Contains(one, "sk-") {
			t.Errorf("Codex gets %s", one)
		}
	}
	job.APIKey = nil
	job.Run += "-2"
	if !refuses(codex, job) {
		t.Error("it started without a key")
	}
	codex, job = aJob(t, "good")
	changes(t, codex.Home, "config/read", object{"layers": nil})
	run(t, codex, job)
	if _, err := os.Stat(filepath.Join(codex.Home, "signed-in")); err == nil {
		t.Error("it got the key before we knew what it loaded")
	}
}

func TestWhatStaysClosed(t *testing.T) {
	t.Parallel()
	codex, job := aJob(t, "good")
	read := filepath.Join(filepath.Dir(job.Folder), "packages")
	writeFile(t, filepath.Join(read, "a.txt"), "a")
	job.Read, job.Websites = []string{read}, []string{"example.com", "*.example.org"}
	home := filepath.Dir(job.Folder)
	settings := work{Job: job, all: codex.Home}.settings(home, func(name string) string { return "the " + name })
	files := settings["permissions"].(table)[profile].(table)["filesystem"].(table)
	for path, want := range map[string]any{
		":minimal": "read", job.Copy: "write", job.Temp: "write", read: "read", filepath.Join(job.Copy, ".git"): "deny", codex.Home: "deny", job.Folder: "deny",
		filepath.Join(home, "Library/Application Support/Workngn Local"): "deny",
		filepath.Join(home, ".ssh"):                                      "deny", filepath.Join(home, ".codex"): "deny", filepath.Join(home, "project"): "deny",
		filepath.Join(home, "copies"): nil, ":root": nil, ":tmpdir": nil, ":slash_tmp": nil, home: nil,
	} {
		if files[path] != want {
			t.Errorf("%s: %v", path, files[path])
		}
	}
	network := settings["permissions"].(table)[profile].(table)["network"].(table)
	if network["enabled"] != true || !same(table{"example.com": "allow", "*.example.org": "allow"}, network["domains"], true) {
		t.Errorf("%v", network)
	}
	if _, there := settings["sandbox_mode"]; there {
		t.Error("with sandbox_mode, our permissions don't count")
	}
	job.Websites = nil
	if network := (work{Job: job, all: codex.Home}.settings(home, os.Getenv))["permissions"].(table)[profile].(table)["network"].(table); network["enabled"] != false {
		t.Errorf("%v", network)
	}
	for name, change := range map[string]func(*Tool, *tool.Job){
		"Codex's folder can be read": func(_ *Tool, job *tool.Job) { job.Read = []string{codex.Home} },
		"Codex's folder in the copy": func(codex *Tool, job *tool.Job) { codex.Home = filepath.Join(job.Copy, "codex") },
		"a folder of keys":           func(_ *Tool, job *tool.Job) { job.Read = []string{job.Folder} },
		"skills":                     func(_ *Tool, job *tool.Job) { job.Skills = read },
		"a level that is a setting":  func(_ *Tool, job *tool.Job) { job.Level = `high"` },
		"a run that is a path":       func(_ *Tool, job *tool.Job) { job.Run = "../x" },
		"a session that isn't here": func(_ *Tool, job *tool.Job) {
			job.GoesOn, job.SessionOf, job.Session = true, tool.Codex, "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d"
		},
	} {
		codex, job := codex, job
		if change(&codex, &job); !refuses(codex, job) {
			t.Errorf("%s: it started", name)
		}
	}
}

func TestRemembers(t *testing.T) {
	t.Parallel()
	home := aFolder(t)
	const session = "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d"
	aSession(t, home, session)
	for id, want := range map[string]bool{session: true, "0199a213-81c0-7800-8aa1-bbab2a035a53": false, "*": false, "../x": false, "": false} {
		if got := (Tool{Home: home}).Remembers(id); got != want {
			t.Errorf("%q: %v", id, got)
		}
	}
}

func TestLook(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		path string
		err  error
		want tool.State
	}{"there": {self(t), nil, tool.Ready}, "missing": {"", exec.ErrNotFound, tool.Missing}, "another program": {"/bin/echo", nil, tool.Unclear}} {
		found := Tool{Helper: []string{self(t), "helper"}, Home: aFolder(t), Find: func(string) (string, error) { return test.path, test.err }}.Look(t.Context())
		if found.State != test.want {
			t.Errorf("%s: %+v", name, found)
		}
	}
}

func TestATaskStaysAText(t *testing.T) {
	t.Parallel()
	codex, job := aJob(t, "says \"}\n{\"method\":\"config/value/write\"} @/etc/hosts $skill /quit")
	_, end := run(t, codex, job)
	if end.State != tool.Finished || !strings.Contains(end.Message, "@/etc/hosts") {
		t.Errorf("%+v", end)
	}
}

func TestLines(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		kind, diff string
		want       [2]int
	}{{"update", "@@ -1 +1,2 @@\n-a\n+b\n+c\n", [2]int{2, 1}}, {"add", "a\nb\n", [2]int{2, 0}}, {"delete", "a", [2]int{0, 1}}, {"add", "", [2]int{0, 0}}} {
		if added, removed := countLines(test.kind, test.diff); !slices.Equal([]int{added, removed}, test.want[:]) {
			t.Errorf("%q: %d %d", test.diff, added, removed)
		}
	}
}

func TestDesktopBrowserStreams(t *testing.T) {
	home := aFolder(t)
	out, err := exec.CommandContext(t.Context(), self(t), "quiet-check", home).CombinedOutput()
	if err != nil || len(out) != 0 || !privateLogin(home) {
		t.Fatal("unexpected output or missing sign-in", err)
	}
}

func TestCodexLookBeforeSignIn(t *testing.T) {
	home := filepath.Join(aFolder(t), "new")
	c := Tool{Helper: []string{self(t), "helper"}, Home: home, Find: func(string) (string, error) { return self(t), nil }}
	if c.Look(t.Context()).State != tool.Ready {
		t.Fatal("version check failed")
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("version check created the future sign-in folder")
	}
}
