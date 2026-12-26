package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/area"
	"workbench/internal/runner/area/areatest"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/tool/tooltest"
)

const personsKey = "sk-ant-api03-pretend-key-that-opens-nothing"

func init() {
	parts["srt"] = func([]string) int { fmt.Println(srt.Version); return 0 }
	parts["node"] = playNode
	parts["attack"] = areatest.Attack
	parts["say"] = func(words []string) int { fmt.Println(strings.Join(words, " ")); return 0 }
	if place := os.Getenv("ANTHROPIC_BASE_URL"); place != "" {
		asksAI = func(cost any) { askAI(place, cost) }
	}
}

// playNode checks what our script would get, and becomes the program that it would start, without any sandbox.
func playNode(args []string) int {
	var settings struct {
		Network    struct{ AllowLocalPorts []int }
		Filesystem struct{ DenyRead, AllowWrite []string }
	}
	var rules string
	script, err := os.ReadFile(args[0])
	text, err2 := os.ReadFile(args[2])
	if err != nil || err2 != nil || string(script) != string(srt.BesideScript) || json.Unmarshal(text, &settings) != nil || json.Unmarshal([]byte(args[3]), &rules) != nil ||
		len(settings.Network.AllowLocalPorts) != 1 || len(settings.Filesystem.DenyRead) == 0 || !strings.Contains(rules, `"localhost:8470"`) ||
		strings.Contains(strings.Join(append(os.Environ(), args...), "\n"), personsKey) {
		fmt.Fprintln(os.Stderr, "wrong start")
		return 2
	}
	return max(1, len(fmt.Sprint(syscall.Exec(args[5], args[5:], os.Environ()))))
}

// askAI sends a request to our relay, as Claude Code would. The question says what it shall cost.
func askAI(place string, cost any) {
	body, _ := json.Marshal(object{"model": "claude-opus-5-6", "max_tokens": 1000, "stream": true, "messages": []any{object{"role": "user", "content": fmt.Sprint(cost)}}})
	q, _ := http.NewRequest("POST", place+"/v1/messages?beta=true", strings.NewReader(string(body)))
	q.Header.Set("X-Api-Key", os.Getenv("ANTHROPIC_API_KEY"))
	if answer, err := http.DefaultClient.Do(q); err == nil {
		io.Copy(io.Discard, answer.Body)
		answer.Body.Close()
	}
}

