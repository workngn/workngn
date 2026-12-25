//go:build !windows

package copies

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const secondRun = "copies-test-second"

func (w *world) further() Further {
	return Further{Name: name, Project: w.project, From: "main", Ticket: "APP-12", Run: 2, RunID: secondRun}
}

// firstRun is a run that has ended: it changed a file, and its ignored folder has something in it.
func (w *world) firstRun() Copy {
	w.Helper()
	made := w.ready()
	w.write(made.Folder+"/src/login.go", "package login // run 1\n")
	w.write(made.Folder+"/node_modules/x", "x")
	w.write(made.Folder+"/data.log/db", "x") // Git ignores this folder too, but it isn't one for programs
	w.save()
	return made
}

func (w *world) goOn() Continued {
	w.Helper()
	next, err := w.copies.Continue(w.Context(), w.further())
	if err != nil {
		w.Fatalf("continue: %v", err)
	}
	if err := w.copies.Prepare(w.Context(), next.Name, "", 0, nil, nil); err != nil {
		w.Fatalf("prepare: %v", err)
	}
	return next
}

func (w *world) saveSecond() Result {
	w.Helper()
	result, err := w.copies.Save(w.Context(), name, gone(secondRun), nil)
	if err != nil {
		w.Fatalf("save: %v", err)
	}
	return result
}

func (w *world) subjects() string {
	w.Helper()
	return strings.ReplaceAll(w.gitIn(w.project, "log", "--format=%s", "agent/"+name), "\n", " < ")
}

// everything describes all files of the copy, and where Git is there.
func (w *world) everything(folder string) string {
	w.Helper()
	out, err := exec.Command("sh", "-c", `cd "$1" && find . -type f ! -path './.git/*' -exec cksum {} + | sort`, "sh", folder).Output()
	if err != nil {
		w.Fatal(err)
	}
	status, _ := w.tryGit(folder, "status", "--porcelain=v2", "--branch", "--ignored")
	return string(out) + status
}

func TestAFollowUpRunKeepsWhatPeopleDid(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.firstRun()
	w.write(made.Folder+"/sam.txt", "from Sam\n")
	w.gitIn(made.Folder, "add", "-A")
	w.gitIn(made.Folder, "commit", "-qm", "Sam's own")
	sams := w.gitIn(made.Folder, "rev-parse", "HEAD")
	w.write(made.Folder+"/node_modules/built", "by Sam's tools") // he tried the work

	next := w.goOn()
	if next.New || !next.Moved || next.Start != sams || next.First != made.Start || next.Folder != made.Folder || next.RunID != secondRun {
		t.Errorf("%+v", next)
	}
	if w.exists(next.Folder + "/.git") {
		t.Error("the agent can reach Git's data")
	}
	if w.read(next.Folder+"/sam.txt") != "from Sam\n" || w.read(next.Folder+"/node_modules/built") != "by Sam's tools" {
		t.Error("something of Sam is gone")
	}
	w.write(next.Folder+"/src/new.go", "package login\n")
	result := w.saveSecond()
	changed := []string{"sam.txt", "src/login.go", "src/new.go"}
	same(t, "changed since the ticket's first run", result.Files, changed)
	if got := w.subjects(); got != "APP-12, run 2 < Sam's own < APP-12, run 1 < first" {
		t.Errorf("the branch: %s", got)
	}
	if status := w.gitIn(next.Folder, "status", "--porcelain"); status != "" {
		t.Errorf("Git isn't clean for Sam afterwards: %s", status)
	}
	// A third one, in which the agent changes nothing.
	third := w.further()
	third.Run, third.RunID = 3, "copies-test-third"
	if again, err := w.copies.Continue(t.Context(), third); err != nil || again.Moved || again.First != made.Start || again.Start != result.Commit {
		t.Fatalf("%+v, %v", again, err)
	}
	if result, err := w.copies.Save(t.Context(), name, gone(third.RunID), nil); err != nil || result.Commit != "" {
		t.Errorf("%+v, %v", result, err)
	} else {
		same(t, "people still decide about all of it", result.Files, changed)
	}
	all, err := w.copies.OpenChanges(t.Context(), w.onList())
	if err != nil {
		t.Fatal(err)
	}
	defer all.Close()
	names := []string{}
	for _, one := range all.Files {
		names = append(names, one.Name)
	}
	same(t, "shown to people", names, changed)
}

