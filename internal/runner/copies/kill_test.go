//go:build !windows

package copies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

const helperOrder = "COPIES_TEST_HELPER"

// work is what a second program does, until it kills itself at one step.
type work struct {
	Runs, Settings, Home, Git, KillAt string
	Prepare                           string // instead of the normal command
	Order                             Order
	Further                           *Further // continue a copy instead
}

func helper() {
	var job work
	if err := json.Unmarshal([]byte(os.Getenv(helperOrder)), &job); err != nil {
		panic(err)
	}
	copies, err := New(job.Runs, job.Settings)
	if err != nil {
		panic(err)
	}
	copies.env = append(copies.env, "HOME="+job.Home, "GIT_CONFIG_GLOBAL="+job.Home+"/.gitconfig")
	if job.Git != "" {
		copies.git = job.Git
	}
	copies.at = func(step string) {
		if step == job.KillAt {
			syscall.Kill(os.Getpid(), syscall.SIGKILL)
			time.Sleep(time.Minute) // the end comes a moment later
		}
	}
	if job.Further != nil {
		if _, err := copies.Continue(context.Background(), *job.Further); err != nil {
			panic(err)
		}
		if err := copies.Prepare(context.Background(), job.Further.Name, "", 0, nil, nil); err != nil {
			panic(err)
		}
		return
	}
	if err := whole(context.Background(), copies, job.Order, job.Prepare); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const prepareCommand = "mkdir -p node_modules; echo x > node_modules/x; ln -f README.md node_modules/shared; echo prepared > prepared"

// whole does a complete run, or what is left of it.
func whole(ctx context.Context, copies *Copies, order Order, prepare string) error {
	if prepare == "" {
		prepare = prepareCommand
	}
	name := fmt.Sprintf("%s-%d", order.Ticket, order.Run)
	list, err := copies.List()
	if err != nil {
		return err
	}
	stage := Making
	if len(list) == 1 {
		stage = list[0].Stage
	}
	switch stage {
	case Making:
		if _, err := copies.Make(ctx, order); err != nil {
			return fmt.Errorf("make: %w", err)
		}
		fallthrough
	case Made:
		if err := copies.Prepare(ctx, name, prepare, time.Minute, nil, nil); err != nil {
			return fmt.Errorf("prepare: %w", err)
		}
		fallthrough
	case Ready:
		folder := list
		if folder, err = copies.List(); err != nil {
			return err
		}
		if _, err := copies.WriteSkills(ctx, name, []SkillFile{{"tests/SKILL.md", "x"}}); err != nil {
			return fmt.Errorf("skills: %w", err)
		}
		if err := os.WriteFile(folder[0].Folder+"/work", []byte("work"), 0o644); err != nil {
			return err
		}
		os.MkdirAll(folder[0].Folder+"/src/.git", 0o755)
		if _, err := copies.Save(ctx, name, gone(runID), nil); err != nil {
			return fmt.Errorf("save: %w", err)
		}
		fallthrough
	default:
		if err := copies.Remove(ctx, name); err != nil {
			return fmt.Errorf("remove: %w", err)
		}
	}
	return nil
}

func (w *world) start(job work) *exec.Cmd {
	w.Helper()
	job.Runs, job.Settings, job.Home, job.Order = w.runs, w.settings, w.home, w.order()
	text, err := json.Marshal(job)
	if err != nil {
		w.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(w.Context(), time.Minute)
	w.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Env = append(os.Environ(), helperOrder+"="+string(text))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		w.Fatal(err)
	}
	return cmd
}

func (w *world) waitFor(path string) {
	w.Helper()
	for range 4000 {
		if w.exists(path) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.Fatalf("%s never came", path)
}

// finish tries again after a kill. A Git that is still ending may hold the run for a moment.
func (w *world) finish() {
	w.Helper()
	var err error
	for range 800 {
		// The kill may have come after everything was done.
		if list, _ := w.copies.List(); len(list) == 0 && w.gitIn(w.project, "for-each-ref", "refs/heads/agent") != "" {
			break
		}
		if err = whole(w.Context(), w.copies, w.order(), ""); !errors.Is(err, ErrBusy) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		w.Fatalf("the second try: %v", err)
	}
	w.gone()
	if got := w.gitIn(w.project, "rev-list", "--count", "main..agent/APP-12-1"); got != "1" {
		w.Errorf("the branch has %s commits", got)
	}
	same(w.T, "in the commit", w.committed(), []string{".gitignore", "README.md", "src/login.go", "src/old.go", "prepared", "work"})
	w.unchanged()
}

func TestKilledAtEveryStep(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var steps []string
	w.copies.at = func(step string) { steps = append(steps, step) }
	if err := whole(t.Context(), w.copies, w.order(), ""); err != nil {
		t.Fatal(err)
	}
	if len(steps) < 15 {
		t.Fatalf("only %d steps: %q", len(steps), steps)
	}
	if !longTests {
		// Each step takes many Git commands, so these are only a few, from the first to the last.
		some := steps[:0:0]
		for i := 0; i < len(steps); i += len(steps) / 5 {
			some = append(some, steps[i])
		}
		steps = some
	}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			cmd := w.start(work{KillAt: step})
			var exit *exec.ExitError
			if err := cmd.Wait(); !errors.As(err, &exit) || exit.Exited() {
				t.Fatalf("it wasn't killed: %v", err)
			}
			w.unchanged()
			w.finish()
		})
	}
	// Someone may also give up, and only clean up.
	for _, step := range steps {
		if !strings.HasPrefix(step, "make: ") {
			continue
		}
		t.Run("give up after "+step, func(t *testing.T) {
			t.Parallel()
			long(t)
			w := newWorld(t)
			w.start(work{KillAt: step}).Wait()
			if list, err := w.copies.List(); err != nil {
				t.Fatal(err)
			} else if len(list) == 1 && list[0].Stage == Making {
				w.remove()
				w.gone()
			}
		})
	}
}

// A Git that we started goes on when we are killed. Nobody may touch the copy until it has ended.
func TestWaitsForALeftoverGit(t *testing.T) {
	// Run alone for the same reason as TestNeedsAGitThatItKnows.
	w := newWorld(t)
	slow, running := w.root+"/slow-git", w.root+"/running"
	w.script(slow, `case "$*" in *checkout-index*)
		running='`+running+`'
		touch "$running"
		while test -f "$running"; do sleep 0.05; done
	esac
	exec git "$@"`)
	cmd := w.start(work{Git: slow})
	w.waitFor(running)
	cmd.Process.Kill()
	cmd.Wait()
	if _, err := w.copies.Make(t.Context(), w.order()); !errors.Is(err, ErrBusy) {
		t.Errorf("while the old Git works: %v", err)
	}
	if err := os.Remove(running); err != nil {
		t.Fatal(err)
	}
	w.finish()
}

// If we are killed, the prepare command has to end too.
func TestPrepareEndsWithUs(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.make()
	started := made.Folder + "/child.log"
	cmd := w.start(work{Prepare: "sleep 62 & echo $! > child.tmp; mv child.tmp child.log; sleep 63"})
	w.waitFor(started)
	cmd.Process.Kill()
	cmd.Wait()
	w.ended(started)
	os.Remove(started)
	w.finish()
}
