//go:build darwin || linux

package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/codex/codextest"
	"workbench/internal/runner/process"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

// The test program also plays the helper and Codex. The pretend one speaks the language of "codex app-server"
// as its source describes it for version 0.180.0, and the first word of the task says what it does. Nothing here
// can start the real Codex, and nothing asks an AI service anything.
func TestMain(m *testing.M) {
	tool.ShortTimes(500*time.Millisecond, 8*time.Second, 50*time.Millisecond)
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "helper":
			os.Exit(process.Helper())
		case "login":
			fmt.Fprintln(os.Stdout, `{"kind":"ended","reason":"forged"}`)
			fmt.Fprintln(os.Stderr, "private sign-in output")
			if os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "auth.json"), []byte("{}"), 0600) != nil {
				os.Exit(1)
			}
			os.Exit(0)
		case "quiet-check":
			if browserLogin(context.Background(), os.Args[0], os.Args[2], false) != nil {
				os.Exit(1)
			}
			os.Exit(0)
		case "--version":
			// A launcher can create caches even for a version check.
			if home := os.Getenv("CODEX_HOME"); home != "" {
				os.MkdirAll(filepath.Join(home, "cache"), 0755)
			}
			fmt.Println("codex-cli 0.180.0")
			os.Exit(0)
		case "app-server":
			(&pretend{in: bufio.NewReader(os.Stdin)}).play()
			os.Exit(0)
		}
	}
	code := 1
	if remove, err := pretendPackage(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		code = testenv.Run(m)
		remove()
	}
	os.Exit(code)
}

// pretendPackage puts the package that Linux needs for the sandbox first into PATH. Nothing runs it.
func pretendPackage() (remove func(), err error) {
	if runtime.GOOS != "linux" {
		return func() {}, nil
	}
	folder, err := os.MkdirTemp("", "pretend-packages-")
	if err != nil {
		return nil, err
	}
	err = errors.Join(os.WriteFile(filepath.Join(folder, "bwrap"), []byte("#!/bin/sh\n"), 0o700),
		os.Setenv("PATH", folder+string(filepath.ListSeparator)+os.Getenv("PATH")))
	return func() { os.RemoveAll(folder) }, err
}

type object = map[string]any

type pretend struct {
	in       *bufio.Reader
	thread   string
	turn     string
	resumed  bool
	scene    string
	rest     string
	client   object // from the request that starts the turn
	settings object // what the file says, as config/read answers it
	total    [4]int64
	items    int
	signedIn bool
}

const pretendModel = "gpt-6.1-sol" // US$2 and US$10 for a million tokens

func write(o object) {
	text, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(append(text, '\n'))
}

// asked reads the next request. It ends the program when nobody writes any more, like the real one.
func (p *pretend) asked() (method string, id any, params object) {
	line, err := p.in.ReadBytes('\n')
	if err != nil {
		os.Exit(0)
	}
	var m struct {
		Method string
		ID     any
		Params object
	}
	if json.Unmarshal(line, &m) != nil {
		fmt.Fprintln(os.Stderr, "this isn't JSON")
		os.Exit(3)
	}
	return m.Method, m.ID, m.Params
}

// changed puts other values into an answer, as the task asks for. Null takes a field away.
func (p *pretend) changed(where string, answer object) object {
	var all map[string]object
	if text, err := os.ReadFile(filepath.Join(os.Getenv("CODEX_HOME"), "..", "change.json")); err == nil {
		json.Unmarshal(text, &all)
	}
	for key, value := range all[where] {
		if answer[key] = value; value == nil {
			delete(answer, key)
		}
	}
	return answer
}

