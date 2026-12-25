package copies

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// smallDisk connects a real disk of 40 MB, which only this test uses.
func (w *world) smallDisk(where string) {
	w.Helper()
	w.mkdir(where)
	image := w.root + "/disk.dmg"
	for _, args := range [][]string{
		{"create", "-quiet", "-size", "40m", "-fs", "APFS", "-volname", "copies-test", image},
		{"attach", "-quiet", "-nobrowse", "-mountpoint", where, image},
	} {
		if out, err := exec.Command("hdiutil", args...).CombinedOutput(); err != nil {
			w.Skipf("no small disk: %v %s", err, out)
		}
	}
	w.Cleanup(func() {
		for range 20 {
			if exec.Command("hdiutil", "detach", "-quiet", "-force", where).Run() == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		w.Error("the small disk is still connected")
	})
}

// fill leaves no room on a disk.
func (w *world) fill(path string) {
	w.Helper()
	file, err := os.Create(path)
	if err != nil {
		w.Fatal(err)
	}
	defer file.Close()
	for size := 1 << 20; size > 0; {
		if _, err := file.Write(make([]byte, size)); errors.Is(err, syscall.ENOSPC) {
			size /= 2
		} else if err != nil {
			w.Fatal(err)
		}
	}
}

func TestFullDisk(t *testing.T) {
	t.Parallel()
	t.Run("the copy doesn't fit", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.write(w.project+"/large", strings.Repeat("0123456789", 6_000_000))
		w.commit("large")
		w.remember()
		w.smallDisk(w.runs + "/disk")
		w.runs += "/disk/runs"
		w.copies = w.open()
		if _, err := w.copies.Make(t.Context(), w.order()); !errors.Is(err, ErrDiskFull) {
			t.Errorf("make: %v", err)
		}
		w.gone()
		if w.gitIn(w.project, "branch", "--list", "agent/*") != "" {
			t.Error("a branch is left")
		}
	})
	t.Run("the commit doesn't fit", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		disk := w.root + "/disk"
		w.smallDisk(disk)
		w.gitIn(w.home, "clone", "-q", w.project, disk+"/web-app")
		w.project = disk + "/web-app"
		w.remember()
		made := w.ready()
		w.write(made.Folder+"/work", strings.Repeat("work", 100_000))
		w.fill(disk + "/full")
		if _, err := w.copies.Save(t.Context(), name, gone(runID), nil); !errors.Is(err, ErrDiskFull) {
			t.Errorf("save: %v", err)
		}
		if len(w.read(made.Folder+"/work")) != 400_000 {
			t.Error("the work is gone")
		}
		os.Remove(disk + "/full")
		same(t, "files", w.save().Files, []string{"work"})
		w.remove()
		w.unchanged()
		w.project = w.home + "/code/web-app" // this disk goes away before the last look
		w.remember()
	})
}

// macOS has a second set of rights beside the usual ones.
func TestAccessLists(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/src/.git/config", "[core]\n\tfsmonitor = "+w.trap()+"\n")
	w.write(made.Folder+"/work", "work")
	w.write(made.Folder+"/node_modules/a", "a")
	outside := w.home + "/closed"
	w.write(outside, "x")
	w.link(outside, made.Folder+"/node_modules/link")
	for _, path := range []string{"/src/.git/config", "/src/.git", "/src", "/work", "/node_modules/a", "/node_modules"} {
		if out, err := exec.Command("chmod", "+a", "everyone deny read,write,delete,delete_child,list,search,add_file,writeattr", made.Folder+path).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	if out, err := exec.Command("chmod", "+a", "everyone deny read", outside).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	result := w.save()
	if out, err := exec.Command("chmod", "+a", "everyone deny delete_child,list", made.Folder+"/node_modules").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	same(t, "files", result.Files, []string{"work"})
	same(t, "removed", result.Removed, []string{"src/.git"})
	w.remove()
	w.gone()
	if list, err := exec.Command("ls", "-le", outside).Output(); err != nil || !strings.Contains(string(list), "deny read") {
		t.Errorf("a file outside of the copy lost its rights: %s, %v", list, err)
	}
}
