//go:build darwin || linux

package kimi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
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

	"workbench/internal/runner/process"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

const (
	key        = "sk-pretend-key-of-a-company-0123456789"
	priceModel = "kimi-k3.1-pro" // US$2 and US$10 for a million tokens
)

// counted is an answer with its number of tokens, as services in OpenAI's format write it.
func counted(in, out int) string {
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}],\"usage\":null}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d,\"total_tokens\":%d}}\n\ndata: [DONE]\n\n", in, out, in+out)
}

// The test program also plays the helper, Sandbox Runtime and OpenCode. It knows which one by the name that it's
// started with. The pretend Kimi speaks the language of "kimi acp" as the source of version 2.11.0
// describes it, and asks the pretend AI service below through our relay. The first word of the task says what it
// does. Nothing here can start one of the real programs, and nothing asks a real AI service anything.
func TestMain(m *testing.M) {
	tool.ShortTimes(500*time.Millisecond, 8*time.Second, 50*time.Millisecond)
	name, version := filepath.Base(os.Args[0]), len(os.Args) == 2 && os.Args[1] == "--version"
	// On a Mac, every program of the person can read how another one was started. So no start of ours may have the key.
	if strings.Contains(strings.Join(append(os.Environ(), os.Args...), "\n"), key) {
		os.Exit(97)
	}
	switch {
	case len(os.Args) > 1 && os.Args[1] == "helper":
		os.Exit(process.Helper())
	case name == "srt" && version:
		fmt.Println(srt.Version)
		os.Exit(0)
	case name == "kimi" && version:
		fmt.Println("kimi " + Version)
		os.Exit(0)
	case strings.HasPrefix(name, "other-") && version:
		fmt.Println(strings.TrimPrefix(name, "other-"))
		os.Exit(0)
	case name == "srt":
		os.Exit(sandboxed())
	case name == "node":
		os.Exit(besides())
	case len(os.Args) > 1 && os.Args[1] == "attack" && attack != nil:
		os.Exit(attack(os.Args[2:]))
	case name == "kimi":
		(&pretend{in: bufio.NewReader(os.Stdin)}).play()
		os.Exit(0)
	}
	code := 1
	if err := pretendPrograms(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		code = testenv.Run(m)
		os.RemoveAll(pretends)
		answers.Close()
	}
	os.Exit(code)
}

// attack is what a tool can try by itself, see areatest. It's nil where nothing can be tried.
var attack func([]string) int

var (
	pretends string // a folder with the pretend programs
	answers  *httptest.Server
)

func pretendPrograms() (err error) {
	if pretends, err = os.MkdirTemp("", "pretend-programs-"); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	for _, name := range []string{"srt", "kimi", "node", "other-0.0.83", "other-0.0.85", "other-2.10.9", "other-2.12.0"} {
		err = errors.Join(err, os.Symlink(self, filepath.Join(pretends, name)))
	}
	if runtime.GOOS == "linux" { // it needs these to be there, and nothing runs them
		for _, name := range []string{"bwrap", "socat", "rg"} {
			err = errors.Join(err, os.WriteFile(filepath.Join(pretends, name), []byte("#!/bin/sh\n"), 0o700))
		}
		err = errors.Join(err, os.Setenv("PATH", pretends+string(filepath.ListSeparator)+os.Getenv("PATH")))
	}
	answers = httptest.NewServer(http.HandlerFunc(aiAnswers))
	return err
}

// aiAnswers plays an AI service. What the question says is how many tokens it names: input/output. Or a status.
func aiAnswers(w http.ResponseWriter, q *http.Request) {
	var asked struct {
		Messages []struct{ Content string }
	}
	if q.Header.Get("Authorization") != "Bearer "+key || json.NewDecoder(q.Body).Decode(&asked) != nil || len(asked.Messages) != 1 {
		w.WriteHeader(400)
		return
	}
	var in, out, status int
	switch text := asked.Messages[0].Content; {
	case text == "no count":
		io.WriteString(w, "data: {}\n\ndata: [DONE]\n\n")
	case text == "slow":
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-q.Context().Done()
	default:
		if n, _ := fmt.Sscanf(text, "status %d", &status); n == 1 {
			w.WriteHeader(status)
			return
		}
		fmt.Sscanf(text, "%d/%d", &in, &out)
		io.WriteString(w, counted(in, out))
	}
}

