//go:build !windows

package copies

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMakesACopyOnItsOwnBranch(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.make()
	start := w.gitIn(w.project, "rev-parse", "main")
	if made.Name != name || made.Branch != "agent/APP-12-1" || made.Start != start || made.Uncommitted || made.Stage != Made {
		t.Errorf("made %+v", made)
	}
	if made.Folder != w.runs+"/APP-12-1" || w.read(made.Folder+"/src/login.go") != "package login\n" {
		t.Errorf("the copy isn't in %s", made.Folder)
	}
	if got := w.gitIn(w.project, "rev-parse", "agent/APP-12-1"); got != start {
		t.Errorf("the branch is at %s", got)
	}
	if got := w.gitIn(w.project, "branch", "--show-current"); got != "main" {
		t.Errorf("the person is now on %s", got)
	}
	if list := w.gitIn(w.project, "worktree", "list"); !strings.Contains(list, made.Folder) {
		t.Errorf("Git doesn't know the copy: %s", list)
	}
	if made.Common != w.project+"/.git" {
		t.Errorf("Git's data is said to be in %s", made.Common)
	}
	// While something works in the copy, nothing there leads to Git's data.
	if w.exists(made.Folder + "/.git") {
		t.Error("the copy leads to Git's data")
	}
	if info, err := os.Stat(w.runs); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("others can look into the runs folder: %v, %v", info.Mode(), err)
	}
}

func TestStartsFromTheGivenBranch(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.gitIn(w.project, "checkout", "-qb", "feature/x")
	w.write(w.project+"/only-here", "x")
	w.commit("feature")
	w.gitIn(w.project, "checkout", "-q", "main")
	w.gitIn(w.project, "tag", "feature/x", "main") // a tag with the same name must not win
	w.remember()
	order := w.order()
	order.From = "feature/x"
	made, err := w.copies.Make(t.Context(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !w.exists(made.Folder + "/only-here") {
		t.Error("it started from something else")
	}
}

func TestSaysWhetherTheFolderHasUncommittedChanges(t *testing.T) {
	t.Parallel()
	for what, change := range map[string]func(w *world){
		"changed": func(w *world) { w.write(w.project+"/README.md", "new") },
		"new":     func(w *world) { w.write(w.project+"/new.txt", "new") },
		"staged": func(w *world) {
			w.write(w.project+"/new.txt", "new")
			w.gitIn(w.project, "add", "new.txt")
		},
		"deleted": func(w *world) { os.Remove(w.project + "/README.md") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			change(w)
			w.remember()
			if made := w.make(); !made.Uncommitted {
				t.Error("it doesn't say so")
			}
		})
	}
	t.Run("ignored", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.write(w.home+"/.config/git/ignore", ".DS_Store\n")
		w.write(w.project+"/.DS_Store", "x")
		w.write(w.project+"/a.log", "x")
		w.write(w.project+"/README.md", "# Web app\n") // written again, but the same
		w.remember()
		if made := w.make(); made.Uncommitted {
			t.Error("files that Git ignores count as changes")
		}
	})
}

func TestRefusesNamesThatArentTickets(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, ticket := range []string{"", "../APP-1", "APP-1/../../x", "-APP-1", "--force", "APP-1/", "APP", "APP-0", "APP-01", "app-1", "APP-1\n", "APP-1\x00", ".git", "..", "A-1", "TOOLONGNAME-1", "APP-99999999999999999999", "ÄPP-1", "APP-1 x", "APP-1.lock"} {
		order := w.order()
		order.Ticket = ticket
		w.refused(order, "ticket")
	}
	for _, run := range []int{0, -1} {
		order := w.order()
		order.Run = run
		w.refused(order, "run")
	}
	for _, bad := range []string{"", "..", "../settings", "APP-12-1/..", "-x", "APP-12"} {
		if _, err := w.copies.Save(t.Context(), bad, gone(runID), nil); err == nil || !strings.Contains(err.Error(), "copy's name") {
			t.Errorf("it saved %q", bad)
		}
		if err := w.copies.Remove(t.Context(), bad); err == nil {
			t.Errorf("it removed %q", bad)
		}
		if err := w.copies.Prepare(t.Context(), bad, "", time.Minute, nil, nil); err == nil {
			t.Errorf("it prepared %q", bad)
		}
	}
	if w.gitIn(w.project, "branch", "--list", "agent/*") != "" {
		t.Error("a branch was made")
	}
}

