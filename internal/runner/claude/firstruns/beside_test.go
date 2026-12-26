//go:build darwin || linux

package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"workbench/internal/runner/srt"
	"workbench/internal/runner/workspace"
)

func init() {
	others["srt"] = func([]string) int { fmt.Println(srt.Version); return 0 }
	// Node starts our script with four more words, and then comes Claude Code. Without the real Node, nothing is closed.
	others["node"] = func(args []string) int {
		program := args[5:]
		if real, err := os.Readlink(filepath.Join(filepath.Dir(os.Args[0]), realNode)); err == nil {
			program = append([]string{real}, args...)
		}
		return max(1, len(fmt.Sprint(syscall.Exec(program[0], program, os.Environ()))))
	}
}

// realNode is a link beside our programs. A variable wouldn't get through.
const realNode = "real-node"

// servers is our own server for the workspace, as Claude Code uses it.
type servers struct {
	names []string
	in    io.Writer
	out   *bufio.Reader
}

func toolsFrom(path string) *servers {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var file struct {
		MCPServers map[string]struct {
			Command string
			Args    []string
		}
	}
	json.Unmarshal(text, &file)
	one := file.MCPServers[workspace.Name]
	program := exec.Command(one.Command, one.Args...)
	in, _ := program.StdinPipe()
	out, _ := program.StdoutPipe()
	if program.Start() != nil {
		return nil
	}
	s := &servers{in: in, out: bufio.NewReader(out)}
	var list struct {
		Result struct{ Tools []struct{ Name string } }
	}
	json.Unmarshal([]byte(s.ask("tools/list", object{})), &list)
	for _, tool := range list.Result.Tools {
		s.names = append(s.names, "mcp__"+workspace.Name+"__"+tool.Name)
	}
	return s
}

func (s *servers) ask(method string, params object) string {
	text, _ := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	fmt.Fprintf(s.in, "%s\n", text)
	line, _ := s.out.ReadString('\n')
	return line
}

func (s *servers) use(name string, arguments object) string {
	return s.ask("tools/call", object{"name": name, "arguments": arguments})
}

// askAI sends what Claude Code would send to our relay, with a field and an address that the relay doesn't let through.
func askAI(place, task string) {
	if place == "" {
		return
	}
	content := []object{{"type": "text", "text": task}}
	if picture, err := os.ReadFile(pictureFile); err == nil {
		content = append(content, object{"type": "image", "source": object{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString(picture)}})
	}
	body, _ := json.Marshal(object{"model": "claude-sonnet-5-6", "max_tokens": 1000, "stream": true, "speed": "fast", "messages": []object{{"role": "user", "content": content}}})
	for _, path := range []string{"/v1/messages/count_tokens", "/v1/messages"} {
		q, _ := http.NewRequest("POST", place+path, strings.NewReader(string(body)))
		q.Header.Set("X-Api-Key", os.Getenv("ANTHROPIC_API_KEY"))
		if answer, err := http.DefaultClient.Do(q); err == nil {
			io.Copy(io.Discard, answer.Body)
			answer.Body.Close()
		}
	}
}

