// Package opencodetest is a pretend OpenCode for tests of everything around it: the runner's own ones and those in a
// browser. It also plays Sandbox Runtime, without any protection, and a model on this computer. It speaks the language
// of "opencode acp" as its source describes it for version 2.6.7. The package opencode has a second one, which can
// do much more that is wrong.
package opencodetest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type object = map[string]any

const session = "ses_0123456789abcdef"

// Is says whether a program was started as OpenCode or as Sandbox Runtime.
func Is(arguments []string) bool {
	if len(arguments) == 2 && arguments[1] == "--version" {
		name := filepath.Base(arguments[0])
		return name == "opencode" || name == "srt"
	}
	return len(arguments) > 1 && arguments[len(arguments)-1] == "acp"
}

// Turn is the work on one task.
type Turn struct {
	Rules  string // our instructions
	Task   string
	GoesOn bool // with an earlier session

	folder string
	model  [3]string // the relay's address, its word and the model
	calls  int
}

// Main does what a program that was started as one of the two has to do, and returns its exit code. work is the agent.
func Main(work func(*Turn)) int {
	if strings.Contains(strings.Join(append(os.Environ(), os.Args...), "\n"), "made-up_KEY") { // the keys of our tests
		fmt.Fprintln(os.Stderr, "a key is in the start settings")
		return 97
	}
	switch {
	case os.Args[1] == "--version" && filepath.Base(os.Args[0]) == "srt":
		fmt.Println("0.0.84")
		return 0
	case os.Args[1] == "--version":
		fmt.Println("opencode v2.6.7")
		return 0
	case os.Args[1] == "--settings":
		return sandboxed()
	}
	var config struct {
		Agent     string `json:"default_agent"`
		Providers map[string]struct {
			Settings struct{ BaseURL, APIKey string }
			Models   map[string]struct{ ModelID string }
		}
	}
	if err := json.Unmarshal([]byte(os.Getenv("OPENCODE_CONFIG_CONTENT")), &config); err != nil {
		fmt.Fprintln(os.Stderr, "wrong settings")
		return 2
	}
	service := config.Providers["workbench"]
	folder, _ := os.Getwd()
	t := &Turn{folder: folder, model: [3]string{service.Settings.BaseURL, service.Settings.APIKey, service.Models["chosen"].ModelID}}
	rules, _ := os.ReadFile(filepath.Join(os.Getenv("OPENCODE_CONFIG_DIR"), "AGENTS.md"))
	t.Rules = string(rules)
	remembers := filepath.Join(os.Getenv("XDG_DATA_HOME"), "session")
	var chosen any
	options := func() []any {
		return []any{object{"id": "model", "currentValue": chosen, "options": []any{object{"value": "workbench/chosen"}}},
			object{"id": "mode", "currentValue": config.Agent, "options": []any{}}}
	}
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return 0
		}
		var m struct {
			Method string
			ID     any
			Params struct {
				SessionID string
				Value     any
				Prompt    []struct{ Text string }
			}
		}
		if err := json.Unmarshal(line, &m); err != nil {
			panic(err)
		}
		answer := func(result object) { write(object{"id": m.ID, "result": result}) }
		switch m.Method {
		case "initialize":
			answer(object{"protocolVersion": 1, "agentInfo": object{"name": "OpenCode", "version": "2.6.7"}})
		case "session/new":
			if err := os.MkdirAll(filepath.Dir(remembers), 0o700); err != nil {
				panic(err)
			}
			if err := os.WriteFile(remembers, []byte(session), 0o600); err != nil {
				panic(err)
			}
			answer(object{"sessionId": session, "configOptions": options()})
		case "session/resume":
			if text, _ := os.ReadFile(remembers); string(text) != m.Params.SessionID {
				write(object{"id": m.ID, "error": object{"code": -32602, "message": "no such session"}})
				continue
			}
			t.GoesOn = true
			answer(object{"configOptions": options()})
		case "session/set_config_option":
			chosen = m.Params.Value
			answer(object{"configOptions": options()})
		case "session/prompt":
			t.Task = m.Params.Prompt[0].Text
			if err := t.Asks(); err != nil {
				write(object{"id": m.ID, "error": object{"code": -32603, "message": err.Error()}})
				continue
			}
			work(t)
			answer(object{"stopReason": "end_turn"})
		case "session/cancel":
			return 0
		}
	}
}