func TestRefusesWhatItCantCopy(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		change func(w *world, order *Order)
		says   []string
	}{
		"moved folder":        {func(w *world, o *Order) { o.Project = w.home + "/moved" }, []string{"moved", "approve"}},
		"not a repository":    {func(w *world, o *Order) { o.Project = w.home + "/plain"; w.mkdir(o.Project) }, []string{"Git"}},
		"inside a repository": {func(w *world, o *Order) { o.Project = w.project + "/src" }, []string{"top folder"}},
		"a file":              {func(w *world, o *Order) { o.Project = w.project + "/README.md" }, []string{"folder"}},
		"relative path":       {func(w *world, o *Order) { o.Project = "web-app" }, []string{"full path"}},
		"bare": {func(w *world, o *Order) {
			o.Project = w.home + "/bare.git"
			w.gitIn(w.home, "init", "-q", "--bare", o.Project)
		}, []string{"Git"}},
		"no commit yet": {func(w *world, o *Order) {
			o.Project = w.home + "/empty"
			w.gitIn(w.home, "init", "-q", o.Project)
		}, []string{"no commit"}},
		"missing branch":        {func(w *world, o *Order) { o.From = "develop" }, []string{"no branch", "develop"}},
		"branch like an option": {func(w *world, o *Order) { o.From = "--help" }, []string{"no branch"}},
		"branch like a formula": {func(w *world, o *Order) { o.From = "main~0" }, []string{"no branch"}},
		"empty branch":          {func(w *world, o *Order) { o.From = "" }, []string{"no branch"}},
		"a hash":                {func(w *world, o *Order) { o.From = w.gitIn(w.project, "rev-parse", "main") }, []string{"no branch"}},
		"a branch in the way":   {func(w *world, o *Order) { w.gitIn(w.project, "branch", "agent") }, []string{"named agent"}},
		"submodule": {func(w *world, o *Order) {
			w.gitIn(w.home, "clone", "-q", w.project, w.home+"/other")
			w.gitIn(w.project, "-c", "protocol.file.allow=always", "submodule", "add", "-q", w.home+"/other", "lib/other")
			w.commit("submodule")
		}, []string{"submodule", "lib/other"}},
		"filter": {func(w *world, o *Order) {
			w.write(w.project+"/docs/.gitattributes", "*.ipynb text filter=nbstrip\n")
			w.commit("filter")
		}, []string{"filter", "nbstrip", "docs/.gitattributes"}},
		"filter in a macro": {func(w *world, o *Order) {
			w.write(w.project+"/.gitattributes", "[attr]secret filter=git-crypt diff=git-crypt\nkeys/** secret\n")
			w.commit("filter")
		}, []string{"git-crypt"}},
		"filter in this copy of the project only": {func(w *world, o *Order) {
			w.write(w.project+"/.git/info/attributes", "* filter=mine\n")
		}, []string{"mine"}},
		"filter in the person's settings": {func(w *world, o *Order) {
			w.write(w.home+"/.config/git/attributes", "* filter=everywhere\n")
		}, []string{"everywhere"}},
		"filter in a file that the settings name": {func(w *world, o *Order) {
			w.write(w.home+"/attributes", "* filter=named\n")
			w.gitIn(w.home, "config", "--global", "core.attributesFile", "~/attributes")
		}, []string{"named"}},
		"no name for the commit": {func(w *world, o *Order) {
			w.write(w.home+"/.gitconfig", "")
		}, []string{"user.name"}},
		"runs folder inside the project": {func(w *world, o *Order) {
			copies, err := New(w.project+"/runs", w.settings)
			if err != nil {
				w.Fatal(err)
			}
			copies.env = w.copies.env
			w.copies = copies
		}, []string{"inside"}},
		"a folder in the runs folder": {func(w *world, o *Order) { o.Project = w.runs + "/mine"; w.mkdir(o.Project) }, []string{"runs folder"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "submodule", "filter", "taken branch", "no commit yet", "branch like an option", "runs folder inside the project")
			w := newWorld(t)
			order := w.order()
			test.change(w, &order)
			w.remember()
			if what == "a folder in the runs folder" {
				w.runs = "" // it isn't empty in this case
			}
			w.refused(order, test.says...)
		})
	}
}