// sandboxed plays Sandbox Runtime. It looks at its settings, and starts the program without any sandbox.
func sandboxed() int {
	var settings struct {
		Network struct {
			Strict bool `json:"strictAllowlist"`
		}
		Filesystem struct{ DenyRead, AllowWrite []string }
	}
	text, err := os.ReadFile(os.Args[2])
	if err != nil || os.Args[1] != "--settings" || json.Unmarshal(text, &settings) != nil || !settings.Network.Strict || len(settings.Filesystem.DenyRead) == 0 || len(settings.Filesystem.AllowWrite) != 3 {
		fmt.Fprintln(os.Stderr, "wrong settings")
		return 2
	}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM)
	cmd := exec.Command(os.Args[3], os.Args[4:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return 1
	}
	go func() {
		for range interrupted {
			cmd.Process.Signal(syscall.SIGTERM)
		}
	}()
	if cmd.Wait() != nil {
		return max(cmd.ProcessState.ExitCode(), 0)
	}
	return 0
}

// besides plays Node with our script for the area. It says in a file what it got, and goes on as Sandbox Runtime.
func besides() int {
	var rules string
	var probe []string
	script, err := os.ReadFile(os.Args[1])
	if err != nil || !bytes.Equal(script, srt.BesideScript) || json.Unmarshal([]byte(os.Args[4]), &rules) != nil || json.Unmarshal([]byte(os.Args[5]), &probe) != nil {
		fmt.Fprintln(os.Stderr, "wrong start")
		return 2
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(os.Args[1]), "besides"), []byte(rules+"\n"+strings.Join(probe[4:], " ")), 0o600); err != nil {
		return 2
	}
	os.Args = append([]string{"srt", "--settings", os.Args[3]}, os.Args[6:]...)
	return sandboxed()
}

type pretend struct {
	in      *bufio.Reader
	config  map[string]string // each line of its settings, with the name of its part before it
	session string
	chosen  any
	calls   int
	folder  string
}

func write(o table) {
	o["jsonrpc"] = "2.0"
	text, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(append(text, '\n'))
}

// tests is the folder where a test leaves a word for the pretend Kimi.
func tests() string { return filepath.Join(os.Getenv("HOME"), "..", "..") }

// asked reads the next message. It ends the program when nobody writes any more, like the real one.
func (p *pretend) asked() (method string, id any, params, result table) {
	line, err := p.in.ReadBytes('\n')
	if err != nil {
		lingers := filepath.Join(tests(), "lingers")
		if os.Rename(lingers, lingers+"-now") == nil {
			time.Sleep(time.Second)
		}
		os.Exit(0)
	}
	var m struct {
		Method         string
		ID             any
		Params, Result table
	}
	if json.Unmarshal(line, &m) != nil {
		fmt.Fprintln(os.Stderr, "this isn't JSON")
		os.Exit(3)
	}
	return m.Method, m.ID, m.Params, m.Result
}

// changed puts other values into an answer, as a test asks for. Null takes a field away.
func changed(where string, answer table) table {
	var all map[string]table
	if text, err := os.ReadFile(filepath.Join(tests(), "change.json")); err == nil {
		json.Unmarshal(text, &all)
	}
	for key, value := range all[where] {
		if answer[key] = value; value == nil {
			delete(answer, key)
		}
	}
	return answer
}