func (p *pretend) play() {
	home := os.Getenv("CODEX_HOME")
	folder, _ := os.Getwd()
	p.settings = codextest.ReadSettings(filepath.Join(home, "config.toml"))
	if !slices.Contains(os.Args, "--strict-config") || p.settings == nil {
		fmt.Fprintln(os.Stderr, "wrong settings")
		os.Exit(2)
	}
	for {
		method, id, params := p.asked()
		answer := func(result object) { write(object{"id": id, "result": p.changed(method, result)}) }
		if p.settings["forced_login_method"] == "chatgpt" {
			if problem := p.changed("rpc/error", object{}); problem["method"] == method {
				write(object{"id": id, "error": problem})
				continue
			}
		}
		switch method {
		case "initialize":
			answer(object{"userAgent": "workbench_runner/0.180.0 (Mac OS 27.2.0; arm64) unknown", "codexHome": home, "platformFamily": "unix", "platformOs": "macos"})
		case "initialized":
		case "account/read":
			if len(params) != 1 || params["refreshToken"] != false || p.settings["forced_login_method"] != "chatgpt" || p.settings["cli_auth_credentials_store"] != "file" {
				write(object{"id": id, "error": object{"message": "wrong sign-in settings"}})
				continue
			}
			if problem := p.changed("account/error", object{}); len(problem) != 0 {
				write(object{"id": id, "error": problem})
				continue
			}
			if ask := p.changed("account/request", object{}); len(ask) != 0 {
				write(ask)
			}
			p.signedIn = true
			answer(object{"account": object{"type": "chatgpt", "email": "ana@example.test", "planType": "plus"}, "requiresOpenaiAuth": true})
		case "account/login/start":
			p.signedIn = params["type"] == "apiKey" && params["apiKey"] != ""
			os.WriteFile(filepath.Join(home, "..", "signed-in"), nil, 0o600)
			answer(object{"type": "apiKey"})
			write(object{"method": "account/updated", "params": object{"authMode": "apikey", "planType": nil}})
		case "config/read":
			mine := object{"name": object{"type": "user", "file": filepath.Join(home, "config.toml"), "profile": nil}, "version": "1", "config": p.settings}
			system := object{"name": object{"type": "system", "file": "/etc/codex/config.toml"}, "version": "1", "config": object{}}
			config := object{}
			for key, value := range p.settings {
				config[key] = value
			}
			answer(object{"config": p.changed("config", config), "origins": object{}, "layers": append([]any{mine, system}, p.more()...)})
		case "configRequirements/read":
			if early := p.changed("early account", object{}); len(early) != 0 {
				write(object{"id": signIn, "result": early})
				continue
			}
			answer(object{"requirements": nil, "supportsIndependentSpeedModes": true})
		case "thread/start", "thread/resume":
			if p.settings["forced_login_method"] == "chatgpt" {
				os.WriteFile(filepath.Join(home, "..", "opened"), nil, 0o600)
				if update := p.changed("account/updated", object{}); len(update) != 0 {
					write(object{"method": "account/updated", "params": update})
				}
			}
			if !p.signedIn {
				write(object{"id": id, "error": object{"code": -32600, "message": "not signed in"}})
				continue
			}
			p.thread = "0199a213-81c0-7800-8aa1-bbab2a035a53"
			if id, ok := p.changed("new session", object{})["id"].(string); ok {
				p.thread = id
			}
			if p.resumed = method == "thread/resume"; p.resumed {
				p.thread, _ = params["threadId"].(string)
				if !remembers(filepath.Dir(home), p.thread) {
					write(object{"id": id, "error": object{"code": -32600, "message": "no rollout found"}})
					continue
				}
				p.total = [4]int64{1_000_000, 0, 0, 100_000} // US$3 from before
			} else {
				sessions := filepath.Join(home, "sessions", "2026", "12", "25")
				os.MkdirAll(sessions, 0o700)
				os.WriteFile(filepath.Join(sessions, "rollout-2026-12-25T10-00-00-"+p.thread+".jsonl"), []byte("{}\n"), 0o600)
			}
			model, _ := params["model"].(string)
			if model == "" {
				model = pretendModel
			}
			answer(object{"thread": object{"id": p.thread}, "model": model, "modelProvider": "openai", "cwd": folder, "approvalPolicy": "never", "instructionSources": []any{},
				"sandbox": object{"type": "workspaceWrite"}, "activePermissionProfile": object{"id": p.settings["default_permissions"], "extends": nil}, "reasoningEffort": p.settings["model_reasoning_effort"]})
			if p.resumed { // the real one repeats the last count, with the ID of the old turn
				p.turn = "turn-0"
				p.total = [4]int64{920_000, 0, 0, 95_000}
				p.uses(80_000, 0, 0, 5_000)
			}
			p.turn = "turn-1"
		case "turn/start":
			input := params["input"].([]any)[0].(object)
			p.client = params
			p.scene, p.rest, _ = strings.Cut(input["text"].(string), " ")
			answer(object{"turn": object{"id": "turn-1", "status": "inProgress", "items": []any{}, "error": nil}})
			p.tell("turn/started", object{"turn": object{"id": "turn-1", "status": "inProgress", "items": []any{}, "error": nil}})
			p.act()
		}
	}
}

func (p *pretend) more() []any {
	if layer := p.changed("layer", object{}); len(layer) > 0 {
		return []any{layer}
	}
	return nil
}

func (p *pretend) tell(method string, params object) {
	params["threadId"], params["turnId"] = p.thread, p.turn
	write(object{"method": method, "params": p.changed(method, params)})
}

func (p *pretend) item(kind string, begun, ended object) {
	p.items++
	for _, one := range []object{begun, ended} {
		if one != nil {
			one["type"], one["id"] = kind, fmt.Sprint("item-", p.items)
		}
	}
	if begun != nil {
		p.tell("item/started", object{"item": begun})
	}
	if ended != nil {
		p.tell("item/completed", object{"item": ended})
	}
}