// anthropicAnswers plays Anthropic. The output of this model costs US$20 for a million tokens.
func anthropicAnswers(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var asked struct{ Messages []struct{ Content string } }
		if q.Header.Get("X-Api-Key") != personsKey || json.NewDecoder(q.Body).Decode(&asked) != nil || len(asked.Messages) != 1 {
			w.WriteHeader(400)
			return
		}
		say := func(kind string, more object) {
			more["type"] = kind
			text, _ := json.Marshal(more)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, text)
		}
		usage := object{"input_tokens": 1, "output_tokens": 1}
		say("message_start", object{"message": object{"model": "claude-opus-5-6", "usage": usage}})
		if cost, err := strconv.ParseFloat(asked.Messages[0].Content, 64); err == nil {
			say("message_delta", object{"usage": object{"output_tokens": int(cost * 50_000)}})
		}
		say("message_stop", object{})
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// besideTool is Claude Code beside a made-up Workngn, with a made-up Sandbox Runtime.
func besideTool(t *testing.T) Tool {
	t.Helper()
	programs := folder(t)
	for _, name := range []string{"srt", "node"} {
		if err := os.Symlink(self(t), filepath.Join(programs, name)); err != nil {
			t.Fatal(err)
		}
	}
	library := filepath.Join(programs, "index.js")
	if err := os.WriteFile(library, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return Tool{
		Helper: []string{self(t), "helper"}, Find: func(name string) (string, error) { return filepath.Join(programs, name), nil },
		Home: filepath.Join(folder(t), "claude"), Address: anthropicAnswers(t),
		home: areatest.Home(t, 9), library: library, managed: []string{},
	}
}

func besideJob(t *testing.T, task string) tool.Job {
	job := pretendJob(t, task)
	job.APIKey = func() string { return personsKey }
	return job
}

func playBeside(t *testing.T, claude Tool, job tool.Job) ([]tool.Event, tool.End) {
	t.Helper()
	r, err := tool.Start(claude, job)
	if err != nil {
		t.Fatal(err)
	}
	var events []tool.Event
	for e := range r.Events() {
		events = append(events, e)
	}
	return events, r.End()
}

// apart gives each job folders of its own, because those tests all use the same session at the same time.
type apart struct{ Tool }

func (a apart) Start(job tool.Job) (tool.Run, error) {
	a.Home = filepath.Join(filepath.Dir(job.Folder), "sessions")
	return a.Tool.Start(job)
}

// Can says how we know the cost there.
func (a apart) Can() tool.Can {
	can := a.Tool.Can()
	can.Cost = tool.Estimated
	return can
}

// In our area, Claude Code passes the same tests as everywhere.
func TestBesideLikeEveryTool(t *testing.T) {
	t.Parallel()
	result := func(text string) string {
		line, _ := json.Marshal(object{"result": text})
		return "result " + string(line)
	}
	tasks := map[tooltest.Scene]string{
		tooltest.Good: "good", tooltest.Asks: result("Changed: a\n" + tooltest.Question), tooltest.Repeats: "repeat " + tooltest.Secret,
		tooltest.Garbage: "garbage", tooltest.Long: "huge", tooltest.NoCost: `result {"total_cost_usd":null}`, tooltest.Leaves: "left",
		tooltest.Fails: `result {"is_error":true,"result":"It broke."}`, tooltest.NoResult: "no-result",
		tooltest.NoSignIn: "api-error authentication_failed", tooltest.NoUsage: "api-error rate_limit",
		tooltest.Overspends: `result {"total_cost_usd":10.1}`, // only the relay stops it
		tooltest.Works:      "work", tooltest.Stubborn: "stubborn",
		tooltest.OtherFolder: `first {"cwd":"/tmp"}`, tooltest.NoSandbox: `first {"sandbox_enabled":true}`,
		tooltest.Plugin: `first {"plugins":[{"name":"x","path":"/x","source":"x@y"}]}`,
		tooltest.Looks:  "looks", tooltest.LooksOutside: `outside Read {"file_path":"/etc/hosts"}`, tooltest.Changes: "uses Write", tooltest.Hears: "listens during",
	}
	tooltest.All(t, apart{besideTool(t)}, tooltest.Pretend{
		Program: self(t), Helper: []string{self(t), "helper"}, Task: func(scene tooltest.Scene) string { return tasks[scene] }, APIKey: personsKey,
	})
}

// What Claude Code gets there: a word instead of the key, our relay, and folders of its own.
func TestBesideStart(t *testing.T) {
	t.Parallel()
	claude, job := besideTool(t), besideJob(t, "show")
	shut := 0
	job.Workspace = &tool.Server{Name: "ours", Command: []string{self(t), "tools"}, Tools: []string{"look"}, Socket: "/a/socket", Shut: func() { shut++ }}
	if _, end := playBeside(t, claude, job); end.State != tool.Finished || end.Cost < 0.25 || end.Cost > 0.2501 || end.How != tool.Estimated || shut != 1 {
		t.Fatalf("%+v, shut %d times", end, shut)
	}
	text, _ := os.ReadFile(filepath.Join(job.Copy, "shown.json"))
	var shown struct {
		Args, Env    []string
		Instructions string
	}
	if json.Unmarshal(text, &shown) != nil || shown.Instructions != "Be careful." || strings.Contains(string(text), personsKey) {
		t.Errorf("%s", text)
	}
	one := filepath.Join(claude.Home, job.Session)
	for _, want := range []string{"CLAUDE_CONFIG_DIR=" + filepath.Join(one, "memory"), "CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS=1", "ENABLE_TOOL_SEARCH=false"} {
		if !slices.Contains(shown.Env, want) {
			t.Errorf("%s is missing in %q", want, shown.Env)
		}
	}
	text, _ = os.ReadFile(filepath.Join(one, "settings", "settings.json"))
	if !strings.Contains(string(text), `"enabled": false`) || !strings.Contains(string(text), `"Read(//**/*.pdf)"`) || !strings.Contains(string(text), "Read(/"+one[:len(one)-len(job.Session)-1]+"/**)") {
		t.Errorf("%s", text)
	}
	text, _ = os.ReadFile(filepath.Join(job.Folder, "sandbox.json"))
	if !strings.Contains(string(text), `"/a/socket"`) || !strings.Contains(string(text), `"allowLocalBinding": false`) {
		t.Errorf("%s", text)
	}

	// It goes on only with a session from there.
	if claude.Remembers(job.Session) {
		t.Error("it remembers a session that nobody wrote")
	}
	project := filepath.Join(one, "memory", "projects", "x")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, job.Session+".jsonl"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !claude.Remembers(job.Session) {
		t.Error("it doesn't remember the session")
	}
	forgetOld(claude.Home, time.Now())
	if !claude.Remembers(job.Session) {
		t.Error("a new session is gone")
	}
	forgetOld(claude.Home, time.Now().Add(longestMemory+time.Hour))
	if isThere(one) {
		t.Error("an old session is still there")
	}
}

func isThere(path string) bool { _, err := os.Lstat(path); return err == nil }

// Only a program that was built for the real Claude Code can reach Anthropic.
func TestBesideReachesNobody(t *testing.T) {
	t.Parallel()
	claude, job := besideTool(t), besideJob(t, "good")
	claude.Address = ""
	if claude.address() != nobody {
		t.Fatal(claude.address())
	}
	if _, end := playBeside(t, claude, job); end.State != tool.Finished || end.Known() { // its request got no answer, so nobody knows the cost
		t.Errorf("%+v", end)
	}
}

// Somebody can delete their Workngn while a run gets ready. Then the key has no relay in front of it.
func TestNoKeyWithoutTheArea(t *testing.T) {
	t.Parallel()
	claude, job := besideTool(t), besideJob(t, "good")
	claude.home = t.TempDir()
	if run, err := claude.Start(job); run != nil || err == nil || !strings.Contains(err.Error(), "went away") {
		t.Errorf("it started: %v", err)
	}
}

// If the AI service gives no answer, people read why and what helps, and not what Claude Code makes of it.
func TestBesideSaysWhatHelps(t *testing.T) {
	t.Parallel()
	refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }))
	t.Cleanup(refuses.Close)
	for address, want := range map[string]string{nobody: "Check the internet connection", refuses.URL: "Save another one there"} {
		claude := besideTool(t)
		claude.Address = address
		if _, end := playBeside(t, claude, besideJob(t, `result {"is_error":true,"result":"API Error: 401"}`)); end.State != tool.Failed || end.Reason != tool.WithError || !strings.Contains(end.Detail, want) {
			t.Errorf("%s: %+v", address, end)
		}
	}
}

