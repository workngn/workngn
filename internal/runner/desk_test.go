package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

// The work comes onto the branch only with proof that every program has ended, and only while the
// project's folder is approved. Otherwise everything stays. No program of an agent runs in this test.
func TestTheWorkIsKept(t *testing.T) {
	testenv.Need(t, "git")
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("runs don't work there yet")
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
			t.Fatalf("git %s: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	os.Mkdir(project, 0o700)
	git("init", "--quiet", "--initial-branch=trunk")
	git("config", "user.name", "Ana")
	git("config", "user.email", "ana@example.com")
	git("commit", "--quiet", "--allow-empty", "-m", "First")

	c, err := copies.New(filepath.Join(base, "runs"), filepath.Join(base, "settings"))
	if err != nil {
		t.Fatal(err)
	}
	approved := true
	d := desk{copies: c, say: t.Logf, allowed: func(string) bool { return approved }, rights: func(_, _ string) (bool, bool) { return approved, false }, home: func(run string) string { return filepath.Join(base, "own-folders", run) }, notes: &secretNotes{filepath.Join(base, "secrets-given"), &usedKeys{}}, values: func(context.Context, []string) ([]string, error) { return nil, nil }}
	record := tool.RecordPath(filepath.Join(d.home(oneRun), "own"))
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		t.Fatal(err)
	}
	var log []tool.Event
	made, err := d.prepare(t.Context(), project, api.RunForRunner{Id: oneRun, Ticket: "APP-1", Number: 1}, rules{}, func(event tool.Event) { log = append(log, event) })
	if err != nil || len(log) != 1 || !strings.Contains(log[0].Text, "from trunk at") {
		t.Fatalf("%v, %+v", err, log)
	}
	if err := os.WriteFile(filepath.Join(made.Folder, "new.txt"), []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}
	stays := func(why string) {
		t.Helper()
		if work := d.keep(oneRun); work == nil || work.Saved || work.Folder != "APP-1-1" {
			t.Errorf("%s: %+v", why, work)
		}
		if _, err := os.Stat(filepath.Dir(record)); err != nil {
			t.Errorf("%s: the run's own folder is gone", why)
		}
	}
	if err := os.WriteFile(record, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	stays("without proof")
	if err := os.Remove(record); err != nil { // as if nothing had ever started
		t.Fatal(err)
	}
	approved = false
	stays("without the approval")
	approved = true

	d.again() // as at the next start of the runner
	work := d.keep(oneRun)
	if work == nil || !work.Saved || work.Files != 1 || work.Branch != "agent/APP-1-1" {
		t.Fatalf("%+v", work)
	}
	if got := git("show", "agent/APP-1-1:new.txt"); got != "work" {
		t.Errorf("the branch has %q", got)
	}
	if _, err := os.Stat(d.home(oneRun)); err == nil {
		t.Error("the run's own folder is still there")
	}
	if d.keep(secondRun) != nil {
		t.Error("a run without a copy has work")
	}
}