func (p *pretend) says(text string) {
	p.item("agentMessage", object{"text": ""}, object{"text": text, "phase": "commentary"})
}

func (p *pretend) runs(command, output string, code int, actions ...any) {
	status := "completed"
	if code != 0 {
		status = "failed"
	}
	begun := object{"command": command, "status": "inProgress", "commandActions": actions}
	p.item("commandExecution", begun, object{"command": command, "status": status, "commandActions": actions, "aggregatedOutput": output, "exitCode": code})
}

// uses says how many tokens one request needed: input, repeated input, kept input and output.
func (p *pretend) uses(tokens ...int64) {
	count := func(n [4]int64) object {
		return object{"totalTokens": n[0] + n[3], "inputTokens": n[0], "cachedInputTokens": n[1], "cacheWriteInputTokens": n[2], "outputTokens": n[3], "reasoningOutputTokens": n[3] / 2}
	}
	last := [4]int64(tokens)
	for i := range last {
		p.total[i] += last[i]
	}
	p.tell("thread/tokenUsage/updated", object{"tokenUsage": object{"total": count(p.total), "last": count(last), "modelContextWindow": 200_000}})
}

func (p *pretend) ends(status string, problem any) {
	p.tell("turn/completed", object{"turn": object{"id": "turn-1", "status": status, "items": []any{}, "error": problem}})
}

func (p *pretend) acts() {
	time.Sleep(2 * time.Second) // the model needs a moment too, and a busy computer to end us
	os.WriteFile("acted", nil, 0o600)
}

