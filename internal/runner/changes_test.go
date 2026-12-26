//go:build !windows

package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

// changed is a saved run in a project, and a server that hears what it changed.
type changed struct {
	known []string // what the runner has to hide
	*testing.T
	sender         *sender
	server         server
	allowed, shown bool
	refuse         int // so many requests fail
	pieces         []api.NewRunChanges
	heard          string // everything that ever reached the server
}

func newChanged(t *testing.T, files map[string]string) *changed {
	t.Helper()
	testenv.Need(t, "git")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &changed{T: t, allowed: true}
	project := filepath.Join(base, "web-app")
	write(t, filepath.Join(project, "login.go"), "old\n")
	for _, args := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"config", "user.name", "Ana"}, {"config", "user.email", "ana@example.com"}, {"add", "."}, {"-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "First"}} {
		if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	list, err := copies.New(filepath.Join(base, "runs"), filepath.Join(base, "settings"))
	if err != nil {
		t.Fatal(err)
	}
	d := desk{
		copies: list, say: t.Logf, home: func(run string) string { return filepath.Join(base, "own", run) },
		allowed: func(string) bool { return c.allowed }, notes: &secretNotes{filepath.Join(base, "secrets-given"), &usedKeys{}}, values: func(context.Context, []string) ([]string, error) { return c.known, nil }, rights: func(_, ticket string) (bool, bool) { return c.allowed && ticket == "APP-1", c.allowed && c.shown },
	}
	if err := os.MkdirAll(filepath.Dir(tool.RecordPath(filepath.Join(d.home(oneRun), "own"))), 0o700); err != nil {
		t.Fatal(err)
	}
	made, err := d.prepare(t.Context(), project, api.RunForRunner{Id: oneRun, Ticket: "APP-1", Number: 1}, rules{}, func(tool.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		write(t, filepath.Join(made.Folder, name), text)
	}
	if work := d.keep(oneRun); work == nil || !work.Saved {
		t.Fatalf("%+v", work)
	}
	c.known = []string{"our-own-key-123"} // only now, otherwise its file isn't on the branch at all
	hears := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.refuse > 0 {
			c.refuse--
			problem(w, 500, api.ServerError, "No.")
			return
		}
		var piece api.NewRunChanges
		if err := json.NewDecoder(r.Body).Decode(&piece); err != nil || r.URL.Path != "/api/v1/runner/runs/"+oneRun+"/changes" {
			t.Errorf("%s: %v", r.URL.Path, err)
		}
		text, _ := json.Marshal(piece)
		c.pieces, c.heard = append(c.pieces, piece), c.heard+string(text)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(hears.Close)
	c.server = (&Runner{limit: patient, transport: testTransport(t)}).serverAt(hears.URL, newKey())
	c.sender = &sender{desk: d, folder: filepath.Join(base, "sent"), home: base}
	return c
}

// send works like a runner that was just started.
func (c *changed) send() {
	c.sender.done, c.sender.later = map[string]bool{}, time.Time{}
	c.sender.send(c.Context(), c.server)
}

func (c *changed) files() (all []api.RunChange) {
	for _, piece := range c.pieces {
		all = append(all, piece.Files...)
	}
	return all
}

func TestChangesReachTheServerWithoutKeys(t *testing.T) {
	t.Parallel()
	secret := "gh" + "p_" + strings.Repeat("a1B2", 8)
	c := newChanged(t, map[string]string{
		"login.go": "new\nkey := \"" + secret + "\"\n// \u202eour-own-key-123\n", ".env": "PLAIN=hidden-in-env\n", "logo.png": "\x89\x00",
		"large.txt": strings.Repeat("0123456789\n", 30_000),
	})
	c.shown, c.refuse = true, 1
	c.sender.send(t.Context(), c.server)
	c.sender.send(t.Context(), c.server) // not again at once
	if len(c.pieces) != 0 {
		t.Fatalf("it doesn't wait: %+v", c.pieces)
	}
	c.send()
	c.send() // the server has them already
	if len(c.pieces) != 1 || !c.pieces[0].Last || !c.pieces[0].Shown || !c.pieces[0].Work.Saved || c.pieces[0].Work.Branch != "agent/APP-1-1" {
		t.Fatalf("%+v", c.pieces)
	}
	for _, never := range []string{secret, "our-own-key-123", "hidden-in-env", "\u202e", "0123456789"} {
		if strings.Contains(c.heard, never) {
			t.Errorf("%q left the computer", never)
		}
	}
	var seen []string
	for _, one := range c.files() {
		text := one.File.Name
		if one.File.Missing != nil {
			text += " " + string(*one.File.Missing)
		}
		seen = append(seen, text)
	}
	if !slices.Equal(seen, []string{".env secret", "large.txt large", "login.go", "logo.png binary"}) {
		t.Errorf("%q", seen)
	}
	login := c.files()[2]
	if login.File.Hidden != 2 || login.File.Added != 3 || !slices.Equal(login.Parts[0].Lines, []string{"-old", "+new", `+key := "[hidden]"`, "+// [U+202E][hidden]"}) || !slices.Equal(login.Parts[0].Hidden, []int{2, 3}) {
		t.Errorf("%+v", login)
	}
}

func TestWithoutAYesNoLineIsSent(t *testing.T) {
	t.Parallel()
	c := newChanged(t, map[string]string{"login.go": "a-new-line\n"})
	c.allowed = false
	c.send()
	if len(c.pieces) != 1 || c.pieces[0].Shown || len(c.files()) != 0 {
		t.Fatalf("a folder that isn't approved: %+v", c.pieces)
	}
	c.allowed, c.pieces = true, nil
	c.send() // approved again, but nobody switched it on
	files := c.files()
	if len(files) != 1 || files[0].File.Name != "login.go" || files[0].File.Added != 1 || *files[0].File.Missing != api.ChangedFileMissingOff || len(files[0].Parts) != 0 || c.pieces[0].Shown {
		t.Errorf("%+v", c.pieces)
	}
	if strings.Contains(c.heard, "a-new-line") {
		t.Error("a line was sent")
	}
}

func TestManyChangesGoInPieces(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for i := range 40 { // 40 files of about 170 KB are more than one run may send
		files["f"+string(rune('a'+i/26))+string(rune('a'+i%26))] = strings.Repeat(strings.Repeat("x", 99)+"\n", 1650)
	}
	c := newChanged(t, files)
	c.shown = true
	c.send()
	full, last := 0, 0
	for i, one := range c.files() {
		if one.File.Number != i+1 {
			t.Fatalf("file %d has the number %d", i+1, one.File.Number)
		}
		if one.File.Missing != nil && *one.File.Missing == api.ChangedFileMissingFull {
			full++
		}
	}
	for _, piece := range c.pieces {
		if size := sent(piece); size > mostInPiece+mostOfFile {
			t.Errorf("a piece has %d bytes", size)
		}
		if piece.Last {
			last++
		}
	}
	if len(c.files()) != 40 || full < 5 || full > 15 || last != 1 || !c.pieces[len(c.pieces)-1].Last || len(c.heard) > mostOfRun*11/10 {
		t.Errorf("%d files, %d of them full, %d ends, %d bytes", len(c.files()), full, last, len(c.heard))
	}
}

// The server had a problem, and then a follow-up run took over the copy. The first run's changes still arrive.
func TestChangesOfAnEarlierRoundStillArrive(t *testing.T) {
	t.Parallel()
	c := newChanged(t, map[string]string{"login.go": "first-round\n"})
	c.shown, c.refuse = true, 1
	c.send()
	list, err := c.sender.desk.copies.List()
	if err != nil || len(list) != 1 || len(c.pieces) != 0 {
		t.Fatalf("%+v, %v", list, err)
	}
	next := list[0]
	next.RunID, next.Start = secondRun, next.Result.Commit
	c.sender.note([]copies.Copy{next})
	waiting := c.sender.unsent([]copies.Copy{next})
	if len(waiting) != 2 || waiting[0].RunID != oneRun && waiting[1].RunID != oneRun {
		t.Fatalf("%+v", waiting)
	}
	if err := os.Remove(c.sender.path(next.RunID)); err != nil {
		t.Fatal(err)
	}
	c.sender.later = time.Time{}
	first := c.sender.unsent([]copies.Copy{next})
	if len(first) != 1 {
		t.Fatalf("%+v", first)
	}
	if err := c.sender.sendOne(t.Context(), c.server, first[0]); err != nil || !strings.Contains(c.heard, "first-round") {
		t.Errorf("%v: %s", err, c.heard)
	}
	if left := c.sender.unsent([]copies.Copy{next}); len(left) != 0 {
		t.Errorf("it's sent again: %+v", left)
	}
	if _, err := os.Lstat(c.sender.path(oneRun)); err == nil {
		t.Error("its file stays forever")
	}
}

// Two projects can use one folder, such as one large repository. Only APP has said yes.
func TestEachProjectHasItsOwnYes(t *testing.T) {
	w, project, _ := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	computer, _ := w.runner.connectedComputer()
	list, _ := w.runner.store.loadFolders(*computer)
	mine, other := list[0], list[0]
	mine.Rules = &rules{Show: true}
	other.ID, other.ProjectID, other.Prefix = newApprovalID(), "other", "WEB"
	if err := w.runner.store.saveFolders(*computer, []approval{other, mine}); err != nil {
		t.Fatal(err)
	}
	folder := mine.Folder.Path
	for ticket, want := range map[string][2]bool{"APP-1": {true, true}, "WEB-1": {true, false}, "OPS-1": {}, "AP-1": {}, "": {}} {
		if allowed, shown := w.runner.rightsOf(folder, ticket); allowed != want[0] || shown != want[1] {
			t.Errorf("%q: allowed %t, shown %t", ticket, allowed, shown)
		}
	}
	if allowed, shown := w.runner.rightsOf(folder+"x", "APP-1"); allowed || shown {
		t.Error("another folder")
	}
}

// goOn is the next stretch of the run, after an answer. The agent writes these files.
func (c *changed) goOn(stretch int, files map[string]string) {
	c.Helper()
	list, err := c.sender.desk.copies.List()
	if err != nil || len(list) != 1 {
		c.Fatalf("%+v, %v", list, err)
	}
	run := aStretch(stretch, "Yes")
	record := tool.RecordPath(filepath.Join(c.sender.desk.home(localName(run)), "own"))
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		c.Fatal(err)
	}
	made, err := c.sender.desk.goOn(c.Context(), list[0].Project, run, rules{}, func(tool.Event) {})
	if err != nil {
		c.Fatal(err)
	}
	for name, text := range files {
		write(c.T, filepath.Join(made.Folder, name), text)
	}
	if work := c.sender.desk.keep(localName(run)); work == nil || !work.Saved {
		c.Fatalf("%+v", work)
	}
}

