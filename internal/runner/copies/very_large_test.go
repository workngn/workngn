//go:build !windows

package copies

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCopyGitStarts(t *testing.T) {
	small := measureCopy(t, 6, 2, 1, 0)
	big := measureCopy(t, 600, 400, 900, 200)
	if small != big {
		t.Errorf("Git starts for make, prepare, save, changes grew from %v to %v", small, big)
	}
}

func TestVeryLargeCopy(t *testing.T) {
	long(t)
	for _, files := range []int{60, 6000, 60000} {
		t.Run(fmt.Sprint(files), func(t *testing.T) {
			measureCopy(t, files, 40000, 900, 200)
		})
	}
}

// Add to the four files and one commit of newWorld. Import the history and
// branch tips together so setting up the test doesn't take thousands of starts.
func growProject(w *world, files, commits, branches, old int) {
	var input strings.Builder
	for i := 1; i < commits; i++ {
		fmt.Fprintf(&input, "commit refs/heads/main\ncommitter Sam <sam@example.com> %d +0000\ndata 1\nx\n", 1700000000+i)
		if i == 1 {
			input.WriteString("from refs/heads/main^0\n")
			for n := 4; n < files; n++ {
				fmt.Fprintf(&input, "M 100644 inline src/%d/file%d\ndata 8\n%08d\n", n/100, n, n)
			}
		}
	}
	for i := 1; i < branches; i++ {
		prefix := "topic-"
		if i <= old {
			prefix = "agent/APP-12-"
		}
		fmt.Fprintf(&input, "reset refs/heads/%s%d\nfrom refs/heads/main\n", prefix, i)
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir, cmd.Stdin = w.project, strings.NewReader(input.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		w.Fatalf("import: %v %s", err, out)
	}
	w.gitIn(w.project, "read-tree", "-mu", "HEAD")
	w.gitIn(w.project, "config", "status.showUntrackedFiles", "all")
	if count := w.gitIn(w.project, "rev-list", "--count", "HEAD"); count != fmt.Sprint(commits) {
		w.Fatalf("got %s commits, want %d", count, commits)
	}
	if count := strings.Count(w.gitIn(w.project, "for-each-ref", "refs/heads"), "\n") + 1; count != branches {
		w.Fatalf("got %d branches, want %d", count, branches)
	}
	w.remember()
}

func measureCopy(t *testing.T, files, commits, branches, old int) (starts [4]int) {
	w := newWorld(t)
	growProject(w, files, commits, branches, old)
	// A sparse file gives the folder its full logical size. Keep it out of
	// world's before/after snapshots, which read every byte into memory.
	cache := w.project + "/cache"
	w.write(cache+"/data", "")
	t.Cleanup(func() { os.RemoveAll(cache) })
	if err := os.Truncate(cache+"/data", 2<<30); err != nil {
		t.Fatal(err)
	}
	w.copies.git = w.root + "/count"
	w.script(w.copies.git, fmt.Sprintf(`echo "$*" >> '%[1]s/calls'
if [ "$1" = status ]; then
  git "$@" > '%[1]s/status' || exit 1
  cat '%[1]s/status'
  exit
fi
exec git "$@"`, w.root))
	var elapsed [4]time.Duration
	var total int
	step := func(i int, start time.Time) {
		elapsed[i] = time.Since(start)
		n := strings.Count(w.read(w.root+"/calls"), "\n")
		starts[i], total = n-total, n
	}
	start := time.Now()
	made := w.make()
	step(0, start)
	if made.Name != fmt.Sprintf("APP-12-%d", old+1) || !made.Uncommitted || w.exists(made.Folder+"/cache") {
		t.Fatal("wrong branch or untracked folder handling")
	}
	if got := w.read(w.root + "/status"); got != "?? cache/\n" {
		t.Errorf("Git listed files inside the untracked folder: %q", got)
	}
	if n := strings.Count(w.read(w.root+"/calls"), "ls-files -z\n"); n != 1 {
		t.Errorf("listed the same index %d times", n)
	}
	room, err := exec.Command("du", "-sk", made.Folder).Output()
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if err := w.copies.Prepare(t.Context(), made.Name, "", 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	step(1, start)
	w.write(made.Folder+"/README.md", "changed\n")
	proof := gone(runID)
	var scanned, size int64
	start = time.Now()
	result, err := w.copies.Save(t.Context(), made.Name, proof, func(r io.Reader) (bool, error) {
		n, err := io.Copy(io.Discard, r)
		if _, ok := r.(*os.File); ok {
			scanned++
			size += n
		}
		return false, err
	})
	if err != nil {
		t.Fatal(err)
	}
	step(2, start)
	if scanned != 1 || size != 8 {
		t.Errorf("checked %d files, %d bytes for secrets", scanned, size)
	}
	made.Result = result
	start = time.Now()
	changes, err := w.copies.OpenChanges(t.Context(), made)
	if err != nil {
		t.Fatal(err)
	}
	changes.Close()
	step(3, start)
	if len(changes.Files) != 1 || changes.Files[0].Name != "README.md" {
		t.Fatal("expected only README.md to change")
	}
	if strings.Count(w.gitIn(w.project, "ls-tree", "-rz", "--name-only", made.Branch), "\x00") != files {
		t.Fatal("wrong file count")
	}
	t.Logf("%d files: make, prepare, save, changes %v; Git %v; copy %s KiB", files, elapsed, starts, strings.Fields(string(room))[0])
	return starts
}

func TestUnchangedFileMemory(t *testing.T) {
	w := newWorld(t)
	w.write(w.project+"/src/big", strings.Repeat("a", 8<<20))
	w.commit("large file")
	w.remember()
	made := w.make()
	r, err := w.copies.open(t.Context(), made.Name, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	files, err := r.filesOf(r.Common, r.Start)
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if !r.isUnchanged("src", files) {
		t.Fatal("unchanged folder looks different")
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used >= 8<<20 {
		t.Errorf("checking an unchanged 8 MiB file allocated %d bytes", used)
	}
}
