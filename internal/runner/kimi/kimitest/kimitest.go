// Package kimitest is a pretend Kimi for tests of everything around it: the runner's own ones and those in a browser. It also
// plays Sandbox Runtime, without any protection, and the AI service. It speaks the language of "kimi acp" as its source
// describes it for version 2.11.0. The package kimi has a second one, which can do much more that is wrong.
package kimitest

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
	"regexp"
	"strings"
)

type object = map[string]any

const session = "session_0123456789abcdef"

// Is says whether a program was started as Kimi, or as Sandbox Runtime for it.
func Is(arguments []string) bool {
	return os.Getenv("KIMI_CODE_HOME") != "" && len(arguments) > 1 && (arguments[1] == "--version" || arguments[len(arguments)-1] == "acp")
}

// Turn is the work on one task.
type Turn struct {
	Rules  string // our instructions
	Task   string
	GoesOn bool // with an earlier session

	folder string
	config string // its settings
	in     *bufio.Reader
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
		fmt.Println("kimi 2.11.0")
		return 0
	case filepath.Base(os.Args[0]) == "node": // with our script, which would start the rest in the area, see srt.Beside
		os.Args = append([]string{"srt", "--settings", os.Args[3]}, os.Args[6:]...)
		return sandboxed()
	case os.Args[1] == "--settings":
		return sandboxed()
	}
	memory := os.Getenv("KIMI_CODE_HOME")
	config, _ := os.ReadFile(filepath.Join(memory, "config.toml"))
	rules, _ := os.ReadFile(filepath.Join(memory, "AGENTS.md"))
	folder, _ := os.Getwd()
	t := &Turn{Rules: string(rules), folder: folder, config: string(config), in: bufio.NewReader(os.Stdin)}
	if !strings.Contains(t.config, "decision = \"ask\"\npattern = \"*\"") {
		fmt.Fprintln(os.Stderr, "wrong settings")
		return 2
	}
	remembers := filepath.Join(memory, "sessions", "session")
	options := []any{object{"id": "model", "currentValue": "workbench/chosen", "options": []any{object{"value": "workbench/chosen"}}},
		object{"id": "mode", "currentValue": "default", "options": []any{}}}
	for {
		m, ok := t.next()
		if !ok {
			return 0
		}
		answer := func(result object) { write(object{"id": m.ID, "result": result}) }
		switch m.Method {
		case "initialize":
			answer(object{"protocolVersion": 1, "agentInfo": object{"name": "Kimi Code CLI", "version": "2.11.0"}})
		case "session/new":
			if err := os.MkdirAll(filepath.Dir(remembers), 0o700); err != nil {
				panic(err)
			}
			if err := os.WriteFile(remembers, []byte(session), 0o600); err != nil {
				panic(err)
			}
			answer(object{"sessionId": session, "configOptions": options})
		case "session/resume":
			if text, _ := os.ReadFile(remembers); string(text) != m.Params.SessionID {
				write(object{"id": m.ID, "error": object{"code": -32602, "message": "no such session"}})
				continue
			}
			t.GoesOn = true
			answer(object{"configOptions": options})
		case "session/set_config_option":
			answer(object{"configOptions": options})
		case "session/prompt":
			t.Task = m.Params.Prompt[0].Text
			work(t)
			answer(object{"stopReason": "end_turn"})
		case "session/cancel":
			return 0
		}
	}
}

type message struct {
	Method string
	ID     any
	Params struct {
		SessionID string
		Prompt    []struct{ Text string }
	}
	Result struct{ Outcome struct{ OptionID string } }
}

func (t *Turn) next() (m message, ok bool) {
	line, err := t.in.ReadBytes('\n')
	if err != nil {
		return m, false
	}
	if err := json.Unmarshal(line, &m); err != nil {
		panic(err)
	}
	return m, true
}

// sandboxed starts Kimi as Sandbox Runtime does, but nothing holds it.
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

// setting returns the first line of the settings that begins with this name.
func (t *Turn) setting(name string) string {
	found := regexp.MustCompile(`(?m)^` + name + ` = "(.*)"$`).FindStringSubmatch(t.config)
	if found == nil {
		return ""
	}
	return found[1]
}

// Asks sends a request to the model, through the runner's relay. In a browser's tests nobody would answer it.
func (t *Turn) Asks() error {
	body, err := json.Marshal(object{"model": t.setting("model"), "stream": true, "messages": []any{object{"role": "user", "content": "Hello"}}})
	if err != nil {
		return err
	}
	q, err := http.NewRequest(http.MethodPost, t.setting("base_url")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return err
	}
	q.Header.Set("Authorization", "Bearer "+t.setting("api_key"))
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

// Company plays the AI service. It wants its key in every request, and says how many tokens each one used.
func Company(model, key string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var asked struct{ Model string }
		if q.URL.Path != "/v1/chat/completions" || q.Header.Get("Authorization") != "Bearer "+key || json.NewDecoder(q.Body).Decode(&asked) != nil || asked.Model != model {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, `data: {"choices":[],"usage":{"prompt_tokens":10000,"completion_tokens":2000}}`+"\n\ndata: [DONE]\n\n")
	})
}

// Says is a message of the agent. The last one is its result.
func (t *Turn) Says(text string) {
	t.calls++
	t.tell(object{"sessionUpdate": "agent_message_chunk", "messageId": fmt.Sprint("msg_", t.calls), "content": object{"type": "text", "text": text}})
}

// Runs shows a command, if the runner allows it. Nothing is started.
func (t *Turn) Runs(command, output string, code int) {
	t.uses("Bash", object{"command": command}, func() []any { return said(output) }, code != 0)
}

// Writes makes a file with this text, if the runner allows it.
func (t *Turn) Writes(name, text string) {
	path := filepath.Join(t.folder, name)
	t.uses("Write", object{"path": path, "content": text}, func() []any {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			panic(err)
		}
		return append([]any{object{"type": "diff", "path": path, "oldText": "", "newText": text}}, said("done")...)
	}, false)
}

func said(text string) []any {
	return []any{object{"type": "content", "content": object{"type": "text", "text": text}}}
}

func (t *Turn) uses(name string, input object, do func() []any, failed bool) {
	t.calls++
	id := fmt.Sprintf("0:functions.%s:%d", name, t.calls)
	t.tell(object{"sessionUpdate": "tool_call", "toolCallId": id, "title": name, "status": "pending"})
	t.tell(object{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "in_progress", "rawInput": input})
	write(object{"id": 1000 + t.calls, "method": "session/request_permission", "params": object{"sessionId": session,
		"toolCall": object{"toolCallId": id, "title": name, "rawInput": input},
		"options":  []any{object{"optionId": "approve_once"}, object{"optionId": "approve_always"}, object{"optionId": "reject"}}}})
	status, result := "failed", said("The user rejected this.")
	if m, _ := t.next(); m.Result.Outcome.OptionID == "approve_once" {
		if result = do(); !failed {
			status = "completed"
		}
	}
	t.tell(object{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status, "content": result})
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
