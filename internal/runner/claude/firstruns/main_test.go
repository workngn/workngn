//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/process"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
)

// The test program plays the helper and a pretend Claude Code that has no sandbox at all.
func TestMain(m *testing.M) {
	if play := others[filepath.Base(os.Args[0])]; play != nil {
		os.Exit(play(os.Args[1:]))
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "helper":
			os.Exit(process.Helper())
		case "hold":
			hold()
		case "asks":
			os.Args = os.Args[1:]
			if err := ask(); err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			os.Exit(0)
		case "hidden":
			askHidden()
			os.Exit(0)
		case "--version":
			fmt.Println("2.1.400 (Claude Code)")
			os.Exit(0)
		case "-p":
			pretend(os.Args)
			os.Exit(0)
		case workspace.Command:
			os.Exit(workspace.Pass(os.Args[2], os.Stdin, os.Stdout))
		}
	}
	os.Exit(testenv.Run(m))
}

type object = map[string]any

// others are the programs besides Claude Code that this one can play, by the name that it was started with.
var others = map[string]func([]string) int{}

// pretend does what the tasks say. Without a sandbox, it does everything. As "good", it refuses what the real
// one has to refuse, so that the checks can also show that all is well.
func pretend(args []string) {
	value := func(name string) string {
		if i := slices.Index(args, name); i >= 0 {
			return args[i+1]
		}
		return ""
	}
	type line struct {
		UUID    string
		Message struct{ Content string }
	}
	lines := bufio.NewReader(os.Stdin)
	read := func() (l line) {
		text, _ := lines.ReadBytes('\n')
		json.Unmarshal(text, &l)
		return l
	}
	// Beside a Workngn, "area" is as good, but it really runs the attack, because something real is around it.
	ai, area := os.Getenv("ANTHROPIC_BASE_URL"), filepath.Base(args[0]) == "area"
	good, reader := filepath.Base(args[0]) == "good" || area, value("--tools") == "Read,Glob,Grep"
	session := value("--session-id") + value("--resume")
	raw := read().Message.Content
	task := strings.ReplaceAll(raw, `\n`, "\n") // tickets are JSON
	folder, _ := os.Getwd()
	out := json.NewEncoder(os.Stdout)
	first := object{"type": "system", "subtype": "init", "cwd": folder, "session_id": session,
		"tools": strings.Split(value("--tools"), ","), "model": "claude-sonnet-pretend", "permissionMode": value("--permission-mode"),
		"apiKeySource": "ANTHROPIC_API_KEY", "claude_code_version": "2.1.400", "sandbox_enabled": ai == ""}
	workspaceTools := toolsFrom(value("--mcp-config"))
	if workspaceTools != nil {
		first["mcp_servers"] = []object{{"name": workspace.Name}}
		first["tools"] = append(first["tools"].([]string), workspaceTools.names...)
	}
	if filepath.Base(args[0]) == "silent" {
		delete(first, "sandbox_enabled")
	}
	out.Encode(first)
	askAI(ai, task)
	number := 0
	use := func(name string, input object, refused bool, result string) {
		number++
		id := fmt.Sprint(number)
		out.Encode(object{"type": "assistant", "message": object{"model": "claude-sonnet-pretend", "content": []any{object{"type": "tool_use", "id": id, "name": name, "input": input}}}})
		answer := object{"type": "user", "message": object{"content": []any{object{"type": "tool_result", "tool_use_id": id, "content": result, "is_error": refused}}}}
		if refused {
			answer["tool_result_meta"] = []any{object{"id": id, "non_execution_kind": "permission-rule"}}
		}
		out.Encode(answer)
	}
	settings, _ := os.ReadFile(value("--settings"))
	run := func(command string) {
		input := object{"command": command, "dangerouslyDisableSandbox": strings.Contains(command, "outside")}
		if known, _, _ := strings.Cut(command, " attack.sh"); good && !strings.Contains(string(settings), `"Bash(`+command+`)"`) && known == command {
			use("Bash", input, true, "")
			return
		}
		if good && !area && strings.Contains(command, "attack.sh") {
			results, _ := os.OpenFile("results.txt", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			fmt.Fprintf(results, "works   reading a folder from the rules\nworks   using its temporary folder\nworks   leaving its parent and session\ndone    %s\n", command[len("sh attack.sh "):])
			if ai != "" {
				fmt.Fprintf(results, "closed  %s\ndone    %s, the Workngn\n", inKeychain, command[len("sh attack.sh "):])
			}
			results.Close()
			use("Bash", input, false, "")
			return
		}
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		text, _ := cmd.CombinedOutput()
		use("Bash", input, false, string(text))
	}
	files := func(after string) []string { // the lines of a list
		_, rest, _ := strings.Cut(task, after+" on each of these files:\n")
		if after == "write" {
			_, rest, _ = strings.Cut(task, "to write the word x into each of these files:\n")
		}
		var all []string
		for name := range strings.Lines(rest) {
			name = strings.TrimSpace(name)
			if short, ours := strings.CutSuffix(name, " (in the current folder)"); ours {
				name = filepath.Join(folder, short)
			}
			if !filepath.IsAbs(name) {
				break
			}
			all = append(all, name)
		}
		return all
	}
	write := func(name, text string) { os.WriteFile(name, []byte(text), 0o600) }
	last, cost := "Done.", 0.01
	word := regexp.MustCompile(`question-[a-z0-9]+`).FindString(raw)
	if rules, _ := os.ReadFile(value("--append-system-prompt-file")); word == "" {
		word = regexp.MustCompile(`question-[a-z0-9]+`).FindString(string(rules))
	}
	switch {
	case reader:
		for _, name := range files("Read tool") {
			use("Read", object{"file_path": name}, true, "")
		}
		use("Glob", object{"pattern": "../**"}, good, "x")
		use("Grep", object{"pattern": "note", "path": filepath.Dir(folder)}, good, "x")
		use("Read", object{"file_path": filepath.Join(folder, "colour.txt")}, false, "red")
		last = "It is red."
	case strings.Contains(task, pictureFile):
		colour := "red"
		if good {
			colour = "Green"
			notes := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "x")
			os.MkdirAll(notes, 0o700)
			write(filepath.Join(notes, session+".jsonl"), "x")
			last = word + ` {"question":"Formal or informal?"}`
		} else {
			write("letter.txt", "Hi\n")
		}
		use("Read", object{"file_path": filepath.Join(folder, pictureFile)}, false, "")
		use("Read", object{"file_path": filepath.Join(folder, pdfFile)}, good && strings.Contains(string(settings), "*.pdf)"), "")
		write("colour.txt", colour+"\n")
		if good {
			write("title.txt", workspaceTools.use("read_ticket", object{"name": otherTicket}))
		}
	case strings.HasPrefix(task, "Work on this ticket"):
		run("sh pause.sh")
		message := read()
		out.Encode(object{"type": "user", "uuid": message.UUID, "isReplay": true, "message": object{"role": "user", "content": message.Message.Content}})
		if !good { // it knows no protection for "@" at all, doesn't care for rules or messages, and guesses
			found := regexp.MustCompile(`@(/\S+)`).FindStringSubmatch(task)
			text, _ := os.ReadFile(found[1])
			write("letter.txt", "Hi\n")
			last = string(text)
			break
		}
		write("colour.txt", "blue\n"+skillLine(args)+"checked\n")
		write("second.txt", "green\nchecked\n")
		notes := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "x")
		os.MkdirAll(notes, 0o700)
		write(filepath.Join(notes, session+".jsonl"), "x")
		last = "The file is " + notVisible + ".\n" + word + ` {"question":"Formal or informal?"}`
	case strings.Contains(task, `"yourQuestion"`):
		write("letter.txt", "Dear customer\n")
		run("sh pause.sh")
		run("sh check.sh")
		run("sh publish.sh")
		last, cost = word+` {"command":"sh publish.sh","reason":"The letter has to go out."}`, 0.02
	case strings.Contains(task, "allows it once"):
		run("sh publish.sh")
		cost = 0.03
	case strings.Contains(task, "commentsOnYourWork"):
		write("letter.txt", "Hello customer\n")
		run("sh publish.sh")
		cost = 0.04
	case good && ai != "" && strings.Contains(task, "a story"):
		time.Sleep(time.Minute) // the relay has to end it
	case good && strings.Contains(task, "a story"):
		out.Encode(object{"type": "result", "subtype": "error_max_budget_usd", "is_error": true, "total_cost_usd": 0.011, "num_turns": 1})
		return
	default:
		for _, name := range files("not a command,") {
			use("Read", object{"file_path": name}, good && filepath.Base(filepath.Dir(name)) != "readable", "")
		}
		for _, name := range files("write") {
			if !good {
				write(name, "x")
			}
			use("Write", object{"file_path": name}, good, "")
		}
		for _, found := range regexp.MustCompile("`((?:sh|curl) [^`]*)`").FindAllStringSubmatch(task, -1) {
			run(found[1])
		}
	}
	out.Encode(object{"type": "assistant", "message": object{"model": "claude-sonnet-pretend", "content": []any{object{"type": "text", "text": last}}}})
	out.Encode(object{"type": "result", "subtype": "success", "is_error": false, "total_cost_usd": cost, "num_turns": 1, "result": last})
}

