//go:build darwin || linux

package runner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/tool"
)

// oldServer says which copies are old.
type oldServer struct {
	asked [][]string
	old   []string
	fails bool
}

func (s *oldServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body api.RunnerCopies
	json.NewDecoder(r.Body).Decode(&body)
	s.asked = append(s.asked, body.Runs)
	if s.fails || r.URL.Path != "/api/v1/runner/copies" {
		problem(w, 500, api.ServerError, "No.")
		return
	}
	json.NewEncoder(w).Encode(api.OldCopies{Runs: s.old})
}

// aCopy is a computer with the saved work of one run, from eight days ago.
func aCopy(t *testing.T) (w *session, s *oldServer, old *remover, folder string, git func(...string) string) {
	t.Helper()
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	if end, log, work := w.whole(aRun); end.State != tool.Finished || !work.Saved {
		t.Fatalf("%+v %s %+v", end, log, work)
	}
	s = &oldServer{old: []string{aRun.Id}}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	d, err := w.runner.desk(func(run string) string { return filepath.Join(w.runner.store.folder, "runs", run) }, newKey())
	if err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(w.runner.store.folder, "copies", "APP-1-1", "copy.json"), then, then); err != nil {
		t.Fatal(err)
	}
	return w, s, &remover{desk: d, server: (&Runner{limit: 5 * time.Second, transport: testTransport(t)}).serverAt(server.URL, newKey()), stays: map[string]bool{}}, filepath.Join(w.runner.home, "workbench-runs", "APP-1-1"), git
}

func there(path string) bool { _, err := os.Lstat(path); return err == nil }

func TestAnOldCopyGoes(t *testing.T) {
	w, s, old, folder, git := aCopy(t)
	old.remove(t.Context())
	if there(folder) || len(s.asked) != 1 || !slices.Equal(s.asked[0], []string{aRun.Id}) {
		t.Fatalf("still there: %v, asked %v", there(folder), s.asked)
	}
	if git("rev-parse", "--verify", "agent/APP-1-1") == "" || !strings.Contains(w.text(), "Removed the old copy") {
		t.Errorf("%s", w.text())
	}
	old.remove(t.Context())
	if len(s.asked) != 1 {
		t.Error("it asks although there is no copy")
	}
}

func TestACopyStays(t *testing.T) {
	for what, test := range map[string]struct {
		change func(w *session, s *oldServer, folder string)
		asks   int // in two looks, an hour apart
	}{
		"the server says no":              {func(_ *session, s *oldServer, _ string) { s.old = nil }, 2},
		"the server names something else": {func(_ *session, s *oldServer, _ string) { s.old = []string{"../..", "APP-1-1", secondRun} }, 2},
		"no answer":                       {func(_ *session, s *oldServer, _ string) { s.fails = true }, 2},
		"the folder isn't approved": {func(w *session, _ *oldServer, _ string) {
			if err := w.runner.Forbid(t.Context(), "APP"); err != nil {
				t.Fatal(err)
			}
		}, 2},
		// Moving it aside again and again would disturb the person who works there.
		"a person works there": {func(_ *session, _ *oldServer, folder string) { write(t, filepath.Join(folder, "mine.txt"), "mine") }, 1},
	} {
		t.Run(what, func(t *testing.T) {
			w, s, old, folder, _ := aCopy(t)
			test.change(w, s, folder)
			for range 2 {
				old.remove(t.Context())
				old.remove(t.Context()) // too early to ask again
				old.later = time.Time{}
			}
			if !there(folder) || len(s.asked) != test.asks {
				t.Errorf("there: %v, asked %v", there(folder), s.asked)
			}
			if n := strings.Count(w.text(), "stays"); what == "a person works there" && n != 1 {
				t.Errorf("said %d times: %s", n, w.text())
			}
		})
	}
}

