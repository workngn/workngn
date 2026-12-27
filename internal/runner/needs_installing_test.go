//go:build darwin || linux

package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
)

const installScript = "sh install.sh"

type installProject struct {
	d             desk
	home, project string
	owner         strings.Builder
}

func installingProject(t *testing.T, script string) *installProject {
	t.Helper()
	w := &installProject{home: tool.RealPath(t.TempDir())}
	t.Setenv("HOME", w.home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(w.home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	w.project = filepath.Join(w.home, "project")
	write(t, filepath.Join(w.project, "install.sh"), script)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "install.sh"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"commit", "-qm", "Install packages"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = w.project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	r := &Runner{home: w.home, store: store{filepath.Join(w.home, "settings")}, out: &w.owner, usedKeys: &usedKeys{}}
	d, err := r.desk(ownFolder(w.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	d.allowed = func(path string) bool { return path == w.project }
	d.values = func(context.Context, []string) ([]string, error) { return nil, nil }
	w.d = d
	return w
}

func (w *installProject) prepare(ctx context.Context, run api.RunForRunner, tell func(tool.Event)) error {
	if err := os.MkdirAll(filepath.Join(w.d.home(run.Id), "own"), 0o700); err != nil {
		return err
	}
	// Run only the fixture script. The real helper needs permissions these tests don't have.
	install := func(ctx context.Context, made copies.Copy, _, command string) error {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		var last tail
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "exec "+command)
		cmd.Dir, cmd.Stdout, cmd.Stderr = made.Folder, &last, &last
		if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
			return err
		}
		return w.d.installResult(ctx.Err(), process.End{Code: cmd.ProcessState.ExitCode()}, &last)
	}
	_, err := w.d.prepareWith(ctx, w.project, run, rules{From: "main", Prepare: installScript}, tell, install)
	return err
}

func TestNeedsInstalling(t *testing.T) {
	for _, tc := range []struct{ name, script, last, how, next string }{
		{"missing program", "workngn_missing_installer", "workngn_missing_installer", "error 127", "PATH"},
		{"question", "printf 'Continue? [y/N] '; read answer || exit 2", "Continue?", "error 2", "without asking"},
		{"network", "echo 'network unavailable' >&2; exit 3", "network unavailable", "error 3", "Run the command"},
		{"node", "echo 'Node 26 required'; exit 4", "Node 26 required", "error 4", "Run the command"},
		{"local file", "test -f local.cfg || { echo 'missing local.cfg'; exit 5; }", "missing local.cfg", "error 5", "Run the command"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := installingProject(t, `echo first-line
i=0
while [ "$i" -lt 500 ]; do echo downloading; i=$((i+1)); done
echo "$PWD"
`+tc.script)
			write(t, filepath.Join(w.project, "local.cfg"), "only here")
			var log string
			err := w.prepare(t.Context(), aRun, func(e tool.Event) { log += e.Text + "\n" })
			if err == nil {
				t.Fatal("install succeeded")
			}
			end := notStarted(err, false)
			if end.State != tool.Failed || end.Reason != "no-start" || !end.Known() || end.Cost != 0 || !strings.Contains(end.Detail, "command that prepares the project") || strings.Contains(end.Detail, tc.last) {
				t.Errorf("%+v", end)
			}
			if !strings.Contains(end.Detail, "computer's owner") || !strings.Contains(log, "nothing was spent") ||
				strings.Contains(log, w.home) || strings.Contains(log, tc.last) || strings.Contains(log, installScript) || strings.Contains(log, "downloading") {
				t.Errorf("ticket: %s", log)
			}
			owner := w.owner.String() + err.Error()
			if strings.Contains(owner, "first-line") || !strings.Contains(owner, installScript) || !strings.Contains(owner, tc.last) ||
				!strings.Contains(owner, tc.how) || !strings.Contains(owner, tc.next) {
				t.Errorf("owner: %s", owner)
			}
		})
	}
}

func TestInstallingBeforeAgentAndRetry(t *testing.T) {
	w := installingProject(t, `test -f "$HOME/repaired" || exit 1
echo ready > "$HOME/installing"
while ! test -f "$HOME/go"; do sleep 0.1; done
echo changed > packages.lock`)
	if err := w.prepare(t.Context(), aRun, func(tool.Event) {}); err == nil {
		t.Fatal("install succeeded")
	}
	write(t, filepath.Join(w.home, "repaired"), "")
	second := aRun
	second.Id, second.Number = secondRun, 2
	progress := make(chan string, 1)
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	go func() {
		done <- w.prepare(ctx, second, func(e tool.Event) {
			if e.Kind == tool.Note && strings.Contains(e.Text, "Preparing the project") {
				progress <- e.Text
			}
		})
	}()
	for {
		if _, err := os.Stat(filepath.Join(w.home, "installing")); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("installation ended early: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	select {
	case note := <-progress:
		if !strings.Contains(note, "hasn't started") {
			t.Error(note)
		}
	default:
		t.Error("no preparation note while the command runs")
	}
	write(t, filepath.Join(w.home, "go"), "")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if work := w.d.keep(secondRun); work == nil || !work.Saved {
		t.Fatal(work)
	} else {
		t.Logf("Files counted as agent work after installation alone: %d", work.Files)
	}
}

func TestInstallingTimesOut(t *testing.T) {
	w := installingProject(t, "echo still-downloading >&2; exec sleep 30")
	ctx := t.Context()
	var log string
	err := w.prepare(ctx, aRun, func(e tool.Event) { log += e.Text })
	if err == nil || !strings.Contains(err.Error(), "longer than 10 minutes") || !strings.Contains(w.owner.String(), "still-downloading") ||
		!strings.Contains(err.Error(), "shorter") || !strings.Contains(log, "nothing was spent") || strings.Contains(log, "still-downloading") {
		t.Errorf("end: %v, ticket: %s, owner: %s", err, log, w.owner.String())
	}
}

func TestInstallingAdvice(t *testing.T) {
	for _, tc := range []struct {
		end  process.End
		next string
	}{
		{process.End{Code: 127}, "PATH"},
		{process.End{TooLong: true}, "shorter"},
		{process.End{Code: 3}, "Run the command"},
	} {
		if err := prepared(tc.end); err == nil || !strings.Contains(err.Error(), tc.next) {
			t.Errorf("%v needs %s", err, tc.next)
		}
	}
}
