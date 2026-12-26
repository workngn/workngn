//go:build darwin || linux

package opencode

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

	"workbench/internal/prices"
	"workbench/internal/runner/process"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

const (
	key        = "sk-pretend-key-of-a-company-0123456789"
	priceModel = "gpt-6.2-sol" // US$2 and US$10 for a million tokens
)

// counted is an answer with its number of tokens, as services in OpenAI's format write it.
func counted(in, out int) string {
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}],\"usage\":null}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d,\"total_tokens\":%d}}\n\ndata: [DONE]\n\n", in, out, in+out)
}

// The test program also plays the helper, Sandbox Runtime and OpenCode. It knows which one by the name that it's
// started with. The pretend OpenCode speaks the language of "opencode acp" as the source of version 2.6.7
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
	case name == "opencode" && version:
		fmt.Println("opencode v" + Version)
		os.Exit(0)
	case strings.HasPrefix(name, "other-") && version:
		fmt.Println(strings.TrimPrefix(name, "other-"))
		os.Exit(0)
	case name == "srt":
		os.Exit(sandboxed())
	case name == "node":
		os.Exit(besides())
	case name == "opencode":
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
	for _, name := range []string{"srt", "opencode", "node", "other-0.0.83", "other-0.0.85", "other-2.6.6", "other-2.7.0"} {
		err = errors.Join(err, os.Symlink(self, filepath.Join(pretends, name)))
	}
	if runtime.GOOS == "linux" { // it needs these to be there, and nothing runs them
		for _, name := range []string{"bwrap", "socat", "rg"} {
			err = errors.Join(err, os.WriteFile(filepath.Join(pretends, name), []byte("#!/bin/sh\n"), 0o700))
		}
		err = errors.Join(err, os.Setenv("PATH", pretends+string(filepath.ListSeparator)+os.Getenv("PATH")))
	}
	answers = httptest.NewServer(http.HandlerFunc(answer))
	return err
}

// answer plays an AI service. What the question says is how many tokens it names: input/output. Or a status.
func answer(w http.ResponseWriter, q *http.Request) {
	var asked struct {
		Messages []struct{ Content string }
	}
	if q.Header.Get("Authorization") != "Bearer "+key || json.NewDecoder(q.Body).Decode(&asked) != nil || len(asked.Messages) != 1 {
		w.WriteHeader(400)
		return
	}
	var in, out, status int
	switch text := asked.Messages[0].Content; {
	case text == "partial count":
		io.WriteString(w, "data: {\"usage\":{\"prompt_tokens\":20}}\n\ndata: [DONE]\n\n")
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
	config  table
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

// asked reads the next request. It ends the program when nobody writes any more, like the real one.
func (p *pretend) asked() (method string, id any, params table) {
	line, err := p.in.ReadBytes('\n')
	if err != nil {
		lingers := filepath.Join(os.Getenv("HOME"), "..", "..", "lingers")
		if os.Rename(lingers, lingers+"-now") == nil {
			time.Sleep(time.Second)
		}
		os.Exit(0)
	}
	var m struct {
		Method string
		ID     any
		Params table
	}
	if json.Unmarshal(line, &m) != nil {
		fmt.Fprintln(os.Stderr, "this isn't JSON")
		os.Exit(3)
	}
	return m.Method, m.ID, m.Params
}

// changed puts other values into an answer, as a test asks for. Null takes a field away.
func changed(where string, answer table) table {
	var all map[string]table
	if text, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "..", "..", "change.json")); err == nil {
		json.Unmarshal(text, &all)
	}
	for key, value := range all[where] {
		if answer[key] = value; value == nil {
			delete(answer, key)
		}
	}
	return answer
}

func (p *pretend) options() []any {
	mine, _ := p.config["providers"].(table)["workbench"].(table)
	var models []any
	for id := range mine["models"].(table) {
		models = append(models, table{"value": "workbench/" + id, "name": "x"})
	}
	return []any{changed("model", table{"id": "model", "currentValue": p.chosen, "options": models}),
		changed("mode", table{"id": "mode", "currentValue": p.config["default_agent"], "options": []any{}})}
}

