//go:build darwin || linux

package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/process"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/tool"
)

func self(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func folder(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// pretendJob is a run of the pretend Claude Code.
func pretendJob(t *testing.T, task string) tool.Job {
	t.Helper()
	all := folder(t)
	job := tool.Job{
		Program: self(t), Helper: []string{self(t), "helper"},
		Run: "run-" + filepath.Base(filepath.Dir(all)), Session: "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d",
		Folder: filepath.Join(all, "ours"), Copy: filepath.Join(all, "copies", "one"), Temp: filepath.Join(all, "copies", "one-temp"),
		Closed:   []string{filepath.Join(all, "project"), filepath.Join(all, "copies")},
		Commands: []string{"go test *"}, Instructions: "Be careful.", Task: task,
		Time: 2 * time.Minute, Budget: 10,
	}
	for _, path := range []string{job.Folder, job.Copy, job.Temp} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return job
}

func start(t *testing.T, job tool.Job) tool.Run {
	t.Helper()
	r, err := tool.Start(Tool{}, job)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.Stop()
		for range r.Events() {
		}
		r.End()
	})
	return r
}

func play(t *testing.T, job tool.Job) ([]tool.Event, tool.End) {
	t.Helper()
	r := start(t, job)
	var events []tool.Event
	for e := range r.Events() {
		events = append(events, e)
	}
	return events, r.End()
}

// No test anywhere may start the real program, also when it's installed. The guard looks at the file
// itself, so another name or a link doesn't help.
func TestNeverTheRealOne(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/bin/echo", "claude", "", "/nowhere/claude"} {
		job := pretendJob(t, "good")
		job.Program = path
		if _, err := tool.Start(Tool{}, job); err == nil {
			t.Errorf("Start accepted %q", path)
		}
		if _, err := ready(t.Context(), []string{self(t), "helper"}, path); err == nil {
			t.Errorf("Ready accepted %q", path)
		}
		if _, err := os.Stat(tool.RecordPath(job.Folder)); err == nil {
			t.Errorf("%q got as far as the record", path)
		}
	}
	link := filepath.Join(folder(t), "claude")
	if err := os.Symlink("/bin/echo", link); err != nil {
		t.Fatal(err)
	}
	if _, err := ready(t.Context(), []string{self(t), "helper"}, link); !errors.Is(err, tool.ErrNotTheRealOne) {
		t.Errorf("a link: %v", err)
	}
	// It isn't broken, so nobody should be sent to check it again.
	if found := (Tool{Helper: []string{self(t), "helper"}, Find: func(string) (string, error) { return link, nil }}).Look(t.Context()); System() == nil && found.State != tool.OnlyFound {
		t.Errorf("the check says %+v", found)
	}
}

func TestReady(t *testing.T) {
	t.Parallel()
	all := folder(t)
	for name, want := range map[string]string{"claude": "", "old": "too old", "stranger": "doesn't look like", "broken": "doesn't start"} {
		path := filepath.Join(all, name)
		if err := os.Symlink(self(t), path); err != nil {
			t.Fatal(err)
		}
		version, err := ready(t.Context(), []string{self(t), "helper"}, path)
		if want == "" && (err != nil || version != "2.1.400") || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %q, %v", name, version, err)
		}
	}
	if _, err := ready(t.Context(), []string{self(t), "helper"}, filepath.Join(all, "old")); !errors.Is(err, errTooOld) {
		t.Errorf("an old one: %v", err)
	}
	missing := func(string) (string, error) { return "", errors.New("missing") }
	there := func(string) (string, error) { return "/somewhere", nil }
	works, blocked := func() error { return nil }, func() error { return programs.ErrBlocked }
	if system("darwin", missing, blocked) != nil || !errors.Is(system("linux", missing, works), errNeedsPackages) || !errors.Is(system("windows", missing, works), process.ErrNotHere) ||
		system("linux", there, works) != nil || !errors.Is(system("linux", there, blocked), programs.ErrBlocked) {
		t.Error("the check of the system is wrong")
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]bool{"2.1.358": false, "2.1.359": false, "2.1.1000": false, "2.2.0": false, "3.0.0": false,
		"2.1.357": true, "2.1.99": true, "2.0.999": true, "1.9.9": true, "": true, "new": true, "2.1.358-beta": false} {
		if tool.Older(version, OldestVersion) != want {
			t.Errorf("%q: %v", version, !want)
		}
	}
}