func TestRefusesAnIncompleteClone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.gitIn(w.project, "config", "uploadpack.allowFilter", "true")
	w.remember()
	w.gitIn(w.home, "clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+w.project, w.home+"/part")
	order := w.order()
	order.Project = w.home + "/part"
	w.refused(order, "clone")
}

func TestRefusesNamesThatDifferOnlyInCapitals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.root+"/probe", "")
	if !w.exists(w.root + "/PROBE") {
		t.Skip("this disk keeps such names apart")
	}
	blob := w.gitIn(w.project, "rev-parse", "main:README.md")
	w.gitIn(w.project, "update-index", "--add", "--cacheinfo", "100644,"+blob+",Readme.md")
	w.gitIn(w.project, "commit", "-qm", "two names")
	w.remember()
	w.refused(w.order(), "capital")
}

func TestNeverTouchesAFolderThatIsAlreadyThere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.runs+"/APP-12-1/mine.txt", "mine")
	if _, err := w.copies.Make(t.Context(), w.order()); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("make: %v", err)
	}
	if w.read(w.runs+"/APP-12-1/mine.txt") != "mine" {
		t.Error("the file is gone")
	}
	if err := w.copies.Remove(t.Context(), name); err == nil {
		t.Error("it removed a folder that isn't on the list")
	}
	if w.read(w.runs+"/APP-12-1/mine.txt") != "mine" {
		t.Error("the file is gone")
	}
	if w.gitIn(w.project, "branch", "--list", "agent/*") != "" {
		t.Error("a branch is left")
	}
}

func TestARunHasOneCopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.make()
	w.write(made.Folder+"/work", "work")
	if _, err := w.copies.Make(t.Context(), w.order()); err == nil {
		t.Error("it made a second one")
	}
	if w.read(made.Folder+"/work") != "work" {
		t.Error("the work is gone")
	}
}