// readSettings knows only as much TOML as our own settings have.
func readSettings(path string) map[string]string {
	text, _ := os.ReadFile(path)
	all, part := map[string]string{}, ""
	for line := range strings.Lines(string(text)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			part = strings.Trim(line, "[]") + "."
		} else if name, value, ok := strings.Cut(line, " = "); ok {
			if strings.HasPrefix(value, `"`) {
				json.Unmarshal([]byte(value), &value)
			}
			all[part+name] = value
		}
	}
	return all
}

const ourModel = `models."workbench/chosen".`

func (p *pretend) options() []any {
	now := map[string]string{"manual": "default"}[p.config["default_permission_mode"]]
	return []any{changed("model", table{"type": "select", "id": "model", "currentValue": p.chosen, "options": []any{table{"value": "workbench/chosen", "name": "x"}}}),
		table{"type": "select", "id": "thinking", "currentValue": "on", "options": []any{table{"value": "on"}}},
		changed("mode", table{"type": "select", "id": "mode", "currentValue": now, "options": []any{table{"value": "default"}, table{"value": "yolo"}}})}
}

func (p *pretend) play() {
	p.folder, _ = os.Getwd()
	p.config = readSettings(filepath.Join(os.Getenv("KIMI_CODE_HOME"), "config.toml"))
	if !slices.Equal(os.Args[1:], []string{"acp"}) || p.config[ourModel+"model"] == "" || p.config["permission.rules.decision"] != "ask" || p.config["permission.rules.pattern"] != "*" {
		fmt.Fprintln(os.Stderr, "wrong settings")
		os.Exit(2)
	}
	p.chosen = p.config["default_model"]
	for {
		method, id, params, _ := p.asked()
		answer := func(result table) { write(table{"id": id, "result": changed(method, result)}) }
		switch method {
		case "initialize":
			answer(table{"protocolVersion": 1, "agentInfo": table{"name": "Kimi Code CLI", "version": Version}, "agentCapabilities": table{}, "authMethods": []any{}})
		case "session/new", "session/resume":
			p.session = "session_0123456789abcdef"
			result := table{"configOptions": p.options(), "modes": table{"currentModeId": "default"}}
			if method == "session/resume" {
				p.session, _ = params["sessionId"].(string)
			} else {
				result["sessionId"] = p.session
			}
			answer(result)
			p.tell(changed("commands", table{"sessionUpdate": "available_commands_update", "availableCommands": []any{table{"name": "compact"}, table{"name": "status"}, table{"name": "help"}}}))
		case "session/set_config_option":
			p.chosen = params["value"]
			p.tell(table{"sessionUpdate": "config_option_update", "configOptions": p.options()})
			answer(table{"configOptions": p.options()})
		case "session/prompt":
			text := params["prompt"].([]any)[0].(table)["text"].(string)
			scene, rest, _ := strings.Cut(text, " ")
			result, problem := p.act(scene, rest)
			if problem != nil {
				write(table{"id": id, "error": problem})
			} else {
				write(table{"id": id, "result": table{"stopReason": result}})
			}
		}
	}
}

func (p *pretend) tell(update table) {
	write(table{"method": "session/update", "params": table{"sessionId": p.session, "update": update}})
}

// says sends a message in small parts.
func (p *pretend) says(text string) {
	p.calls++
	for part := range slices.Chunk([]byte(text), 64<<10) {
		p.tell(table{"sessionUpdate": "agent_message_chunk", "messageId": fmt.Sprint("msg_", p.calls), "content": table{"type": "text", "text": string(part)}})
	}
}

func text(of string) []any {
	return []any{table{"type": "content", "content": table{"type": "text", "text": of}}}
}

// begins shows that the model wants to use a tool.
func (p *pretend) begins(name string, input table) (id string) {
	p.calls++
	id = fmt.Sprintf("0:functions.%s:%d", name, p.calls)
	p.tell(table{"sessionUpdate": "tool_call", "toolCallId": id, "title": name, "status": "pending", "content": text("")})
	args, _ := json.Marshal(input)
	p.tell(table{"sessionUpdate": "tool_call_update", "toolCallId": id, "title": "Words for people", "status": "in_progress", "rawInput": input, "content": text(string(args))})
	return id
}