func TestGoodRun(t *testing.T) {
	t.Parallel()
	r := start(t, pretendJob(t, "good"))
	var events []tool.Event
	for e := range r.Events() {
		events = append(events, e)
	}
	end := r.End()
	want := []tool.Event{
		{Kind: tool.Said, Text: "I'll look first."},
		{Kind: tool.Read, File: "colour.txt"},
		{Kind: tool.Changed, File: "colour.txt", Added: 2, Removed: 1},
		{Kind: tool.Changed, File: "new.txt", Added: 2},
		{Kind: tool.Ran, Text: "go test ./..."},
		{Kind: tool.Output, Text: "ok"},
		{Kind: tool.Ran, Text: "curl https://example.com"},
		{Kind: tool.Note, Text: "The agent asked to run this outside the sandbox. That is switched off."},
		{Kind: tool.Refused, Text: "curl https://example.com"},
		{Kind: tool.Refused, Text: "read", File: "/etc/secret"},
		{Kind: tool.Ran, Text: "go test ./..."},
		{Kind: tool.Output, Text: "FAIL", Failed: true},
		{Kind: tool.Note, Text: "Claude Code sent something new that Workngn doesn't know. It isn't shown here."},
		{Kind: tool.Said, Text: "All done."},
	}
	if !slices.Equal(events, want) {
		t.Errorf("events:\n%+v\nwant:\n%+v", events, want)
	}
	if end.State != tool.Finished || end.Reason != "" || end.Message != "Done." || end.Cost != 0.25 || !end.Known() ||
		end.Turns != 2 || end.Version != "2.1.400" || end.Model != "pretend-1" {
		t.Errorf("end: %+v", end)
	}
	// The refused command didn't run. The same one twice counts as it ended the last time.
	if did := end.Did; did.Ran != 2 || did.ChangedAfter || !slices.Equal(did.Commands, []tool.Command{{Text: "go test ./...", Failed: true}}) {
		t.Errorf("it did: %+v", did)
	}
}

