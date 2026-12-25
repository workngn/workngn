//go:build !windows

package copies

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/process"
)

// Everything happens in temporary folders, with a home folder of its own. So no test can read or
// change the real settings of the person who runs it.
func TestMain(m *testing.M) {
	if os.Getenv(helperOrder) != "" {
		helper()
		return
	}
	home, err := os.MkdirTemp("", "copies-home-")
	if err != nil {
		panic(err)
	}
	for _, setting := range os.Environ() {
		name, _, _ := strings.Cut(setting, "=")
		if strings.HasPrefix(name, "GIT_") || strings.HasPrefix(name, "XDG_") {
			os.Unsetenv(name)
		}
	}
	// On macOS, /usr/bin/git looks for the real one each time. Going there directly is much faster.
	if folder, err := exec.Command("git", "--exec-path").Output(); err == nil {
		bin := filepath.Join(strings.TrimSpace(string(folder)), "../../bin")
		if _, err := os.Stat(bin + "/git"); err == nil {
			os.Setenv("PATH", filepath.Clean(bin)+":"+os.Getenv("PATH"))
		}
	}
	os.Setenv("HOME", home)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// However this is started, only a few tests run at once. Each of them starts many programs, and a
	// computer has only so many places for them.
	flag.Parse()
	if tests := flag.Lookup("test.parallel"); tests.Value.(flag.Getter).Get().(int) > 4 {
		tests.Value.Set("4")
	}
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// world is one person's computer: a home folder, a project in it, and our copies.
type world struct {
	*testing.T
	root, home, project, runs, settings string
	copies                              *Copies
	before                              map[string]string
}

// newWorld makes a project with a few files. At the end of the test, the project must look exactly
// as it did after the last call of remember, and no trap may have run.
func newWorld(t *testing.T) *world {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &world{T: t, root: root, home: root + "/home", project: root + "/home/code/web-app", runs: root + "/home/workbench-runs", settings: root + "/home/settings"}
	w.mkdir(w.project)
	w.write(w.home+"/.gitconfig", "[user]\n\tname = Sam Example\n\temail = sam@example.com\n[gc]\n\tauto = 0\n[maintenance]\n\tauto = false\n[core]\n\tfsync = none\n[init]\n\tdefaultBranch = main\n")
	w.gitIn(w.project, "init", "-q")
	w.write(w.project+"/README.md", "# Web app\n")
	w.write(w.project+"/src/login.go", "package login\n")
	w.write(w.project+"/src/old.go", "package login // old\n")
	w.write(w.project+"/.gitignore", "node_modules/\n*.log\n")
	w.commit("first")
	w.copies = w.open()
	w.remember()
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		w.unchanged()
		if w.exists(w.trapped()) {
			t.Errorf("a trap ran: %s", w.read(w.trapped()))
		}
	})
	return w
}

func (w *world) open() *Copies {
	w.Helper()
	copies, err := New(w.runs, w.settings)
	if err != nil {
		w.Fatal(err)
	}
	copies.env = append(copies.env, "HOME="+w.home)
	return copies
}

func (w *world) order() Order {
	return Order{Project: w.project, From: "main", Ticket: "APP-12", Run: 1, RunID: runID}
}

const (
	name  = "APP-12-1"
	runID = "copies-test"
)

// gone proves that no program of our run works. It never had any, so this looks at none and ends none.
func gone(id string) process.Gone {
	folder, err := os.MkdirTemp("", "gone-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(folder)
	proof, err := process.CheckGone(filepath.Join(folder, "processes.json"), id)
	if err != nil {
		panic(err)
	}
	return proof
}

func (w *world) make() Copy {
	w.Helper()
	made, err := w.copies.Make(w.Context(), w.order())
	if err != nil {
		w.Fatalf("make: %v", err)
	}
	return made
}

// ready makes a copy that an agent could work in.
func (w *world) ready() Copy {
	w.Helper()
	made := w.make()
	if err := w.copies.Prepare(w.Context(), made.Name, "", time.Minute, nil, nil); err != nil {
		w.Fatalf("prepare: %v", err)
	}
	return made
}

func (w *world) save() Result {
	w.Helper()
	result, err := w.copies.Save(w.Context(), name, gone(runID), nil)
	if err != nil {
		w.Fatalf("save: %v", err)
	}
	return result
}

func (w *world) remove() {
	w.Helper()
	if err := w.copies.Remove(w.Context(), name); err != nil {
		w.Fatalf("remove: %v", err)
	}
}

// refused says that no copy may come out, for a reason that names every part.
func (w *world) refused(order Order, parts ...string) {
	w.Helper()
	_, err := w.copies.Make(w.Context(), order)
	if err == nil {
		w.Fatal("it made a copy")
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			w.Errorf("the reason doesn't say %q: %v", part, err)
		}
	}
	if list, err := w.copies.List(); err != nil || len(list) != 0 {
		w.Errorf("the list has %v, %v", list, err)
	}
	if entries, _ := os.ReadDir(w.runs); len(entries) != 0 {
		w.Errorf("something is left in the runs folder: %v", entries)
	}
}