// may asks for a permission, as the real one does with our rule.
func (p *pretend) may(id, name string, input table) bool {
	question := changed("question", table{"toolCallId": id, "title": name, "rawInput": input, "content": text("Requesting approval")})
	write(table{"id": 1000 + p.calls, "method": "session/request_permission", "params": changed("asking", table{"sessionId": p.session, "toolCall": question,
		"options": []any{table{"optionId": "approve_once"}, table{"optionId": "approve_always"}, table{"optionId": "reject"}}})})
	_, _, _, result := p.asked()
	outcome, _ := result["outcome"].(table)
	return outcome["optionId"] == "approve_once"
}

// uses goes the whole way of a tool. It says if the tool was allowed.
func (p *pretend) uses(name string, input table, result []any, failed bool) bool {
	id := p.begins(name, input)
	status := "completed"
	yes := p.may(id, name, input)
	if !yes {
		result, status = text("The user rejected this."), "failed"
	} else if failed {
		status = "failed"
	}
	p.tell(table{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status, "content": result, "rawOutput": "x"})
	return yes
}

func (p *pretend) runs(command, output string, code int) bool {
	return p.uses("Bash", table{"command": command}, text(output), code != 0)
}

// model asks the AI service through the relay, like the real one, with what its settings say.
func (p *pretend) model(question string) (problem table) {
	body, _ := json.Marshal(table{"model": p.config[ourModel+"model"], "stream": true, "messages": []any{table{"role": "user", "content": question}}})
	q, _ := http.NewRequest("POST", p.config["providers.workbench.base_url"]+"/chat/completions", strings.NewReader(string(body)))
	q.Header.Set("Authorization", "Bearer "+p.config["providers.workbench.api_key"])
	answer, err := (&http.Client{Transport: &http.Transport{}}).Do(q)
	if err != nil {
		return table{"code": -32603, "message": "no connection", "data": table{"code": "provider.connection_error"}}
	}
	defer answer.Body.Close()
	io.Copy(io.Discard, answer.Body)
	switch answer.StatusCode {
	case 200:
		return nil
	case 401, 403:
		return table{"code": -32000, "message": "Authentication required"}
	case 429:
		return table{"code": -32603, "message": "Too much.", "data": table{"code": "provider.rate_limit"}}
	}
	return table{"code": -32603, "message": "It broke.", "data": table{"code": "provider.api_error"}}
}

func acts() {
	time.Sleep(2 * time.Second) // the model needs a moment too, and a busy computer to end us
	os.WriteFile("acted", nil, 0o600)
}

const usual = "10000/2000" // US$0.04

