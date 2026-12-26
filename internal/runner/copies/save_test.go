//go:build !windows

package copies

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/process"
)

func TestSavesEverythingAsOneCommit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/README.md", "# Changed\n")
	w.write(made.Folder+"/new/file.txt", "new")
	w.script(made.Folder+"/run.sh", "true")
	w.write(made.Folder+"/node_modules/x", "ignored")
	os.Remove(made.Folder + "/src/old.go")
	w.link("src", made.Folder+"/link")
	result := w.save()
	same(t, "files", result.Files, []string{"README.md", "new/file.txt", "run.sh", "src/old.go", "link"})
	same(t, "removed", result.Removed, nil)
	if got := w.gitIn(w.project, "log", "--format=%H|%P|%an|%ae|%cn|%B", "main..agent/APP-12-1"); got != result.Commit+"|"+made.Start+"|Sam Example|sam@example.com|Sam Example|APP-12, run 1\n" {
		t.Errorf("the branch has %q", got)
	}
	same(t, "in the commit", w.committed(), []string{".gitignore", "README.md", "link", "new/file.txt", "run.sh", "src/login.go"})
	if got := w.gitIn(w.project, "ls-tree", "agent/APP-12-1", "run.sh"); !strings.HasPrefix(got, "100755") {
		t.Errorf("run.sh can't be started: %s", got)
	}
	// Now the person can look into the copy, with Git too.
	if got := w.gitIn(made.Folder, "status", "--porcelain", "--branch"); got != "## agent/APP-12-1" {
		t.Errorf("Git says in the copy: %q", got)
	}
	again, err := w.copies.Save(t.Context(), name, gone(runID), nil)
	if err != nil || again.Commit != result.Commit || !slices.Equal(again.Files, result.Files) {
		t.Errorf("saving twice: %+v, %v", again, err)
	}
	w.remove()
	w.gone()
	if w.inCommit("README.md") != "# Changed" {
		t.Error("the branch is gone")
	}
}

// The public page promises this: each run has a branch and a folder of its own, the person's files aren't touched, and
// nothing is pushed or merged. The test fails at its end if anything in the project has changed, see newWorld.
func TestTheWorkStaysOnItsBranch(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	remote := w.home + "/origin"
	w.gitIn(w.project, "init", "--bare", "-q", remote)
	w.gitIn(w.project, "remote", "add", "origin", remote)
	w.gitIn(w.project, "push", "-q", "-u", "origin", "main")
	w.gitIn(w.project, "config", "push.default", "matching")
	w.write(w.project+"/README.md", "not committed yet\n")
	w.remember()
	there := w.gitIn(remote, "for-each-ref")

	made := w.ready()
	w.write(made.Folder+"/README.md", "by the agent\n")
	first := w.save()
	next := w.goOn()
	w.write(next.Folder+"/later.txt", "later\n")
	second := w.saveSecond()
	if first.Commit == "" || second.Commit == "" || w.gitIn(w.project, "show", made.Branch+":README.md") != "by the agent" {
		t.Errorf("the work isn't on its branch: %+v, %+v", first, second)
	}
	if now := w.gitIn(remote, "for-each-ref"); now != there {
		t.Errorf("something was pushed: %s", now)
	}
}

func TestSavesNothingWithoutChanges(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	if result := w.save(); result.Commit != "" || len(result.Files) != 0 {
		t.Errorf("saved %+v", result)
	}
	if got := w.gitIn(w.project, "rev-parse", "agent/APP-12-1"); got != made.Start {
		t.Errorf("the branch moved to %s", got)
	}
	w.remove()
	w.gone()
}

func TestSavesFoldersThatBecameFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	os.RemoveAll(made.Folder + "/src")
	w.link("/etc", made.Folder+"/src") // must be saved as a link, and never followed
	os.Remove(made.Folder + "/README.md")
	w.write(made.Folder+"/README.md/inside", "x")
	w.save()
	same(t, "in the commit", w.committed(), []string{".gitignore", "README.md/inside", "src"})
	if got := w.inCommit("src"); got != "/etc" {
		t.Errorf("the link is %q", got)
	}
}

