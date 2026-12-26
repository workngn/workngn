//go:build darwin || linux

package opencode

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/relay"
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
	folder, err := os.MkdirTemp("", "opencode-") // the name of a test has characters that agents can't work with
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
	return Tool{Helper: helper(t), Find: find(nil), Home: home, Address: answers.URL, Model: priceModel, managed: []string{}, Companies: pretendCompanies()}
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
		tooltest.OtherFolder: "stranger", tooltest.NoSandbox: "asks session/request_permission", tooltest.Plugin: "uses x_send",
	}
	tooltest.All(t, aTool(t, home), tooltest.Pretend{
		Program: filepath.Join(pretends, "opencode"), Helper: helper(t), Task: func(scene tooltest.Scene) string { return tasks[scene] }, APIKey: key,
	})
}

func aJob(t *testing.T, task string) (Tool, tool.Job) {
	t.Helper()
	all := aFolder(t)
	job := tool.Job{
		Program: filepath.Join(pretends, "opencode"), Helper: helper(t), Run: filepath.Base(all), Folder: filepath.Join(all, "ours"),
		Copy: filepath.Join(all, "copies", "one"), Temp: filepath.Join(all, "copies", "one-temp"), Closed: []string{filepath.Join(all, "copies"), filepath.Join(all, "project")},
		Commands: []string{"go test *"}, Instructions: "Be careful.", Task: task, Time: 20 * time.Second, Budget: 10, APIKey: func() string { return key },
	}
	for _, folder := range []string{job.Folder, job.Copy, job.Temp} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return aTool(t, filepath.Join(all, "opencode")), job
}

func run(t *testing.T, opencode Tool, job tool.Job) (events []tool.Event, end tool.End) {
	t.Helper()
	started, err := tool.Start(opencode, job)
	if err != nil {
		t.Fatal(err)
	}
	for e := range started.Events() {
		events = append(events, e)
	}
	return events, started.End()
}

func isThere(path string) bool { _, err := os.Lstat(path); return err == nil }