// What isn't in a commit stops everything, and the copy stays exactly as the person left it.
func TestUnsavedWorkIsNeverTouched(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		do   func(w *world, folder string)
		says string
	}{
		"a changed file":                    {func(w *world, f string) { w.write(f+"/README.md", "Sam's words\n") }, "README.md"},
		"a new file":                        {func(w *world, f string) { w.write(f+"/notes.txt", "x") }, "notes.txt"},
		"a deleted file":                    {func(w *world, f string) { os.Remove(f + "/README.md") }, "README.md"},
		"an ignored file, maybe with a key": {func(w *world, f string) { w.write(f+"/keys.log", "x") }, "keys.log"},
		"only added for the next commit": {func(w *world, f string) {
			w.write(f+"/README.md", "added\n")
			w.gitIn(f, "add", "README.md")
			w.write(f+"/README.md", "# Web app\n")
		}, "README.md"},
		"an ignored folder that isn't for programs": {func(w *world, f string) { w.write(f+"/data.log/notes", "x") }, "data.log/notes"},
		"another branch in the copy":                {func(w *world, f string) { w.gitIn(f, "switch", "-qc", "sam") }, "another branch is open"},
		"no branch in the copy":                     {func(w *world, f string) { w.gitIn(f, "switch", "-q", "--detach") }, "another branch is open"},
		"a merge that isn't finished": {func(w *world, f string) {
			w.gitIn(f, "branch", "side", "HEAD~1")
			w.gitIn(f, "commit", "-q", "--allow-empty", "-m", "x")
			w.gitIn(f, "merge", "-q", "--no-commit", "--no-ff", "-s", "ours", w.gitIn(f, "commit-tree", "-p", "side", "-m", "other", "HEAD^{tree}"))
		}, "isn't finished"},
		"a project of his own in an ignored folder": {func(w *world, f string) {
			w.mkdir(f + "/node_modules/his")
			w.gitIn(f+"/node_modules/his", "init", "-q")
		}, ".git"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.firstRun()
			test.do(w, made.Folder)
			w.remember() // a branch of his own is no change by us
			before := w.everything(made.Folder)
			_, err := w.copies.Continue(t.Context(), w.further())
			if !errors.Is(err, ErrUnsaved) || !strings.Contains(err.Error(), test.says) {
				t.Errorf("%v", err)
			}
			if after := w.everything(made.Folder); after != before {
				t.Errorf("before:\n%s\nafter:\n%s", before, after)
			}
			if list, err := w.copies.List(); err != nil || len(list) != 1 || list[0].Stage != Saved || list[0].RunID != runID {
				t.Errorf("%+v, %v", list, err)
			}
		})
	}
}

// A person's file beside those of the programs stays known as theirs, however many runs come after it.
func TestAPersonsFileInABuildFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.firstRun()
	mine := made.Folder + "/node_modules/my-notes.txt"
	w.write(mine, "a day of work")
	asks := func(when string) {
		t.Helper()
		var changed *ChangedError
		if err := w.copies.Remove(t.Context(), name); !errors.As(err, &changed) || changed.Count != 1 || changed.Files[0] != "node_modules/my-notes.txt" || w.read(mine) != "a day of work" {
			t.Errorf("%s: %v", when, err)
		}
	}
	asks("before")
	w.goOn()
	w.write(made.Folder+"/node_modules/y", "from the agent")
	w.saveSecond()
	asks("after the second run")
	third := w.further()
	third.Run, third.RunID = 3, "copies-test-third"
	if _, err := w.copies.Continue(t.Context(), third); err != nil {
		t.Fatal(err)
	}
	if _, err := w.copies.Save(t.Context(), name, gone(third.RunID), nil); err != nil {
		t.Fatal(err)
	}
	asks("after the third run")
	os.Remove(mine)
	if err := w.copies.Remove(t.Context(), name); err != nil {
		t.Errorf("nothing of a person is left: %v", err)
	}
}

func TestThePersonMovedTheFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.firstRun()
	moved := w.home + "/moved"
	w.write(made.Folder+"/README.md", "only added\n")
	w.gitIn(made.Folder, "add", "README.md")
	w.write(made.Folder+"/README.md", "# Web app\n")
	if err := os.Rename(made.Folder, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := w.copies.Continue(t.Context(), w.further()); !errors.Is(err, ErrUnsaved) || !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("what was only added would be lost: %v", err)
	}
	if got := w.gitIn(moved, "show", ":README.md"); got != "only added" {
		t.Errorf("it is gone: %q", got)
	}
	// Without that, a new folder is made, and the moved one has nothing to do with it.
	w.gitIn(moved, "reset", "-q")
	w.write(moved+"/new.txt", "mine")
	next := w.goOn()
	if !next.New || next.Folder != made.Folder {
		t.Errorf("%+v", next)
	}
	w.saveSecond()
	tip := w.gitIn(w.project, "rev-parse", "agent/"+name)
	if out, err := w.tryGit(moved, "commit", "-q", "--allow-empty", "-m", "from the moved folder"); err == nil {
		t.Errorf("Git still works there: %s", out)
	}
	if w.gitIn(w.project, "rev-parse", "agent/"+name) != tip || w.read(moved+"/new.txt") != "mine" {
		t.Error("the moved folder reached the branch, or lost a file")
	}
	if status := w.gitIn(next.Folder, "status", "--porcelain"); status != "" {
		t.Errorf("Git isn't clean in the new folder: %s", status)
	}
	w.remove()
}

func TestTheEarlierCopyIsGone(t *testing.T) {
	t.Parallel()
	for what, lose := range map[string]func(w *world, made Copy){
		"the person deleted the folder": func(w *world, made Copy) { os.RemoveAll(made.Folder) },
		"we removed it long ago":        func(w *world, made Copy) { w.remove() },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.firstRun()
			lose(w, made)
			next, err := w.copies.Continue(t.Context(), w.further())
			if err != nil {
				t.Fatal(err)
			}
			if !next.New || next.Moved || next.First != made.Start || w.read(next.Folder+"/src/login.go") != "package login // run 1\n" {
				t.Errorf("%+v", next)
			}
			// The branch has an agent's work, which must not run with all rights of the person.
			if err := w.copies.Prepare(t.Context(), name, "touch ran", time.Minute, nil, nil); err == nil || w.exists(next.Folder+"/ran") {
				t.Errorf("the command ran, %v", err)
			}
			if err := w.copies.Prepare(t.Context(), name, "", 0, nil, nil); err != nil {
				t.Fatal(err)
			}
			w.write(next.Folder+"/new.txt", "x")
			w.saveSecond()
			if got := w.subjects(); got != "APP-12, run 2 < APP-12, run 1 < first" {
				t.Errorf("the branch: %s", got)
			}
		})
	}
}

func TestNothingToGoOnFrom(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.copies.Continue(t.Context(), w.further()); !errors.Is(err, ErrBranchGone) {
		t.Errorf("nothing was ever there: %v", err)
	}
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	if _, err := w.copies.Continue(t.Context(), w.further()); !errors.Is(err, ErrNotSaved) || w.read(made.Folder+"/work") != "x" {
		t.Errorf("not saved: %v", err)
	}
	w.save()
	w.mkdir(w.home + "/other")
	other := w.further()
	other.Project = w.home + "/other"
	if _, err := w.copies.Continue(t.Context(), other); err == nil {
		t.Error("it went on for another project")
	}
	other = w.further()
	other.Ticket = "APP-1"
	if _, err := w.copies.Continue(t.Context(), other); err == nil {
		t.Error("it went on for another ticket")
	}
	// Sam looks at the branch in his own folder, after he deleted the copy.
	os.RemoveAll(made.Folder)
	w.gitIn(w.project, "worktree", "remove", "-f", "-f", made.Folder)
	w.gitIn(w.project, "switch", "-q", "agent/"+name)
	w.remember()
	if _, err := w.copies.Continue(t.Context(), w.further()); !errors.Is(err, ErrUnsaved) || !strings.Contains(err.Error(), w.project) {
		t.Errorf("open in his folder: %v", err)
	}
	w.gitIn(w.project, "switch", "-q", "main")
	w.gitIn(w.project, "branch", "-qD", "agent/"+name)
	w.remember()
	if _, err := w.copies.Continue(t.Context(), w.further()); !errors.Is(err, ErrBranchGone) {
		t.Errorf("without the branch: %v", err)
	}
}

// Only one run can get a copy, and nobody can remove it at the same moment.
func TestOnlyOneRunGoesOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.firstRun()
	results := make(chan error, 3)
	for _, id := range []string{"copies-test-a", "copies-test-b", "copies-test-c"} {
		further := w.further()
		further.RunID = id
		go func() { _, err := w.open().Continue(t.Context(), further); results <- err }()
	}
	got := 0
	for range 3 {
		switch err := <-results; {
		case err == nil:
			got++
		case !errors.Is(err, ErrBusy) && !errors.Is(err, ErrNotSaved):
			t.Error(err)
		}
	}
	if got != 1 {
		t.Errorf("%d runs got the copy", got)
	}
	if err := w.copies.Remove(t.Context(), name); !errors.Is(err, ErrNotSaved) || !w.exists(made.Folder+"/src/login.go") {
		t.Errorf("removed while a run has it: %v", err)
	}
}