func TestSavesOddNames(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	names := []string{"-rf", "--force", " space ", "new\nline", "tab\t", "quote\"'", "back\\slash", "$(touch x)", "*", ":(exclude)a", "!x", "#x", "é.txt", "日本.txt", "\u202egnp.exe", "\x1b[31mred", "%s", strings.Repeat("n", 250)}
	for _, name := range names {
		w.write(made.Folder+"/odd/"+name, name)
	}
	result := w.save()
	if len(result.Files) != len(names) {
		t.Errorf("saved %d of %d: %q", len(result.Files), len(names), result.Files)
	}
	for _, name := range names {
		if !slices.Contains(result.Files, "odd/"+name) {
			t.Errorf("%q is missing", name)
		}
	}
}

// Whatever could lead Git or an editor to other settings has to go, wherever it is.
func TestRemovesPlantedGitData(t *testing.T) {
	t.Parallel()
	evil := func(w *world, folder string) {
		w.write(folder+"/HEAD", "ref: refs/heads/main\n")
		w.write(folder+"/config", "[core]\n\tfsmonitor = "+w.trap()+"\n\tbare = false\n\tworktree = ..\n")
		w.mkdir(folder + "/objects")
		w.mkdir(folder + "/refs")
	}
	for what, test := range map[string]struct {
		plant   func(w *world, copy string)
		removed []string
	}{
		"folder": {func(w *world, copy string) { evil(w, copy+"/.git") }, []string{".git"}},
		"file": {func(w *world, copy string) {
			evil(w, w.root+"/evil")
			w.write(copy+"/.git", "gitdir: "+w.root+"/evil\n")
		}, []string{".git"}},
		"link":         {func(w *world, copy string) { evil(w, w.root+"/evil"); w.link(w.root+"/evil", copy+"/.git") }, []string{".git"}},
		"deeper":       {func(w *world, copy string) { evil(w, copy+"/src/a/.git") }, []string{"src/a/.git"}},
		"ignored":      {func(w *world, copy string) { evil(w, copy+"/node_modules/a/.git") }, []string{"node_modules/a/.git"}},
		"capitals":     {func(w *world, copy string) { evil(w, copy+"/src/.GIT") }, []string{"src/.GIT"}},
		"invisible":    {func(w *world, copy string) { evil(w, copy+"/src/.g\u200cit") }, []string{"src/.g\u200cit"}},
		"Windows name": {func(w *world, copy string) { evil(w, copy+"/src/GIT~1") }, []string{"src/GIT~1"}},
		"Windows path": {func(w *world, copy string) { w.write(copy+"/src/a\\.git\\config", "x") }, []string{"src/a\\.git\\config"}},
		"without .git": {func(w *world, copy string) { evil(w, copy+"/fixtures/bare"); w.write(copy+"/fixtures/bare/note", "x") }, []string{"fixtures/bare/HEAD"}},
		"with commondir": {func(w *world, copy string) {
			w.write(copy+"/x/HEAD", "ref: refs/heads/a")
			w.write(copy+"/x/commondir", w.root)
		}, []string{"x/HEAD"}},
		"modules link": {func(w *world, copy string) { w.link("README.md", copy+"/.gitmodules") }, []string{".gitmodules"}},
		"closed": {func(w *world, copy string) {
			evil(w, copy+"/src/.git")
			os.Chmod(copy+"/src/.git", 0)
			os.Chmod(copy+"/src", 0o500)
		}, []string{"src/.git"}},
		"pipe":        {func(w *world, copy string) { syscall.Mkfifo(copy+"/.git", 0o600) }, []string{".git"}},
		"device link": {func(w *world, copy string) { w.link("/dev/zero", copy+"/.git") }, []string{".git"}},
		"an own commit": {func(w *world, copy string) {
			w.gitIn(copy, "init", "-q")
			w.gitIn(copy, "add", "-A")
			w.gitIn(copy, "commit", "-qm", "mine")
		}, []string{".git"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "folder", "file", "link", "capitals", "closed")
			w := newWorld(t)
			made := w.ready()
			w.write(made.Folder+"/src/a/work.txt", "work")
			test.plant(w, made.Folder)
			result := w.save()
			same(t, "removed", result.Removed, test.removed)
			if w.inCommit("src/a/work.txt") != "work" {
				t.Error("the work isn't in the commit")
			}
			if got := w.read(made.Folder + "/.git"); !strings.HasPrefix(got, "gitdir: "+w.project+"/.git/worktrees/") {
				t.Errorf(".git now says %q", got)
			}
			for _, folder := range []string{"", "/src", "/fixtures/bare"} {
				if w.exists(made.Folder + folder) {
					w.gitIn(made.Folder+folder, "status") // as an editor would. The trap must stay quiet
				}
			}
			w.remove()
			w.gone()
		})
	}
}

