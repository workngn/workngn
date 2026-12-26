// A pretend Claude Code for the browser tests. It asks no AI service. It adds one file, says that
// it works, waits until the test creates a file in the home folder, and then says that it has finished.
// Until then, it uses the tools for the workspace as files of the test say. If the test wants that, it
// first asks a question or for a command instead.
// If it may only read, it answers at once. For the tests of Codex, OpenCode and Kimi, it also plays those, see other.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"workbench/internal/runner/codex/codextest"
	"workbench/internal/runner/kimi/kimitest"
	"workbench/internal/runner/opencode/opencodetest"
)

type object = map[string]any

// other changes one file and finishes at once. The second time, it goes on with its earlier work.
func other(t interface {
	Says(text string)
	Runs(command, output string, code int)
	Writes(name, text string)
}, goesOn bool) {
	t.Says("I'm looking at it.")
	t.Runs("go test ./...", "FAIL: TestPaying", 1)
	if goesOn {
		t.Writes("retry.txt", "Try twice\n")
		t.Says("Changed: Paying is tried twice.")
		return
	}
	t.Writes("retry.txt", "Try again\n")
	t.Says("Changed: Paying is tried again.")
}

func main() {
	if codextest.Is(os.Args) {
		codextest.Main(func(t *codextest.Turn) { other(t, t.GoesOn) })
		return
	}
	if kimitest.Is(os.Args) {
		os.Exit(kimitest.Main(func(t *kimitest.Turn) { other(t, t.GoesOn) }))
	}
	if opencodetest.Is(os.Args) {
		os.Exit(opencodetest.Main(func(t *opencodetest.Turn) { other(t, t.GoesOn) }))
	}
	value := func(name string) string {
		if i := slices.Index(os.Args, name); i >= 0 && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
		return ""
	}
	model := "pretend-1"
	switch asked := value("--model"); asked {
	case "":
	case "fable", "opus", "sonnet", "haiku":
		model = "claude-" + asked + "-5-6"
	default:
		model = asked
	}
	if slices.Contains(os.Args, "--version") {
		os.Stdout.WriteString("2.1.400 (Claude Code)\n")
		return
	}
	in := bufio.NewReader(os.Stdin)
	task, _ := in.ReadBytes('\n')
	messages := make(chan object, 100)
	go func() {
		defer close(messages)
		for {
			line, err := in.ReadBytes('\n')
			var message object
			if err != nil || json.Unmarshal(line, &message) != nil {
				return
			}
			messages <- message
		}
	}()
	var settings struct {
		Sandbox struct{ Enabled bool }
	}
	text, _ := os.ReadFile(value("--settings"))
	json.Unmarshal(text, &settings)
	folder, _ := os.Getwd()
	servers, tools, use := workspace(value("--mcp-config"))
	write(object{
		"type": "system", "subtype": "init", "cwd": folder, "session_id": value("--session-id") + value("--resume"),
		"tools": append(strings.Split(value("--tools"), ","), tools...), "mcp_servers": servers, "skills": []any{}, "plugins": []any{},
		"model": model, "permissionMode": value("--permission-mode"), "apiKeySource": "none",
		"claude_code_version": "2.1.400", "sandbox_enabled": settings.Sandbox.Enabled, "additional_directories": []any{},
	})
	if !slices.Contains(strings.Split(value("--tools"), ","), "Bash") {
		write(object{"type": "result", "subtype": "success", "is_error": false, "num_turns": 1, "total_cost_usd": 0.02, "result": "We check it in `login.go`."})
		in.ReadBytes('\n')
		return
	}
	write(object{"type": "assistant", "message": object{"model": model, "content": []any{object{"type": "text", "text": "I'm looking at it."}}}})
	if strings.Contains(string(task), "allows it once") { // then nothing else may run
		write(object{"type": "assistant", "message": object{"model": model, "content": []any{object{"type": "tool_use", "id": "one", "name": "Bash", "input": object{"command": "pnpm add zod"}}}}})
		write(object{"type": "user", "message": object{"content": []any{object{"type": "tool_result", "tool_use_id": "one", "content": "Done"}}}})
		end(messages, "The command has ended.", 0.1)
		return
	}
	write(object{"type": "assistant", "message": object{"model": model, "content": []any{object{"type": "tool_use", "id": "one", "name": "Bash", "input": object{"command": "go test ./..."}}}}})
	write(object{"type": "user", "message": object{"content": []any{object{"type": "tool_result", "tool_use_id": "one", "is_error": true, "content": "FAIL: TestPaying"}}}})
	if _, err := os.Stat("old-name.txt"); err == nil {
		largeReview()
	} else if _, err := os.Stat("new-name.txt"); err == nil {
		writeReviewFile("part-01.txt", "Revised\nSecond\n")
	}
	if err := os.WriteFile("retry.txt", []byte("Try again\n"), 0o600); err != nil {
		panic(err)
	}
	rules, _ := os.ReadFile(value("--append-system-prompt-file"))
	word := regexp.MustCompile("question-[a-z0-9]{12}").FindString(string(rules))
	review := filepath.Join(os.Getenv("HOME"), "agent-review")
	if os.Remove(review) == nil {
		if err := os.WriteFile(review+"-answer", nil, 0o600); err != nil {
			panic(err)
		}
		end(messages, "I read the comments.\n"+word+` {"question": "How many attempts?", "choices": ["Two", "Three"]}`, 0.1)
		return
	}
	if os.Remove(filepath.Join(os.Getenv("HOME"), "agent-may-want")) == nil {
		end(messages, "I need a package.\n"+word+` {"command": "pnpm add zod", "reason": "The form needs it."}`, 0.1)
		return
	}
	if os.Remove(filepath.Join(os.Getenv("HOME"), "agent-may-ask")) == nil { // so it asks only once
		end(messages, "I need to know something.\n"+word+` {"question": "Which account should win?", "choices": ["The older one", "The one used last"]}`, 0.1)
		return
	}
	uses := 1
	for range 600 { // at most a minute, also if the test is gone
		if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "agent-may-finish")); err == nil {
			break
		}
		asked := filepath.Join(os.Getenv("HOME"), fmt.Sprintf("agent-uses-%d", uses))
		if _, err := os.Stat(asked + "-answer"); err == nil { // an earlier start did this
			uses++
			continue
		}
		if text, err := os.ReadFile(asked); err == nil {
			// Renamed at the end, so that the test never reads half of it.
			if os.WriteFile(asked+"-part", use(text), 0o600) != nil || os.Rename(asked+"-part", asked+"-answer") != nil {
				return
			}
			uses++
		}
		select {
		case message, ok := <-messages:
			if !ok {
				return // the runner is gone
			}
			message["isReplay"] = true
			write(message)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if os.Remove(review+"-answer") == nil {
		if err := os.WriteFile("retry.txt", []byte("Try twice. Then stop.\n"), 0o600); err != nil {
			panic(err)
		}
		end(messages, "Changed: Paying stops after two attempts.\nTested: Nothing.", 0.25)
		return
	}
	end(messages, "Changed: Paying is tried again.\nTested: Nothing.", 0.25)
}