// A first message that differs in anything ends the run before the agent acts.
func TestWrongFirstMessage(t *testing.T) {
	t.Parallel()
	for name, first := range map[string]string{
		"more tools":         `{"tools":["Bash","Read","Edit","Write","WebFetch"]}`,
		"fewer tools":        `{"tools":["Bash","Read","Edit"]}`,
		"a tool twice":       `{"tools":["Bash","Read","Edit","Edit"]}`,
		"a tool server":      `{"mcp_servers":[{"name":"x"}]}`,
		"a skill":            `{"skills":["x"]}`,
		"a plugin":           `{"plugins":[{"name":"x","path":"/x","source":"x@market"}]}`,
		"a false plugin":     `{"plugins":[{"name":"x","path":"/x","source":"x@builtin"}]}`,
		"another folder":     `{"cwd":"/"}`,
		"more folders":       `{"additional_directories":["/"]}`,
		"another mode":       `{"permissionMode":"bypassPermissions"}`,
		"a mode for changes": `{"permissionMode":"acceptEdits"}`,
		"a mode that judges": `{"permissionMode":"auto"}`,
		"a mode for plans":   `{"permissionMode":"plan"}`,
		"no mode":            `{"permissionMode":null}`,
		"no sandbox":         `{"sandbox_enabled":false}`,
		"sandbox not named":  `{"sandbox_enabled":null}`,
		"another session":    `{"session_id":"x"}`,
		"an old version":     `{"claude_code_version":"2.1.357"}`,
		"no version":         `{"claude_code_version":null}`,
		"an API key":         `{"apiKeySource":"ANTHROPIC_API_KEY"}`,
		"the wrong type":     `{"tools":"all"}`,
		"another capital":    `{"tools":["bash","Read","Edit","Write"]}`,
		"a mode in capitals": `{"permissionMode":"DontAsk"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := pretendJob(t, "first "+first)
			_, end := play(t, job)
			if end.State != tool.Failed || end.Reason != tool.WrongStart {
				t.Errorf("end: %+v", end)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); err == nil {
				t.Error("the agent acted")
			}
		})
	}
	for _, scenario := range []string{"early", "strange", "straight-to-the-end"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			job := pretendJob(t, scenario)
			_, end := play(t, job)
			if end.State != tool.Failed || end.Reason != tool.WrongStart {
				t.Errorf("end: %+v", end)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); err == nil {
				t.Error("the agent acted")
			}
		})
	}
}

func TestHowItEnds(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		task   string
		state  tool.Ended
		reason tool.Reason
		detail string
		cost   float64
		known  bool
	}{
		"well":                       {`result {}`, tool.Finished, "", "", 0.25, true},
		"an error named success":     {`result {"is_error":true,"result":"It broke"}`, tool.Failed, tool.WithError, "It broke", 0.25, true},
		"no error mark":              {`result {"is_error":null}`, tool.Failed, tool.WithError, "Done.", 0.25, true},
		"another subtype":            {`result {"subtype":"error_max_turns"}`, tool.Failed, tool.WithError, "", 0.25, true},
		"well, but a bad exit":       {`result {"exit":3}`, tool.Failed, tool.WithError, "", 0.25, true},
		"the budget":                 {`result {"subtype":"error_max_budget_usd","is_error":true,"total_cost_usd":10.4,"exit":1}`, tool.Stopped, tool.CostLimit, "", 10.4, true},
		"no cost":                    {`result {"total_cost_usd":null}`, tool.Finished, "", "", 10, false},
		"a cost below nothing":       {`result {"total_cost_usd":-5}`, tool.Finished, "", "", 10, false},
		"a cost as text":             {`result {"total_cost_usd":"0.01"}`, tool.Finished, "", "", 10, false},
		"a cost of nothing":          {`result {"total_cost_usd":0}`, tool.Finished, "", "", 10, false},
		"a cost above the budget":    {`result {"total_cost_usd":12}`, tool.Finished, "", "", 12, true},
		"a cost that shrinks":        {`costs 3 0.5`, tool.Finished, "", "", 3, true},
		"a cost too big to read":     {`costs 1e999`, tool.Finished, "", "", 10, false},
		"a cost that disappears":     {`costs 12 null`, tool.Finished, "", "", 12, false},
		"signed out":                 {`api-error authentication_failed`, tool.Failed, tool.SignedOut, "Not logged in", 0, true},
		"the subscription is used":   {`api-error rate_limit`, tool.Failed, tool.UsageLimit, "Not logged in", 0, true},
		"another error of Anthropic": {`api-error server_error`, tool.Failed, tool.WithError, "Not logged in", 0, true},
		"no result":                  {`no-result`, tool.Failed, tool.NoResult, "it crashed in ~", 10, false},
		"no message at all":          {`silent`, tool.Failed, tool.NoResult, "sandbox required", 10, false},
		"half a result":              {`half`, tool.Failed, tool.NoResult, "", 10, false},
		"it doesn't go":              {`lingers`, tool.Finished, "", "", 0.25, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, end := play(t, pretendJob(t, test.task))
			if end.State != test.state || end.Reason != test.reason || !strings.Contains(end.Detail, test.detail) ||
				end.Cost != test.cost || end.Known() != test.known {
				t.Errorf("end: %+v", end)
			}
			if home, _ := os.UserHomeDir(); strings.Contains(end.Detail, home) {
				t.Errorf("the home folder is in %q", end.Detail)
			}
		})
	}
}

// Claude Code counts the earlier runs of a session too, and we don't.
func TestTheCostOfAFollowUpRun(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		before      float64
		task        string
		cost, spent float64
		known       bool
	}{
		"as usual":                   {2, `result {"total_cost_usd":2.5}`, 0.5, 2.5, true},
		"nobody knows the earlier":   {-1, `result {"total_cost_usd":2.5}`, 2.5, 2.5, true},
		"less than the earlier":      {2, `result {"total_cost_usd":1}`, 1, 1, true},
		"nothing although it worked": {2, `result {"total_cost_usd":2}`, 10, -1, false},
		"no cost":                    {2, `result {"total_cost_usd":null}`, 10, -1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := pretendJob(t, test.task)
			job.GoesOn, job.SessionOf, job.Spent = true, tool.Claude, test.before
			if _, end := play(t, job); end.State != tool.Finished || end.Cost != test.cost || end.Spent != test.spent || end.Known() != test.known {
				t.Errorf("%+v", end)
			}
		})
	}
}

func TestGarbage(t *testing.T) {
	t.Parallel()
	events, end := play(t, pretendJob(t, "garbage"))
	if end.State != tool.Finished || len(events) != 1 || events[0].Kind != tool.Note {
		t.Errorf("events %+v, end %+v", events, end)
	}
}

func TestCost(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"0": true, "1.5": true, "-0.01": false, "null": false, "": false, `"1"`: false, "1e999": false, "[]": false} {
		if _, known := (result{Cost: json.RawMessage(text)}).cost(); known != want {
			t.Errorf("%q: known %v", text, known)
		}
	}
}

func TestHugeOutput(t *testing.T) {
	t.Parallel()
	events, end := play(t, pretendJob(t, "huge"))
	if end.State != tool.Finished || len(events) != 202 {
		t.Fatalf("%d events, it ended as %s, %s", len(events), end.State, end.Reason)
	}
	for _, e := range events[1:] {
		if len(e.Text) > 32<<10 || !e.Cut {
			t.Fatalf("%d bytes, cut: %v", len(e.Text), e.Cut)
		}
	}
	if text := events[1].Text; !strings.HasSuffix(text, "é line\nthe end") || strings.Contains(text, "\uFFFD") {
		t.Errorf("the end is missing: %q", text[len(text)-40:])
	}
}

// pids reads the two numbers that the pretend agent says.
func pids(t *testing.T, e tool.Event) (all []int) {
	t.Helper()
	for field := range strings.FieldsSeq(e.Text) {
		var pid int
		if _, err := fmt.Sscan(field, &pid); err != nil {
			t.Fatalf("no number in %+v", e)
		}
		all = append(all, pid)
	}
	return all
}

func gone(t *testing.T, all []int) {
	t.Helper()
	for _, pid := range all {
		// An ended program keeps its number for a moment, until the system takes note.
		for deadline := time.Now().Add(20 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("process %d still runs", pid)
				break
			}
		}
	}
}

func TestStop(t *testing.T) {
	t.Parallel()
	for _, task := range []string{"work", "stubborn"} {
		t.Run(task, func(t *testing.T) {
			t.Parallel()
			r := start(t, pretendJob(t, task))
			running := pids(t, <-r.Events())
			r.Stop()
			r.Stop()
			for range r.Events() {
			}
			end := r.End()
			if end.State != tool.Stopped || end.Reason != tool.ByPerson || end.Known() == (task == "stubborn") {
				t.Errorf("end: %+v", end)
			}
			gone(t, running)
		})
	}
}

func TestTimeLimit(t *testing.T) {
	t.Parallel()
	var events []tool.Event
	var end tool.End
	for limit := 4 * time.Second; len(events) == 0 && limit < time.Minute; limit *= 3 { // a busy computer needs longer to start
		job := pretendJob(t, "work")
		job.Time = limit
		events, end = play(t, job)
	}
	if len(events) == 0 {
		t.Fatalf("it never said anything: %+v", end)
	}
	if end.State != tool.Stopped || end.Reason != tool.TimeLimit {
		t.Errorf("end: %+v", end)
	}
	gone(t, pids(t, events[0]))
}

// A stop that comes after the end changes nothing.
func TestStopAfterTheEnd(t *testing.T) {
	t.Parallel()
	r := start(t, pretendJob(t, "result {}"))
	for range r.Events() {
	}
	r.Stop()
	if end := r.End(); end.State != tool.Finished {
		t.Errorf("end: %+v", end)
	}
	r.Stop()
}

func TestNothingIsLeftBehind(t *testing.T) {
	t.Parallel()
	events, end := play(t, pretendJob(t, "left"))
	if end.State != tool.Finished || len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
	gone(t, pids(t, events[0]))
}

func TestLostHelper(t *testing.T) {
	t.Parallel()
	job := pretendJob(t, "stubborn")
	r := start(t, job)
	running := pids(t, <-r.Events())
	var saved struct{ Helper process.Process }
	text, err := os.ReadFile(tool.RecordPath(job.Folder))
	if err := errors.Join(err, json.Unmarshal(text, &saved)); err != nil {
		t.Fatal(err)
	}
	syscall.Kill(saved.Helper.PID, syscall.SIGKILL)
	for range r.Events() {
	}
	if end := r.End(); end.State != tool.Failed || end.Reason != tool.NoResult {
		t.Errorf("end: %+v", end)
	}
	gone(t, running)
}

func TestOnlyOnce(t *testing.T) {
	t.Parallel()
	job := pretendJob(t, "result {}")
	play(t, job)
	if _, err := tool.Start(Tool{}, job); !errors.Is(err, process.ErrStartedBefore) {
		t.Errorf("a second start: %v", err)
	}
}

// Someone with the run's temporary folder open is noticed too, and never ended.
func TestSomeoneInTheTemporaryFolder(t *testing.T) {
	t.Parallel()
	job := pretendJob(t, "work")
	r := start(t, job)
	running := pids(t, <-r.Events())
	editor := exec.Command("/bin/sleep", "30")
	editor.Dir, editor.SysProcAttr = job.Temp, &syscall.SysProcAttr{Setsid: true}
	if err := editor.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { editor.Process.Kill(); editor.Wait() }()
	r.Stop()
	for range r.Events() {
	}
	if end := r.End(); end.Reason != tool.LeftBehind || len(end.Left) != 1 || end.Left[0].PID != editor.Process.Pid {
		t.Errorf("end: %+v", end)
	}
	gone(t, running)
	if err := editor.Process.Signal(syscall.Signal(0)); err != nil {
		t.Error("we ended it")
	}
}

func TestWhatClaudeCodeGets(t *testing.T) {
	for name, value := range map[string]string{"ANTHROPIC_API_KEY": "forgotten-key", "ANTHROPIC_BASE_URL": "https://example.com",
		"CLAUDE_CODE_USE_BEDROCK": "1", "NODE_OPTIONS": "--require=x", "DATABASE_URL": "postgres://example.com"} {
		t.Setenv(name, value)
	}
	job := pretendJob(t, "show")
	_, end := play(t, job)
	if end.State != tool.Finished {
		t.Fatalf("end: %+v", end) // a forgotten key would show up as WrongStart
	}
	text, err := os.ReadFile(filepath.Join(job.Copy, "shown.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Args, Env    []string
		Instructions string
	}
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	allowed := []string{"HOME", "USER", "LOGNAME", "PATH", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "TMPDIR", "TERM", "PWD", "GOCACHE", "GIT_CEILING_DIRECTORIES", process.Label}
	for _, variable := range got.Env {
		name, _, _ := strings.Cut(variable, "=")
		if !slices.Contains(allowed, name) && !strings.HasPrefix(name, "CLAUDE_CODE_") && name != "DISABLE_AUTOUPDATER" && !strings.HasPrefix(name, "__CF") {
			t.Errorf("it got %s", name)
		}
	}
	for _, want := range []string{"CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1", "CLAUDE_CODE_DISABLE_CLAUDE_MDS=1",
		"CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK=1", "CLAUDE_CODE_DISABLE_REFUSAL_FALLBACK=1", "TMPDIR=" + job.Temp, "GOCACHE=" + job.Temp + "/go-build", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(job.Copy)} {
		if !slices.Contains(got.Env, want) {
			t.Errorf("%s is missing", want)
		}
	}
	args := strings.Join(got.Args, " ")
	for _, want := range []string{"--setting-sources  --strict", "--strict-mcp-config", "--permission-prompts none", "--disable-slash-commands",
		"--tools Bash,Read,Edit,Write", "--permission-mode dontAsk", "--max-budget-usd 10.00", "--session-id " + job.Session} {
		if !strings.Contains(args, want) {
			t.Errorf("%q is missing in %q", want, args)
		}
	}
	if got.Instructions != job.Instructions || strings.Contains(args, job.Instructions) || strings.Contains(args, job.Task) {
		t.Errorf("texts must go through files and pipes, not arguments: %q", args)
	}
}

func TestChosenAPIKey(t *testing.T) {
	t.Parallel()
	const key = "a-key-that-looks-like-nothing"
	job := pretendJob(t, "show")
	job.APIKey = func() string { return key }
	events, end := play(t, job)
	if end.State != tool.Finished || len(events) != 1 || events[0].Text != "key [hidden]" {
		t.Errorf("events %+v, end %+v", events, end)
	}
	if text := fmt.Sprintf("%+v %#v", job, job); strings.Contains(text, key) {
		t.Error("printing a job shows the key")
	}
	files, _ := filepath.Glob(filepath.Join(job.Folder, "*"))
	for _, file := range files {
		if text, _ := os.ReadFile(file); strings.Contains(string(text), key) {
			t.Errorf("the key is in %s", file)
		}
		if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
			t.Errorf("%s is open to others", file)
		}
	}
	if len(files) != 3 {
		t.Errorf("files: %v", files)
	}
}

// Claude Code counts tokens for each model, and those of earlier runs too. We want all models, and only this run.
func TestTheTokensOfARun(t *testing.T) {
	t.Parallel()
	const both = `"modelUsage":{"a":{"inputTokens":100,"cacheCreationInputTokens":200,"cacheReadInputTokens":700,"outputTokens":50},"b":{"inputTokens":10,"outputTokens":5}}`
	all := tool.Tokens{Input: 1010, Cached: 700, Output: 55}
	for name, test := range map[string]struct {
		task       string
		goesOn     bool
		before     *tool.Tokens
		want, used *tool.Tokens
	}{
		"as usual":                 {`result {` + both + `}`, false, nil, &all, &all},
		"the budget":               {`result {"subtype":"error_max_budget_usd","is_error":true,"total_cost_usd":10.4,"exit":1,` + both + `}`, false, nil, &all, &all},
		"it goes on":               {`result {` + both + `}`, true, &tool.Tokens{Input: 1000, Cached: 700, Output: 50}, &tool.Tokens{Input: 10, Output: 5}, &all},
		"nobody knows the earlier": {`result {` + both + `}`, true, nil, nil, &all},
		"less than the earlier":    {`result {` + both + `}`, true, &tool.Tokens{Input: 2000}, nil, &all},
		"it doesn't say them":      {`result {}`, false, nil, nil, nil},
		"none, although it worked": {`result {"modelUsage":{"a":{"inputTokens":0}}}`, false, nil, nil, &tool.Tokens{}},
		"less than nothing":        {`result {"modelUsage":{"a":{"inputTokens":-1}}}`, false, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := pretendJob(t, test.task)
			if job.Used = test.before; test.goesOn {
				job.GoesOn, job.SessionOf, job.Spent = true, tool.Claude, 0.1
			}
			_, end := play(t, job)
			same := func(a, b *tool.Tokens) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
			if !same(end.Tokens, test.want) || !same(end.Used, test.used) {
				t.Errorf("tokens %+v, of the session %+v", end.Tokens, end.Used)
			}
		})
	}
}