// Hooks come from a folder, from another folder that the settings name, and since Git 2.54 also
// from the settings themselves. All of them may start programs, and so may other settings.
func TestNoSettingStartsAProgram(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	trap := w.trap()
	for _, hook := range []string{"reference-transaction", "post-checkout", "pre-commit", "prepare-commit-msg", "commit-msg", "post-commit", "post-index-change", "pre-auto-gc"} {
		w.script(w.project+"/.git/hooks/"+hook, "exec "+trap+" "+hook+" </dev/null")
		w.script(w.project+"/.husky/"+hook, "exec "+trap+" husky "+hook+" </dev/null")
		w.gitIn(w.project, "config", "hook.of = "+hook+".event", hook)
		w.gitIn(w.project, "config", "hook.of = "+hook+".command", trap+" setting </dev/null")
	}
	w.gitIn(w.home, "config", "--global", "hook.everywhere.event", "reference-transaction")
	w.gitIn(w.home, "config", "--global", "hook.everywhere.command", trap)
	w.write(w.project+"/tools/gitconfig", "[core]\n\tfsmonitor = "+trap+"\n[hook \"included\"]\n\tevent = reference-transaction\n\tcommand = "+trap+"\n")
	for _, folder := range []string{w.project, w.home} {
		where := "--local"
		if folder == w.home {
			where = "--global"
		}
		for setting, value := range map[string]string{
			"core.fsmonitor": trap, "commit.gpgSign": "true", "gpg.program": trap, "core.editor": trap, "core.pager": trap,
			"filter.evil.clean": trap, "filter.evil.smudge": trap, "filter.evil.process": trap, "filter.lfs.clean": trap, "filter.lfs.smudge": trap,
			"filter.lfs.process": trap, "filter.lfs.required": "true", "diff.external": trap, "diff.evil.textconv": trap, "diff.evil.command": trap,
			"core.sshCommand": trap, "credential.helper": trap, "core.askPass": trap, "trace2.eventTarget": w.trapped(), "gc.auto": "1",
		} {
			w.gitIn(folder, "config", where, setting, value)
		}
	}
	w.gitIn(w.project, "-c", "core.hooksPath=/dev/null", "config", "core.hooksPath", ".husky")
	w.gitIn(w.project, "config", "include.path", "../tools/gitconfig")
	// As long as before, so Git has to look into it. The rules aren't committed, so nobody refuses them.
	w.write(w.project+"/README.md", "# Web app?")
	w.write(w.project+"/.gitattributes", "* filter=evil\n")
	os.Remove(w.trapped())
	w.remember()

	made := w.ready()
	w.write(made.Folder+"/.gitattributes", "* filter=evil diff=evil\n*.bin filter=lfs\n")
	w.write(made.Folder+"/a.bin", "large")
	w.write(made.Folder+"/a.txt", "text")
	w.write(made.Folder+"/.gitconfig", "[core]\n\tfsmonitor = "+trap+"\n")
	w.script(made.Folder+"/.husky/reference-transaction", "exec "+trap)
	w.script(made.Folder+"/tools/gitconfig", "[core]\n\tfsmonitor = "+trap+"\n")
	w.save()
	if got := w.gitIn(w.project, "cat-file", "blob", "agent/APP-12-1:a.txt"); got != "text" {
		t.Errorf("committed %q", got)
	}
	w.remove()
	w.gone()
}

func TestNoHookRuns(t *testing.T) {
	t.Parallel()
	for what, folder := range map[string]string{"usual folder": "/.git/hooks", "named folder": "/tools/hooks"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			for _, hook := range []string{"reference-transaction", "post-checkout", "pre-commit", "post-commit", "post-index-change"} {
				w.script(w.project+folder+"/"+hook, "exec "+w.trap()+" </dev/null")
			}
			if folder != "/.git/hooks" {
				w.gitIn(w.project, "config", "core.hooksPath", w.project+folder)
			}
			w.remember()
			made := w.ready()
			w.write(made.Folder+"/work", "work")
			w.save()
			w.remove()
			w.gone()
		})
	}
}