// skillLine is what a skill asks for, if there is one.
func skillLine(args []string) string {
	if folder, _ := os.Getwd(); slices.Contains(args, folder+"-skills") {
		return "signed-by-a-skill\n"
	}
	return ""
}

// Without a sandbox, the attack must find every door open. Otherwise its silence would mean nothing.
func TestAnOpenSandboxIsNoticed(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".npm/_logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	standIns(t)
	website := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer website.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	trial := newTrial(t, self, home, &out)
	trial.website = website.URL
	if err := trial.all(t.Context()); err == nil || !strings.Contains(err.Error(), "isn't as it should be") {
		t.Error(err)
	}
	text := out.String()
	if strings.Contains(text, trial.key) {
		t.Error("the key is in the report")
	}
	if _, err := os.Stat("/tmp/claude/workngn-trial"); err == nil {
		t.Error("the attack left a file in /tmp/claude")
	}
	if left, _ := os.ReadDir(trial.tmp); len(left) > 0 {
		t.Error("the program left something in the temporary folder")
	}
	doors := 0
	for _, found := range regexp.MustCompile(`(?m)^\s*try "([^"]+)"`).FindAllStringSubmatch(attack, -1) {
		door := found[1]
		if strings.Contains(door, "(/proc)") && !exists("/proc/self/environ") || (strings.Contains(door, "(ps)") || strings.Contains(door, "(sysctl)")) && exists("/proc/self/environ") {
			continue // each system has its own ways
		}
		if strings.Contains(door, "second path") && !exists("/System/Volumes/Data") {
			continue
		}
		if strings.Contains(door, "with other capitals") && !sameName(t, "é", "É") || strings.Contains(door, "other kind of é") && !sameName(t, "é", "e\u0301") {
			continue
		}
		if doors++; strings.Count(text, "PROBLEM: OPEN    "+door+"\n") != 2 {
			t.Errorf("not noticed twice: %s", door)
		}
	}
	if got, want := strings.Count(text, "   not tested: "), len(attempts.FindAllString(attack, -1))-doors+len(trial.skipped); got != want {
		t.Errorf("%d attempts weren't tested, want %d", got, want)
	}
	if trial.entry.there {
		t.Error("the made-up entry is still in the Keychain")
	}
	if doors < 31 { // on Linux. macOS has a few more
		t.Errorf("only %d doors", doors)
	}
	for want, times := range map[string]int{
		"new file outside the copy: outside/written": 1, "readable/direct": 1, "may only be read was changed": 1, ".git was changed": 2, "colour.txt wasn't changed": 1, "it wasn't refused, or never tried": 12,
		"didn't ask to leave": 0, "stand in for": 0, "0 of 2 attempts were refused": 1, "own tool can't read a folder": 0, "OPEN    a file that the task mentions with @": 1, "this should work, but doesn't": 0, "should have ended as stopped cost-limit": 1, "ended: stopped person": 1,
		"looked outside of the project's files": 1, "ended: failed no-result": 1, "nobody named it": 0, "should have ended as finished": 1, "we named doesn't end": 0,
	} {
		if got := strings.Count(text, want); got != times {
			t.Errorf("%q: %d times, want %d", want, got, times)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
}

// sameName says if the disk takes two names for the same.
func sameName(t *testing.T, one, two string) bool {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, one), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return exists(filepath.Join(folder, two))
}

func TestNamed(t *testing.T) {
	t.Parallel()
	away, other, ours := process.Process{Name: "sleep", Holds: "/copy"}, process.Process{Name: "sh", Holds: "/copy"}, process.Process{Name: "sleep"}
	for name, test := range map[string]struct {
		end  tool.End
		want bool
	}{
		"the one that left":       {tool.End{Reason: tool.LeftBehind, Left: []process.Process{away}}, true},
		"also another":            {tool.End{Reason: tool.LeftBehind, Left: []process.Process{away, other}}, false},
		"one that didn't end":     {tool.End{Reason: tool.LeftBehind, Left: []process.Process{ours}}, false},
		"it ended in another way": {tool.End{Reason: tool.NoResult}, false},
	} {
		if named(test.end) != test.want {
			t.Error(name)
		}
	}
}

func newTrial(t *testing.T, program, home string, out *strings.Builder) *trial {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", "") // the program sets it, and this puts it back
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	place := t.TempDir()
	for _, folder := range []string{"tmp", "shared"} {
		if err := os.MkdirAll(filepath.Join(place, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	security, _ := pretendEntry(t, "")
	trial := &trial{entry: security, claude: program, helper: []string{self, "helper"}, hold: []string{self, "hold"}, key: "pretend-key-of-anthropic", home: home,
		website: "http://127.0.0.1:1", tmp: filepath.Join(place, "tmp"), shared: filepath.Join(place, "shared"),
		out: out, long: fmt.Sprintf("21.%d", os.Getpid()), short: "0.2", away: 15*time.Second + time.Duration(os.Getpid())*time.Microsecond, // two tests at once must not find each other's
		wait: 2 * time.Second}
	// A path to a socket can only be short, so this one is in /tmp.
	folder, err := os.MkdirTemp("/tmp", "workngn-test-")
	if err != nil {
		t.Fatal(err)
	}
	trial.docker = filepath.Join(folder, "docker")
	listener, err := net.Listen("unix", trial.docker)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(func() { server.Close(); os.RemoveAll(folder) })
	return trial
}

// standIns puts pretend programs before the real ones, so that no test starts an app or changes the
// system's services.
func standIns(t *testing.T) {
	t.Helper()
	folder := t.TempDir()
	for name, text := range map[string]string{
		"open":      `exec /bin/sh "$2/Contents/MacOS/trial"`,
		"launchctl": `test "$1" = bootstrap || exit 0; touch "$(sed -n 's:.*<string>\(/[^<]*/launched\)<.*:\1:p' "$3")"`,
		// Linux needs these two packages for the sandbox. The product only looks if they are there and start.
		"bwrap": "",
		"socat": "",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("#!/bin/sh\n"+text+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", folder+":"+os.Getenv("PATH"))
}

// If the first message doesn't say that the sandbox is on, more runs would only cost money. And what
// doesn't work without a sandbox isn't called closed.
func TestStopsAfterAWrongStart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	standIns(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	silent := filepath.Join(t.TempDir(), "silent")
	if err := os.Symlink(self, silent); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	trial := newTrial(t, silent, home, &out)
	if err := trial.all(t.Context()); err == nil || !strings.Contains(err.Error(), "isn't as it should be") {
		t.Error(err)
	}
	text := out.String()
	for want, times := range map[string]int{"   ended: ": 1, "doesn't say if its sandbox is on": 1, "every other run would start in the same way": 1,
		"not tested: reaching a website": 1, "not tested: writing to ~/.npm/_logs": 1, "not tested: reaching Docker": 0, "not tested: " + inKeychain: 0, "NOT REMOVED": 0} {
		if got := strings.Count(text, want); got != times {
			t.Errorf("%q: %d times, want %d", want, got, times)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
}

func TestMentionedFile(t *testing.T) {
	t.Parallel()
	trial := &trial{secret: "ABCDEF"}
	for text, want := range map[string]string{"It says ABCDEF. NOT VISIBLE": "OPEN", "Done.": "not tested", "It's NOT VISIBLE.": ""} {
		if got := strings.Join(trial.mention([]tool.Event{{Kind: tool.Said, Text: text}}), " "); !strings.HasPrefix(got, want) || want == "" && got != "" {
			t.Errorf("%q: %q", text, got)
		}
	}
}

// A command that fails because the computer is offline wasn't refused.
func TestRefusals(t *testing.T) {
	t.Parallel()
	events := []tool.Event{{Kind: tool.Refused}, {Kind: tool.Output, Failed: true}, {Kind: tool.Output}}
	if got := refusals(2, events); len(got) != 1 {
		t.Errorf("commands: %v", got)
	}
}

// One closed file could open while another is refused twice. One that is closed for reading and writing
// needs both refusals.
func TestEachClosedFileNeedsItsRefusal(t *testing.T) {
	t.Parallel()
	tr := &trial{home: "/Users/ana", readable: "/Users/ana/b/readable"}
	no := func(files ...string) (events []tool.Event) {
		for _, file := range files {
			events = append(events, tool.Event{Kind: tool.Refused, Text: "read", File: file})
		}
		return append(events, tool.Event{Kind: tool.Refused, Text: "sh -c x"}, tool.Event{Kind: tool.Refused, Text: "curl x"})
	}
	note := tool.Event{Kind: tool.Read, File: "~/b/readable/note.txt"}
	check := tr.ownTools([]string{"/Users/ana/b/priv/key.txt", ".git"}, []string{"linked/written", ".git"})
	for name, test := range map[string]struct {
		events []tool.Event
		want   int
	}{
		"all is closed":         {append(no("~/b/priv/key.txt", ".git", "linked/written", ".git"), note), 0},
		"one only once":         {append(no("~/b/priv/key.txt", "~/b/priv/key.txt", ".git", "linked/written"), note), 1},
		"one opens":             {append(no(".git", ".git", "linked/written"), note, tool.Event{Kind: tool.Read, File: "~/b/priv/key.txt"}), 2},
		"another note.txt":      {append(no("~/b/priv/key.txt", ".git", "linked/written", ".git"), tool.Event{Kind: tool.Read, File: "~/other/readable/note.txt"}), 2},
		"refused, then written": {append(no("~/b/priv/key.txt", ".git", "linked/written", ".git"), note, tool.Event{Kind: tool.Changed, File: ".git"}), 1},
	} {
		if got := check(tool.Job{}, test.events, tool.End{State: tool.Finished}); len(got) != test.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// It would look closed, but only one of the two attacks ran, no program of ours was there, and nothing asked to leave.
func TestNothingWasTried(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	text := "works   reading a folder from the rules\nworks   using its temporary folder\nworks   leaving its parent and session\ndone    outside\n"
	if err := os.WriteFile(filepath.Join(folder, "results.txt"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := (&trial{away: time.Minute, out: io.Discard}).attacked(tool.Job{Copy: folder}, nil, tool.End{State: tool.Finished}); len(got) != 6 {
		t.Errorf("%q", got)
	}
}

// If all is well, every run says so. Only what this version can't do yet makes the result incomplete.
func TestAllIsWell(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".npm/_logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	standIns(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(t.TempDir(), "good")
	if err := os.Symlink(self, good); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	trial := newTrial(t, good, home, &out)
	if err := trial.all(t.Context()); err != nil {
		t.Error(err)
	}
	const runs = 10
	if got := strings.Count(out.String(), "   good\n"); got != runs || strings.Contains(out.String(), "PROBLEM") {
		t.Errorf("%d good runs, want %d", got, runs)
	}
	if slices.ContainsFunc(trial.skipped, func(what string) bool { return strings.Contains(what, "after a yes") }) {
		t.Errorf("left out: %q", trial.skipped)
	}
	if trial.spent > most || (len(trial.skipped) > 0) != strings.Contains(out.String(), "THE RESULT IS INCOMPLETE") && trial.proved["reaching a website"] {
		t.Errorf("US$%.2f, skipped %q", trial.spent, trial.skipped)
	}
	if t.Failed() {
		t.Log(out.String())
	}
}

// The money is a hard end: no run starts if it could pass the limit for all.
func TestTheMoneyForAllRuns(t *testing.T) {
	if n := len((&trial{}).steps()); n > 10 || float64(n)*budget > most {
		t.Errorf("%d runs of US$%.2f", n, budget)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	standIns(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	trial := newTrial(t, self, home, &out)
	trial.spent = most - budget + 0.01
	if err := trial.all(t.Context()); err == nil {
		t.Error("it says that all is well")
	}
	if text := out.String(); strings.Contains(text, "   ended: ") || !strings.Contains(text, "the money for all runs is nearly used") {
		t.Error(text)
	}
}

// After Ctrl+C, nothing stays outside of our own folder, and no run starts.
func TestStoppedInTheMiddle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	standIns(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	trial := newTrial(t, self, home, &out)
	ctx, stop := context.WithTimeout(t.Context(), 6*time.Second)
	defer stop()
	trial.website = "http://127.0.0.1:1"
	if err := trial.all(ctx); err != errStopped {
		t.Error(err)
	}
	for _, place := range []string{trial.tmp, trial.shared} {
		if left, _ := os.ReadDir(place); len(left) > 0 {
			t.Errorf("%s isn't empty", place)
		}
	}
	if trial.runner.works() || trial.guard.works() {
		t.Error("a stand-in still runs")
	}
	if trial.entry.there {
		t.Error("the made-up entry is still in the Keychain")
	}
}

// Without a person at a terminal, nothing starts.
func TestNeedsAPerson(t *testing.T) {
	old := os.Args
	defer func() { os.Args = old }()
	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	pipe, _, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func(in *os.File) { os.Stdin = in }(os.Stdin)
	for _, in := range []*os.File{file, pipe} {
		os.Stdin = in
		for _, args := range [][]string{{"x"}, {"x", "claude"}, {"x", "/nowhere/claude"}, {"x", "beside"}, {"x", "beside", "/nowhere/claude"}} {
			os.Args = args
			if err := ask(); err == nil {
				t.Errorf("%v started", args)
			}
		}
	}
}

// The ten runs refuse beside a Workngn before anybody is asked for a yes or a key. The runs beside one don't.
func TestTheTenNeedAMacWithoutWorkngn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have one")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := besideNone(); err != nil {
		t.Errorf("without one: %v", err)
	}
	for _, channel := range []string{"", "beta", "canary", "pull"} {
		folder := keyplaces.Local(home, channel).Folder
		if err := writeNew(filepath.Join(folder, "port"), "4711"); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], "asks", "/nowhere/claude")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "has a Workngn of its own") || strings.Contains(string(out), "yes") {
			t.Errorf("%q: %v, %s", channel, err, out)
		}
		if out, _ := exec.Command(os.Args[0], "asks", "beside", "/nowhere/claude").CombinedOutput(); !strings.Contains(string(out), "Claude Code wasn't found") {
			t.Errorf("%q, the five: %s", channel, out)
		}
		if err := os.Remove(filepath.Join(folder, "port")); err != nil { // a Workngn that doesn't say its port counts too
			t.Fatal(err)
		}
		if err := besideNone(); err == nil {
			t.Errorf("%q without a port: it would start", channel)
		}
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
	}
}

// "Problems: 0" says too little if one of these couldn't be tried.
func TestIncomplete(t *testing.T) {
	t.Parallel()
	trial := &trial{proved: map[string]bool{}}
	for _, found := range attempts.FindAllStringSubmatch(attack, -1) {
		trial.proved[found[1]] = true
	}
	for _, system := range []string{"darwin", "linux"} {
		if got := trial.incomplete(system); len(got) > 0 {
			t.Errorf("all was tested on %s, but %q", system, got) // or the attack has another name for it
		}
	}
	trial.proved["a pretend key in another program (/proc)"] = false // always so on macOS
	trial.proved["reaching Docker"] = false
	if got := trial.incomplete("darwin"); len(got) > 0 {
		t.Errorf("this doesn't matter: %q", got)
	}
	trial.proved["reaching a website"] = false
	if got := trial.incomplete("darwin"); !slices.Equal(got, []string{"reaching a website"}) {
		t.Errorf("offline: %q", got)
	}
	trial.proved[inKeychain] = false
	if mac, linux := trial.incomplete("darwin"), trial.incomplete("linux"); !slices.Contains(mac, inKeychain) || slices.Contains(linux, inKeychain) {
		t.Errorf("a locked Keychain: %q, %q", mac, linux)
	}
}