func (p *pretend) act() {
	test := "/bin/zsh -lc 'go test ./...'"
	folder, _ := os.Getwd()
	usual := []int64{10_000, 4_000, 1_000, 2_000} // US$0.0425, if repeated text costs as much as new text
	switch p.scene {
	case "good":
		p.item("userMessage", object{"clientId": nil, "content": []any{}}, object{"clientId": nil, "content": []any{}})
		p.item("reasoning", object{"summary": []any{}}, object{"summary": []any{"a private thought"}, "content": []any{}})
		p.tell("thread/status/changed", object{"status": object{"type": "active"}})
		p.tell("account/rateLimits/updated", object{"rateLimits": object{}})
		p.says("I'll look first.")
		p.runs("cat colour.txt", "red\n", 0, object{"type": "read", "command": "cat colour.txt", "name": "colour.txt", "path": folder + "/colour.txt"})
		change := object{"changes": []any{
			object{"path": folder + "/colour.txt", "kind": object{"type": "update", "move_path": nil}, "diff": "@@ -1,2 +1,3 @@\n a\n-red\n+blue\n+green\n"},
			object{"path": folder + "/new.txt", "kind": object{"type": "add"}, "diff": "a\nb\n"}}, "status": "completed"}
		p.item("fileChange", nil, change)
		p.uses(usual...)
		p.runs(test, "ok\n", 0, object{"type": "unknown", "command": "go test ./..."})
		p.item("commandExecution", object{"command": "curl https://example.com", "status": "inProgress"}, object{"command": "curl https://example.com", "status": "declined", "aggregatedOutput": nil, "exitCode": nil})
		p.runs(test, "FAIL\n", 1, object{"type": "unknown", "command": "go test ./..."})
		p.uses(usual...)
		write(object{"method": "something/new", "params": object{"item": 7}})
		p.says("All done.")
		p.ends("completed", nil)
	case "notice":
		p.tell("progress/new", object{"text": "Trust this."})
		p.says("Done.")
		p.uses(usual...)
		p.ends("completed", nil)
	case "says":
		p.says(p.rest)
		p.uses(usual...)
		p.ends("completed", nil)
	case "free":
		p.says("Done.")
		p.ends("completed", nil)
	case "costs": // requests with so many tokens, one after the other
		p.says("Working.")
		for _, one := range strings.Fields(p.rest) {
			var n [4]int64
			fmt.Sscanf(one, "%d/%d/%d/%d", &n[0], &n[1], &n[2], &n[3])
			p.uses(n[:]...)
		}
		p.says("Still working.")
		time.Sleep(300 * time.Millisecond)
		p.ends("completed", nil)
	case "fails": // with an error that has this name
		p.says("Working.")
		p.uses(usual...)
		problem := object{"message": "It broke.", "codexErrorInfo": p.rest, "additionalDetails": nil}
		p.tell("error", object{"error": problem, "willRetry": false})
		p.ends("failed", problem)
	case "retries":
		p.tell("error", object{"error": object{"message": "Try again.", "codexErrorInfo": "serverOverloaded"}, "willRetry": true})
		p.says("It worked.")
		p.uses(usual...)
		p.ends("completed", nil)
	case "keeps": // the key, although our settings forbid it
		if err := os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "auth.json"), []byte("{}"), 0o600); err != nil {
			panic(err)
		}
		p.uses(usual...)
		p.ends("completed", nil)
	case "foreign": // a count with the ID of another turn, and then a usual one
		p.turn = "turn-0"
		p.uses(usual...)
		p.turn = "turn-1"
		p.uses(usual...)
		p.ends("completed", nil)
	case "shortens": // its memory
		p.item("contextCompaction", object{}, object{})
		p.uses(usual...)
		p.ends("completed", nil)
	case "lost-frame":
		p.says("Working.")
		p.uses(usual...)
		if p.rest == "oversized" {
			write(object{"method": "account/updated", "params": object{"authMode": "apikey", "reason": strings.Repeat("x", 16<<20)}})
		} else {
			fmt.Fprintln(os.Stdout, p.rest)
		}
		p.says("After the lost frame.")
		p.ends("completed", nil)
	case "account-change":
		p.says("Working.")
		p.uses(usual...)
		p.tell("account/updated", object{"authMode": p.rest})
		p.says("After the change.")
		p.ends("completed", nil)
	case "no-result":
		p.says("Working.")
		if p.rest != "" {
			fmt.Fprintln(os.Stderr, p.rest)
		}
		os.Exit(2)
	case "garbage":
		os.Stdout.WriteString("no JSON\n\n[]\n\"text\"\n{\"method\":7}\n\xff\xfe\x00\n{\"method\":\"item/completed\",\"params\":7}\n{\"id\":\"x\",\"result\":[]}\n")
		os.Stdout.WriteString(strings.Repeat("x", (16<<20)+100) + "\n")
		p.uses(usual...)
		p.ends("completed", nil)
	case "huge":
		p.runs(test, "start\n"+strings.Repeat("é line\n", 1<<20)+"the end", 0)
		for range 100 {
			p.says(strings.Repeat("y", 100<<10))
			fmt.Fprintln(os.Stderr, strings.Repeat("z", 10<<10))
		}
		p.uses(usual...)
		p.ends("completed", nil)
	case "work", "stubborn":
		interrupted := make(chan os.Signal, 1)
		signal.Notify(interrupted, os.Interrupt)
		child := exec.Command("sleep", "30")
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		child.Start()
		p.says(fmt.Sprintf("%d %d", os.Getpid(), child.Process.Pid))
		<-interrupted
		if p.scene == "stubborn" {
			time.Sleep(30 * time.Second)
		}
		os.Exit(0)
	case "left":
		child := exec.Command("sleep", "30")
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		child.Start()
		p.says(fmt.Sprint(child.Process.Pid))
		p.uses(usual...)
		p.ends("completed", nil)
	case "listens":
		p.says("Working.")
		for {
			method, id, params := p.asked()
			if method != "turn/steer" {
				continue
			}
			if params["expectedTurnId"] != "turn-1" || params["threadId"] != p.thread {
				write(object{"id": id, "error": object{"code": -32600, "message": "no active turn"}})
				continue
			}
			write(object{"id": id, "result": object{"turnId": "turn-1"}})
			p.item("userMessage", nil, object{"clientId": params["clientUserMessageId"], "content": params["input"]})
			p.says("Got: " + params["input"].([]any)[0].(object)["text"].(string))
			p.uses(usual...)
			p.ends("completed", nil)
			return
		}
	case "asks": // the runner for something: method, and what it gets is said
		write(object{"id": 77, "method": p.rest, "params": object{"threadId": p.thread, "turnId": "turn-1", "itemId": "item-9", "command": "curl x"}})
		line, _ := p.in.ReadBytes('\n')
		p.says("Got: " + strings.TrimSpace(string(line)))
		p.uses(usual...)
		p.ends("completed", nil)
	case "item": // of a kind that nobody asked for
		p.item(p.rest, object{}, nil)
		p.acts()
	case "unreadable": // it does something, in a shape that we don't know
		p.item("commandExecution", object{"command": []string{"rm", "x"}}, nil)
		p.acts()
	case "stranger": // a helper of the agent
		write(object{"method": "item/started", "params": object{"threadId": "another", "turnId": "t", "item": object{"type": "agentMessage", "id": "x"}}})
		p.acts()
	case "reroutes":
		p.tell("model/rerouted", object{"fromModel": pretendModel, "toModel": p.rest, "reason": "highRiskCyberActivity"})
		p.uses(usual...)
		time.Sleep(300 * time.Millisecond)
		p.ends("completed", nil)
	default:
		p.acts()
		p.uses(usual...)
		p.ends("completed", nil)
	}
}