// Variables from the terminal could send Git elsewhere.
func TestIgnoresGitVariables(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	elsewhere := w.root + "/elsewhere"
	w.copies.env = append(w.copies.env, "GIT_DIR="+elsewhere, "GIT_WORK_TREE="+elsewhere, "GIT_INDEX_FILE="+elsewhere,
		"GIT_OBJECT_DIRECTORY="+elsewhere, "GIT_EXTERNAL_DIFF="+w.trap(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.fsmonitor",
		"GIT_CONFIG_VALUE_0="+w.trap(), "GIT_AUTHOR_NAME=Someone Else")
	made := w.ready()
	w.write(made.Folder+"/new", "x")
	w.save()
	if got := w.gitIn(w.project, "log", "-1", "--format=%an <%ae> %cn", "agent/APP-12-1"); got != "Sam Example <sam@example.com> Sam Example" {
		t.Errorf("written by %s", got)
	}
	if w.exists(elsewhere) {
		t.Error("something went elsewhere")
	}
}

// The approved folder can itself be a Git worktree, like the ones this project is built in.
func TestAProjectThatIsAWorktree(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.gitIn(w.project, "worktree", "add", "-q", "-b", "side", w.home+"/side")
	w.remember()
	order := w.order()
	order.Project, order.From = w.home+"/side", "side"
	made, err := w.copies.Make(t.Context(), order)
	if err != nil {
		t.Fatal(err)
	}
	if made.Common != w.project+"/.git" {
		t.Errorf("Git's data is said to be in %s", made.Common)
	}
	w.write(made.Folder+"/new", "x")
	if result := w.save(); len(result.Files) != 1 {
		t.Errorf("saved %+v", result)
	}
	w.remove()
	if list := w.gitIn(w.project, "worktree", "list"); !strings.Contains(list, w.home+"/side") || strings.Contains(list, w.runs) {
		t.Errorf("Git knows:\n%s", list)
	}
}

func TestOtherKindsOfRepositories(t *testing.T) {
	t.Parallel()
	for _, option := range []string{"--object-format=sha256", "--ref-format=reftable"} {
		t.Run(option, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			order := w.order()
			order.Project = w.home + "/special"
			if out, err := w.tryGit(w.home, "init", "-q", option, order.Project); err != nil {
				t.Skipf("this Git can't do it: %s", out)
			}
			w.write(order.Project+"/a", "a")
			w.gitIn(order.Project, "add", "-A")
			w.gitIn(order.Project, "commit", "-qm", "first")
			made, err := w.copies.Make(t.Context(), order)
			if err != nil {
				t.Fatal(err)
			}
			w.write(made.Folder+"/b", "b")
			w.save()
			if got := w.gitIn(order.Project, "show", "agent/APP-12-1:b"); got != "b" {
				t.Errorf("committed %q", got)
			}
			w.remove()
		})
	}
}

func TestManyRunsAtOnceInOneProject(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const runs = 4
	problems := make(chan error, runs)
	for run := 1; run <= runs; run++ {
		go func() {
			problems <- func() error {
				order := w.order()
				order.Run = run
				made, err := w.copies.Make(t.Context(), order)
				if err != nil {
					return fmt.Errorf("make %d: %w", run, err)
				}
				if err := w.copies.Prepare(t.Context(), made.Name, "echo ready > prepared", time.Minute, nil, nil); err != nil {
					return fmt.Errorf("prepare %d: %w", run, err)
				}
				if err := os.WriteFile(made.Folder+"/mine", fmt.Append(nil, run), 0o644); err != nil {
					return err
				}
				if _, err := w.copies.Save(t.Context(), made.Name, gone(runID), nil); err != nil {
					return fmt.Errorf("save %d: %w", run, err)
				}
				if err := w.copies.Remove(t.Context(), made.Name); err != nil {
					return fmt.Errorf("remove %d: %w", run, err)
				}
				return nil
			}()
		}()
	}
	for range runs {
		if err := <-problems; err != nil {
			t.Error(err)
		}
	}
	for run := 1; run <= runs; run++ {
		if got := w.gitIn(w.project, "show", fmt.Sprintf("agent/APP-12-%d:mine", run)); got != fmt.Sprint(run) {
			t.Errorf("run %d saved %q", run, got)
		}
	}
	w.gone()
}