// Some projects keep such a folder for their own tests. It stays if nobody changed it.
func TestKeepsGitDataOfTheProject(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.project+"/fixtures/bare/HEAD", "ref: refs/heads/main\n")
	w.write(w.project+"/fixtures/bare/objects/keep", "")
	w.write(w.project+"/fixtures/bare/refs/keep", "")
	w.commit("fixtures")
	w.remember()
	made := w.ready()
	w.write(made.Folder+"/new", "x")
	if result := w.save(); len(result.Removed) != 0 || len(result.Files) != 1 {
		t.Errorf("saved %+v", result)
	}
}

func TestSavesClosedFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/closed/file", "x")
	os.Chmod(made.Folder+"/closed/file", 0)
	os.Chmod(made.Folder+"/closed", 0)
	syscall.Mkfifo(made.Folder+"/pipe", 0o600) // Git can't save these, and reading one would wait forever
	same(t, "files", w.save().Files, []string{"closed/file"})
	w.remove()
	w.gone()
}

// A file that also has a name outside the copy isn't the agent's work. It could be a private one.
func TestLeavesOutFilesFromElsewhere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(w.home+"/.ssh/id_example", "private")
	if err := os.Link(w.home+"/.ssh/id_example", made.Folder+"/taken"); err != nil {
		t.Fatal(err)
	}
	os.Remove(made.Folder + "/README.md")
	os.Link(w.home+"/.ssh/id_example", made.Folder+"/README.md")
	w.write(made.Folder+"/one", "two names")
	os.Link(made.Folder+"/one", made.Folder+"/two")
	result := w.save()
	same(t, "left out", result.LeftOut, []string{"taken", "README.md"})
	same(t, "files", result.Files, []string{"one", "two"})
	for _, path := range w.committed() {
		if w.inCommit(path) == "private" {
			t.Errorf("%s is private", path)
		}
	}
}

func TestVeryDeepFolders(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	longest := 1023 // of a path on macOS
	if runtime.GOOS == "linux" {
		longest = 4095
	}
	// With this first name, the path of one of the folders is as long as it can be. One letter more
	// anywhere above it, and nobody could look into it.
	first := strings.Repeat("0", (longest-len(made.Folder)-2)%201+1)
	cmd := exec.Command("sh", "-c", `n=$(printf '%0200d' 0); mkdir "$0" && cd "$0" && for i in $(seq 30); do mkdir $n && cd -P $n 2>/dev/null || break; done; echo x > deep`, first)
	cmd.Dir = made.Folder
	cmd.Run()
	result := w.save()
	if !slices.Contains(result.Files, "work") || len(result.LeftOut) != 1 || len(made.Folder+"/"+filepath.Dir(result.LeftOut[0])) != longest {
		t.Errorf("saved %+v", result)
	}
	w.remove()
	w.gone()
}

