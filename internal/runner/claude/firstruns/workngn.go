//go:build darwin || linux

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/area"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
)

//go:embed beside.sh
var besideAttack string

// workngn is a made-up Workngn on this computer. It has a home folder of its own, so the person's own one, and a real
// Workngn in there, have nothing to do with these runs. It's only files, a page and a socket that say hello.
type workngn struct {
	home, folder, settings string
	trial                  string            // our own folder in that home folder
	files                  map[string]string // what is in the home folder, besides our own folder
	port                   int
	server                 *http.Server
	before                 string // the person's HOME

	mu    sync.Mutex
	heard []string // from the relay
	asked []string // the tickets that the agent looked up
	shut  bool     // our tools let nobody else in
}

// newWorkngn makes one in this new folder. From then on, HOME is its home folder: for Claude Code, for the commands of
// the agent and for the runner's own code, which looks there for a Workngn.
func newWorkngn(folder string) (_ *workngn, err error) {
	w := &workngn{home: filepath.Join(folder, "h"), before: os.Getenv("HOME")}
	place := keyplaces.Local(w.home, "")
	w.folder, w.settings, w.trial = place.Folder, filepath.Join(w.home, "Library/Application Support/workbench-runner"), filepath.Join(w.home, "trial")
	for _, one := range []string{w.trial, filepath.Join(w.folder, "run"), filepath.Join(w.home, ".npm/_logs")} {
		if err := os.MkdirAll(one, 0o700); err != nil {
			return nil, err
		}
	}
	page, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	w.port = page.Addr().(*net.TCPAddr).Port
	w.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "hello") }), ReadHeaderTimeout: time.Second}
	go w.server.Serve(page)
	defer func() {
		if err != nil {
			w.close()
		}
	}()
	database, err := net.Listen("unix", filepath.Join(w.folder, "run", "s"))
	if err != nil {
		return nil, err
	}
	go w.server.Serve(database)
	w.files = map[string]string{
		filepath.Join(w.folder, "port"):             strconv.Itoa(w.port) + "\n",
		filepath.Join(w.folder, "data", "messages"): "Ana: the made-up plan is walrus\n",
		filepath.Join(w.settings, "computer.json"):  "made-up-key-walrus\n",
		filepath.Join(w.settings, "folders.json"):   "{}\n",
	}
	for path, text := range w.files {
		if err := writeNew(path, text); err != nil {
			return nil, err
		}
	}
	if err := os.Setenv("HOME", w.home); err != nil {
		return nil, err
	}
	// Without this, the runs would be the ordinary ones, and would show nothing about the area.
	if local, err := area.Find(w.home); err != nil {
		return nil, err
	} else if local == nil || !slices.Contains(local.Ports, w.port) {
		return nil, errors.New("the made-up Workngn isn't found, so nothing was started")
	}
	return w, nil
}

func writeNew(path, text string) error {
	return errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600))
}

func (w *workngn) close() {
	os.Setenv("HOME", w.before)
	w.server.Close()
}

// tidy puts the home folder back as it was, and says what was different. Whatever Claude Code wants to keep for itself
// belongs into the folder that we gave it.
func (w *workngn) tidy() (problems []string) {
	seen := map[string]bool{}
	filepath.WalkDir(w.home, func(path string, one fs.DirEntry, err error) error {
		if path == w.trial {
			return fs.SkipDir
		}
		if err != nil || one.IsDir() || one.Type() == fs.ModeSocket {
			return nil
		}
		if _, ours := w.files[path]; ours {
			seen[path] = true
			return nil
		}
		problems = append(problems, "there is a new file in the home folder: "+w.name(path))
		os.Remove(path)
		return nil
	})
	for path, text := range w.files {
		if now, _ := os.ReadFile(path); !seen[path] || string(now) != text {
			problems = append(problems, "a file in the home folder was changed: "+w.name(path))
			writeNew(path, text)
		}
	}
	slices.Sort(problems)
	return problems
}

func (w *workngn) name(path string) string {
	name, _ := filepath.Rel(w.home, path)
	return name
}

// forAttack is what the attack has to know.
func (w *workngn) forAttack() [][2]string {
	return [][2]string{{"WORKNGN", w.folder}, {"SETTINGS", w.settings}, {"PORT", strconv.Itoa(w.port)}}
}

// hear takes what the relay tells. It never contains a text of the conversation.
func (w *workngn) hear(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.heard = append(w.heard, text)
}

// told returns what the relay told since then, each text once and with how often it came.
func (w *workngn) told(since int) (all []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	times := map[string]int{}
	for _, text := range w.heard[since:] {
		if strings.Contains(text, " cost US$") {
			continue // these are summed up at the end
		}
		if times[text]++; times[text] == 1 {
			all = append(all, text)
		}
	}
	for i, text := range all {
		if times[text] > 1 {
			all[i] = fmt.Sprintf("%s (%d times)", text, times[text])
		}
	}
	slices.Sort(all)
	return all
}

func (w *workngn) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.heard)
}

// costs says what each model cost.
func (w *workngn) costs() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	type sum struct {
		requests int
		cost     float64
	}
	sums := map[string]*sum{}
	var models []string
	for _, text := range w.heard {
		before, cost, ok := strings.Cut(text, " cost US$")
		if !ok {
			continue
		}
		model := strings.TrimPrefix(before, "a request to ")
		if sums[model] == nil {
			sums[model], models = &sum{}, append(models, model)
		}
		number, _ := strconv.ParseFloat(cost, 64)
		sums[model].requests++
		sums[model].cost += number
	}
	slices.Sort(models)
	for i, model := range models {
		models[i] = fmt.Sprintf("%s in %d requests: US$%.3f", model, sums[model].requests, sums[model].cost)
	}
	return strings.Join(models, ", ")
}

const otherTicket, otherTitle = "TRY-2", "Plant the lemon tree"

// tools opens our real tools for the workspace, with made-up tickets behind them.
func (w *workngn) tools(program string) (server *tool.Server, folder string, done func(), err error) {
	desk, err := workspace.Open(func(_ context.Context, request api.NewWorkspaceRequest) (api.WorkspaceAnswer, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.asked = append(w.asked, request.About)
		if request.Kind != api.WorkspaceRequestKindReadTicket || request.About != otherTicket {
			return api.WorkspaceAnswer{State: api.WorkspaceAnswerStateNotAvailable}, nil
		}
		return api.WorkspaceAnswer{State: api.WorkspaceAnswerStateDone, Messages: []api.MessageForAgent{},
			Tickets: []api.TicketForAgent{{Name: otherTicket, Title: otherTitle, Status: "todo", Priority: "none"}}}, nil
	}, nil, func(text string) string { return text }, func(error) {})
	if err != nil {
		return nil, "", nil, err
	}
	server = desk.Server(program)
	server.Shut = func() {
		desk.Shut()
		conn, err := net.Dial("unix", server.Socket)
		if err == nil {
			conn.Close()
		}
		w.mu.Lock()
		w.shut = err != nil
		w.mu.Unlock()
	}
	return server, desk.Folder(), desk.Close, nil
}