func (p *pretend) play() {
	p.folder, _ = os.Getwd()
	if !slices.Equal(os.Args[1:], []string{"acp"}) || json.Unmarshal([]byte(os.Getenv("OPENCODE_CONFIG_CONTENT")), &p.config) != nil {
		fmt.Fprintln(os.Stderr, "wrong settings")
		os.Exit(2)
	}
	for {
		method, id, params := p.asked()
		answer := func(result table) { write(table{"id": id, "result": changed(method, result)}) }
		switch method {
		case "initialize":
			answer(table{"protocolVersion": 1, "agentInfo": table{"name": "OpenCode", "version": Version}, "agentCapabilities": table{}})
		case "session/new", "session/resume":
			p.session = "ses_0123456789abcdef"
			result := table{"configOptions": p.options()}
			if method == "session/resume" {
				p.session, _ = params["sessionId"].(string)
			} else {
				result["sessionId"] = p.session
			}
			answer(result)
			p.tell(changed("commands", table{"sessionUpdate": "available_commands_update", "availableCommands": []any{table{"name": "init"}, table{"name": "review"}, table{"name": "goal"}, table{"name": "compact"}}}))
		case "session/set_config_option":
			p.chosen = params["value"]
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

// uses runs a tool. The result is what the last message has in it, or nil if the tool goes on.
func (p *pretend) uses(name string, input, result table) {
	p.calls++
	id := fmt.Sprint("call_", p.calls)
	p.tell(table{"sessionUpdate": "tool_call", "toolCallId": id, "name": name, "title": name, "status": "pending", "rawInput": table{}})
	for range 2 {
		p.tell(table{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "in_progress", "rawInput": input})
	}
	if result != nil {
		result["sessionUpdate"], result["toolCallId"] = "tool_call_update", id
		if result["status"] == "failed" {
			result["rawInput"] = input
		}
		p.tell(result)
	}
}

func text(of string) []any {
	return []any{table{"type": "content", "content": table{"type": "text", "text": of}}}
}

func (p *pretend) runs(command, output string, code int) {
	p.calls++
	id := fmt.Sprint("call_", p.calls)
	input := table{"command": command, "cwd": p.folder}
	p.tell(table{"sessionUpdate": "tool_call", "toolCallId": id, "name": "shell", "status": "pending", "rawInput": table{}})
	p.tell(table{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "in_progress", "rawInput": input})
	p.tell(table{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "content": text(output), "rawOutput": table{"metadata": table{"exit": code, "status": "completed"}}})
}

// model asks the AI service through the relay, like the real one, with what its settings say.
func (p *pretend) model(question string) (problem table) {
	settings := p.config["providers"].(table)["workbench"].(table)["settings"].(table)
	name := p.config["providers"].(table)["workbench"].(table)["models"].(table)["chosen"].(table)["modelID"]
	body, _ := json.Marshal(table{"model": name, "stream": true, "messages": []any{table{"role": "user", "content": question}}})
	q, _ := http.NewRequest("POST", settings["baseURL"].(string)+"/chat/completions", strings.NewReader(string(body)))
	q.Header.Set("Authorization", "Bearer "+settings["apiKey"].(string))
	answer, err := (&http.Client{Transport: &http.Transport{}}).Do(q)
	if err != nil {
		return table{"code": -32603, "message": "no connection", "data": table{}}
	}
	defer answer.Body.Close()
	io.Copy(io.Discard, answer.Body)
	if answer.StatusCode != 200 {
		return table{"code": -32603, "message": "It broke.", "data": table{"service": "session", "status": answer.StatusCode}}
	}
	return nil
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
		p.uses("read", table{"path": "colour.txt"}, table{"status": "completed", "content": text("red\n"), "rawOutput": table{}})
		p.uses("grep", table{"pattern": "red"}, table{"status": "completed", "content": text("colour.txt\n"), "rawOutput": table{}})
		p.uses("edit", table{"path": "colour.txt"}, table{"status": "completed", "content": text("done"), "rawOutput": table{"metadata": table{"files": []any{
			table{"file": p.folder + "/colour.txt", "patch": "", "additions": 2, "deletions": 1, "status": "modified"}}}}})
		p.model(usual)
		p.runs("go test ./...", "ok\n", 0)
		p.uses("shell", table{"command": "curl https://example.com"}, table{"status": "failed", "content": text("Permission denied: shell"), "rawOutput": table{"error": "Permission denied: shell"}})
		p.uses("webfetch", table{"url": "https://example.com"}, table{"status": "failed", "rawOutput": table{"error": "Permission denied: webfetch"}})
		p.runs("go test ./...", "FAIL\n", 1)
		p.tell(table{"sessionUpdate": "something_new", "x": 7})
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
	case "error": // from OpenCode itself, without a request
		return "", table{"code": -32000, "message": "provider authentication required", "data": table{}}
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
		p.uses("shell", table{"command": "go test ./..."}, nil)
		for method := ""; method != "session/cancel"; {
			method, _, _ = p.asked()
		}
		if scene == "stubborn" {
			time.Sleep(30 * time.Second)
		}
		os.WriteFile(filepath.Join(os.Getenv("HOME"), "..", "memory", "cancelled"), nil, 0o600)
		return "cancelled", nil
	case "left":
		p.says(fmt.Sprint(child()))
		return good()
	case "once": // these commands
		for _, command := range strings.Split(rest, ",") {
			p.runs(command, "ok\n", 0)
		}
		p.model(usual)
		acts()
	case "uses": // this tool, and it works
		p.uses(rest, table{"path": "x"}, table{"status": "completed", "content": text(""), "rawOutput": table{}})
		acts()
	case "stranger": // a helper of the agent
		p.tell(table{"sessionUpdate": "tool_call", "toolCallId": "x", "name": "read", "_meta": table{"opencode/child-session": table{"id": "ses_other"}}})
		acts()
	case "asks": // the runner for something, and what it gets is said
		write(table{"id": 77, "method": rest, "params": table{"sessionId": p.session}})
		line, _ := p.in.ReadBytes('\n')
		p.says("Got: " + strings.TrimSpace(string(line)))
		p.model(usual)
		acts()
	default:
		acts()
		return good()
	}
	return "end_turn", nil
}

var pretendCompanies = func() map[string]prices.Company { return map[string]prices.Company{answers.URL: prices.OpenAI} }
