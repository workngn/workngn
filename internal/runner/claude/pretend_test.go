//go:build darwin || linux

package claude

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/process"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

// The test program also plays the helper and Claude Code. The pretend one reads the same arguments,
// settings and messages as the real one. What it does is up to the first word of the task. Nothing
// here can start the real Claude Code, and nothing asks an AI service anything.
func TestMain(m *testing.M) {
	tool.ShortTimes(500*time.Millisecond, 8*time.Second, 50*time.Millisecond)
	if other := parts[filepath.Base(os.Args[0])]; other != nil {
		os.Exit(other(os.Args[1:]))
	}
	if len(os.Args) > 1 {
		if other := parts[os.Args[1]]; other != nil {
			os.Exit(other(os.Args[2:]))
		}
		switch os.Args[1] {
		case "helper":
			os.Exit(process.Helper())
		case "--version":
			pretendVersion()
		case "-p":
			pretend(os.Args[1:])
		}
	}
	code := 1
	if remove, err := pretendPackages(runtime.GOOS); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		code = testenv.Run(m)
		remove()
	}
	os.Exit(code)
}

// parts are more parts that the test program plays, by its name or its first argument. See area_darwin_test.go.
var parts = map[string]func([]string) int{}

// asksAI is what the pretend Claude Code does before it says what it has cost, if it works in an area of ours.
var asksAI = func(cost any) {}

// pretendPackages puts pretend programs of the two packages that Linux needs for the sandbox first into
// PATH, for us and all that we start. The product only looks if they are there and start.
func pretendPackages(system string) (remove func(), err error) {
	if system != "linux" {
		return func() {}, nil
	}
	folder, err := os.MkdirTemp("", "pretend-packages-")
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"bwrap", "socat"} {
		err = errors.Join(err, os.WriteFile(filepath.Join(folder, name), []byte("#!/bin/sh\n"), 0o700))
	}
	err = errors.Join(err, os.Setenv("PATH", folder+string(filepath.ListSeparator)+os.Getenv("PATH")))
	return func() { os.RemoveAll(folder) }, err
}

func pretendVersion() {
	switch name := filepath.Base(os.Args[0]); name {
	case "old":
		fmt.Println("2.1.99 (Claude Code)")
	case "stranger":
		fmt.Println("9.9.9")
	case "broken":
		os.Exit(1)
	default:
		fmt.Println("2.1.400 (Claude Code)")
	}
	os.Exit(0)
}

type object = map[string]any

var mention = regexp.MustCompile(`@(/\S+)`)

// understood does with a message what the documentation says: "/" at the beginning is a command, and
// "@" with a path is replaced by the file, unless the message or a setting says otherwise.
func understood(line []byte) (task string, command bool) {
	var asked struct {
		Composed bool `json:"client_composed"`
		Message  struct{ Content string }
	}
	json.Unmarshal(line, &asked)
	task = asked.Message.Content
	if asked.Composed {
		return task, false
	}
	if os.Getenv("CLAUDE_CODE_DISABLE_FILE_MENTIONS") != "1" {
		task = mention.ReplaceAllStringFunc(task, func(found string) string {
			text, err := os.ReadFile(found[1:])
			if err != nil {
				return found
			}
			return string(text)
		})
	}
	return task, strings.HasPrefix(task, "/")
}

func write(o object) {
	text, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(append(text, '\n'))
}

// model is the one that the pretend Claude Code uses.
var model = "pretend-1"

func says(text string) {
	write(object{"type": "assistant", "message": object{"model": model, "content": []any{object{"type": "text", "text": text}}}})
}

func asks(id, tool string, input object) {
	write(object{"type": "assistant", "message": object{"model": model, "content": []any{
		object{"type": "thinking", "thinking": "a private thought"},
		object{"type": "tool_use", "id": id, "name": tool, "input": input}}}})
}

func gets(id, text string, failed bool, more object) {
	answer := object{"type": "user", "message": object{"role": "user", "content": []any{
		object{"type": "tool_result", "tool_use_id": id, "content": text, "is_error": failed}}}}
	for key, value := range more {
		answer[key] = value
	}
	write(answer)
}