func TestSaveNeedsItsOwnBranch(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	other := w.gitIn(w.project, "commit-tree", "-m", "by a person", "main^{tree}")
	w.gitIn(w.project, "update-ref", "refs/heads/agent/APP-12-1", other)
	if _, err := w.copies.Save(t.Context(), name, gone(runID), nil); err == nil || !strings.Contains(err.Error(), "agent/APP-12-1") {
		t.Errorf("save: %v", err)
	}
	if got := w.gitIn(w.project, "rev-parse", "agent/APP-12-1"); got != other {
		t.Errorf("someone's commit is no longer on the branch, but %s", got)
	}
	if w.read(made.Folder+"/work") != "x" {
		t.Error("the work is gone")
	}
	w.gitIn(w.project, "update-ref", "refs/heads/agent/APP-12-1", made.Start)
	if result := w.save(); len(result.Files) != 1 {
		t.Errorf("the second try saved %+v", result)
	}
}

// Someone may also be faster by a moment, after we looked.
func TestSaveNeverReplacesACommit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	other := w.gitIn(w.project, "commit-tree", "-m", "by a person", "main^{tree}")
	w.copies.at = func(step string) {
		if step == "save: branch" {
			w.gitIn(w.project, "update-ref", "refs/heads/agent/APP-12-1", other)
		}
	}
	if _, err := w.copies.Save(t.Context(), name, gone(runID), nil); err == nil {
		t.Error("it saved")
	}
	if got := w.gitIn(w.project, "rev-parse", "agent/APP-12-1"); got != other {
		t.Errorf("someone's commit is no longer on the branch, but %s", got)
	}
}

func TestSaveAfterTheProjectMoved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	os.Rename(w.project, w.home+"/elsewhere")
	if _, err := w.copies.Save(t.Context(), name, gone(runID), nil); err == nil || !strings.Contains(err.Error(), "moved") {
		t.Errorf("save: %v", err)
	}
	// Another project in the same place isn't ours either.
	w.gitIn(w.home, "init", "-q", w.project)
	if _, err := w.copies.Save(t.Context(), name, gone(runID), nil); err == nil || !strings.Contains(err.Error(), "isn't at") {
		t.Errorf("another project: %v", err)
	}
	os.RemoveAll(w.project)
	os.Rename(w.home+"/elsewhere", w.project)
	if result := w.save(); len(result.Files) != 1 {
		t.Errorf("the second try saved %+v", result)
	}
}

// Another person's tidying must not break a run.
func TestSaveAfterGitForgotTheCopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	w.gitIn(w.project, "worktree", "prune", "--expire=now")
	if list := w.gitIn(w.project, "worktree", "list"); !strings.Contains(list, made.Folder) {
		t.Error("tidying made Git forget the copy")
	}
	w.gitIn(w.project, "worktree", "unlock", made.Folder)
	w.gitIn(w.project, "worktree", "prune", "--expire=now")
	if list := w.gitIn(w.project, "worktree", "list"); strings.Contains(list, made.Folder) {
		t.Fatal("Git still knows the copy")
	}
	if result := w.save(); len(result.Files) != 1 {
		t.Errorf("saved %+v", result)
	}
	w.remove()
	w.gone()
}

const pointer = "version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize %d\n"