func (c *changed) names() (all []string) {
	for _, one := range c.files() {
		all = append(all, one.File.Name)
	}
	return all
}

// The agent changes a file and asks, and changes a second one after the answer. People review both.
func TestChangesOfARunThatPaused(t *testing.T) {
	t.Parallel()
	c := newChanged(t, map[string]string{"first.txt": "before the question\n"})
	c.shown = true
	c.send()
	if got := c.names(); !slices.Equal(got, []string{"first.txt"}) {
		t.Fatalf("while it's paused: %q", got)
	}
	c.pieces = nil
	c.goOn(2, map[string]string{"second.txt": "after the answer\n"})
	c.send()
	c.send() // the server has them already
	if got := c.names(); len(c.pieces) != 1 || !slices.Equal(got, []string{"first.txt", "second.txt"}) {
		t.Errorf("after the answer: %q in %d pieces", got, len(c.pieces))
	}
	// The last stretch only says something. That takes nothing away.
	c.pieces = nil
	c.goOn(3, nil)
	c.send()
	if got := c.names(); len(c.pieces) != 1 || !slices.Equal(got, []string{"first.txt", "second.txt"}) {
		t.Errorf("after a stretch without changes: %q in %d pieces", got, len(c.pieces))
	}
}

// The server didn't hear the earlier stretches. What it hears later must never be older than what it has.
func TestOnlyTheNewestStretchIsSent(t *testing.T) {
	t.Parallel()
	c := newChanged(t, map[string]string{"file.txt": "1\n"})
	c.shown, c.refuse = true, 1
	c.send()
	for stretch := 2; stretch <= 10; stretch++ { // as text, 10 comes before 2
		c.goOn(stretch, map[string]string{"file.txt": strings.Repeat("x", stretch) + "\n"})
		c.refuse = 1
		if stretch < 10 {
			c.send()
		}
	}
	c.refuse = 0
	c.send()
	c.send()
	if len(c.pieces) != 1 || !strings.Contains(c.heard, "+"+strings.Repeat("x", 10)+`"`) {
		t.Errorf("%d pieces: %s", len(c.pieces), c.heard)
	}
	if left, err := os.ReadDir(c.sender.folder); err != nil || len(left) != 1 {
		t.Errorf("old files stay: %v, %v", left, err)
	}
}

func TestNoteFailureLog(t *testing.T) {
	for _, stage := range []string{"directory", "file"} {
		t.Run(stage, func(t *testing.T) {
			var log strings.Builder
			s := sender{folder: filepath.Join(t.TempDir(), "private-folder")}
			s.desk.say = func(format string, args ...any) { fmt.Fprintf(&log, format, args...) }
			if stage == "directory" {
				write(t, s.folder, "block the directory")
			} else {
				write(t, filepath.Join(s.path(oneRun)+".tmp", "keep"), "block the temporary file")
			}
			s.note([]copies.Copy{{RunID: oneRun, Stage: copies.Saved, Name: "APP-1-1"}})
			if !strings.Contains(log.String(), "Couldn't note what changed in \"APP-1-1\"") || strings.Contains(log.String(), "unknown reason") || strings.Contains(log.String(), "private") {
				t.Fatalf("log %q", log.String())
			}
		})
	}
}
