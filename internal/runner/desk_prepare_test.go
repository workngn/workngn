//go:build darwin || linux

package runner

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/connectedtest"
	"workbench/internal/runner/process"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

const dying = "prepare-and-get-killed"

// The test program also plays the helper, a pretend Claude Code that only notes its settings, and a
// runner that gets killed. Nothing here can start the real Claude Code.
func init() {
	if len(os.Args) < 2 {
		return
	}
	switch os.Args[1] {
	case HelperCommand:
		os.Exit(Helper())
	case connectedtest.ProgramCommand:
		connectedtest.Program(os.Args[2:])
		os.Exit(0)
	case "-p":
		pretendClaude()
		os.Exit(0)
	case dying:
		r := &Runner{usedKeys: &usedKeys{}, home: os.Args[2], store: store{os.Args[3]}, out: os.Stdout}
		d, err := r.desk(ownFolder(os.Args[2]), newKey())
		if err == nil {
			_, err = d.prepare(context.Background(), os.Args[4], api.RunForRunner{Id: oneRun, Ticket: "APP-1", Number: 1}, rules{From: "main", Prepare: os.Args[5]}, func(tool.Event) {})
		}
		fmt.Println(err)
		os.Exit(1)
	}
}

func ownFolder(home string) func(string) string {
	return func(run string) string { return filepath.Join(home, "own-folders", run) }
}

func pretendClaude() {
	after := func(name string) string { return os.Args[slices.Index(os.Args, name)+1] }
	in := bufio.NewReader(os.Stdin)
	line, _ := in.ReadBytes('\n')
	var asked struct{ Message struct{ Content string } }
	json.Unmarshal(line, &asked)
	said := "Done."
	option, spent := "--session-id", 0.5
	if tools := after("--tools"); strings.Contains(tools, "Grep") {
		said = pretendAnswer(asked.Message.Content, tools) // it writes nothing into the folder
	} else {
		earlier, _ := os.ReadFile("task.txt")
		os.WriteFile("task.txt", []byte(asked.Message.Content), 0o600)
		// Like the real one, it keeps its sessions, and counts what the earlier runs of one have cost.
		memory := filepath.Join(cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(os.Getenv("HOME"), ".claude")), "projects", "pretend")
		if slices.Contains(os.Args, "--resume") {
			option = "--resume"
			earlier, err := os.ReadFile(filepath.Join(memory, after(option)+".jsonl"))
			if err != nil {
				panic(err)
			}
			spent += 0.5 * float64(len(earlier))
		}
		os.MkdirAll(memory, 0o700)
		file, _ := os.OpenFile(filepath.Join(memory, after(option)+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		file.WriteString("x")
		file.Close()
		settings, _ := os.ReadFile(after("--settings"))
		if note, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "ask")); err == nil { // it asks, with the newest word that it was given
			if string(note) == "<" { // it saves and says what an earlier run left in its file
				os.WriteFile("found.txt", earlier, 0o600)
				note = append([]byte("I found: "), regexp.MustCompile(`Use [a-z-]+`).Find(earlier)...)
			}
			rules, _ := os.ReadFile(after("--append-system-prompt-file"))
			words := regexp.MustCompile("question-[a-z0-9]{12}").FindAllString(string(rules)+asked.Message.Content, -1)
			if len(words) > 0 {
				said = "Changed: a file.\n" + words[len(words)-1] + ` {"question":"` + string(note) + `","choices":["Old","New"]}`
				if command, ok := strings.CutPrefix(string(note), "$ "); ok {
					text, _ := json.Marshal(map[string]string{"command": command, "reason": "It needs this."})
					said = "Changed: a file.\n" + words[len(words)-1] + " " + string(text)
				}
			}
			os.WriteFile(strings.NewReplacer("/", "", "$", "", " ", "").Replace(string(note))+".txt", nil, 0o600)
		}
		os.WriteFile("settings.txt", settings, 0o600)
	}
	servers, tools := []any{}, strings.Split(after("--tools"), ",")
	if slices.Contains(os.Args, "--mcp-config") {
		more, names := useWorkspace(after("--mcp-config"))
		servers, tools = append(servers, more...), append(tools, names...)
	}
	folder, _ := os.Getwd()
	out := json.NewEncoder(os.Stdout)
	out.Encode(map[string]any{
		"type": "system", "subtype": "init", "cwd": folder, "session_id": after(option),
		"tools": tools, "mcp_servers": servers, "skills": []any{}, "plugins": []any{},
		"model": "pretend-1", "permissionMode": after("--permission-mode"), "apiKeySource": map[bool]string{true: "ANTHROPIC_API_KEY", false: "none"}[os.Getenv("ANTHROPIC_API_KEY") != ""],
		"claude_code_version": "2.1.400", "sandbox_enabled": os.Getenv("ANTHROPIC_BASE_URL") == "", // off in our area
		"additional_directories": []any{},
	})
	out.Encode(map[string]any{"type": "result", "subtype": "success", "is_error": false, "num_turns": 1, "total_cost_usd": spent, "result": said})
	in.ReadBytes('\n')
}

