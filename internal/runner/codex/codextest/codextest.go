// Package codextest is a pretend Codex for tests of everything around it: the runner's own ones and those in a
// browser. It speaks the language of "codex app-server" as its source describes it for version 0.180.0, and asks
// no AI service anything. The package codex has a second one, which can do much more that is wrong.
package codextest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type object = map[string]any

// Model has a price in our list: US$2 and US$10 for a million tokens.
const Model = "gpt-6.1-sol"

const session = "0199a213-81c0-7800-8aa1-bbab2a035a53"

// Is says whether a program was started as Codex.
func Is(arguments []string) bool {
	return len(arguments) > 1 && (arguments[1] == "app-server" || arguments[1] == "--version" && os.Getenv("CODEX_HOME") != "")
}

// Turn is the work on one task.
type Turn struct {
	Rules  string // our instructions
	Task   string
	GoesOn bool // with an earlier session

	mu     sync.Mutex
	folder string
	record string // the file with the session
	total  int64
	items  int
}

// Main does what a program that was started as Codex has to do. work is the agent.
func Main(work func(*Turn)) {
	if os.Args[1] == "--version" {
		fmt.Println("codex-cli 0.180.0")
		return
	}
	home := os.Getenv("CODEX_HOME")
	folder, _ := os.Getwd()
	t := &Turn{folder: folder}
	settings := ReadSettings(filepath.Join(home, "config.toml"))
	in := bufio.NewReader(os.Stdin)
	signedIn := false
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var m struct {
			Method string
			ID     any
			Params object
		}
		if err := json.Unmarshal(line, &m); err != nil {
			panic(err)
		}
		answer := func(result object) { t.write(object{"id": m.ID, "result": result}) }
		text := func(name string) string { text, _ := m.Params[name].(string); return text }
		switch m.Method {
		case "initialize":
			answer(object{"userAgent": "workbench_runner/0.180.0 (pretend)", "codexHome": home})
		case "config/read":
			answer(object{"config": settings, "layers": []any{object{"name": object{"type": "user", "file": filepath.Join(home, "config.toml")}, "config": settings}}})
		case "configRequirements/read":
			answer(object{"requirements": nil})
		case "account/login/start":
			signedIn = text("apiKey") != ""
			answer(object{"type": "apiKey"})
		case "thread/start", "thread/resume":
			if t.GoesOn = m.Method == "thread/resume"; t.GoesOn {
				found, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+text("threadId")+".jsonl"))
				t.record = found[0]
				record, _ := os.ReadFile(t.record)
				fmt.Sscan(string(record), &t.total)
			} else {
				t.record = filepath.Join(home, "sessions", "2026", "12", "25", "rollout-2026-12-25T10-00-00-"+session+".jsonl")
				os.MkdirAll(filepath.Dir(t.record), 0o700)
			}
			if !signedIn {
				t.write(object{"id": m.ID, "error": object{"message": "not signed in"}})
				continue
			}
			t.Rules = text("developerInstructions")
			model := text("model")
			if model == "" {
				model = Model
			}
			answer(object{"thread": object{"id": session}, "model": model, "modelProvider": "openai", "cwd": folder, "approvalPolicy": "never", "instructionSources": []any{},
				"sandbox": object{"type": "workspaceWrite"}, "activePermissionProfile": object{"id": settings["default_permissions"]}, "reasoningEffort": settings["model_reasoning_effort"]})
			if t.GoesOn { // the real one repeats the last count, with the ID of the old turn
				t.count("turn-0", 0)
			}
		case "turn/start":
			t.Task = m.Params["input"].([]any)[0].(object)["text"].(string)
			answer(object{"turn": object{"id": "turn-1"}})
			t.tell("turn/started", object{"turn": object{"id": "turn-1"}})
			go func() {
				work(t)
				t.count("turn-1", 100_000) // US$0.20
				os.WriteFile(t.record, fmt.Appendln(nil, t.total), 0o600)
				t.tell("turn/completed", object{"turn": object{"id": "turn-1", "status": "completed"}})
			}()
		case "turn/steer": // a message for the working agent
			answer(object{"turnId": "turn-1"})
			t.item(object{"type": "userMessage", "clientId": m.Params["clientUserMessageId"]})
		}
	}
}

// Says is a message of the agent. The last one is its result.
func (t *Turn) Says(text string) { t.item(object{"type": "agentMessage", "text": text}) }

// Runs shows a command. Nothing is started.
func (t *Turn) Runs(command, output string, code int) {
	begun := object{"type": "commandExecution", "command": command, "status": "inProgress"}
	t.tell("item/started", object{"item": begun})
	t.item(object{"type": "commandExecution", "command": command, "status": "completed", "aggregatedOutput": output, "exitCode": code})
}

// Writes makes a file with this text.
func (t *Turn) Writes(name, text string) {
	path := filepath.Join(t.folder, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		panic(err)
	}
	t.item(object{"type": "fileChange", "status": "completed", "changes": []any{object{"path": path, "kind": object{"type": "add"}, "diff": text}}})
}

func (t *Turn) item(one object) { t.tell("item/completed", object{"item": one}) }

func (t *Turn) count(turn string, tokens int64) {
	count := func(input int64) object {
		return object{"inputTokens": input, "outputTokens": 0, "cachedInputTokens": 0, "cacheWriteInputTokens": 0}
	}
	t.total += tokens
	t.write(object{"method": "thread/tokenUsage/updated", "params": object{"threadId": session, "turnId": turn,
		"tokenUsage": object{"total": count(t.total), "last": count(tokens)}}})
}

func (t *Turn) tell(method string, params object) {
	params["threadId"], params["turnId"] = session, "turn-1"
	t.write(object{"method": method, "params": params})
}

func (t *Turn) write(line object) {
	text, err := json.Marshal(line)
	if err != nil {
		panic(err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	os.Stdout.Write(append(text, '\n'))
}