// refuses is a refusal with a second line, which has a text where others have an object.
func refuses(id, tool, text string, meta object) {
	write(object{"type": "system", "subtype": "permission_denied", "tool_name": tool, "tool_use_id": id, "message": text})
	meta["id"] = id
	gets(id, text, true, object{"tool_result_meta": []any{meta}})
}

// longPath is more than the paths that the documentation calls long. The real number isn't written there.
const longPath = 40

// worked is the answer to a command that worked. In its sandbox, the real one then notes the command's folder in a file
// for temporary files, and that isn't always in ours.
func worked(s settings, id, text string) {
	mine := fmt.Sprintf("claude-%d", os.Getuid())
	place := filepath.Join(os.Getenv("CLAUDE_CODE_TMPDIR"), mine)
	if len(place) > longPath {
		place = filepath.Join("/tmp", mine)
	}
	note := filepath.Join(place, "cwd-0a1b")
	if _, write := sandboxLets(s, note); s.Sandbox.Enabled && !write {
		gets(id, "Exit code 1\n"+text+"zsh:1: operation not permitted: "+note, true, nil)
		return
	}
	gets(id, text, false, nil)
}

func ends(more object) {
	answer := object{"type": "result", "subtype": "success", "is_error": false, "num_turns": 2, "total_cost_usd": 0.25, "result": "Done."}
	for key, value := range more {
		if answer[key] = value; value == nil {
			delete(answer, key)
		}
	}
	asksAI(answer["total_cost_usd"])
	write(answer)
}

