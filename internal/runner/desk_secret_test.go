//go:build !windows

package runner

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/apikey/pretend"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

// An agent wrote the person's key into files. They stay in the folder, and people hear which ones and why.
// While nobody can read the key, nothing gets onto the branch at all.
func TestAFileWithTheAPIKeyStaysInTheFolder(t *testing.T) {
	testenv.Need(t, "git")
	t.Parallel()
	place := &pretend.Place{}
	w := withPlace(t, place)
	if err := place.Save(t.Context(), pretendKey); err != nil {
		t.Fatal(err)
	}
	if _, err := w.runner.APIKey(t.Context()); err != nil { // as before a run
		t.Fatal(err)
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(base, "web-app")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", project, "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	git("init", "--quiet", "--initial-branch=trunk")
	git("config", "user.name", "Ana")
	git("config", "user.email", "ana@example.com")
	git("commit", "--quiet", "--allow-empty", "-m", "First")
	list, err := copies.New(filepath.Join(base, "runs"), filepath.Join(base, "settings"))
	if err != nil {
		t.Fatal(err)
	}
	own := newKey()
	d := desk{
		copies: list, say: w.runner.say, home: func(run string) string { return filepath.Join(base, "own", run) }, values: w.runner.values(own), notes: w.runner.secretNotes(),
		allowed: func(string) bool { return true }, rights: func(_, _ string) (bool, bool) { return true, true },
	}
	if err := os.MkdirAll(filepath.Join(d.home(oneRun), "own"), 0o700); err != nil {
		t.Fatal(err)
	}
	made, err := d.prepare(t.Context(), project, api.RunForRunner{Id: oneRun, Ticket: "APP-1", Number: 1}, rules{}, func(tool.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(made.Folder, "good.txt"), "fine")
	write(t, filepath.Join(made.Folder, "config.txt"), "key: "+pretendKey)
	write(t, filepath.Join(made.Folder, "encoded.txt"), base64.StdEncoding.EncodeToString([]byte("x"+pretendKey)))
	write(t, filepath.Join(made.Folder, "computer.txt"), own.reveal())
	write(t, filepath.Join(made.Folder, pretendKey+".txt"), "x")

	place.Broken = errors.New("locked")
	if work := d.keep(oneRun); work == nil || work.Saved || !strings.Contains(w.text(), "can't make sure") {
		t.Errorf("with a locked place: %+v, %s", work, w.text())
	}
	place.Broken = nil
	if err := place.Save(t.Context(), "sk-ant-api03-a-new-one-0000000000"); err != nil { // the old one still counts
		t.Fatal(err)
	}
	work := d.keep(oneRun)
	if work == nil || !work.Saved || work.Files != 1 || work.Secret == nil || !slices.Equal(*work.Secret, []string{"computer.txt", "config.txt", "encoded.txt", "[hidden].txt"}) {
		t.Fatalf("%+v, %v", work, work.Secret)
	}
	if got := strings.Fields(git("ls-tree", "-r", "--name-only", "agent/APP-1-1")); !slices.Equal(got, []string{"good.txt"}) {
		t.Errorf("the branch has %v", got)
	}
	if text := w.text(); !strings.Contains(text, "not on the branch: computer.txt, config.txt") {
		t.Errorf("the person reads %s", text)
	}
	w.checkPrivate(t)

	// Later the server gets the changes, with the same list, and still without a key in any name.
	var heard []byte
	hears := httptest.NewServer(http.HandlerFunc(func(answer http.ResponseWriter, r *http.Request) {
		heard, _ = io.ReadAll(r.Body)
		answer.WriteHeader(http.StatusNoContent)
	}))
	defer hears.Close()
	sends := &sender{desk: d, folder: filepath.Join(base, "sent"), home: base, done: map[string]bool{}}
	sends.send(t.Context(), w.runner.serverAt(hears.URL, own))
	if text := string(heard); !strings.Contains(text, `"secret":["computer.txt","config.txt","encoded.txt","[hidden].txt"]`) || strings.Contains(text, pretendKey) {
		t.Errorf("the server hears %s", text)
	}
	if text, err := os.ReadFile(filepath.Join(made.Folder, "config.txt")); err != nil || !strings.Contains(string(text), pretendKey) {
		t.Errorf("the work in the folder is gone: %v", err)
	}
}
