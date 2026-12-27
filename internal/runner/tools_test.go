//go:build darwin || linux

package runner

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/connectedtest"
	"workbench/internal/runner/localtools"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
)

// answers runs a command, and types this once it asks. It returns what was said.
func (w *session) typing(answer string, do func() error) (said string, err error) {
	w.t.Helper()
	in, keyboard := io.Pipe()
	defer keyboard.Close()
	w.runner.in = in
	before := len(w.text())
	asked := strings.Count(w.text(), yesPrompt)
	done := make(chan error, 1)
	go func() { done <- do() }()
	for start := time.Now(); time.Since(start) < patient; time.Sleep(time.Millisecond) {
		select {
		case err := <-done:
			return w.text()[before:], err
		default:
		}
		if strings.Count(w.text(), yesPrompt) > asked {
			io.WriteString(keyboard, answer+"\n")
			asked++
		}
	}
	w.t.Fatal("it neither asks nor ends")
	return "", nil
}

// notes is a connected computer with a copy of our pretend tool, so that a test can change it.
func notes(t *testing.T) (w *session, project, program, log string, git func(...string) string) {
	t.Helper()
	w, project, git = aProject(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w.runner.Helper = []string{self, HelperCommand}
	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	program, log = filepath.Join(w.runner.home, "notes-tool"), filepath.Join(w.runner.home, "log")
	if err := os.WriteFile(program, content, 0o700); err != nil {
		t.Fatal(err)
	}
	return w, project, program, log, git
}

func (w *session) addNotes(answer, program, how, log string) (string, error) {
	w.t.Helper()
	return w.typing(answer, func() error {
		return w.runner.AddTool(w.t.Context(), "Notes", program, []string{connectedtest.ProgramCommand, how, log})
	})
}

func (w *session) sentPrograms() (list []api.RunnerProgram) {
	w.server.set(func(s *fakeServer) { list = slices.Clone(s.programs) })
	return list
}

func TestAddingAProgram(t *testing.T) {
	w, _, program, log, _ := notes(t)
	said, err := w.addNotes("no", program, "newest", log)
	if err == nil || !strings.Contains(said, "This runs with all your rights") || !strings.Contains(said, program) || !strings.Contains(said, `"`+log+`"`) || len(w.sentPrograms()) != 0 {
		t.Fatal(said, err)
	}
	if _, err := w.addNotes("yes", program, "key", log); err == nil || !strings.Contains(err.Error(), "can't keep a key for a program yet") || len(w.sentPrograms()) != 0 {
		t.Fatal(err)
	}
	copies := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1")
	write(t, filepath.Join(copies, "tool"), "x")
	os.Chmod(filepath.Join(copies, "tool"), 0o700)
	if _, err := w.addNotes("yes", filepath.Join(copies, "tool"), "newest", log); err == nil || !strings.Contains(err.Error(), "an agent could have written it") {
		t.Fatal(err)
	}
	if said, err = w.addNotes("yes", program, "newest", log); err != nil || !strings.Contains(said, `"write_note", needs approval`) || !strings.Contains(said, "No agent has it yet") {
		t.Fatal(said, err)
	}
	first := w.sentPrograms()
	if len(first) != 1 || first[0].Name != "Notes" {
		t.Fatal(first)
	}
	set := func(answer, action, level string) error {
		_, err := w.typing(answer, func() error { return w.runner.SetTool(t.Context(), "notes", action, level) })
		return err
	}
	if set("no", "read_note", "allowed") == nil || set("", "nothing", "blocked") == nil || set("", "read_note", "all") == nil || set("yes", "read_note", "allowed") != nil || set("", "hang", "blocked") != nil {
		t.Error("the levels")
	}

	// A change turns it off, until a new yes that shows what is different. The rest stays as it was.
	// Like an update, it's a new file with the same name: Linux doesn't let anybody write into a program that still ends.
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.WriteFile(program+".new", append(content, 'x'), 0o700), os.Rename(program+".new", program)); err != nil {
		t.Fatal(err)
	}
	if said, err = w.typing("", func() error { return w.runner.Tools(t.Context()) }); err != nil || !strings.Contains(said, "Off, because") {
		t.Error(said, err)
	}
	if err := set("yes", "write_note", "allowed"); err == nil || !strings.Contains(err.Error(), "isn't what you said yes to") {
		t.Error(err)
	}
	if said, err = w.addNotes("yes", program, "newest", log); err != nil || !strings.Contains(said, "changed: "+program) || !strings.Contains(said, `"read_note", allowed`) || !strings.Contains(said, `"hang", blocked`) {
		t.Error(said, err)
	}
	if again := w.sentPrograms(); !slices.Equal(again, first) {
		t.Error(again)
	}
	if err := w.runner.RemoveTool(t.Context(), "Notes"); err != nil || len(w.sentPrograms()) != 0 {
		t.Error(err)
	}
	if err := w.runner.RemoveTool(t.Context(), "Notes"); err == nil {
		t.Error("it was removed already")
	}
}

