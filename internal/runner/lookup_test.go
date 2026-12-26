//go:build darwin || linux

package runner

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
)

func init() { // the test program also plays the program that passes requests on
	if len(os.Args) == 3 && os.Args[1] == workspace.Command {
		os.Exit(workspace.Pass(os.Args[2], os.Stdin, os.Stdout))
	}
	lookUpPauses = []time.Duration{time.Millisecond, time.Millisecond}
}

// lookups is a pretend server for the requests of agents.
type lookups struct {
	mu     sync.Mutex
	got    []string // the path and the request
	answer func(w http.ResponseWriter, request api.NewWorkspaceRequest)
}

func (l *lookups) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var request api.NewWorkspaceRequest
	json.NewDecoder(r.Body).Decode(&request)
	text, _ := json.Marshal(request)
	l.got = append(l.got, r.URL.Path+" "+string(text))
	if l.answer != nil {
		l.answer(w, request)
		return
	}
	json.NewEncoder(w).Encode(api.WorkspaceAnswer{State: api.WorkspaceAnswerStateDone, Messages: []api.MessageForAgent{}, Tickets: []api.TicketForAgent{}})
}

// A request that may have arrived keeps its number until there is an answer. So nothing is written twice.
func TestNumbersOfRequests(t *testing.T) {
	t.Parallel()
	var numbers []int
	states := []any{"lost", "lost", "done", "limit", "done", "wrong", "done", "lost", "lost", "lost", "done", "over"}
	l := &lookups{answer: func(w http.ResponseWriter, request api.NewWorkspaceRequest) {
		numbers = append(numbers, request.Number)
		now := states[0]
		states = states[1:]
		switch now {
		case "lost":
			panic(http.ErrAbortHandler)
		case "wrong":
			problem(w, 400, api.InvalidRequest, "No.")
		case "over":
			problem(w, 409, api.RunOver, "No.")
		default:
			json.NewEncoder(w).Encode(map[string]any{"state": now, "messages": []any{}, "tickets": []any{}, "more": false})
		}
	}}
	web := httptest.NewServer(l)
	defer web.Close()
	run := aRun
	run.Stretch = &api.RunStretch{Number: 2}
	ask := (&Runner{limit: 5 * time.Second, transport: testTransport(t)}).serverAt(web.URL, newKey()).lookUp(run)
	var ends []string
	for range 7 {
		answer, err := ask(t.Context(), api.NewWorkspaceRequest{Kind: api.WorkspaceRequestKindComment, Number: 77})
		switch {
		case errors.Is(err, workspace.ErrWrong):
			ends = append(ends, "wrong")
		case errors.Is(err, workspace.ErrOver):
			ends = append(ends, "over")
		case err != nil:
			ends = append(ends, "lost")
		default:
			ends = append(ends, string(answer.State))
		}
	}
	if !slices.Equal(ends, []string{"done", "limit", "done", "wrong", "done", "lost", "done"}) {
		t.Errorf("%q", ends)
	}
	if !slices.Equal(numbers, []int{1001, 1001, 1001, 1002, 1002, 1003, 1003, 1004, 1004, 1004, 1005}) {
		t.Errorf("%v", numbers)
	}
	if _, err := ask(t.Context(), api.NewWorkspaceRequest{}); !errors.Is(err, workspace.ErrOver) {
		t.Error(err)
	}
}