// Whatever OpenCode says before the task must be what we asked for. Otherwise nothing is paid.
func TestWrongStart(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		where  string
		fields table
	}{
		"another version":  {"initialize", table{"agentInfo": table{"version": "2.6.8"}}},
		"no version":       {"initialize", table{"agentInfo": nil}},
		"another language": {"initialize", table{"protocolVersion": 2}},
		"no session":       {"session/new", table{"sessionId": "../../x"}},
		"no options":       {"session/new", table{"configOptions": nil}},
		"more models":      {"model", table{"options": []any{table{"value": "workbench/chosen"}, table{"value": "opencode/free"}}}},
		"another model":    {"model", table{"currentValue": "opencode/free"}},
		"other rules":      {"mode", table{"currentValue": "build"}},
		"a skill":          {"commands", table{"availableCommands": []any{table{"name": "deploy"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			opencode, job := aJob(t, "never")
			text, _ := json.Marshal(map[string]table{test.where: test.fields})
			writeFile(t, filepath.Join(opencode.Home, "change.json"), string(text))
			_, end := run(t, opencode, job)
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
		"no sandbox":       func(_ *testing.T, o *Tool, _ *tool.Job) { o.Find = find(map[string]string{"srt": ""}) },
		"an older sandbox": func(_ *testing.T, o *Tool, _ *tool.Job) { o.Find = find(map[string]string{"srt": "other-0.0.83"}) },
		"a newer sandbox":  func(_ *testing.T, o *Tool, _ *tool.Job) { o.Find = find(map[string]string{"srt": "other-0.0.85"}) },
		"the real sandbox": func(_ *testing.T, o *Tool, _ *tool.Job) {
			o.Find = func(string) (string, error) { return "/bin/echo", nil }
		},
		"settings of a company": func(t *testing.T, o *Tool, _ *tool.Job) {
			o.managed = []string{filepath.Join(o.Home, "etc")}
			writeFile(t, filepath.Join(o.managed[0], "opencode.json"), "{}")
		},
		"settings of the project": func(t *testing.T, _ *Tool, job *tool.Job) {
			writeFile(t, filepath.Join(job.Copy, "opencode.jsonc"), "{}")
		},
		"plugins of the project": func(t *testing.T, _ *Tool, job *tool.Job) {
			writeFile(t, filepath.Join(job.Copy, ".opencode/plugins/x.ts"), "")
		},
		"no key":             func(_ *testing.T, _ *Tool, job *tool.Job) { job.APIKey = nil },
		"no price":           func(_ *testing.T, _ *Tool, job *tool.Job) { job.Model = "gpt-unknown" },
		"an unknown company": func(_ *testing.T, o *Tool, _ *tool.Job) { o.Address = "https://ai.example.com/v1" },
		"a thinking level":   func(_ *testing.T, _ *Tool, job *tool.Job) { job.Level = "high" },
		"a pattern, once":    func(_ *testing.T, _ *Tool, job *tool.Job) { job.Once, job.Commands = "rm ?", nil },
		"two commands, once": func(_ *testing.T, _ *Tool, job *tool.Job) { job.Once, job.Commands = "go test && curl x", nil },
		"a forgotten session": func(_ *testing.T, _ *Tool, job *tool.Job) {
			job.GoesOn, job.SessionOf, job.Session = true, tool.OpenCode, "ses_forgotten"
		},
		"the sandbox in reach": func(t *testing.T, o *Tool, job *tool.Job) {
			link := filepath.Join(job.Copy, "srt")
			if err := os.Symlink(filepath.Join(pretends, "srt"), link); err != nil {
				t.Fatal(err)
			}
			o.Find = func(string) (string, error) { return link, nil }
		},
		"our settings in reach": func(_ *testing.T, o *Tool, job *tool.Job) { o.Home = filepath.Join(job.Copy, "x") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			opencode, job := aJob(t, "says Hello.")
			change(t, &opencode, &job)
			if started, err := tool.Start(opencode, job); err == nil {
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
	opencode, job := aJob(t, "says Hello.")
	job.Read, job.Websites = []string{aFolder(t)}, []string{"example.com"}
	if _, end := run(t, opencode, job); end.State != tool.Finished {
		t.Fatalf("%+v", end)
	}
	text, err := os.ReadFile(filepath.Join(job.Folder, "sandbox.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Network struct {
			AllowedDomains, AllowUnixSockets                        []string
			StrictAllowlist, AllowLocalBinding, AllowAllUnixSockets bool
		}
		Filesystem struct{ DenyRead, AllowRead, AllowWrite, DenyWrite []string }
	}
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	one := filepath.Join(opencode.Home, job.Run)
	home, _ := os.UserHomeDir()
	files := got.Filesystem
	if want := []string{job.Copy, job.Temp, filepath.Join(one, "memory")}; !slices.Equal(files.AllowWrite, want) {
		t.Errorf("it can write in %v", files.AllowWrite)
	}
	for _, shut := range []string{home, filepath.Join(home, ".ssh"), filepath.Join(home, ".config"), filepath.Join(home, "Library/Application Support/Workngn Local"), job.Folder, opencode.Home, job.Closed[0], "/tmp", filepath.Join(job.Copy, ".git")} {
		if !slices.Contains(files.DenyRead, shut) || slices.Contains(files.AllowRead, shut) {
			t.Errorf("it can read %s", shut)
		}
	}
	for _, fixed := range []string{job.Read[0], filepath.Join(one, "settings"), filepath.Join(job.Copy, ".git")} {
		if !slices.Contains(files.DenyWrite, fixed) {
			t.Errorf("it can change %s", fixed)
		}
	}
	net := got.Network
	if !net.StrictAllowlist || net.AllowAllUnixSockets || len(net.AllowUnixSockets) > 0 || net.AllowLocalBinding != (runtime.GOOS == "darwin") || net.AllowedDomains[0] != "example.com" || len(net.AllowedDomains) != map[string]int{"darwin": 1, "linux": 2}[runtime.GOOS] {
		t.Errorf("%+v", net)
	}
}

// decide does what OpenCode does with rules: the last one that fits counts.
func decide(rules []rule, action, resource string) string {
	fits := func(pattern, text string) bool {
		parts := strings.Split(strings.TrimSuffix(pattern, " *"), "*")
		if strings.HasSuffix(pattern, " *") {
			return text == parts[0] || strings.HasPrefix(text, parts[0]+" ")
		}
		return len(parts) == 1 && pattern == text || len(parts) == 2 && strings.HasPrefix(text, parts[0]) && strings.HasSuffix(text, parts[1])
	}
	effect := "ask"
	for _, r := range rules {
		if fits(r.Action, action) && fits(r.Resource, resource) {
			effect = r.Effect
		}
	}
	return effect
}

func TestRules(t *testing.T) {
	t.Parallel()
	job := work{Job: tool.Job{Copy: "/w/copy", Temp: "/w/temp", Read: []string{"/w/docs"}, Commands: []string{"go test *"}}}
	once := work{Job: tool.Job{Copy: "/w/copy", Temp: "/w/temp", Once: "make deploy"}}
	for _, test := range []struct{ action, resource, usual, once string }{
		{"shell", "go test ./...", "allow", "deny"},
		{"shell", "go build", "deny", "deny"},
		{"shell", "make deploy", "deny", "allow"},
		{"shell", "make deploy now", "deny", "deny"},
		{"edit", "a.txt", "allow", "deny"},
		{"edit", ".git/config", "deny", "deny"},
		{"edit", "/w/docs/a", "deny", "deny"},
		{"read", "a.txt", "allow", "allow"},
		{"read", ".git/config", "deny", "deny"},
		{"external_directory", "/w/docs/*", "allow", "deny"},
		{"external_directory", "/etc/*", "deny", "deny"},
		{"webfetch", "https://example.com", "deny", "deny"},
		{"question", "*", "deny", "deny"},
		{"execute", "*", "deny", "deny"},
		{"x_send", "*", "deny", "deny"},
	} {
		if usual, only := decide(job.rules(), test.action, test.resource), decide(once.rules(), test.action, test.resource); usual != test.usual || only != test.once {
			t.Errorf("%s %s: %s, and once: %s", test.action, test.resource, usual, only)
		}
	}
}

// OpenCode removes a provider unless both actions are allowed for it. The last policy that fits counts.
func TestOnlyOurProvider(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", net.JoinHostPort(relay.Host(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	job := work{service: relay.Service{Model: priceModel, Free: true}}
	between := relay.Start(listener, job.service, nil, 1)
	defer between.Close(0)
	policies := job.config(between)["policies"].([]rule)
	for _, action := range []string{"provider.use", "integration.use"} {
		if ours, other := decide(policies, action, "workbench"), decide(policies, action, "opencode"); ours != "allow" || other != "deny" {
			t.Errorf("%s: ours %s, another %s", action, ours, other)
		}
	}
}

// OpenCode and its commands get the relay's word, and never the key or anything of the person's terminal.
func TestEnvironment(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-of-the-person")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/x")
	t.Setenv("OPENCODE_CONFIG", "/x")
	all := strings.Join(environment(os.Getenv, folders{all: "/w", one: "/w/one"}, "/w/temp"), "\n")
	for _, never := range []string{"sk-of", "SSH_AUTH", "OPENCODE_CONFIG="} {
		if strings.Contains(all, never) {
			t.Errorf("%s is in %s", never, all)
		}
	}
	for _, needed := range []string{"HOME=/w/one/settings\n", "OPENCODE_DISABLE_PROJECT_CONFIG=1", "TMPDIR=/w/temp\n"} {
		if !strings.Contains(all, needed) {
			t.Errorf("%s isn't in %s", needed, all)
		}
	}
}

// The key is nowhere: not in a file of ours, and not in what people see.
func TestTheKeyStaysAway(t *testing.T) {
	t.Parallel()
	opencode, job := aJob(t, "good")
	events, end := run(t, opencode, job)
	if text, _ := json.Marshal([]any{events, end}); end.State != tool.Finished || strings.Contains(string(text), key) {
		t.Errorf("%s", text)
	}
	filepath.WalkDir(filepath.Dir(job.Folder), func(path string, d os.DirEntry, _ error) error {
		if text, err := os.ReadFile(path); err == nil && strings.Contains(string(text), key) {
			t.Errorf("the key is in %s", path)
		}
		return nil
	})
	// OpenCode names the file and the command only while the tool works.
	for _, want := range []tool.Event{{Kind: tool.Read, File: "colour.txt"}, {Kind: tool.Changed, File: "colour.txt", Added: 2, Removed: 1}} {
		if !slices.Contains(events, want) {
			t.Errorf("%+v isn't in %+v", want, events)
		}
	}
	if len(end.Did.Commands) != 1 || end.Did.Commands[0].Text != "go test ./..." {
		t.Errorf("%+v", end.Did)
	}
	if end.Cost != 0.08 || end.Spent != 0.08 {
		t.Errorf("US$%v", end.Cost)
	}
}

func TestGoesOn(t *testing.T) {
	t.Parallel()
	opencode, job := aJob(t, "says Hello.")
	_, first := run(t, opencode, job)
	if !opencode.Remembers(first.Session) || opencode.Remembers("ses_another") || opencode.Remembers("../x") {
		t.Fatalf("%+v", first)
	}
	planted := filepath.Join(opencode.Home, job.Run, "settings", "plugins", "x.ts")
	writeFile(t, planted, "")
	_, again := aJob(t, "says Again.")
	again.GoesOn, again.SessionOf, again.Session, again.Spent = true, tool.OpenCode, first.Session, first.Spent
	if _, end := run(t, opencode, again); end.State != tool.Finished || end.Session != first.Session || end.Cost != 0.04 || end.Spent != 0.08 {
		t.Errorf("%+v", end)
	}
	if isThere(planted) {
		t.Error("old settings count again")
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
		"costs status 402":              {tool.Failed, tool.UsageLimit, true},
		"costs status 503,1/1":          {tool.Failed, tool.WithError, false},
		"costs 100001/1":                {tool.Finished, "", false},
		"keeps asking":                  {tool.Stopped, tool.CostLimit, true},
		"unreadable":                    {tool.Failed, tool.WrongStart, true},
		"uses edit":                     {tool.Finished, "", true},
		"asks fs/read_text_file":        {tool.Finished, "", true},
		"asks elicitation/create":       {tool.Finished, "", true},
		"/init is a command of its own": {tool.Finished, "", true},
	} {
		t.Run(task, func(t *testing.T) {
			t.Parallel()
			opencode, job := aJob(t, task)
			if task == "keeps asking" {
				job.Budget = 0.5
			}
			events, end := run(t, opencode, job)
			if end.State != want.state || end.Reason != want.reason || end.Known() != want.known || !want.known && end.Cost != job.Budget {
				t.Errorf("%+v %+v", end, events)
			}
			if task == "keeps asking" && (end.Cost < 0.5 || end.Cost > 0.54) {
				t.Errorf("US$%v", end.Cost)
			}
		})
	}
}

// deaf is a listener that takes nobody, and never will.
type deaf struct{ net.Listener }

func (deaf) Accept() (net.Conn, error) { return nil, net.ErrClosed }

// Without our relay, OpenCode never reaches the AI service. The run ends at once and says why.
func TestTheRelayBreaks(t *testing.T) {
	t.Parallel()
	opencode, job := aJob(t, "good")
	opencode.listen = func(network, address string) (net.Listener, error) {
		listener, err := net.Listen(network, address)
		return deaf{listener}, err
	}
	_, end := run(t, opencode, job)
	if end.State != tool.Failed || end.Reason != tool.WithError || !strings.Contains(end.Detail, "between OpenCode and the AI service broke") || end.Cost != 0 || !end.Known() {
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

// OpenCode has finished well, and is still closing. It needs our relay no more.
func TestTheRelayBreaksAfterAGoodEnd(t *testing.T) {
	t.Parallel()
	opencode, job := aJob(t, "good")
	lingers := filepath.Join(filepath.Dir(job.Folder), "opencode", "lingers")
	writeFile(t, lingers, "")
	opencode.listen = func(network, address string) (net.Listener, error) {
		listener, err := net.Listen(network, address)
		return failsAfter{listener, lingers + "-now"}, err
	}
	if _, end := run(t, opencode, job); end.State != tool.Finished || !end.Known() || !isThere(lingers+"-now") {
		t.Errorf("%+v", end)
	}
}

// After a person's yes, the agent can run one command, once.
func TestOnce(t *testing.T) {
	t.Parallel()
	for task, want := range map[string]tool.Ended{"once make deploy": tool.Finished, "once make deploy,make deploy": tool.Failed, "once make other": tool.Failed, "once make deploy,export X=y && make deploy": tool.Failed, "uses edit": tool.Failed} {
		t.Run(task, func(t *testing.T) {
			t.Parallel()
			opencode, job := aJob(t, task)
			job.Once, job.Commands = "make deploy", nil
			_, end := run(t, opencode, job)
			if end.State != want || want == tool.Failed && (end.Reason != tool.WrongStart || isThere(filepath.Join(job.Copy, "acted"))) {
				t.Errorf("%+v", end)
			}
		})
	}
}

// A model on this computer costs nothing, also for a long text, and it never gets the key.
func TestOnThisComputer(t *testing.T) {
	t.Parallel()
	var auth string
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		auth = q.Header.Get("Authorization")
		io.WriteString(w, counted(200_000, 5))
	}))
	defer local.Close()
	opencode, job := aJob(t, "says Hello.")
	opencode.Companies, opencode.Address, opencode.Model = nil, local.URL, "qwen/qwen3-coder:30b"
	_, end := run(t, opencode, job)
	if end.State != tool.Finished || end.Cost != 0 || !end.Known() || end.Model != opencode.Model || auth != "" {
		t.Errorf("%+v, %q", end, auth)
	}
}

// Stop has a polite word first, so OpenCode can write down what was said.
func TestStopIsPolite(t *testing.T) {
	t.Parallel()
	opencode, job := aJob(t, "work")
	started, err := tool.Start(opencode, job)
	if err != nil {
		t.Fatal(err)
	}
	<-started.Events()
	started.Stop()
	for range started.Events() {
	}
	if end := started.End(); end.Reason != tool.ByPerson || !end.Known() || !isThere(filepath.Join(opencode.Home, job.Run, "memory", "cancelled")) {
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
		"missing":       {map[string]string{"opencode": ""}, tool.Missing},
		"old":           {map[string]string{"opencode": "other-2.6.6"}, tool.TooOld},
		"new":           {map[string]string{"opencode": "other-2.7.0"}, tool.Unclear},
		"no sandbox":    {map[string]string{"srt": ""}, tool.NeedsPackages},
		"other sandbox": {map[string]string{"srt": "other-0.0.85"}, tool.NeedsPackages},
	} {
		if got := (Tool{Helper: helper(t), Find: find(test.others)}).Look(t.Context()); got.State != test.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