// gitIn runs Git as the person would, with all of their settings.
func (w *world) gitIn(folder string, args ...string) string {
	w.Helper()
	out, err := w.tryGit(folder, args...)
	if err != nil {
		w.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSuffix(out, "\n")
}

func (w *world) tryGit(folder string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = folder
	cmd.Env = append(os.Environ(), "HOME="+w.home, "GIT_OPTIONAL_LOCKS=0", "GIT_TRACE2_EVENT=0")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (w *world) commit(text string) {
	w.Helper()
	w.gitIn(w.project, "add", "-A")
	w.gitIn(w.project, "commit", "-qm", text)
}

func (w *world) mkdir(path string) {
	w.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		w.Fatal(err)
	}
}

func (w *world) write(path, text string) {
	w.Helper()
	w.mkdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		w.Fatal(err)
	}
}

func (w *world) script(path, text string) {
	w.Helper()
	w.write(path, "#!/bin/sh\n"+text+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		w.Fatal(err)
	}
}

func (w *world) link(target, path string) {
	w.Helper()
	w.mkdir(filepath.Dir(path))
	if err := os.Symlink(target, path); err != nil {
		w.Fatal(err)
	}
}

func (w *world) read(path string) string {
	w.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		w.Fatal(err)
	}
	return string(text)
}

func (w *world) exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// inCommit reads a file from the agent's branch.
func (w *world) inCommit(path string) string {
	w.Helper()
	return w.gitIn(w.project, "show", "agent/"+name+":"+path)
}

func (w *world) committed() []string {
	w.Helper()
	return strings.Split(strings.TrimSuffix(w.gitIn(w.project, "ls-tree", "-r", "-z", "--name-only", "agent/"+name), "\x00"), "\x00")
}

func (w *world) trapped() string { return w.root + "/trapped" }

// trap is a program that must never run. It leaves a mark, and passes on what it gets, as a filter
// would.
func (w *world) trap() string {
	w.Helper()
	path := w.root + "/trap.sh"
	w.script(path, "echo \"$0 $*\" >> '"+w.trapped()+"'\ncat")
	return path
}

func (w *world) remember() { w.before = w.picture() }

func (w *world) unchanged() {
	w.Helper()
	after := w.picture()
	paths := slices.Collect(maps.Keys(w.before))
	paths = slices.AppendSeq(paths, maps.Keys(after))
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		if w.before[path] != after[path] {
			w.Errorf("the person's folder changed: %s\nbefore: %s\nafter:  %s", path, w.before[path], after[path])
		}
	}
}

// picture describes every file of the project, and of Git's data in it. It leaves out only what a
// run may add there: objects, its own branch, and Git's note about the copy.
func (w *world) picture() map[string]string {
	w.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(w.project, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		short, _ := filepath.Rel(w.project, path)
		for _, ours := range []string{".git/objects", ".git/worktrees", ".git/refs/heads/agent", ".git/logs/refs/heads/agent", ".git/lfs"} {
			if short == ours {
				return fs.SkipDir
			}
		}
		if entry.IsDir() {
			files[short] = "folder"
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		content := ""
		if info.Mode().IsRegular() {
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			content = fmt.Sprintf("%x", sha256.Sum256(text))
		} else if info.Mode()&fs.ModeSymlink != 0 {
			content, _ = os.Readlink(path)
		}
		files[short] = fmt.Sprint(info.Mode(), info.Size(), info.ModTime().UnixNano(), content)
		return nil
	})
	if err != nil {
		w.Fatal(err)
	}
	return files
}

// gone checks that nothing of the run is left but its branch.
func (w *world) gone() {
	w.Helper()
	if entries, _ := os.ReadDir(w.runs); len(entries) != 0 {
		w.Errorf("left in the runs folder: %v", entries)
	}
	if list := w.gitIn(w.project, "worktree", "list", "--porcelain"); strings.Count(list, "worktree ") != 1 {
		w.Errorf("Git still knows a copy:\n%s", list)
	}
	if list, err := w.copies.List(); err != nil || len(list) != 0 {
		w.Errorf("the list has %v, %v", list, err)
	}
	filepath.WalkDir(w.settings, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			w.Errorf("left in the settings: %s", path)
		}
		return nil
	})
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func contains(t *testing.T, buffer *bytes.Buffer, part string) {
	t.Helper()
	if !strings.Contains(buffer.String(), part) {
		t.Errorf("no %q in %q", part, buffer.String())
	}
}

// A normal run takes the most likely and the most dangerous cases. The others only repeat them with
// rarer names, places and numbers. Before a release, all of them run:
//
//	WORKBENCH_LONG_TESTS=1 go test ./internal/runner/copies
var longTests = os.Getenv("WORKBENCH_LONG_TESTS") != ""

func long(t *testing.T) {
	t.Helper()
	if !longTests {
		t.Skip("long. Set WORKBENCH_LONG_TESTS=1 to run it")
	}
}

// often skips a case that isn't among those for a normal run.
func often(t *testing.T, what string, cases ...string) {
	t.Helper()
	if !slices.Contains(cases, what) {
		long(t)
	}
}