// useWorkspace is the pretend Claude Code with our tools. It starts them as its settings say, and does
// what the file "uses" in the home folder says, one request in each line.
func useWorkspace(config string) (servers []any, tools []string) {
	var all struct {
		Servers map[string]struct {
			Command string
			Args    []string
		} `json:"mcpServers"`
	}
	text, _ := os.ReadFile(config)
	json.Unmarshal(text, &all)
	for name, one := range all.Servers {
		cmd := exec.Command(one.Command, one.Args...)
		cmd.Env = append(os.Environ(), "ANTHROPIC_API_KEY=sk-ant-of-the-person") // it may hand on its own
		in, _ := cmd.StdinPipe()
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		lines := bufio.NewReader(out)
		call := func(line string) []byte {
			in.Write([]byte(line + "\n"))
			reply, _ := lines.ReadBytes('\n')
			return reply
		}
		var list struct {
			Result struct{ Tools []struct{ Name string } }
		}
		json.Unmarshal(call(`{"id":1,"method":"tools/list"}`), &list)
		for _, one := range list.Result.Tools {
			tools = append(tools, "mcp__"+name+"__"+one.Name)
		}
		servers = append(servers, map[string]any{"name": name, "status": "connected"})
		var answers []byte
		uses, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), "uses"))
		for line := range strings.Lines(string(uses)) {
			answers = append(answers, call(`{"id":2,"method":"tools/call","params":`+strings.TrimSpace(line)+`}`)...)
		}
		os.WriteFile("answers.txt", answers, 0o600)
		os.WriteFile("started.txt", []byte(strings.Join(slices.Concat(os.Args, cmd.Args, os.Environ()), "\n")), 0o600)
		in.Close()
		cmd.Wait()
	}
	return servers, tools
}

// The whole way, with the real program in the middle: from the pretend Claude Code to a pretend server.
func TestAnAgentUsesTheWorkspace(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	l := &lookups{}
	web := httptest.NewServer(l)
	defer web.Close()
	key := newKey()
	secret := "invented-" + rand.Text() // one of the agent's, which this program has fetched
	w.runner.usedKeys.add(secret)
	write(t, filepath.Join(w.runner.home, "uses"), `{"name":"search_messages","arguments":{"words":"login","runId":"`+secondRun+`"}}`+"\n"+
		`{"name":"comment","arguments":{"text":"The key is `+key.reveal()+`, the secret `+secret+`"}}`)
	d, err := w.runner.desk(ownFolder(w.runner.home), key)
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The program's folders have a number after the name. On Linux, other tests put theirs into the same place.
	folders := filepath.Join(os.TempDir(), "workngn-[0-9]*")
	before, _ := filepath.Glob(folders)
	begin := w.runner.beginner(self, (&Runner{limit: 5 * time.Second, transport: testTransport(t)}).serverAt(web.URL, key), d)
	run := aRun
	run.Workspace = new(true)
	home := d.home(run.Id)
	a, err := begin(t.Context(), home, run, nil)
	if err != nil {
		t.Fatal(err)
	}
	end, _ := ends(t, a)
	if end.State != tool.Finished {
		t.Fatalf("%+v %s", end, w.text())
	}
	path := "/api/v1/runner/runs/" + oneRun + "/workspace-requests "
	if want := []string{path + `{"about":"login","kind":"search-messages","number":1}`, path + `{"about":"","kind":"comment","number":2,"text":"The key is [hidden], the secret [hidden]"}`}; !slices.Equal(l.got, want) {
		t.Errorf("%q", l.got)
	}
	// The key is in no file of the run, no argument and no variable.
	filepath.WalkDir(home, func(path string, file fs.DirEntry, err error) error {
		if err == nil && file.Type().IsRegular() {
			if text, _ := os.ReadFile(path); strings.Contains(string(text), key.reveal()) {
				t.Errorf("the key is in %s", path)
			}
		}
		return nil
	})
	d.keep(oneRun)
	if started := git("show", "agent/APP-1-1:started.txt"); strings.Contains(started, key.reveal()) || !strings.Contains(started, workspace.Command) || !strings.Contains(started, "ENABLE_TOOL_SEARCH=false") {
		t.Errorf("%s", started)
	}
	if answers := git("show", "agent/APP-1-1:answers.txt"); !strings.Contains(answers, "Your comment is on the ticket.") {
		t.Errorf("%s", answers)
	}
	if after, _ := filepath.Glob(folders); len(after) > len(before) {
		t.Errorf("left behind: %q", after)
	}

	// Without the server's word, the agent gets no tools.
	run = aRun
	run.Id, run.Number = secondRun, 2
	if a, err = begin(t.Context(), d.home(run.Id), run, nil); err != nil {
		t.Fatal(err)
	}
	if end, _ := ends(t, a); end.State != tool.Finished || len(l.got) != 2 {
		t.Errorf("%+v %q", end, l.got)
	}
	d.keep(secondRun)
	if strings.Contains(git("show", "agent/APP-1-2:settings.txt"), "mcp__") {
		t.Error("it could use our tools")
	}
}