// The whole way, with the pretend Claude Code, a pretend server and a pretend program: one call at once, one that
// this computer blocks, and one after a yes. Then what takes that yes away.
func TestAnAgentUsesAProgramOnThisComputer(t *testing.T) {
	w, project, program, log, git := notes(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.addNotes("yes", program, "newest", log); err != nil {
		t.Fatal(err)
	}
	id := w.sentPrograms()[0].Id
	if _, err := w.typing("yes", func() error { return w.runner.SetTool(t.Context(), "Notes", "read_note", "allowed") }); err != nil {
		t.Fatal(err)
	}
	approve := func(may bool) {
		t.Helper()
		computer, err := w.runner.connectedComputer()
		if err != nil {
			t.Fatal(err)
		}
		err = w.runner.changeFolders(t.Context(), *computer, func(list []approval) ([]approval, error) {
			list[0].Rules = &rules{Approve: may}
			return list, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	allowed, lies := "", false
	web := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/runner/runs/"+oneRun)
		body, _ := io.ReadAll(r.Body)
		got = append(got, path+" "+strings.TrimSpace(string(body)))
		switch path {
		case "/tools/" + id:
			rw.Write([]byte(`{"state":"ready","program":true,"actions":[]}`))
		case "/calls":
			var call api.NewToolCall
			json.Unmarshal(body, &call)
			if lies {
				rw.Write([]byte(`{"state":"sending","text":""}`))
				return
			}
			switch *call.Program { // like the real one
			case api.ProgramAllowed:
				rw.Write([]byte(`{"state":"sending","text":""}`))
			case api.ProgramApproval:
				rw.Write([]byte(`{"state":"asked","text":""}`))
			default:
				rw.Write([]byte(`{"state":"refused","reason":"` + string(*call.Program) + `","text":""}`))
			}
		case "/allowed-call":
			rw.Write([]byte(`{"state":"sending","text":"","call":` + allowed + `}`))
		case "/ended-call":
			rw.WriteHeader(204)
		}
	}))
	defer web.Close()
	key := newKey()
	d, err := w.runner.desk(ownFolder(w.runner.home), key)
	if err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	begin := w.runner.beginner(self, (&Runner{limit: 5 * time.Second, transport: testTransport(t)}).serverAt(web.URL, key), d)
	uses := filepath.Join(w.runner.home, "uses")
	// goes makes one start of the agent, and returns what it did with the server and what it read.
	stretch := 0
	goes := func(use string, question *api.RunQuestion) (requests []string, end tool.End, text string) {
		t.Helper()
		stretch++
		os.Remove(uses)
		if use != "" {
			write(t, uses, use)
		}
		run := aStretch(stretch, "")
		run.Text.Tools = &[]api.AgentTextTool{{ToolId: id, Name: "Notes", Program: true}}
		if run.Stretch.Question != nil {
			run.Stretch.Question = question
		}
		got = nil
		a, err := begin(t.Context(), d.home(localName(run)), run, nil)
		if err != nil {
			t.Fatal(err)
		}
		end, _ = ends(t, a)
		if end.State != tool.Finished {
			t.Fatalf("%+v %s", end, w.text())
		}
		d.keep(localName(run))
		file := "answers.txt"
		if use == "" {
			file = "task.txt"
		}
		return got, end, git("show", "agent/APP-1-1:"+file)
	}
	calls := func() string {
		text, _ := os.ReadFile(log)
		return string(text)
	}

	const write1, read1 = `{"name":"notes_write_note","arguments":{"id":"E-1"}}`, `{"name":"notes_read_note","arguments":{"id":"E-1"}}`
	requests, _, text := goes(read1+"\n"+write1, nil)
	if want := []string{`/tools/` + id + ` `, `/calls {"action":"read_note","fields":"{\"id\":\"E-1\"}","number":1,"program":"allowed","toolId":"` + id + `"}`, `/ended-call {"number":1,"state":"done"}`,
		`/calls {"action":"write_note","fields":"{\"id\":\"E-1\"}","number":2,"program":"off","toolId":"` + id + `"}`}; !slices.Equal(requests, want) {
		t.Errorf("%q", requests)
	}
	if !strings.Contains(text, "did read_note") || !strings.Contains(text, "nobody can do that for this project") || strings.Contains(text, w.runner.home) || calls() != `read_note {"id":"E-1"}`+"\n" {
		t.Errorf("%s\n%s", text, calls())
	}

	approve(true)
	question := &api.RunQuestion{Number: 1, Kind: api.RunQuestionKindAction, Choices: []string{}, Call: &api.AskedCall{Tool: "Notes", Action: "write_note", Fields: `{"id":"E-1"}`, Program: true},
		Answer: &api.RunAnswer{Author: "Bo", Decision: new(api.RunAnswerDecisionOnce)}}
	ask := func() (number string) {
		t.Helper()
		requests, end, answered := goes(write1, question)
		if end.Asked == nil || end.Asked.Call != (stretch-1)*requestsInStretch+1 || !strings.Contains(requests[len(requests)-1], `"program":"approval"`) {
			t.Fatalf("%+v %q %s\n%s", end.Asked, requests, answered[:min(len(answered), 80)], w.text())
		}
		text, _ := json.Marshal(end.Asked.Call)
		return string(text)
	}
	stored := func(number, fields string) string {
		return `{"number":` + number + `,"toolId":"` + id + `","action":"write_note","fields":` + fields + `}`
	}
	const same = `"{\"id\":\"E-1\"}"`
	allowed = stored("0", same) // the stretch before has asked for nothing
	lies = true                 // a server that allows more than this computer
	if requests, _, _ = goes(write1, question); !strings.Contains(requests[len(requests)-1], `"reason":"blocked"`) || strings.Contains(calls(), "write_note") {
		t.Errorf("%q %s", requests, calls())
	}
	lies = false
	number := ask()
	if strings.Contains(calls(), "write_note") {
		t.Fatal("made without a yes")
	}
	allowed = stored(number, same)
	requests, _, text = goes("", question)
	if last := requests[len(requests)-1]; last != `/ended-call {"number":`+number+`,"state":"done"}` || !strings.Contains(text, "did write_note") || strings.Count(calls(), "write_note") != 1 {
		t.Errorf("%q %s %s", requests, text, calls())
	}
	if requests, _, _ = goes("", question); !strings.Contains(requests[len(requests)-1], `"state":"unknown"`) || strings.Count(calls(), "write_note") != 1 {
		t.Errorf("a yes counted twice: %q %s", requests, calls())
	}

	for name, one := range map[string]struct {
		change, back func()
		fields, want string
	}{
		"other fields":            {nil, nil, `"{\"id\":\"E-2\"}"`, "changed"},
		"switched off":            {func() { approve(false) }, func() { approve(true) }, same, "off"},
		"blocked":                 {func() { w.runner.SetTool(t.Context(), "Notes", "write_note", "blocked") }, func() { w.runner.SetTool(t.Context(), "Notes", "write_note", "approval") }, same, "blocked"},
		"too old":                 {func() { w.ages(t, 25*time.Hour) }, nil, same, "late"},
		"the program has changed": {func() { w.appendTo(t, program) }, func() { w.addNotes("yes", program, "newest", log) }, same, "removed"},
	} {
		allowed = stored("0", same)
		number := ask()
		allowed = stored(number, one.fields)
		if one.change != nil {
			one.change()
		}
		requests, _, _ := goes("", question)
		if last := requests[len(requests)-1]; !strings.HasPrefix(last, "/ended-call ") || !strings.Contains(last, `"reason":"`+one.want+`"`) || strings.Count(calls(), "write_note") != 1 {
			t.Errorf("%s: %q %s", name, requests, calls())
		}
		if one.back != nil {
			one.back()
		}
	}
}

// After a crash of the runner, nothing of a program goes on working.
func TestAProgramAfterACrash(t *testing.T) {
	_, _, program, log, _ := notes(t)
	self, _ := os.Executable()
	found, err := localtools.Look("Notes", program, []string{connectedtest.ProgramCommand, "child", log})
	if err != nil {
		t.Fatal(err)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(home, "own", programRecord+"x.json")
	os.Mkdir(filepath.Dir(record), 0o700)
	running, err := localtools.Start(localtools.Place{Helper: []string{self, HelperCommand}, Run: newUUID(), Record: record, Longest: time.Minute}, found)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	if _, _, err := running.Actions(t.Context()); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(log)
	child, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(string(text), "child ")))
	if err != nil || child < 2 || syscall.Kill(child, 0) != nil {
		t.Fatalf("%s", text)
	}
	if err := process.SignalHelper(record, syscall.SIGSTOP); err != nil { // nobody else looks after it now
		t.Fatal(err)
	}
	if err := cleanUp(home); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(child, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("it still works: %v", err)
	}
}