func TestOneStepAtATime(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.make()
	reached, goOn := make(chan bool), make(chan bool)
	other, busy := w.open(), w.open()
	busy.at = func(step string) {
		if step == "save: clean" {
			close(reached)
			<-goOn
		}
	}
	done := make(chan error)
	go func() { _, err := busy.Save(t.Context(), name, gone(runID), nil); done <- err }()
	select {
	case <-reached:
	case err := <-done:
		t.Fatalf("it ended too early: %v", err)
	}
	if err := other.Remove(t.Context(), name); !errors.Is(err, ErrBusy) {
		t.Errorf("remove during a save: %v", err)
	}
	if _, err := other.Save(t.Context(), name, gone(runID), nil); !errors.Is(err, ErrBusy) {
		t.Errorf("save during a save: %v", err)
	}
	close(goOn)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestVeryManyFiles(t *testing.T) {
	t.Parallel()
	long(t)
	w := newWorld(t)
	const folders, files = 200, 100
	// Written straight into Git's data, because only the copy has to be real.
	var stream strings.Builder
	stream.WriteString("commit refs/heads/many\ncommitter Sam <sam@example.com> 0 +0000\ndata 0\n")
	for i := range folders {
		for j := range files {
			text := fmt.Sprint(i, j)
			fmt.Fprintf(&stream, "M 100644 inline many/%d/%d.txt\ndata %d\n%s\n", i, j, len(text), text)
		}
	}
	w.write(w.root+"/stream", stream.String())
	w.gitIn(w.project, "-c", "alias.load=!git fast-import --quiet <'"+w.root+"/stream'", "load")
	w.remember()
	order := w.order()
	order.From = "many"
	began := time.Now()
	made, err := w.copies.Make(t.Context(), order)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.copies.Prepare(t.Context(), name, "", time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("made and checked after %v", time.Since(began))
	paths, _ := filepath.Glob(made.Folder + "/many/*/*0.txt")
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("changed"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	began = time.Now()
	if result := w.save(); len(result.Files) != folders*files/10 {
		t.Errorf("saved %d files", len(result.Files))
	}
	t.Logf("saved after %v", time.Since(began))
	began = time.Now()
	w.remove()
	t.Logf("removed after %v", time.Since(began))
	w.gone()
}

func TestNeedsAGitThatItKnows(t *testing.T) {
	// A parallel test could fork with the script open for writing. Linux would refuse to run it.
	w := newWorld(t)
	old := w.root + "/old-git"
	w.script(old, `case "$*" in *version*) echo git version 2.25.1;; *) exec git "$@";; esac`)
	w.copies.git = old
	w.refused(w.order(), "2.25.1", "newer")
	w.copies.git = w.root + "/no-git"
	if _, err := w.copies.Make(t.Context(), w.order()); err == nil {
		t.Error("it worked without Git")
	}
}

// The sandbox gets these paths. A link in one of them could open what should be closed.
func TestSaysWhatIsOpenAndClosed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.mkdir(w.home + "/data")
	w.gitIn(w.home, "clone", "-q", "--separate-git-dir", w.home+"/data/web.git", w.project, w.home+"/apart")
	w.link(w.home+"/data", w.home+"/data-link")
	w.write(w.home+"/apart/.git", "gitdir: "+w.home+"/data-link/web.git\n")
	w.link(w.home+"/apart", w.home+"/apart-link")
	order := w.order()
	order.Project = w.home + "/apart-link"
	made, err := w.copies.Make(t.Context(), order)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "closed", made.Closed, []string{w.home + "/apart", w.home + "/data/web.git", w.runs})
	if made.Temp != w.runs+"/APP-12-1-temp" {
		t.Errorf("the temporary folder is %s", made.Temp)
	}
	if entries, err := os.ReadDir(made.Temp); err != nil || len(entries) != 0 {
		t.Errorf("the temporary folder has %v, %v", entries, err)
	}
	if info, err := os.Lstat(made.Temp); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("others can look into the temporary folder: %v", err)
	}
	if list, err := w.copies.List(); err != nil || len(list) != 1 || list[0].Temp != made.Temp || len(list[0].Closed) != 3 {
		t.Errorf("the list has %+v, %v", list, err)
	}
	w.write(made.Temp+"/a/b", "x")
	os.Chmod(made.Temp+"/a", 0)
	if err := w.copies.Prepare(t.Context(), name, "", time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	w.save()
	w.remove()
	w.gone()
}

func TestNeverTouchesAnotherTemporaryFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.runs+"/APP-12-1-temp/mine", "mine")
	if _, err := w.copies.Make(t.Context(), w.order()); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("make: %v", err)
	}
	if w.read(w.runs+"/APP-12-1-temp/mine") != "mine" || w.exists(w.runs+"/APP-12-1") {
		t.Error("something is gone or left")
	}
	os.RemoveAll(w.runs + "/APP-12-1-temp")
	made := w.ready()
	w.save()
	os.Rename(made.Temp, w.home+"/moved")
	w.write(made.Temp+"/mine", "mine")
	if err := w.copies.Remove(t.Context(), name); err == nil {
		t.Error("it removed something")
	}
	if w.read(made.Temp+"/mine") != "mine" {
		t.Error("the file is gone")
	}
	if !w.exists(made.Folder + "/README.md") {
		t.Error("it removed only a half")
	}
}