func (p *pretend) act(scene, rest string) (stop string, problem table) {
	good := func() (string, table) { return "end_turn", p.model(usual) }
	child := func() int {
		cmd := exec.Command("sleep", "30")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // as the real one starts its commands
		cmd.Start()
		return cmd.Process.Pid
	}
	switch scene {
	case "good":
		p.tell(table{"sessionUpdate": "agent_thought_chunk", "messageId": "x", "content": table{"type": "text", "text": "a private thought"}})
		p.says("I'll look first.")
		p.uses("Read", table{"path": "colour.txt"}, text("red\n"), false)
		p.uses("Grep", table{"pattern": "red"}, text("colour.txt\n"), false)
		p.uses("Edit", table{"path": p.folder + "/colour.txt"}, append([]any{table{"type": "diff", "path": p.folder + "/colour.txt", "oldText": "a\nred\nb\n", "newText": "a\nblue\ngreen\nb\n"}}, text("done")...), false)
		p.model(usual)
		p.runs("go test ./...", "ok\n", 0)
		p.runs("curl https://example.com", "", 0)
		p.uses("Write", table{"path": "/etc/hosts", "content": "x"}, nil, false)
		p.runs("go test ./...", "FAIL\n", 1)
		p.tell(table{"sessionUpdate": "something_new", "x": 7})
		p.tell(table{"sessionUpdate": "notice", "severity": "warning", "title": "Model request failed; retrying (attempt 2)"})
		p.says("All done.")
		return good()
	case "says":
		p.says(rest)
		return good()
	case "stops": // for this reason
		p.model(usual)
		return rest, nil
	case "costs": // requests with so many tokens, one after the other
		p.says("Working.")
		for _, one := range strings.Split(rest, ",") {
			if problem = p.model(one); problem != nil {
				return "", problem
			}
		}
		return "end_turn", nil
	case "keeps": // asking until somebody stops it
		for p.model(usual) == nil {
		}
		time.Sleep(10 * time.Second)
	case "error": // from Kimi itself, without a request
		return "", table{"code": -32000, "message": "Authentication required", "data": "x"}
	case "no-result":
		p.says("Working.")
		os.Exit(2)
	case "garbage":
		os.Stdout.WriteString("no JSON\n\n[]\n\"text\"\n{\"method\":7}\n\xff\xfe\x00\n{\"id\":\"x\",\"result\":[]}\n")
		os.Stdout.WriteString(strings.Repeat("x", (16<<20)+100) + "\n")
		return good()
	case "unreadable": // it does something, in a shape that we don't know
		p.tell(table{"sessionUpdate": "tool_call_update", "toolCallId": 7, "status": "in_progress"})
		acts()
	case "huge":
		p.runs("go test ./...", "start\n"+strings.Repeat("é line\n", 1<<20)+"the end", 0)
		for range 30 {
			p.says(strings.Repeat("y", 100<<10))
			fmt.Fprintln(os.Stderr, strings.Repeat("z", 10<<10))
		}
		return good()
	case "work", "stubborn":
		asked := make(chan os.Signal, 1)
		signal.Notify(asked, syscall.SIGTERM)
		p.says(fmt.Sprintf("%d %d", os.Getpid(), child()))
		p.begins("Bash", table{"command": "go test ./..."})
		for method := ""; method != "session/cancel"; {
			method, _, _, _ = p.asked()
		}
		if scene == "stubborn" {
			time.Sleep(30 * time.Second)
		}
		os.MkdirAll(filepath.Join(os.Getenv("KIMI_CODE_HOME"), "sessions"), 0o700)
		os.WriteFile(filepath.Join(os.Getenv("KIMI_CODE_HOME"), "sessions", "cancelled"), nil, 0o600)
		return "cancelled", nil
	case "left":
		p.says(fmt.Sprint(child()))
		return good()
	case "once": // these commands. It runs only what was allowed
		for _, command := range strings.Split(rest, ",") {
			if p.runs(command, "ok\n", 0) {
				file, _ := os.OpenFile("ran", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
				file.WriteString(command + "\n")
				file.Close()
			}
		}
		return good()
	case "takes": // this tool, without asking
		p.tell(table{"sessionUpdate": "tool_call_update", "toolCallId": p.begins(rest, table{"path": "x"}), "status": "completed", "content": text("")})
		acts()
	case "wants": // this tool, and it asks
		p.may(p.begins(rest, table{"path": "x"}), rest, table{"path": "x"})
		acts()
	case "stranger": // a helper of the agent
		p.tell(table{"sessionUpdate": "tool_call", "toolCallId": "agent-1:0:x", "title": "Read", "status": "pending"})
		acts()
	case "mode": // it changes how it asks
		p.tell(table{"sessionUpdate": "current_mode_update", "currentModeId": rest})
		acts()
	case "asks": // the runner for something, and what it gets is said
		write(table{"id": 77, "method": rest, "params": table{"sessionId": p.session}})
		line, _ := p.in.ReadBytes('\n')
		p.says("Got: " + strings.TrimSpace(string(line)))
		p.model(usual)
	default:
		acts()
		return good()
	}
	return "end_turn", nil
}