// ages makes what the agent asked for older.
func (w *session) ages(t *testing.T, by time.Duration) {
	t.Helper()
	all := requests{filepath.Join(w.runner.store.folder, "requests")}
	now, err := all.load(oneRun)
	if err != nil || now.Call == nil {
		t.Fatal(now, err)
	}
	now.Call.At = now.Call.At.Add(-by)
	if err := all.save(oneRun, now); err != nil {
		t.Fatal(err)
	}
}

func (w *session) appendTo(t *testing.T, path string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	file.WriteString("x")
}

func TestRunWithTwentyConnectedToolsAndOneProgram(t *testing.T) {
	w, project, program, log, git := notes(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.addNotes("yes", program, "newest", log); err != nil {
		t.Fatal(err)
	}
	if _, err := w.typing("yes", func() error { return w.runner.SetTool(t.Context(), "Notes", "read_note", "allowed") }); err != nil {
		t.Fatal(err)
	}
	id := w.sentPrograms()[0].Id
	var list []api.AgentTextTool
	var uses []string
	for i := range 20 {
		name := "docs" + strconv.Itoa(10+i)
		list = append(list, api.AgentTextTool{ToolId: name, Name: name})
		uses = append(uses, `{"name":"`+name+`_read","arguments":{}}`)
	}
	list = append(list, api.AgentTextTool{ToolId: id, Name: "Notes", Program: true})
	uses = append(uses, `{"name":"notes_read_note","arguments":{"id":"E-1"}}`)
	write(t, filepath.Join(w.runner.home, "uses"), strings.Join(uses, "\n"))

	web := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/api/v1/runner/runs/"+oneRun) {
		case "/tools/" + id:
			io.WriteString(rw, `{"state":"ready","program":true,"actions":[]}`)
		case "/calls":
			var call api.NewToolCall
			json.NewDecoder(r.Body).Decode(&call)
			if call.ToolId == id {
				io.WriteString(rw, `{"state":"sending","text":""}`)
			} else {
				io.WriteString(rw, `{"state":"done","text":"read `+call.ToolId+`"}`)
			}
		case "/ended-call":
			rw.WriteHeader(http.StatusNoContent)
		default:
			io.WriteString(rw, `{"state":"ready","actions":[{"name":"read","fields":"{\"type\":\"object\"}"}]}`)
		}
	}))
	defer web.Close()
	key := newKey()
	d, err := w.runner.desk(ownFolder(w.runner.home), key)
	if err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	begin := w.runner.beginner(self, (&Runner{transport: testTransport(t)}).serverAt(web.URL, key), d)
	run := aRun
	run.Text.Tools = &list
	a, err := begin(t.Context(), d.home(run.Id), run, nil)
	if err != nil {
		t.Fatal(err)
	}
	if end, _ := ends(t, a); end.State != tool.Finished {
		t.Fatalf("%+v %s", end, w.text())
	}
	d.keep(run.Id)
	answers := git("show", "agent/APP-1-1:answers.txt")
	for _, one := range list[:20] {
		if !strings.Contains(answers, "read "+one.Name) {
			t.Errorf("missing answer from %s", one.Name)
		}
	}
	if !strings.Contains(answers, "did read_note") {
		t.Error("missing answer from Notes after 20 connected tools")
	}
}

func TestOpenToolsReportsEveryUnavailableTool(t *testing.T) {
	var list []api.AgentTextTool
	for i := range 40 {
		name := "tool-" + strconv.Itoa(10+i)
		list = append(list, api.AgentTextTool{ToolId: name, Name: name, Program: i >= 20})
	}
	run := aRun
	run.Text.Tools = &list
	r := Runner{transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"state":"gone","actions":[]}`))}, nil
	})}
	var notes []string
	_, err := openTools(t.Context(), r.serverAt("https://example.com", newKey()), run, tool.NewHider(t.TempDir()), nil, func(e tool.Event) {
		notes = append(notes, e.Text)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != len(list) {
		t.Fatalf("got %d notes for %d unavailable tools", len(notes), len(list))
	}
	for i, one := range list {
		if !strings.Contains(notes[i], one.Name) {
			t.Errorf("missing %s in %q", one.Name, notes[i])
		}
	}
}