// sandboxed starts OpenCode as Sandbox Runtime does, but nothing holds it.
func sandboxed() int {
	var settings struct {
		Network struct {
			Strict bool `json:"strictAllowlist"`
		}
		Filesystem struct{ DenyRead []string }
	}
	text, _ := os.ReadFile(os.Args[2])
	if json.Unmarshal(text, &settings) != nil || !settings.Network.Strict || len(settings.Filesystem.DenyRead) == 0 {
		fmt.Fprintln(os.Stderr, "wrong settings")
		return 2
	}
	cmd := exec.Command(os.Args[3], os.Args[4:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if cmd.Run() != nil {
		return 1
	}
	return 0
}

// Asks sends one more request to the model.
func (t *Turn) Asks() error { return ask(t.model[0], t.model[1], t.model[2]) }

// ask goes through the runner's relay.
func ask(address, word, model string) error {
	body, err := json.Marshal(object{"model": model, "stream": true, "messages": []any{object{"role": "user", "content": "Hello"}}})
	if err != nil {
		return err
	}
	q, err := http.NewRequest(http.MethodPost, address+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return err
	}
	q.Header.Set("Authorization", "Bearer "+word)
	answer, err := (&http.Client{Transport: &http.Transport{}}).Do(q) // without a proxy
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	said, err := io.ReadAll(answer.Body)
	if err == nil && (answer.StatusCode != http.StatusOK || !strings.Contains(string(said), "[DONE]")) {
		err = fmt.Errorf("the model answered %d", answer.StatusCode)
	}
	return err
}

// Model plays a model on this computer. It refuses every request that has a key, because such a model gets none.
func Model(name string) http.Handler { return answers(name, "") }

// Company plays one that wants its key in every request, and says how many tokens each one used.
func Company(model, key string) http.Handler { return answers(model, "Bearer "+key) }

func answers(name, sign string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var asked struct{ Model string }
		if q.URL.Path != "/v1/chat/completions" || q.Header.Get("Authorization") != sign || json.NewDecoder(q.Body).Decode(&asked) != nil || asked.Model != name {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, `data: {"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200}}`+"\n\ndata: [DONE]\n\n")
	})
}

// Says is a message of the agent. The last one is its result.
func (t *Turn) Says(text string) {
	t.calls++
	t.tell(object{"sessionUpdate": "agent_message_chunk", "messageId": fmt.Sprint("msg_", t.calls), "content": object{"type": "text", "text": text}})
}

// Runs shows a command. Nothing is started.
func (t *Turn) Runs(command, output string, code int) {
	t.uses("shell", object{"command": command}, object{"exit": code, "status": "completed"}, output)
}

// Writes makes a file with this text.
func (t *Turn) Writes(name, text string) {
	path := filepath.Join(t.folder, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		panic(err)
	}
	t.uses("write", object{"path": path}, object{"files": []any{object{"file": path, "additions": 1, "deletions": 0}}}, "done")
}

func (t *Turn) uses(name string, input, result object, output string) {
	t.calls++
	id := fmt.Sprint("call_", t.calls)
	t.tell(object{"sessionUpdate": "tool_call", "toolCallId": id, "name": name, "status": "pending", "rawInput": object{}})
	t.tell(object{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "in_progress", "rawInput": input})
	t.tell(object{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "rawOutput": object{"metadata": result},
		"content": []any{object{"type": "content", "content": object{"type": "text", "text": output}}}})
}

func (t *Turn) tell(update object) {
	write(object{"method": "session/update", "params": object{"sessionId": session, "update": update}})
}

func write(line object) {
	line["jsonrpc"] = "2.0"
	text, err := json.Marshal(line)
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(append(text, '\n'))
}
