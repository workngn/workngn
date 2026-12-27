//go:build darwin || linux

package runner

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

const madeUpSecret = "a-made-up-secret-value"

// secretWorld is a computer with a project, and a server that has one secret for each run of the agent's owner.
type secretWorld struct {
	*session
	from    server
	git     func(...string) string
	mu      sync.Mutex
	fetched int
	refuse  bool   // it doesn't take the changes
	heard   string // everything that reached it
}

func newSecretWorld(t *testing.T) *secretWorld {
	t.Helper()
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	all := &secretWorld{session: w, git: git}
	page := httptest.NewServer(http.HandlerFunc(func(to http.ResponseWriter, asked *http.Request) {
		all.mu.Lock()
		defer all.mu.Unlock()
		if run, _, ok := strings.Cut(strings.TrimPrefix(asked.URL.Path, "/api/v1/runner/runs/"), "/secrets/"); ok {
			if !there(filepath.Join(w.runner.store.folder, "secrets-given", run)) {
				t.Error("the first value is fetched before the note is there")
			}
			all.fetched++
			value := madeUpSecret
			json.NewEncoder(to).Encode(api.SecretForRun{Website: "example.com", Value: &value})
			return
		}
		if all.refuse {
			problem(to, 500, api.ServerError, "No.")
			return
		}
		var piece api.NewRunChanges
		json.NewDecoder(asked.Body).Decode(&piece)
		text, _ := json.Marshal(piece)
		all.heard += string(text)
		to.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(page.Close)
	all.from = server{address: page.URL, key: newKey(), client: page.Client()}
	return all
}

// starts lets the agent of a run work until its end. The pretend one writes the ticket into task.txt, so with
// the secret in the ticket, it's as if the agent had written it there.
func (w *secretWorld) starts(run api.RunForRunner) (end tool.End, log string, d desk) {
	w.t.Helper()
	d, err := w.runner.desk(ownFolder(w.runner.home), w.from.key)
	if err != nil {
		w.t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	a, err := w.runner.beginner(self, w.from, d)(w.t.Context(), d.home(run.Id), run, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	var lines []string
	for event := range a.Events() {
		lines = append(lines, event.Text)
	}
	return a.End(), strings.Join(lines, "\n"), d
}

func (w *secretWorld) sends(d desk) {
	changes := &sender{desk: d, folder: filepath.Join(w.runner.store.folder, "sent"), home: w.runner.home, done: map[string]bool{}}
	changes.send(w.t.Context(), w.from)
}

func (w *secretWorld) noted(run string) bool {
	return there(filepath.Join(w.runner.store.folder, "secrets-given", run))
}

// crash forgets everything that was only in memory.
func (w *secretWorld) crash() desk {
	w.t.Helper()
	w.runner.usedKeys = &usedKeys{}
	d, err := w.runner.desk(ownFolder(w.runner.home), w.from.key)
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

func withSecret(run api.RunForRunner) api.RunForRunner {
	run.Text.Secrets = &[]api.AgentTextSecret{{Name: "NPM_TOKEN", Website: "example.com"}}
	return writesSecret(run)
}

func writesSecret(run api.RunForRunner) api.RunForRunner {
	run.Text.Parts = []api.AgentTextPart{{Kind: "title", Text: "Login fails"}, {Kind: "description", Text: "Use " + madeUpSecret}}
	return run
}

// From the start to the changes on the server: the value is in memory and in the agent's own file, and nowhere
// else. The log has no name of a secret, because everyone who sees the ticket can read it.
func TestASecretStaysOnTheComputer(t *testing.T) {
	w := newSecretWorld(t)
	write(t, filepath.Join(w.runner.home, "ask"), "May I print "+madeUpSecret+"?")
	run := withSecret(aRun)
	run.Stretch = &api.RunStretch{Number: 1, MayAsk: true}
	end, log, d := w.starts(run)
	if end.State != tool.Finished || end.Asked == nil || end.Asked.Text != "May I print [hidden]?" || w.fetched != 1 {
		t.Fatalf("%+v, %d fetched, %s, %s", end, w.fetched, log, w.text())
	}
	if !strings.Contains(log, "The computer got 1 secret") || strings.Contains(log, "NPM_TOKEN") {
		t.Errorf("the log says %s", log)
	}
	work := d.keep(oneRun)
	if work == nil || !work.Saved || work.OnlyInFolder != nil || work.Secret == nil || !slices.Contains(*work.Secret, "task.txt") {
		t.Fatalf("%+v, %s", work, w.text())
	}
	if files := strings.Fields(w.git("ls-tree", "-r", "--name-only", "agent/APP-1-1")); slices.Contains(files, "task.txt") || !slices.Contains(files, "settings.txt") {
		t.Errorf("the branch has %v", files)
	}

	w.refuse = true
	w.sends(d)
	if !w.noted(oneRun) {
		t.Error("the note is gone before the server has the changes")
	}
	w.refuse = false
	w.sends(d)
	if !w.noted(oneRun) || !strings.Contains(w.heard, "settings.txt") {
		t.Errorf("the note is gone while the copy is there, or the server heard nothing: %s", w.heard)
	}
	own := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1", "task.txt")
	for _, root := range []string{w.runner.home, w.runner.store.folder} {
		filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() || path == own || filepath.Base(path) == "ask" {
				return nil
			}
			// The pretend agent also named a file after its question, and our list of files has that name.
			if text, _ := os.ReadFile(path); strings.Contains(strings.ReplaceAll(string(text), "MayIprint"+madeUpSecret+"?.txt", ""), madeUpSecret) {
				t.Errorf("the value is in %s", path)
			}
			return nil
		})
	}
	if strings.Contains(log+w.text()+w.heard, madeUpSecret) {
		t.Error("the value is in a log")
	}

	// Somebody else goes on in the same copy, where the file still is. Their run gets no secret, and the value
	// stays hidden from it all the same.
	next := writesSecret(followUp())
	next.Stretch = &api.RunStretch{Number: 1, MayAsk: true}
	end, _, d = w.starts(next)
	if end.Asked == nil || end.Asked.Text != "May I print [hidden]?" || w.fetched != 1 || w.noted(secondRun) {
		t.Errorf("%+v, %d fetched", end, w.fetched)
	}
	if work := d.keep(secondRun); work == nil || !work.Saved || work.Secret == nil || !slices.Contains(*work.Secret, "task.txt") {
		t.Errorf("%+v", work)
	}
}

// After a crash, nobody knows what to look for in the files of that run. Another run isn't held up by it.
func TestAfterACrashNothingOfARunWithSecretsIsSaved(t *testing.T) {
	w := newSecretWorld(t)
	if end, log, _ := w.starts(withSecret(aRun)); end.State != tool.Finished {
		t.Fatalf("%+v, %s, %s", end, log, w.text())
	}
	d := w.crash()
	d.again()
	work := d.keep(oneRun)
	if work == nil || work.Saved || work.Branch != "" || work.OnlyInFolder == nil || *work.OnlyInFolder != api.SecretsLost {
		t.Fatalf("%+v", work)
	}
	if w.git("branch", "--list", "agent/APP-1-1") != "" && w.git("rev-parse", "agent/APP-1-1") != w.git("rev-parse", "main") {
		t.Error("something is on the branch")
	}
	if text, err := os.ReadFile(filepath.Join(w.runner.home, "workbench-runs", "APP-1-1", "task.txt")); err != nil || !strings.Contains(string(text), madeUpSecret) {
		t.Errorf("the work in the folder is gone: %v", err)
	}
	if text := w.text(); !strings.Contains(text, "doesn't know them any more") || strings.Contains(text, madeUpSecret) {
		t.Errorf("the person reads %s", text)
	}

	other := aRun
	other.Id, other.Number = secondRun, 2
	_, _, d = w.starts(other)
	if work := d.keep(secondRun); work == nil || !work.Saved || work.OnlyInFolder != nil {
		t.Errorf("a run without secrets: %+v", work)
	}
	w.sends(d)
	if !w.noted(oneRun) || strings.Contains(w.heard, "APP-1-1") || !strings.Contains(w.heard, "APP-1-2") {
		t.Errorf("the note is gone, or the server heard the wrong run: %s", w.heard)
	}
}

// The work is saved, but the server doesn't have the changes when the runner ends. A line that was removed can
// still hold the value, so they are never sent.
func TestChangesAreNotSentWithoutKnowingTheSecrets(t *testing.T) {
	w := newSecretWorld(t)
	_, _, d := w.starts(withSecret(aRun))
	if work := d.keep(oneRun); work == nil || !work.Saved {
		t.Fatalf("%+v, %s", work, w.text())
	}
	w.refuse = true
	w.sends(d)
	d, w.refuse = w.crash(), false
	w.sends(d)
	if !strings.Contains(w.heard, `"lost":true`) || !strings.Contains(w.heard, `"files":[]`) || strings.Contains(w.heard, "task.txt") || !strings.Contains(w.text(), "can't show what changed") {
		t.Errorf("heard %s, %s", w.heard, w.text())
	}
	w.heard = ""
	if w.sends(d); w.heard != "" {
		t.Errorf("it says so again: %s", w.heard)
	}
	if work := d.keep(oneRun); work == nil || !work.Saved || work.OnlyInFolder != nil {
		t.Errorf("the work is on the branch already: %+v", work)
	}
}

func TestWithoutANoteNoSecretIsFetched(t *testing.T) {
	w := newSecretWorld(t)
	if err := os.Mkdir(filepath.Join(w.runner.store.folder, "secrets-given"), 0o500); err != nil { // nothing can be written there
		t.Fatal(err)
	}
	end, _, _ := w.starts(withSecret(aRun))
	if end.State != tool.Failed || end.Reason != "no-secrets" || w.fetched != 0 {
		t.Errorf("%+v, %d fetched", end, w.fetched)
	}
	if there(filepath.Join(w.runner.home, "workbench-runs", "APP-1-1")) {
		t.Error("the copy of a run that never started is still there")
	}
}

// Runs get their secrets while others are saved.
func TestSecretsOfTwoRunsAtOnce(t *testing.T) {
	t.Parallel()
	first, second := "the-first-made-up-value", "the-second-made-up-value"
	r := &Runner{usedKeys: &usedKeys{}, store: store{t.TempDir()}}
	var both sync.WaitGroup
	for id, value := range map[string]*string{oneRun: &first, secondRun: &second} {
		page := httptest.NewServer(http.HandlerFunc(func(to http.ResponseWriter, _ *http.Request) {
			json.NewEncoder(to).Encode(api.SecretForRun{Website: "example.com", Value: value})
		}))
		defer page.Close()
		both.Go(func() {
			run := wants("NPM_TOKEN")
			run.Id = id
			list, err := giveSecrets(t.Context(), server{address: page.URL, key: newKey(), client: page.Client()}, run, r.secretNotes(), func(tool.Event) {})
			if err != nil || len(list) != 1 || list[0].value.reveal() != *value {
				t.Errorf("%v, %v", list, err)
			}
			if !slices.Contains(r.usedKeys.list(), *value) || r.secretNotes().check(id) != nil {
				t.Error("its own run doesn't know the value")
			}
		})
	}
	both.Wait()
	r.usedKeys = &usedKeys{} // a crash
	if one, two := r.secretNotes().check(oneRun), r.secretNotes().check("another", secondRun); one != errSecretsLost || two != errSecretsLost {
		t.Errorf("%v, %v", one, two)
	}
}

// asksWhatItFinds is a later run whose agent saves and says what an earlier one left in task.txt.
func (w *secretWorld) asksWhatItFinds(id string, number int) api.RunForRunner {
	write(w.t, filepath.Join(w.runner.home, "ask"), "<")
	run := followUp()
	run.Id, run.Number, run.Stretch = id, number, &api.RunStretch{Number: 1, MayAsk: true}
	return run
}

// The program ended since the first run, so it can't tell any more which files hold the secret. The later run
// gets only what is on the branch, and no memory. That also holds if a run without secrets came in between.
func TestALaterRunAfterARestartStartsInANewFolder(t *testing.T) {
	const third = "cccccccc-1111-4111-8111-000000028855"
	for what, between := range map[string]bool{"right after": false, "after another run in the same copy": true} {
		t.Run(what, func(t *testing.T) {
			w := newSecretWorld(t)
			_, _, d := w.starts(withSecret(aRun))
			d.keep(oneRun)
			w.sends(d)
			id, number := secondRun, 2
			if between {
				if _, log, _ := w.starts(followUp()); !strings.Contains(log, "Goes on in the copy APP-1-1") {
					t.Fatalf("without a restart: %s", log)
				}
				write(t, filepath.Join(w.runner.home, "workbench-runs", "APP-1-1", "task.txt"), "Use "+madeUpSecret)
				d.keep(secondRun)
				w.sends(d)
				id, number = third, 3
			}
			w.crash()
			w.heard = ""
			end, log, d := w.starts(w.asksWhatItFinds(id, number))
			if end.Asked == nil || strings.Contains(end.Asked.Text+log, madeUpSecret) {
				t.Fatalf("%+v, %s", end, log)
			}
			if !strings.Contains(log, "nobody can check the earlier copy") || !strings.Contains(log, "APP-1-1-old-1") || !strings.Contains(log, "memory of the earlier run is gone") {
				t.Errorf("the log says %s", log)
			}
			if work := d.keep(id); work == nil || !work.Saved || work.Branch != "agent/APP-1-1" || work.Folder != "APP-1-1" {
				t.Fatalf("%+v, %s", work, w.text())
			}
			w.sends(d)
			for _, name := range strings.Fields(w.git("ls-tree", "-r", "--name-only", "agent/APP-1-1")) {
				if strings.Contains(name+w.git("show", "agent/APP-1-1:"+name), madeUpSecret) {
					t.Errorf("the value is on the branch, in %s", name)
				}
			}
			if strings.Contains(w.heard+w.text(), madeUpSecret) || !strings.Contains(w.heard, "found.txt") {
				t.Errorf("the server heard %s", w.heard)
			}
			old := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1-old-1")
			if text, err := os.ReadFile(filepath.Join(old, "task.txt")); err != nil || !strings.Contains(string(text), madeUpSecret) || !w.noted(oneRun) {
				t.Errorf("the earlier work or its note is gone: %v", err)
			}

			// The new copy is like any other. The old one goes when the person says so, and the note with it.
			remove := func() error { return w.runner.RemoveCopy(t.Context(), "APP-1-1-old-1") }
			if _, err := w.asks(remove, "no"); err == nil || !there(old) || !w.noted(oneRun) {
				t.Errorf("after a no: %v", err)
			}
			if text, err := w.asks(remove, "yes"); err != nil || there(old) || w.noted(oneRun) || !strings.Contains(text, "task.txt") {
				t.Errorf("after a yes: %v, %s", err, text)
			}
			next := followUp()
			next.Id, next.Number = "dddddddd-1111-4111-8111-000000028855", 4
			if end, log, _ := w.starts(next); end.State != tool.Finished || !strings.Contains(log, "Goes on in the copy APP-1-1") {
				t.Errorf("%+v, %s", end, log)
			}
		})
	}
}

// The work could never be saved. The person looks at it, and then removes it. While an agent may work there,
// nobody can.
func TestRemovingACopyWithLostSecrets(t *testing.T) {
	w := newSecretWorld(t)
	w.starts(withSecret(aRun))
	// The worker has its folders beside its settings, and so has the command.
	if err := os.CopyFS(filepath.Join(w.runner.store.folder, "runs", oneRun), os.DirFS(ownFolder(w.runner.home)(oneRun))); err != nil {
		t.Fatal(err)
	}
	w.crash().again()
	folder, memory := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1"), filepath.Join(w.runner.store.folder, "work.json")
	if !strings.Contains(w.text(), "copies --remove APP-1-1") {
		t.Errorf("the person reads %s", w.text())
	}
	remove := func() error { return w.runner.RemoveCopy(t.Context(), "APP-1-1") }
	write(t, memory, `{"run":"`+oneRun+`"}`)
	if _, err := w.asks(remove); err == nil || !strings.Contains(err.Error(), "an agent works") || !there(folder) {
		t.Errorf("while it works: %v", err)
	}
	write(t, memory, `{}`)
	write(t, filepath.Join(folder, "my  plan\u202e.txt"), "") // people see which one it is, not a similar name
	if _, err := w.asks(remove, "no"); err == nil || !there(filepath.Join(folder, "task.txt")) || !w.noted(oneRun) {
		t.Errorf("after a no: %v", err)
	}
	if text, err := w.asks(remove, "yes"); err != nil || there(folder) || w.noted(oneRun) || !strings.Contains(text, "task.txt") || !strings.Contains(text, "my  plan[U+202E].txt") || strings.Contains(text, madeUpSecret) {
		t.Errorf("after a yes: %v, %s", err, text)
	}
	if err := remove(); err == nil || !strings.Contains(err.Error(), "there is no copy") {
		t.Errorf("again: %v", err)
	}
}