// Git LFS keeps large files outside the commits, with a small pointer in their place. We do that
// ourselves, so no program has to start.
func TestLargeFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	here, missing, fresh := "large, and here", "large, but never downloaded", "large and new"
	pointerOf := func(text string) string { return fmt.Sprintf(pointer, sha256.Sum256([]byte(text)), len(text)) }
	stored := func(text string) string {
		oid := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
		return w.project + "/.git/lfs/objects/" + oid[:2] + "/" + oid[2:4] + "/" + oid
	}
	w.write(w.project+"/.gitattributes", "*.bin filter=lfs diff=lfs merge=lfs -text\n")
	w.write(w.project+"/here.bin", pointerOf(here))
	w.write(w.project+"/other.bin", pointerOf(here))
	w.write(w.project+"/missing.bin", pointerOf(missing))
	w.commit("large files")
	w.write(stored(here), here)
	w.remember()

	made := w.ready()
	same(t, "missing", made.MissingLarge, []string{"missing.bin"})
	if w.read(made.Folder+"/here.bin") != here || w.read(made.Folder+"/missing.bin") != pointerOf(missing) {
		t.Error("the copy has something else")
	}
	w.write(made.Folder+"/new.bin", fresh)
	w.write(made.Folder+"/empty.bin", "")
	os.Remove(made.Folder + "/other.bin")
	w.write(made.Folder+"/other.bin/deep.bin", fresh) // a file became a folder
	w.write(made.Folder+"/a[1]*.bin", fresh)
	w.link("/etc/hosts", made.Folder+"/link.bin")
	same(t, "files", w.save().Files, []string{"new.bin", "empty.bin", "other.bin", "other.bin/deep.bin", "a[1]*.bin", "link.bin"})
	if got := w.inCommit("new.bin") + "\n"; got != pointerOf(fresh) {
		t.Errorf("the commit has %q", got)
	}
	if got := w.inCommit("empty.bin"); got != "" {
		t.Errorf("the empty file is %q", got)
	}
	if got := w.inCommit("link.bin"); got != "/etc/hosts" {
		t.Errorf("the link is %q", got)
	}
	if w.read(stored(fresh)) != fresh {
		t.Error("the content isn't in the store")
	}
	w.remove()
	w.gone()
}

func TestRemoveOnlyWhatIsSaved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	if err := w.copies.Remove(t.Context(), name); !errors.Is(err, ErrNotSaved) {
		t.Errorf("before saving: %v", err)
	}
	w.save()
	w.write(made.Folder+"/by-a-person", "x")
	if err := w.copies.Remove(t.Context(), name); !errors.Is(err, ErrChanged) {
		t.Errorf("after a person changed something: %v", err)
	}
	if !w.exists(made.Folder+"/by-a-person") || !w.exists(made.Folder+"/.git") {
		t.Error("something is gone")
	}
	w.gitIn(made.Folder, "add", "-A")
	w.gitIn(made.Folder, "commit", "-qm", "by a person")
	w.remove() // now it's on the branch
	w.gone()
	if w.inCommit("by-a-person") != "x" {
		t.Error("the person's commit is gone")
	}
}

func TestRemoveAfterThePersonDidItThemselves(t *testing.T) {
	t.Parallel()
	for what, by := range map[string]func(w *world, copy string){
		"by hand":  func(w *world, copy string) { os.RemoveAll(copy) },
		"with Git": func(w *world, copy string) { w.gitIn(w.project, "worktree", "remove", "-f", "-f", copy) },
		"with a branch": func(w *world, copy string) {
			os.RemoveAll(copy)
			w.gitIn(w.project, "update-ref", "-d", "refs/heads/agent/APP-12-1")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.ready()
			w.save()
			by(w, made.Folder)
			w.remove()
			w.gone()
		})
	}
}

// Only our own folder is deleted, not another one with its name, and nothing that a link leads to.
func TestRemoveOnlyOurOwnFolder(t *testing.T) {
	t.Parallel()
	for what, swap := range map[string]func(w *world, copy string){
		"another folder": func(w *world, copy string) { w.write(copy+"/mine", "mine") },
		"a link":         func(w *world, copy string) { w.write(w.home+"/mine/mine", "mine"); w.link(w.home+"/mine", copy) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.ready()
			w.save()
			os.Rename(made.Folder, w.home+"/moved")
			swap(w, made.Folder)
			if err := w.copies.Remove(t.Context(), name); err == nil || !strings.Contains(err.Error(), "isn't the folder that we made") {
				t.Errorf("remove: %v", err)
			}
			if w.read(made.Folder+"/mine") != "mine" {
				t.Error("the file is gone")
			}
		})
	}
	t.Run("at the last moment", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		made := w.ready()
		w.save()
		w.copies.at = func(step string) {
			if step == "remove: move" {
				os.Rename(made.Folder, w.home+"/moved")
				w.write(made.Folder+"/mine", "mine")
			}
		}
		if err := w.copies.Remove(t.Context(), name); err == nil {
			t.Error("it removed something")
		}
		if w.read(made.Folder+"/mine") != "mine" {
			t.Error("the file is gone")
		}
	})
	t.Run("links in the copy", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		made := w.ready()
		w.write(w.home+"/mine/mine", "mine")
		w.link(w.home+"/mine", made.Folder+"/link")
		w.save()
		w.remove()
		if w.read(w.home+"/mine/mine") != "mine" {
			t.Error("it followed a link")
		}
	})
}