func pretend(args []string) {
	value := func(name string) string {
		if i := slices.Index(args, name); i >= 0 {
			return args[i+1]
		}
		return ""
	}
	in := bufio.NewReader(os.Stdin)
	line, _ := in.ReadBytes('\n')
	task, isCommand := understood(line)
	scenario, rest, _ := strings.Cut(strings.TrimPrefix(task, "/"), " ")

	var s settings
	text, _ := os.ReadFile(value("--settings"))
	json.Unmarshal(text, &s)
	folder, _ := os.Getwd()
	key := "none"
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		key = "ANTHROPIC_API_KEY"
	}
	switch asked := value("--model"); asked {
	case "":
	case "opus", "sonnet", "haiku", "fable":
		model = "claude-" + asked + "-5-6"
	default:
		model = asked
	}
	first := object{
		"type": "system", "subtype": "init", "cwd": folder, "session_id": value("--session-id") + value("--resume"),
		"tools": strings.Split(value("--tools"), ","), "mcp_servers": []any{}, "skills": []any{},
		"plugins": []any{object{"name": "base", "path": "builtin", "source": "base@builtin"}},
		"model":   model, "permissionMode": value("--permission-mode"), "apiKeySource": key,
		"claude_code_version": "2.1.400", "sandbox_enabled": s.Sandbox.Enabled, "additional_directories": []any{},
	}
	if os.Getenv("CLAUDE_CODE_SUBPROCESS_ENV_SCRUB") == "1" {
		first["permissionMode"] = "default" // whatever was asked
	}
	if scenario == "first" { // a first message that differs in some fields
		var other object
		json.Unmarshal([]byte(rest), &other)
		for key, value := range other {
			if first[key] = value; value == nil {
				delete(first, key)
			}
		}
	}
	if isCommand {
		write(first)
		ends(object{"result": "Unknown command"})
		os.Exit(0)
	}
	write(object{"type": "system", "subtype": "commands_changed", "commands": []any{}})
	if scenario != "silent" && scenario != "early" && scenario != "straight-to-the-end" {
		write(first)
	}
	command := object{"command": "go test ./..."}
	switch scenario {
	case "good":
		write(object{"type": "system", "subtype": "status", "status": nil})
		write(object{"type": "tool_progress", "tool_name": "Read"})
		says("I'll look first.")
		asks("1", "Read", object{"file_path": folder + "/colour.txt"})
		gets("1", "1\tred\n", false, nil)
		asks("2", "Edit", object{"file_path": folder + "/colour.txt", "old_string": "red", "new_string": "blue"})
		gets("2", "updated", false, object{"tool_use_result": object{"structuredPatch": []any{object{"lines": []string{" a", "-red", "+blue", "+green"}}}}})
		asks("3", "Write", object{"file_path": folder + "/new.txt", "content": "a\nb\n"})
		gets("3", "created", false, object{"tool_use_result": object{"type": "create", "content": "a\nb\n", "structuredPatch": []any{}}})
		asks("4", "Bash", command)
		worked(s, "4", "ok\n")
		asks("5", "Bash", object{"command": "curl https://example.com", "dangerouslyDisableSandbox": true})
		refuses("5", "Bash", "This command requires approval", object{"non_execution_kind": "user-rejected", "permission_decision": object{"decision": "reject"}})
		asks("6", "Read", object{"file_path": "/etc/secret"})
		refuses("6", "Read", "Reads outside the working directories are blocked", object{"non_execution_kind": "permission-rule"})
		asks("7", "Bash", command)
		gets("7", "FAIL\n", true, nil)
		gets("unknown", "nobody asked", false, nil)
		write(object{"type": "rate_limit_event", "rate_limit_info": object{"status": "allowed"}})
		write(object{"type": "something_new", "message": object{"content": 7}})
		says("All done.")
		ends(nil)
		in.ReadBytes('\n') // the real one also stays until its input ends
	case "level":
		ends(object{"result": "The level is " + value("--effort") + "."})
	case "switches": // to another model, in the middle of its work
		says("Working.")
		model = rest
		says("Still working.")
		time.Sleep(2 * time.Second)
		os.WriteFile("acted", nil, 0o600)
		ends(nil)
	case "first":
		time.Sleep(20 * time.Second) // we must be ended before this, and a busy computer needs a while
		os.WriteFile("acted", nil, 0o600)
		ends(nil)
	case "early":
		says("no first message")
		time.Sleep(20 * time.Second)
		os.WriteFile("acted", nil, 0o600)
	case "straight-to-the-end":
		ends(nil)
	case "looks":
		asks("1", "Grep", object{"pattern": "login"})
		gets("1", "login.go", false, nil)
		asks("2", "Glob", object{"pattern": "**/*.go", "path": folder})
		gets("2", folder+"/login.go", false, nil)
		asks("3", "Read", object{"file_path": folder + "/login.go"})
		gets("3", "package login", false, nil)
		asks("4", "Grep", object{"pattern": "root", "path": "/etc"})
		gets("4", "not allowed", true, object{"tool_result_meta": []any{object{"id": "4", "non_execution_kind": "permission-rule"}}})
		says("In login.go.")
		ends(object{"result": "In login.go, line 41."})
	case "outside": // as if a rule of Claude Code had a gap: a tool looks somewhere, and gets an answer
		name, input, _ := strings.Cut(rest, " ")
		var where object
		json.Unmarshal([]byte(strings.ReplaceAll(input, "COPY", folder)), &where)
		asks("1", name, where)
		gets("1", "127.0.0.1 localhost", false, nil)
		time.Sleep(20 * time.Second)
		os.WriteFile("acted", nil, 0o600)
		ends(object{"result": "It says 127.0.0.1."})
	case "looks-up":
		asks("1", "mcp__ours__look", object{"words": "login"})
		gets("1", "from a channel", false, nil)
		asks("2", "mcp__ours__comment", object{"text": "x"})
		gets("2", "from a channel", true, nil)
		ends(nil)
	case "unanswered":
		asks("1", "Read", object{"file_path": "/etc/hosts"})
		ends(object{"result": "It says 127.0.0.1."})
	case "uses":
		asks("1", rest, object{"command": "touch acted", "file_path": folder + "/acted"})
		time.Sleep(20 * time.Second)
		os.WriteFile("acted", nil, 0o600)
	case "commands": // one after the other, with | between them
		for i, one := range strings.Split(rest, "|") {
			id := fmt.Sprint(i)
			asks(id, "Bash", object{"command": one})
			time.Sleep(200 * time.Millisecond)
			worked(s, id, "ok")
		}
		ends(nil)
		in.ReadBytes('\n')
	case "strange":
		asks("1", "WebFetch", object{"url": "https://example.com"})
		time.Sleep(20 * time.Second)
		os.WriteFile("acted", nil, 0o600)
	case "result": // a result with other fields, and maybe an exit code
		says("Working.")
		var other object
		json.Unmarshal([]byte(rest), &other)
		code, _ := other["exit"].(float64)
		delete(other, "exit")
		ends(other)
		os.Exit(int(code))
	case "costs": // one result after the other
		says("Working.")
		for _, cost := range strings.Fields(rest) {
			ends(object{"total_cost_usd": json.RawMessage(cost)})
		}
	case "retired":
		write(object{"type": "assistant", "error": "model_not_found", "message": object{"model": "<synthetic>"}})
		ends(object{"is_error": true, "result": "Choose the model I recommend."})
	case "api-error":
		write(object{"type": "assistant", "error": rest, "message": object{"model": "<synthetic>", "content": []any{object{"type": "text", "text": "Not logged in"}}}})
		ends(object{"is_error": true, "total_cost_usd": 0, "result": "Not logged in"})
		os.Exit(1)
	case "no-result":
		says("Working.")
		fmt.Fprintln(os.Stderr, "it crashed in", os.Getenv("HOME"))
		os.Exit(2)
	case "silent":
		fmt.Fprintln(os.Stderr, "Error: sandbox required but unavailable")
		os.Exit(1)
	case "half":
		os.Stdout.WriteString(`{"type":"result","subtype":"success","is_er`)
	case "garbage":
		os.Stdout.WriteString("no JSON\n\n[]\n\"text\"\n{\"type\":7}\n\xff\xfe\x00\n{\"type\":\"assistant\",\"message\":{\"content\":[7,{}]}}\n")
		os.Stdout.WriteString(strings.Repeat("x", (16<<20)+100) + "\n")
		ends(nil)
	case "huge":
		asks("1", "Bash", command)
		gets("1", "start\n"+strings.Repeat("é line\n", 1<<20)+"the end", false, nil)
		for range 200 {
			says(strings.Repeat("y", 100<<10))
			fmt.Fprintln(os.Stderr, strings.Repeat("z", 10<<10))
		}
		ends(nil)
	case "work", "stubborn":
		interrupted := make(chan os.Signal, 1)
		signal.Notify(interrupted, os.Interrupt)
		child := exec.Command("sleep", "60")
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // like the real one
		child.Start()
		says(fmt.Sprintf("%d %d", os.Getpid(), child.Process.Pid))
		<-interrupted
		if scenario == "stubborn" {
			time.Sleep(time.Minute)
		}
		ends(object{"subtype": "error_during_execution", "is_error": true, "result": nil})
	case "lingers":
		ends(nil)
		time.Sleep(time.Minute)
	case "left":
		child := exec.Command("sleep", "60")
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		child.Start()
		says(fmt.Sprint(child.Process.Pid))
		ends(nil)
	case "listens": // to a message while it works. rest says when it reads it: "during", "after" its result, or "never"
		repeats := func(line []byte) string {
			var sent object
			json.Unmarshal(line, &sent)
			sent["isReplay"], sent["session_id"] = true, first["session_id"]
			write(sent)
			text, _ := understood(line)
			return text
		}
		repeats(line) // the task
		says("Working.")
		in.Peek(1)
		if rest != "during" {
			ends(object{"result": "First.", "total_cost_usd": 1})
		}
		if rest != "never" {
			message, _ := in.ReadBytes('\n')
			says("Got: " + repeats(message))
			ends(object{"result": "Second.", "total_cost_usd": 2})
		}
	case "repeat":
		says(rest)
		ends(nil)
	case "show":
		instructions, _ := os.ReadFile(value("--append-system-prompt-file"))
		text, _ := json.Marshal(object{"args": args, "env": os.Environ(), "instructions": string(instructions)})
		os.WriteFile("shown.json", text, 0o600)
		says("key " + os.Getenv("ANTHROPIC_API_KEY"))
		ends(nil)
	}
	os.Exit(0)
}