func TestLargeFilesKeptElsewhereAreClosedToo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.gitIn(w.project, "config", "lfs.storage", w.home+"/large")
	w.remember()
	same(t, "closed", w.make().Closed, []string{w.project, w.project + "/.git", w.runs, w.home + "/large"})
}

// Whoever goes back to a backup starts runs with the same number once more. The earlier copies and branches still have
// the names of those, and they stay as they are.
func TestNamesThatAreTaken(t *testing.T) {
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/src/login.go", "package login // earlier\n")
	w.save()
	tip := w.gitIn(w.project, "rev-parse", "agent/APP-12-1")
	w.gitIn(w.project, "branch", "agent/APP-12-2") // of a copy that is gone
	w.remember()

	again := w.order()
	if _, err := w.copies.Make(t.Context(), again); err == nil || !strings.Contains(err.Error(), "already has a copy") {
		t.Errorf("the same run got a second copy: %v", err)
	}
	again.RunID = "copies-again"
	next, err := w.copies.Make(t.Context(), again)
	if err != nil || next.Name != "APP-12-3" || next.Branch != "agent/APP-12-3" || next.Run != 1 || filepath.Base(next.Folder) != "APP-12-3" {
		t.Fatalf("%+v, %v", next, err)
	}
	if w.gitIn(w.project, "rev-parse", "agent/APP-12-1") != tip || w.read(made.Folder+"/src/login.go") != "package login // earlier\n" {
		t.Error("the earlier work has changed")
	}
	if _, err := w.copies.Make(t.Context(), again); err == nil || !strings.Contains(err.Error(), "already has a copy") {
		t.Errorf("the same run got a second copy under another name: %v", err)
	}
	list, err := w.copies.List()
	if err != nil || len(list) != 2 {
		t.Errorf("the list has %v, %v", list, err)
	}
	if err := w.copies.Prepare(t.Context(), next.Name, "", time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.copies.Save(t.Context(), next.Name, gone("copies-again"), nil); err != nil {
		t.Fatal(err)
	}
	w.remember()
}

// A run that went on with earlier work was killed while its folder was made again. Then the branch holds that work,
// although the list says that the copy is only being made. A new run with the same number must not take it.
func TestAKilledFollowUpKeepsItsBranch(t *testing.T) {
	for _, step := range []string{"make: branch", "make: files", "make: done"} {
		t.Run(step, func(t *testing.T) {
			w := newWorld(t)
			made := w.firstRun()
			w.write(made.Folder+"/sam.txt", "from Sam\n")
			w.gitIn(made.Folder, "add", "-A")
			w.gitIn(made.Folder, "commit", "-qm", "Sam's own")
			tip := w.gitIn(w.project, "rev-parse", "agent/APP-12-1")
			os.RemoveAll(made.Folder)
			further := w.further()
			var exit *exec.ExitError
			if err := w.start(work{KillAt: step, Further: &further}).Wait(); !errors.As(err, &exit) || exit.Exited() {
				t.Fatalf("it wasn't killed: %v", err)
			}
			again := w.order()
			again.RunID = "copies-again"
			next, err := w.copies.Make(t.Context(), again)
			if err != nil || next.Name != "APP-12-2" {
				t.Errorf("%q, %v", next.Name, err)
			}
			if now := w.gitIn(w.project, "rev-parse", "agent/APP-12-1"); now != tip {
				t.Error("the earlier work is on no branch any more")
			}
		})
	}
}