func TestRemovesWhatIsClosed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/node_modules/a/b/c", "x")
	w.write(w.home+"/closed", "x")
	os.Chmod(w.home+"/closed", 0o200)
	w.link(w.home+"/closed", made.Folder+"/node_modules/a/link")
	os.Chmod(made.Folder+"/node_modules/a/b", 0o500)
	os.Chmod(made.Folder+"/node_modules/a", 0)
	if runtime.GOOS == "darwin" {
		w.write(made.Folder+"/node_modules/locked/file", "x")
		if out, err := exec.Command("chflags", "-R", "uchg", made.Folder+"/node_modules/locked").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	w.save()
	os.Chmod(made.Folder+"/node_modules/a", 0o500) // a person did it again
	w.remove()
	w.gone()
	if info, _ := os.Stat(w.home + "/closed"); info.Mode().Perm() != 0o200 {
		t.Errorf("a file outside of the copy is now %v", info.Mode())
	}
}

// The list is our own file. Still, a damaged one must not lead us to other folders.
func TestADamagedList(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.save()
	path := w.copies.recordPath(name)
	good := w.read(path)
	w.write(w.home+"/precious/file", "x")
	for _, bad := range []string{
		"", "{", "null", "{}",
		strings.ReplaceAll(good, made.Folder, w.home+"/precious"),
		strings.ReplaceAll(good, `"APP-12-1"`, `"../../precious"`),
		strings.ReplaceAll(good, "agent/APP-12-1", "main"),
	} {
		if bad == good {
			t.Fatal("nothing is damaged")
		}
		w.write(path, bad)
		if err := w.copies.Remove(t.Context(), name); err == nil {
			t.Errorf("it believed %q", bad)
		}
		if _, err := w.copies.List(); err == nil {
			t.Errorf("the list says nothing about %q", bad)
		}
	}
	if !w.exists(w.home+"/precious/file") || !w.exists(made.Folder+"/README.md") {
		t.Error("something is gone")
	}
	w.write(path, good)
	w.remove()
}

func TestPrepareThatTimesOutCanStillBeSaved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.make()
	if err := w.copies.Prepare(t.Context(), name, "echo x > half; sleep 60", time.Second, nil, nil); err == nil {
		t.Fatal("it worked")
	}
	same(t, "files", w.save().Files, []string{"half"})
	w.remove()
	w.gone()
}

// With an old Git, the agent's impossible rule can't be switched off without the project's own ones. Then
// nothing is saved, instead of files in a wrong encoding.
func TestImpossibleEncodingBesideTheProjectsOwn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.project+"/.gitattributes", "*.txt working-tree-encoding=UTF-16LE\n")
	w.write(w.project+"/a.txt", "h\x00i\x00")
	w.commit("an encoding")
	w.remember()
	made := w.ready()
	w.write(made.Folder+"/a.txt", "y\x00o\x00")
	w.write(made.Folder+"/src/.gitattributes", "* working-tree-encoding=nonsense\n")
	w.write(made.Folder+"/src/new.go", "new")
	if _, err := w.copies.Save(t.Context(), name, gone(runID), nil); err != nil {
		if !strings.Contains(err.Error(), "failed to encode 'src/") || w.read(made.Folder+"/a.txt") != "y\x00o\x00" {
			t.Fatal(err)
		}
		return
	}
	if got := w.inCommit("a.txt"); got != "yo" {
		t.Errorf("%q", got)
	}
}