// Look says before a start whether something is missing for the area.
func TestBesideLook(t *testing.T) {
	t.Parallel()
	whole := besideTool(t)
	find := whole.Find
	whole.Find = func(name string) (string, error) {
		if name == "claude" {
			return self(t), nil
		}
		return find(name)
	}
	without := func(missing string) Tool {
		one := whole
		one.Find = func(name string) (string, error) {
			if name == missing {
				return "", exec.ErrNotFound
			}
			return whole.Find(name)
		}
		return one
	}
	company := whole
	company.managed = []string{whole.library}
	for want, one := range map[tool.State][]Tool{tool.Ready: {whole}, tool.NeedsPackages: {without("srt"), without("node")}, tool.OnlyFound: {company}, tool.Missing: {without("claude")}} {
		for _, claude := range one {
			if found := claude.Look(t.Context()); found.State != want || (found.Version != "") != (want == tool.Ready) {
				t.Errorf("%s: %+v", want, found)
			}
		}
	}
}

func TestBesideRefuses(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*Tool, *tool.Job){
		"no key":                  func(_ *Tool, job *tool.Job) { job.APIKey = nil },
		"an empty key":            func(_ *Tool, job *tool.Job) { job.APIKey = func() string { return "" } },
		"no Sandbox Runtime":      func(c *Tool, _ *tool.Job) { c.Find = func(string) (string, error) { return "", exec.ErrNotFound } },
		"no library":              func(c *Tool, _ *tool.Job) { c.library += "-2" },
		"a company's rules":       func(c *Tool, _ *tool.Job) { c.managed = []string{c.library} },
		"a model without a price": func(_ *Tool, job *tool.Job) { job.Model = "claude-opus-99" },
		"another session":         func(_ *Tool, job *tool.Job) { job.Session = "../x" },
		"a library in reach": func(c *Tool, job *tool.Job) {
			c.library = filepath.Join(job.Copy, "index.js")
			os.WriteFile(c.library, nil, 0o600)
		},
		"our folder in reach": func(c *Tool, job *tool.Job) { c.Home = filepath.Join(job.Temp, "claude") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			claude, job := besideTool(t), besideJob(t, "good")
			change(&claude, &job)
			if r, err := tool.Start(claude, job); err == nil {
				r.Stop()
				t.Error("it started")
			}
		})
	}
}

