package journal

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A real disk of 20 MB, which only this test uses.
func TestARealFullDisk(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	disk, image := root+"/disk", root+"/disk.dmg"
	os.Mkdir(disk, 0o700)
	for _, args := range [][]string{
		{"create", "-quiet", "-size", "20m", "-fs", "HFS+", "-volname", "journal-test", image},
		{"attach", "-quiet", "-nobrowse", "-mountpoint", disk, image},
	} {
		if out, err := exec.Command("hdiutil", args...).CombinedOutput(); err != nil {
			t.Skipf("no small disk: %v %s", err, out)
		}
	}
	t.Cleanup(func() {
		for range 20 {
			if exec.Command("hdiutil", "detach", "-quiet", "-force", disk).Run() == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Error("the small disk is still connected")
	})
	folder := disk + "/logs"
	j, err := Open(folder, run)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	add(t, j, `{"n":"one"}`, 1)
	full, err := os.Create(disk + "/full")
	if err != nil {
		t.Fatal(err)
	}
	for size := 1 << 20; size > 0; {
		if _, err := full.Write(make([]byte, size)); errors.Is(err, syscall.ENOSPC) {
			size /= 2
		} else if err != nil {
			t.Fatal(err)
		}
	}
	full.Close()
	// The last block of the log may still have room for a few small ones.
	event := `{"text":"` + strings.Repeat("x", 30_000) + `"}`
	for range 3 {
		if _, err := j.Append([]byte(event)); !errors.Is(err, ErrDiskFull) {
			t.Fatalf("append: %v", err)
		}
	}
	if s := j.State(); s.Missing != 3 || !errors.Is(s.Problem, ErrDiskFull) {
		t.Errorf("state: %+v", s)
	}
	same(t, "what is there can still be sent", list(t, j), []string{`{"n":"one"}`})
	if err := j.Confirmed(1); err != nil && !errors.Is(err, ErrDiskFull) {
		t.Errorf("confirmed: %v", err)
	}
	if s := j.State(); s.Confirmed != 1 {
		t.Errorf("state: %+v", s)
	}
	if err := os.Remove(disk + "/full"); err != nil {
		t.Fatal(err)
	}
	add(t, j, event, 3)
	close(t, j)
	if j, err = Open(folder, run); err != nil {
		t.Fatal(err)
	}
	got := list(t, j)
	if len(got) != 3 || !isNote(got[1]) || !strings.Contains(got[1], "3 events") || got[2] != event || j.State().Confirmed != 1 {
		t.Errorf("events: %.300q", got)
	}
}