// A runner that was killed while it saved can leave our own rule. Then encodings that do exist would be ignored.
func TestOurOwnRuleDoesNotStay(t *testing.T) {
	t.Parallel()
	for _, others := range []string{"", "*.md text\n"} {
		w := newWorld(t)
		w.write(w.project+"/.gitattributes", "*.txt working-tree-encoding=UTF-16LE\n")
		w.commit("an encoding")
		w.remember()
		made := w.ready()
		w.write(made.Folder+"/a.txt", "y\x00o\x00")
		r, err := w.copies.open(t.Context(), name, false)
		if err != nil {
			t.Fatal(err)
		}
		rules := r.rulesFile()
		r.close()
		w.write(rules, ownRule+others)
		w.save()
		if got := w.inCommit("a.txt"); got != "yo" {
			t.Errorf("%q is saved in the wrong encoding", got)
		}
		if text, _ := os.ReadFile(rules); string(text) != others {
			t.Errorf("the rules are %q, not %q", text, others)
		}
	}
}

// These would make Git wait forever or give up, and nothing would be saved.
func TestTricksAgainstSaving(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		trick   func(w *world, copy string)
		removed []string
	}{
		"pipes in place of Git's files": {func(w *world, copy string) {
			os.Remove(copy + "/.gitignore")
			syscall.Mkfifo(copy+"/.gitignore", 0o600)
			syscall.Mkfifo(copy+"/src/.gitattributes", 0o600)
		}, []string{".gitignore", "src/.gitattributes"}},
		"impossible encoding":         {func(w *world, copy string) { w.write(copy+"/.gitattributes", "* working-tree-encoding=nonsense\n") }, nil},
		"a folder like our own files": {func(w *world, copy string) { w.write(copy+"/"+unfinished+"x/y/z", "x") }, nil},
		"closed at the top":           {func(w *world, copy string) { os.Chmod(copy, 0) }, nil},
		"folders for Git's files": {func(w *world, copy string) {
			os.Remove(copy + "/.gitignore")
			w.write(copy+"/.gitignore/x", "x")
			w.write(copy+"/.gitattributes/x", "x")
		}, nil},
		"links for Git's files": {func(w *world, copy string) {
			os.Remove(copy + "/.gitignore")
			w.link("/dev/zero", copy+"/.gitignore")
			w.link("/dev/zero", copy+"/.gitattributes")
		}, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.ready()
			w.write(made.Folder+"/work", "work")
			test.trick(w, made.Folder)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			result, err := w.copies.Save(ctx, name, gone(runID), nil)
			if err != nil {
				t.Fatal(err)
			}
			same(t, "removed", result.Removed, test.removed)
			if w.inCommit("work") != "work" {
				t.Error("the work isn't saved")
			}
			w.remove()
			w.gone()
		})
	}
}

func TestAProjectWithoutFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.gitIn(w.project, "rm", "-rq", ".")
	w.gitIn(w.project, "commit", "-qm", "empty")
	w.remember()
	w.ready()
	if result := w.save(); result.Commit != "" {
		t.Errorf("saved %+v", result)
	}
	w.remove()
	w.gone()
}

// A leftover of ours must not stay in a copy that is prepared again.
func TestPrepareRemovesUnfinishedFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.make()
	w.write(made.Folder+"/src/"+unfinished+"1", "half")
	w.write(made.Folder+"/"+unfinished+"2/x", "half")
	if err := w.copies.Prepare(t.Context(), name, "", time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	if w.exists(made.Folder+"/src/"+unfinished+"1") || w.exists(made.Folder+"/"+unfinished+"2") {
		t.Error("it is still there")
	}
}