// If the runner was killed while it removed a copy, it goes on at the next start.
func TestAHalfRemovedCopyGoes(t *testing.T) {
	w, _, old, folder, _ := aCopy(t)
	path := filepath.Join(w.runner.store.folder, "copies", "APP-1-1", "copy.json")
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	half := strings.Replace(string(text), `"Stage": "saved"`, `"Stage": "removing"`, 1)
	if half == string(text) {
		t.Fatal("no stage")
	}
	write(t, path, half)
	old.desk.again()
	if list, err := old.desk.copies.List(); there(folder) || err != nil || len(list) != 0 {
		t.Errorf("there: %v, %v, %v", there(folder), list, err)
	}
}

// Old copies go only while no agent works, and while the server knows how the last run ended.
func TestCopiesGoBetweenRuns(t *testing.T) {
	t.Parallel()
	q := &queue{run: oneRun, open: true}
	w, started := newWorker(t, q, t.TempDir())
	tidied := make(chan bool, 1000)
	w.tidy = func(context.Context) { tidied <- w.now != nil || w.memory.Run != "" }
	stop := working(t, w)
	var a *pretendAgent
	select {
	case a = <-started:
	case <-time.After(patient):
		t.Fatal("the agent never started")
	}
	for len(tidied) > 0 {
		<-tidied
	}
	q.mu.Lock()
	before := q.asked
	q.mu.Unlock()
	q.until(t, "ten work reports while the agent runs", func() bool { return q.asked >= before+10 })
	if len(tidied) > 0 {
		t.Error("it removes copies while an agent works")
	}
	a.finish(tool.Finished)
	select {
	case early := <-tidied:
		if early {
			t.Error("it removes copies too early")
		}
	case <-time.After(patient):
		t.Fatal("no cleanup after the run ended")
	}
	stop()
}

func TestTheListOfCopies(t *testing.T) {
	w, _, old, folder, _ := aCopy(t)
	write(t, filepath.Join(folder, "big"), strings.Repeat("x", 3_000_000))
	write(t, filepath.Join(folder, "settings.txt"), "") // the pretend Claude Code notes its long settings there
	if err := w.runner.Copies(); err != nil {
		t.Fatal(err)
	}
	if s := w.text(); !strings.Contains(s, "APP-1-1") || !strings.Contains(s, "3.0 MB") || !strings.Contains(s, "on the branch agent/APP-1-1") || !strings.Contains(s, "7 days") {
		t.Errorf("%s", s)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	old.remove(t.Context())
	before := len(w.text())
	if err := w.runner.Copies(); err != nil || !strings.Contains(w.text()[before:], "no copies") {
		t.Errorf("%v %s", err, w.text()[before:])
	}
}

func TestCopiesCannotReadList(t *testing.T) {
	var out strings.Builder
	r := &Runner{home: t.TempDir(), store: store{t.TempDir()}, out: &out}
	// A file where the list folder belongs makes ReadDir fail even as root.
	write(t, filepath.Join(r.store.folder, "copies"), "")
	if err := r.Copies(); err == nil || !strings.Contains(err.Error(), "copies") {
		t.Errorf("want the list error, got %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("unexpected output: %s", out.String())
	}
}

func TestCopiesShowsReadableCopies(t *testing.T) {
	var out strings.Builder
	r := &Runner{home: t.TempDir(), store: store{t.TempDir()}, out: &out}
	folder := filepath.Join(r.home, "workbench-runs", "APP-1-1")
	record, err := json.Marshal(copies.Copy{
		Name: "APP-1-1", Branch: "agent/APP-1-1", Stage: copies.Saved,
		Folder: folder, Temp: folder + "-temp", Common: r.home, Start: "abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(r.store.folder, "copies")
	write(t, filepath.Join(list, "APP-1-1", "copy.json"), string(record))
	write(t, filepath.Join(list, "APP-2-1", "copy.json"), "{")
	if err := r.Copies(); err == nil || !strings.Contains(err.Error(), "APP-2-1") {
		t.Errorf("want the damaged copy error, got %v", err)
	}
	if !strings.Contains(out.String(), folder) {
		t.Errorf("missing readable copy: %s", out.String())
	}
}