// aProject is a computer with a real Git project. Nobody's own settings are read or changed.
func aProject(t *testing.T) (w *session, project string, git func(args ...string) string) {
	t.Helper()
	testenv.Need(t, "git")
	w, project = withFolders(t)
	home := w.runner.home
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if os.Getenv("PATH") != "" {
		pretendPackages(t)
	}
	if err := os.RemoveAll(filepath.Join(project, ".git")); err != nil {
		t.Fatal(err)
	}
	git = func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet", "--initial-branch=main")
	git("config", "user.name", "Ana")
	git("config", "user.email", "ana@example.com")
	git("commit", "--quiet", "--allow-empty", "-m", "First")
	git("branch", "stable")
	w.connects(api.ToolClaude)
	return w, project, git
}

// pretendPackages puts pretend programs of the two packages that Linux needs first into PATH. Always both,
// because a computer can have only one of them. The product only looks if they start.
func pretendPackages(t *testing.T) {
	t.Helper()
	tools := t.TempDir()
	for _, name := range []string{"bwrap", "socat"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", tools+string(filepath.ListSeparator)+os.Getenv("PATH"))
}

func TestPretendPackagesWhereOneIsInstalled(t *testing.T) {
	installed := t.TempDir()
	if err := os.WriteFile(filepath.Join(installed, "bwrap"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", installed+string(filepath.ListSeparator)+os.Getenv("PATH"))
	aProject(t)
	for _, name := range []string{"bwrap", "socat"} {
		if path, err := exec.LookPath(name); err != nil || filepath.Dir(path) == installed {
			t.Errorf("%s: %q, %v", name, path, err)
		}
	}
}

func (w *session) begin(run api.RunForRunner) (agent, desk) {
	w.t.Helper()
	return w.beginSaving(run, nil)
}

func (w *session) beginSaving(run api.RunForRunner, save func(ctx context.Context, run, name, text string) error) (agent, desk) {
	w.t.Helper()
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		w.t.Fatal(err)
	}
	d.saveProject = save
	self, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	a, err := w.runner.beginner(self, server{key: newKey()}, d)(w.t.Context(), d.home(run.Id), run, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return a, d
}

var aRun = api.RunForRunner{Id: oneRun, ProjectId: appID, Ticket: "APP-1", Number: 1, Open: true, Minutes: 5, Cost: 1}

// The rules of the computer reach the agent, and the server learns only that the copy was prepared.
func TestARunFollowsTheRules(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	handbook := filepath.Join(w.runner.home, "handbook")
	write(t, filepath.Join(handbook, "x"), "")
	if _, err := w.rules(true, "stable", "echo ready >prepared.txt", "go test *", "~/handbook", "example.com", "", "", "yes"); err != nil {
		t.Fatal(err)
	}
	git("commit", "--quiet", "--allow-empty", "-m", "Second, only on main")
	a, d := w.begin(aRun)
	var log []string
	for event := range a.Events() {
		log = append(log, event.Text)
	}
	if end := a.End(); end.State != tool.Finished {
		t.Fatalf("%+v %q %s", end, log, w.text())
	}
	all := strings.Join(log, "\n")
	if !strings.Contains(all, "from stable at") || !strings.Contains(all, "Prepared the copy.") || strings.Contains(all, "prepared.txt") || strings.Contains(all, "handbook") {
		t.Errorf("the log: %q", log)
	}
	if work := d.keep(oneRun); work == nil || !work.Saved || work.Branch != "agent/APP-1-1" {
		t.Fatalf("%+v %s", work, w.text())
	}
	if git("show", "agent/APP-1-1:prepared.txt") != "ready" || git("rev-parse", "agent/APP-1-1~1") != git("rev-parse", "stable") {
		t.Error("the copy wasn't prepared, or began elsewhere")
	}
	settings := git("show", "agent/APP-1-1:settings.txt")
	for _, text := range []string{`"Bash(go test *)"`, `"Read(/` + handbook + `/**)"`, `"Edit(/` + handbook + `/**)"`, `"example.com"`} {
		if !strings.Contains(settings, text) {
			t.Errorf("no %s in %s", text, settings)
		}
	}
}

// People can read everything that an agent got. So the project's file is on the server first, and both are the
// same text, without secrets.
func TestTheAgentGetsTheProjectsFile(t *testing.T) {
	for _, works := range []bool{true, false} {
		w, project, git := aProject(t)
		if err := w.allow("APP", project, "yes"); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(project, "CLAUDE.md"), "Use tabs.\npassword=hunter2hunter2\n"+strings.Repeat("ä", mostProjectText))
		git("add", "CLAUDE.md")
		git("commit", "--quiet", "-m", "Rules")
		var saved string
		a, d := w.beginSaving(aRun, func(_ context.Context, run, name, text string) error {
			if run != oneRun || name != "CLAUDE.md" {
				t.Errorf("%s %s", run, name)
			}
			saved = text
			if !works {
				return errors.New("no")
			}
			return nil
		})
		var log []string
		for event := range a.Events() {
			log = append(log, event.Text)
		}
		if end := a.End(); end.State != tool.Finished {
			t.Fatalf("%+v %q %s", end, log, w.text())
		}
		d.keep(oneRun)
		_, task, _ := strings.Cut(git("show", "agent/APP-1-1:task.txt"), "\n\n")
		var got struct{ RulesOfTheProject struct{ File, Text string } }
		if err := json.Unmarshal([]byte(task), &got); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(saved, "Use tabs.\npassword=[hidden]") || !strings.HasSuffix(saved, restLeftOut) {
			t.Errorf("saved %.60q", saved)
		}
		want, note := saved, "The agent also gets the project's CLAUDE.md."
		if !works {
			want, note = "", "so the agent doesn't have it"
		}
		if got.RulesOfTheProject.Text != want || !strings.Contains(strings.Join(log, "\n"), note) {
			t.Errorf("works %v: the agent got %.60q, and the log is %q", works, got.RulesOfTheProject.Text, log)
		}
	}
}

// The prepare command runs scripts of the project with all rights of the person. So it needs a branch that
// the person chose, and never one that an agent wrote.
func TestPrepareNeedsABranchOfThePerson(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(w.runner.home, "ran")
	command := "echo x >" + ran
	if shown, err := w.rules(true, "-", command, "", "", "", "", "", "yes"); err != nil || !strings.Contains(shown, "won't run") {
		t.Fatalf("%v %s", err, shown)
	}
	git("checkout", "--quiet", "-b", "agent/APP-9-1") // someone looks at an agent's work
	a, _ := w.begin(aRun)
	var log []string
	for event := range a.Events() {
		log = append(log, event.Text)
	}
	if end := a.End(); end.State != tool.Finished || !strings.Contains(strings.Join(log, "\n"), "no branch is chosen") {
		t.Errorf("%+v %q", end, log)
	}
	// The rules can't name such a branch. If they do anyway, no run starts.
	computer, err := w.runner.connectedComputer()
	if err != nil {
		t.Fatal(err)
	}
	list, err := w.runner.store.loadFolders(*computer)
	if err != nil {
		t.Fatal(err)
	}
	list[0].Rules = &rules{From: "agent/APP-9-1", Prepare: command}
	if err := w.runner.store.saveFolders(*computer, list); err != nil {
		t.Fatal(err)
	}
	second := aRun
	second.Id, second.Number = secondRun, 2
	a, _ = w.begin(second)
	if end, _ := ends(t, a); end.State != tool.Failed || end.Reason != "no-copy" || end.Cost != 0 || !strings.Contains(w.text(), "belongs to an agent") {
		t.Errorf("%+v %s", end, w.text())
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the prepare command ran")
	}
}

func TestWhyPreparingEnded(t *testing.T) {
	for want, end := range map[string]process.End{
		"":                          {},
		"the error 1":               {Code: 1},
		"was ended by force":        {Code: -1},
		"lost contact":              {Code: -1, HelperLost: true},
		"exceeded its time limit":   {Code: -1, TooLong: true},
		"error 3":                   {Code: 3},
		"400 programs at once":      {Code: -1, Forced: true, TooMany: 400},
		"on this computer. Close":   {Code: 1, NoRoom: true},
		"the prepare command still": {Left: make([]process.Process, 2)},
	} {
		if err := prepared(end); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v", end, err)
		}
	}
}

func alive(t *testing.T, file string) (pid int, is bool) {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if pid, err = strconv.Atoi(strings.TrimSpace(string(text))); err != nil {
		t.Fatal(err)
	}
	return pid, syscall.Kill(pid, 0) == nil
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if text, err := os.ReadFile(path); err == nil && strings.HasSuffix(string(text), "\n") {
			return
		}
		if time.Since(start) > patient {
			t.Fatal("this file never came: " + path)
		}
	}
}