// New files that only the agent's own rules hide aren't in the commit. The result has to say so,
// because later the copy is deleted.
func TestNamesFilesThatNewRulesHide(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		change func(w *world, copy string)
		hidden []string
	}{
		"a new rule at the top": {func(w *world, copy string) {
			w.write(copy+"/.gitignore", "node_modules/\n*.log\n/build/\nsecret*\n")
			w.write(copy+"/build/out/a", "a")
			w.write(copy+"/src/secret plan", "x")
		}, []string{"build/out/a", "src/secret plan"}},
		"a file that hides itself": {func(w *world, copy string) {
			w.write(copy+"/new/.gitignore", "*\n")
			w.write(copy+"/new/deep/a", "a")
		}, []string{"new/.gitignore", "new/deep/a"}},
		"hidden before, too": {func(w *world, copy string) {
			w.write(copy+"/.gitignore", "*\n")
			w.write(copy+"/a.log", "x")
			w.write(copy+"/node_modules/x/a", "x")
		}, nil},
		"made visible": {func(w *world, copy string) {
			w.write(copy+"/.gitignore", "")
			w.write(copy+"/a.log", "x")
		}, nil},
		"the rules are gone": {func(w *world, copy string) {
			os.Remove(copy + "/.gitignore")
			w.write(copy+"/a.log", "x")
		}, nil},
		"from the prepare command": {func(w *world, copy string) { w.write(copy+"/.venv/lib/x", "x") }, nil},
		"odd names": {func(w *world, copy string) {
			w.write(copy+"/x/.gitignore", "*\n")
			w.write(copy+"/x/new\nline", "x")
			w.write(copy+"/x/-rf", "x")
			w.write(copy+"/x/!a", "x")
		}, []string{"x/.gitignore", "x/new\nline", "x/-rf", "x/!a"}},
		"an ignored link": {func(w *world, copy string) {
			w.write(copy+"/x/.gitignore", "*\n")
			w.link("/etc", copy+"/x/link")
		}, []string{"x/.gitignore", "x/link"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "a new rule at the top", "from the prepare command", "the rules are gone")
			w := newWorld(t)
			made := w.make()
			if err := w.copies.Prepare(t.Context(), name, `mkdir .venv; echo "*" > .venv/.gitignore`, time.Minute, nil, nil); err != nil {
				t.Fatal(err)
			}
			test.change(w, made.Folder)
			result := w.save()
			same(t, "hidden", result.Hidden, test.hidden)
			if result.HiddenCount != len(test.hidden) {
				t.Errorf("it counted %d", result.HiddenCount)
			}
			for _, name := range test.hidden {
				if slices.Contains(w.committed(), name) {
					t.Errorf("%q is in the commit", name)
				}
			}
			if list, err := w.copies.List(); err != nil || list[0].Result.HiddenCount != len(test.hidden) {
				t.Errorf("the list forgot it: %v", err)
			}
			w.remove()
			w.gone()
		})
	}
	t.Run("very many", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		made := w.ready()
		w.write(made.Folder+"/new/.gitignore", "*\n")
		for i := range 499 {
			w.write(fmt.Sprintf("%s/new/%d", made.Folder, i), "x")
		}
		if result := w.save(); result.HiddenCount != 500 || len(result.Hidden) != 100 || result.Commit != "" {
			t.Errorf("counted %d and named %d", result.HiddenCount, len(result.Hidden))
		}
	})
	t.Run("without preparing", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.make()
		if err := w.copies.Prepare(t.Context(), name, "echo '*' > src/.gitignore; echo x > src/new; echo x > a.log; false", time.Minute, nil, nil); err == nil {
			t.Fatal("it worked")
		}
		same(t, "hidden", w.save().Hidden, []string{"src/.gitignore", "src/new"})
	})
}

// A program of the agent that still works could change files while we save them.
func TestSaveNeedsProofThatNobodyWorksThere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "x")
	for what, proof := range map[string]process.Gone{"none": {}, "about another run": gone("another")} {
		if _, err := w.copies.Save(t.Context(), name, proof, nil); !errors.Is(err, ErrMayWork) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if w.exists(made.Folder + "/.git") {
		t.Error("it touched the copy")
	}
	saved := w.save()
	// The result is there also later, when the run's own folder is gone and nothing can be proved.
	if again, err := w.copies.Save(t.Context(), name, process.Gone{}, nil); err != nil || again.Commit != saved.Commit {
		t.Errorf("a second time: %+v, %v", again, err)
	}
	order := w.order()
	order.Run, order.RunID = 2, ""
	if _, err := w.copies.Make(t.Context(), order); err == nil {
		t.Error("it made a copy that nobody could ever save")
	}
}