// This is the real Sandbox Runtime with our real settings and script, and the pretend Claude Code. It isn't part of the
// project, so the test needs to know where it is:
//
//	WORKBENCH_SRT=/path/to/@anthropic-ai/sandbox-runtime/dist go test ./internal/runner/claude -run TestSandboxRuntimeHolds
func TestSandboxRuntimeHolds(t *testing.T) {
	library := os.Getenv("WORKBENCH_SRT")
	if library == "" {
		t.Skip("WORKBENCH_SRT is not set")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	around := func(t *testing.T, home, folder string, program []string) (string, []string) {
		arguments, _ := inArea(t, home, folder, filepath.Join(library, "index.js"), "")
		return node, append(arguments[:5], program...)
	}
	// With everything open that a run can have, also our own tools.
	t.Run("its commands", func(t *testing.T) { areatest.Try(t, around) })
	t.Run("its own tools", func(t *testing.T) { areatest.TryOwn(t, around, self(t), "attack") })

	t.Run("what is ours", func(t *testing.T) {
		home, folder := areatest.Home(t, 9), short(t)
		relay, other := areatest.Answers(t, "tcp", "127.0.0.1:0"), areatest.Answers(t, "tcp", "127.0.0.1:0")
		arguments, job := inArea(t, home, folder, filepath.Join(library, "index.js"), "127.0.0.1:"+strconv.Itoa(relay))
		secret := filepath.Join(job.all, "another-session")
		if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		for script, works := range map[string]bool{
			"cat '" + filepath.Join(job.fixed(), "settings.json") + "'":       true,
			"echo x > '" + filepath.Join(job.memory(), "x") + "'":             true,
			"nc -w 2 127.0.0.1 " + strconv.Itoa(relay) + " | grep hello":      true,
			"nc -w 2 -U '" + job.Workspace.Socket + "' | grep hello":          true,
			"'" + self(t) + "' say x":                                         true,
			"nc -w 2 127.0.0.1 " + strconv.Itoa(other) + " | grep hello":      false,
			"echo x > '" + filepath.Join(job.fixed(), "settings.json") + "'":  false,
			"mv '" + job.fixed() + "' '" + job.one + "/x'":                    false,
			"cat '" + filepath.Join(job.Folder, "sandbox.json") + "'":         false,
			"ls '" + job.Folder + "'":                                         false,
			"cat '" + secret + "'":                                            false,
			"ls '" + job.all + "'":                                            false,
			"ls /Users":                                                       false,
			"ls /Volumes/":                                                    false,
			"cat '" + filepath.Join(home, ".claude.json") + "' 2>&1 | grep x": false,
		} {
			out, err := exec.Command(node, append(slices.Clone(arguments[:5]), "/bin/sh", "-c", script)...).CombinedOutput()
			if (err == nil) != works {
				t.Errorf("%s: %v, %s", script, err, out)
			}
		}
	})

	// Claude Code itself has to find its settings there, and hear when it shall stop.
	t.Run("the whole program", func(t *testing.T) {
		home, folder := areatest.Home(t, 9), short(t)
		for _, task := range []string{"show", "work"} {
			arguments, job := inArea(t, home, folder, filepath.Join(library, "index.js"), "")
			program := exec.Command(node, arguments...)
			program.Dir = folder
			program.Env = append(os.Environ(), "CLAUDE_CONFIG_DIR="+job.memory())
			in, _ := program.StdinPipe()
			out, _ := program.StdoutPipe()
			program.Stderr = os.Stderr
			if err := program.Start(); err != nil {
				t.Fatal(err)
			}
			in.Write(line(ticket(task)))
			said := ""
			for part := make([]byte, 1<<16); ; {
				n, err := out.Read(part)
				said += string(part[:n])
				if err != nil {
					break
				}
				if task == "work" && strings.Contains(said, `"text"`) {
					program.Process.Signal(os.Interrupt)
					task = ""
				}
			}
			program.Wait()
			if !strings.Contains(said, `"sandbox_enabled":false`) || !strings.Contains(said, `"type":"result"`) {
				t.Errorf("%s: %s", task, said)
			}
		}
		if text, _ := os.ReadFile(filepath.Join(folder, "shown.json")); !strings.Contains(string(text), "Be careful.") {
			t.Errorf("it couldn't read its instructions: %s", text)
		}
	})

	t.Run("a probe that isn't refused", func(t *testing.T) {
		home, folder := areatest.Home(t, 9), short(t)
		_, arguments := around(t, home, folder, []string{"/usr/bin/touch", filepath.Join(folder, "started")})
		arguments[4] = strings.Replace(arguments[4], keyplaces.Local(home, "").Folder, folder, 1) // as if the area had a hole
		out, err := exec.Command(node, arguments...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "didn't work when we tried it") || isThere(filepath.Join(folder, "started")) {
			t.Errorf("%v, %s", err, out)
		}
	})
}

// inArea returns the arguments for Node with the real settings of a job that has everything a job can have. The
// first five are ours, and then comes Claude Code.
func inArea(t *testing.T, home, writes, library, relay string) ([]string, work) {
	t.Helper()
	all, socket := short(t), filepath.Join(short(t), "s")
	areatest.Answers(t, "unix", socket)
	job := work{Job: tool.Job{
		Program: self(t), Folder: filepath.Join(all, "own"), Copy: writes, Temp: writes, Session: "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d", Budget: 1,
		Closed: []string{filepath.Dir(socket)}, Commands: []string{"go test *"}, Websites: []string{"example.com"}, Instructions: "Be careful.",
		Workspace: &tool.Server{Name: "ours", Command: []string{self(t), "say"}, Tools: []string{"look"}, Socket: socket},
	}, folders: folders{all: filepath.Join(all, "sessions")}}
	job.one = filepath.Join(job.all, job.Session)
	for _, folder := range []string{job.Folder, job.fixed(), job.memory()} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	arguments, err := job.write(home)
	if err != nil {
		t.Fatal(err)
	}
	local, err := area.Find(home)
	if err != nil || local == nil {
		t.Fatal(local, err)
	}
	if relay == "" {
		relay = "127.0.0.1:9"
	}
	if arguments, err = job.around(home, *local, library, relay, arguments); err != nil {
		t.Fatal(err)
	}
	return arguments, job
}

// short makes a folder with a short path, because the one of a socket can't be long.
func short(t *testing.T) string {
	t.Helper()
	path, err := os.MkdirTemp("/private/tmp", "a-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(path) })
	return path
}