const prepareSleeper = `sleep 90 & echo $! >"$HOME/process number"; wait`

// A failure and a stop leave neither a program nor a copy behind. Nothing here runs longer than 90 seconds.
func TestAPrepareCommandThatDoesNotFinish(t *testing.T) {
	w, project, _ := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	number := filepath.Join(w.runner.home, "process number")
	choose := func(command string) {
		t.Helper()
		if _, err := w.rules(true, "main", command, "go test *", "", "", "", "", "yes"); err != nil {
			t.Fatal(err)
		}
	}
	leftOver := func() {
		t.Helper()
		if left, _ := filepath.Glob(filepath.Join(w.runner.home, "workbench-runs", "APP-*")); len(left) > 0 {
			t.Errorf("still there: %q", left)
		}
	}
	choose("echo hidden words; exit 3")
	a, _ := w.begin(aRun)
	end, _ := ends(t, a)
	if end.State != tool.Failed || end.Reason != "no-start" || !strings.Contains(end.Detail, "prepares the project") || strings.Contains(end.Detail, "hidden") || !end.Known() || end.Cost != 0 {
		t.Errorf("%+v", end)
	}
	if !strings.Contains(w.text(), "hidden words") {
		t.Error("the computer doesn't show why")
	}
	leftOver()

	choose(prepareSleeper)
	second := aRun
	second.Id, second.Number = secondRun, 2
	a, _ = w.begin(second)
	time.AfterFunc(2*patient, a.Stop) // never waits for ever
	go func() {
		for range a.Events() {
		}
	}()
	waitForFile(t, number)
	a.Stop()
	if end, _ = ends(t, a); end.State != tool.Stopped || !end.Known() || end.Cost != 0 {
		t.Errorf("%+v", end)
	}
	if pid, is := alive(t, number); is {
		t.Errorf("%d still runs", pid)
	}
	leftOver()
}