// Files that may be private, hidden files and hooks: a follow-up run mustn't make anyone forget them.
func TestWarningsStayInAFollowUpRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.script(w.project+"/hooks/pre-commit", "true")
	w.gitIn(w.project, "config", "core.hooksPath", "hooks")
	w.commit("hooks")
	w.remember()
	made := w.ready()
	w.write(w.home+"/private", "private")
	if err := os.Link(w.home+"/private", made.Folder+"/linked"); err != nil {
		t.Fatal(err)
	}
	w.write(made.Folder+"/sub/.gitignore", "secret\n")
	w.write(made.Folder+"/sub/secret", "x")
	w.script(made.Folder+"/hooks/pre-commit", "echo run 1")
	first := w.save()
	same(t, "left out at first", first.LeftOut, []string{"linked"})
	next := w.goOn()
	w.write(next.Folder+"/new.txt", "x")
	second := w.saveSecond()
	same(t, "left out", second.LeftOut, []string{"linked"})
	same(t, "hidden", second.Hidden, []string{"sub/secret"})
	same(t, "hooks", second.Hooks, []string{"hooks/pre-commit"})
	same(t, "changed", second.Files, []string{"hooks/pre-commit", "new.txt", "sub/.gitignore"}) // since the first run
	if w.read(w.home+"/private") != "private" {
		t.Error("the private file changed")
	}
}

// Whenever the runner is killed, Sam's commit and all files are still there, and the next try works.
func TestKilledWhileContinuing(t *testing.T) {
	t.Parallel()
	begin := func(t *testing.T, folderGone bool) (*world, Copy) {
		w := newWorld(t)
		made := w.firstRun()
		w.write(made.Folder+"/sam.txt", "from Sam\n")
		w.gitIn(made.Folder, "add", "-A")
		w.gitIn(made.Folder, "commit", "-qm", "Sam's own")
		if folderGone {
			os.RemoveAll(made.Folder)
		}
		return w, made
	}
	for kind, folderGone := range map[string]bool{"same folder": false, "new folder": true} {
		w, _ := begin(t, folderGone)
		var steps []string
		w.copies.at = func(step string) { steps = append(steps, step) }
		w.goOn()
		if len(steps) < 8 {
			t.Fatalf("only %q", steps)
		}
		for _, step := range steps {
			t.Run(kind+", "+step, func(t *testing.T) {
				t.Parallel()
				if folderGone {
					often(t, step, "clear: worktree", "make: list", "make: branch", "make: files", "make: done")
				}
				w, made := begin(t, folderGone)
				further := w.further()
				var exit *exec.ExitError
				if err := w.start(work{KillAt: step, Further: &further}).Wait(); !errors.As(err, &exit) || exit.Exited() {
					t.Fatalf("it wasn't killed: %v", err)
				}
				if got := w.subjects(); got != "Sam's own < APP-12, run 1 < first" {
					t.Fatalf("the branch: %s", got)
				}
				if !folderGone && (w.read(made.Folder+"/sam.txt") != "from Sam\n" || w.read(made.Folder+"/node_modules/x") != "x") {
					t.Error("a file is gone")
				}
				// What the next start of the runner does.
				list, err := w.copies.List()
				if err != nil {
					t.Fatal(err)
				}
				for _, one := range list {
					switch one.Stage {
					case Continuing:
						err = w.copies.Settle(t.Context(), name)
					case Made, Ready:
						_, err = w.copies.Save(t.Context(), name, gone(one.RunID), nil)
					case Making:
						err = w.copies.Remove(t.Context(), name)
					}
					if err != nil {
						t.Fatalf("%s: %v", one.Stage, err)
					}
				}
				if !folderGone {
					if status := w.gitIn(made.Folder, "status", "--porcelain"); status != "" {
						t.Errorf("Git isn't clean for Sam: %s", status)
					}
				}
				next := w.goOn()
				if next.First != made.Start || w.read(next.Folder+"/sam.txt") != "from Sam\n" {
					t.Errorf("%+v", next)
				}
				w.write(filepath.Join(next.Folder, "new.txt"), "x")
				w.saveSecond()
				if got := w.subjects(); got != "APP-12, run 2 < Sam's own < APP-12, run 1 < first" {
					t.Errorf("the branch at the end: %s", got)
				}
			})
		}
	}
}