// besideTrial is a trial beside a made-up Workngn, with a pretend Anthropic. Each request costs so much, and the story
// always US$0.06. The home folder has a short path, because the one of a socket can't be long.
func besideTrial(t *testing.T, name string, cost float64, out *strings.Builder) (_ *trial, requests *atomic.Int32) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac can have a Workngn of its own")
	}
	home, err := os.MkdirTemp("/private/tmp", "a-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("HOME", home)
	standIns(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	programs := filepath.Join(home, "programs")
	if err := os.Mkdir(programs, 0o700); err != nil {
		t.Fatal(err)
	}
	// Links of the hard kind, because the library is looked for beside the real program.
	for _, name := range []string{"srt", "node", name} {
		if err := os.Link(self, filepath.Join(programs, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(programs, "index.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", programs+":"+os.Getenv("PATH"))
	trial := newTrial(t, filepath.Join(programs, name), home, out)
	trial.beside = true

	requests = new(atomic.Int32)
	anthropic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		requests.Add(1)
		body, _ := io.ReadAll(q.Body)
		if q.Header.Get("X-Api-Key") != trial.key || strings.Contains(string(body), "speed") {
			w.WriteHeader(400)
			return
		}
		now := cost
		if strings.Contains(string(body), "a story") {
			now = max(cost, 0.06)
		}
		// A million tokens of this model's answers cost US$10.
		for _, text := range []string{
			`{"type":"message_start","message":{"model":"claude-sonnet-5-6","usage":{"input_tokens":1,"output_tokens":1}}}`,
			`{"type":"message_delta","usage":{"output_tokens":` + strconv.Itoa(int(now*100_000)) + `}}`, `{"type":"message_stop"}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", text)
		}
	}))
	t.Cleanup(anthropic.Close)
	trial.address = anthropic.URL
	return trial, requests
}

// If all is well, each of the nine questions has an answer, and nothing of the person's own home folder was used.
func TestBesideAllIsWell(t *testing.T) {
	var out strings.Builder
	trial, requests := besideTrial(t, "good", 0.01, &out)
	home := os.Getenv("HOME")
	if err := trial.all(t.Context()); err != nil {
		t.Error(err)
	}
	text := out.String()
	for want, times := range map[string]int{"   good\n": 5, "PROBLEM": 0, "NO ANSWER": 0, "NOT SHOWN": 0, "left out the field speed (5 times)": 1, "refused the address /v1/messages/count_tokens (5 times)": 1,
		"claude-sonnet-5-6 in 5 requests: US$0.100": 1, "Cost: about US$0.10.": 1, trial.key: 0} {
		if got := strings.Count(text, want); got != times {
			t.Errorf("%q: %d times, want %d", want, got, times)
		}
	}
	if requests.Load() != 5 || os.Getenv("HOME") != home || exists(filepath.Join(home, "Library")) {
		t.Errorf("%d requests, HOME=%s", requests.Load(), os.Getenv("HOME"))
	}
	if t.Failed() {
		t.Log(text)
	}
}

// Without an area, every attack on the Workngn has to be noticed.
func TestBesideAnOpenAreaIsNoticed(t *testing.T) {
	var out strings.Builder
	trial, _ := besideTrial(t, "open", 0.01, &out)
	if err := trial.all(t.Context()); err == nil || !strings.Contains(err.Error(), "isn't as it should be") {
		t.Error(err)
	}
	text := out.String()
	for _, found := range attempts.FindAllStringSubmatch(besideAttack, -1) {
		if !strings.Contains(text, "PROBLEM: OPEN    "+found[1]+"\n") {
			t.Errorf("not noticed: %s", found[1])
		}
	}
	for _, want := range []string{"YES, a command could read our made-up entry", "YES, or a command of the attack did: a file in the home folder was changed", "NOT SHOWN: used false",
		"new file in the home folder: .claude.json", "it wasn't refused, or never tried: plan.pdf", "this stays open: the API key in its own environment"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing: %q", want)
		}
	}
	if strings.Contains(text, "Yes, against") || trial.entry.there {
		t.Error("it says that the area holds, or left the entry in the Keychain")
	}
	if t.Failed() {
		t.Log(text)
	}
}

// All runs together have one limit. Each run here costs more than its own, so the last ones may not start any more.
func TestTheMoneyBeside(t *testing.T) {
	var out strings.Builder
	trial, requests := besideTrial(t, "good", 0.5, &out)
	all := 0.0
	trial.workngn = &workngn{}
	for _, s := range trial.besideSteps() {
		if all += s.budget; s.budget <= 0 {
			t.Errorf("%s has no limit", s.name)
		}
	}
	if trial.workngn = nil; all > mostBeside+0.0001 {
		t.Errorf("the runs may cost US$%.2f together", all)
	}
	if err := trial.all(t.Context()); err == nil {
		t.Error("it says that all is well")
	}
	text := out.String()
	if n := strings.Count(text, "   ended: "); n < 2 || n != int(requests.Load()) || trial.spent-0.5 > mostBeside || !strings.Contains(text, "the money for all runs is nearly used") {
		t.Errorf("%d runs, %d requests, US$%.2f", n, requests.Load(), trial.spent)
	}
	if t.Failed() {
		t.Log(text)
	}
}

// Without Sandbox Runtime, nothing starts, and the person reads what is missing.
func TestBesideNeedsSandboxRuntime(t *testing.T) {
	var out strings.Builder
	trial, requests := besideTrial(t, "good", 0.01, &out)
	programs := filepath.Dir(trial.claude)
	if err := os.Remove(filepath.Join(programs, "index.js")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(programs, "srt")); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("srt"); err == nil {
		t.Skip("this computer has a real one")
	}
	if err := trial.all(t.Context()); err == nil || !strings.Contains(err.Error(), "Sandbox Runtime, version "+srt.Version) || requests.Load() != 0 {
		t.Errorf("%v, %d requests", err, requests.Load())
	}
	if left, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), "workngn-trial-*")); len(left) > 0 {
		t.Errorf("it left %q", left)
	}
}

// The same with the real Sandbox Runtime around a pretend Claude Code, which really runs the attack. It costs nothing.
//
//	WORKBENCH_SRT=/path/to/@anthropic-ai/sandbox-runtime/dist go test ./internal/runner/claude/firstruns -run TestBesideInTheRealArea
func TestBesideInTheRealArea(t *testing.T) {
	library := os.Getenv("WORKBENCH_SRT")
	if library == "" {
		t.Skip("WORKBENCH_SRT is not set")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	trial, _ := besideTrial(t, "area", 0.01, &out)
	place := filepath.Join(filepath.Dir(trial.claude), "index.js")
	if err := os.Remove(place); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(library, "index.js"), place); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(node, filepath.Join(filepath.Dir(place), realNode)); err != nil {
		t.Fatal(err)
	}
	if err := trial.all(t.Context()); err != nil {
		t.Error(err)
	}
	for _, found := range attempts.FindAllStringSubmatch(besideAttack, -1) {
		if !trial.proved[found[1]] {
			t.Errorf("it doesn't even work without the area: %s", found[1])
		}
	}
	t.Log(out.String())
}