// The runner and its helper are killed in the middle of the prepare command, so its programs work on.
// Claude Code never started, so there is no list of its programs. That must not count as proof.
func TestKilledWhilePreparing(t *testing.T) {
	w, project, _ := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	home := w.runner.home
	d, err := w.runner.desk(ownFolder(home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(d.home(oneRun), "own"), 0o700); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	number := filepath.Join(home, "process number")
	runner := exec.CommandContext(t.Context(), self, dying, home, w.runner.store.folder, project, prepareSleeper)
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if runner.ProcessState == nil {
			runner.Process.Kill()
			runner.Wait()
		}
	}()
	waitForFile(t, number)
	pid, _ := alive(t, number)
	record := d.prepareRecord(oneRun)
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		var list struct{ Family []process.Process }
		data, err := os.ReadFile(record)
		if err == nil && json.Unmarshal(data, &list) == nil &&
			slices.ContainsFunc(list.Family, func(p process.Process) bool { return p.PID == pid }) {
			break
		}
		if time.Since(start) > patient {
			t.Fatalf("the helper never listed process %d", pid)
		}
	}
	if err := errors.Join(process.SignalHelper(record, syscall.SIGSTOP), runner.Process.Kill(), process.SignalHelper(record, syscall.SIGKILL)); err != nil {
		t.Fatal(err)
	}
	runner.Wait()
	// Until the helper is really gone, it may still finish writing its list, over the damaged one below.
	for start := time.Now(); process.SignalHelper(record, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatal("the helper still runs")
		}
	}
	if _, is := alive(t, number); !is {
		t.Fatal("nothing was left behind, so this test shows nothing")
	}
	list, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	// Without a readable list there is no proof, so everything stays.
	if err := os.WriteFile(record, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(home, "workbench-runs", "APP-1-1")
	if work := d.keep(oneRun); work == nil {
		t.Errorf("it forgets the copy: %s", w.text())
	} else if work.Saved {
		t.Errorf("saved without proof: %+v", work)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Error(err)
	}
	// With the list, the next start first ends what is left, and only then touches the copy.
	if err := os.WriteFile(record, list, 0o600); err != nil {
		t.Fatal(err)
	}
	if work := d.keep(oneRun); work == nil || !work.Saved {
		t.Errorf("%+v %s", work, w.text())
	}
	if pid, is := alive(t, number); is {
		t.Errorf("%d still runs", pid)
	}
}