// Together with retry.txt, sixty files in the large review.
func largeReview() {
	if err := os.Rename("old-name.txt", "new-name.txt"); err != nil {
		panic(err)
	}
	if err := os.Remove("obsolete.txt"); err != nil {
		panic(err)
	}
	// A one-pixel GIF.
	writeReviewFile("picture.gif", "GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	writeReviewFile("large.txt", strings.Repeat("A long file.\n", 20000))
	writeReviewFile("long.txt", strings.Repeat("x", 20000)+"\n")
	writeReviewFile("windows.txt", "One\r\nTwo\r\n")
	writeReviewFile("café au lait.txt", "Coffee\n")
	for i := 1; i <= 52; i++ {
		writeReviewFile(fmt.Sprintf("part-%02d.txt", i), "First\nSecond\n")
	}
}

func writeReviewFile(name, text string) {
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		panic(err)
	}
}

// Without a cost, a run can't go on after a question.
func end(messages <-chan object, text string, cost float64) {
	write(object{"type": "result", "subtype": "success", "is_error": false, "num_turns": 1, "total_cost_usd": cost, "result": text,
		"modelUsage": object{"pretend": object{"inputTokens": 400, "cacheCreationInputTokens": 800, "cacheReadInputTokens": 40_000, "outputTokens": 1_500}}})
	for range messages { // the real one also stays until its input ends
	}
}

// workspace starts the tools that the runner offers, as the real one does, and says what they are.
func workspace(config string) (servers []any, tools []string, use func(call []byte) []byte) {
	servers = []any{}
	var all struct {
		Servers map[string]struct {
			Command string
			Args    []string
		} `json:"mcpServers"`
	}
	text, _ := os.ReadFile(config) // without it, there are none
	json.Unmarshal(text, &all)
	for name, one := range all.Servers {
		cmd := exec.Command(one.Command, one.Args...)
		in, _ := cmd.StdinPipe()
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		lines := bufio.NewReader(out)
		ask := func(method string, params []byte) []byte {
			fmt.Fprintf(in, `{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`+"\n", method, params)
			reply, _ := lines.ReadBytes('\n')
			return reply
		}
		var list struct {
			Result struct{ Tools []struct{ Name string } }
		}
		json.Unmarshal(ask("tools/list", []byte("{}")), &list)
		for _, one := range list.Result.Tools {
			tools = append(tools, "mcp__"+name+"__"+one.Name)
		}
		servers = append(servers, object{"name": name, "status": "connected"})
		use = func(call []byte) []byte { return ask("tools/call", call) }
	}
	return servers, tools, use
}

func write(line object) {
	text, err := json.Marshal(line)
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(append(text, '\n'))
}
