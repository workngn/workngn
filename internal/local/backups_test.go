//go:build !windows

package local

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func (h home) list() []Backup { return (&Place{Folder: h.folder}).Backups() }

// What a person saves stays, whatever Workngn saves and deletes by itself.
func TestABackupOfOnesOwnStays(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	h.expect("save", 0, "Why:saved", asBefore)
	mine := h.list()[0]
	for range 4 {
		h.expect("save", 0)
	}
	h.expect("write", 0)
	for range kept + 2 {
		h.open("start", mine.Name, 0, asBefore)
	}
	h.expect("newer", 0, updated)
	count := map[string]int{}
	for _, one := range h.list() {
		count[one.Why]++
		if !one.Opens || one.Newer {
			t.Errorf("%+v", one)
		}
	}
	if count["saved"] != 5 || count["opening"] != kept+2 || count["update"] != 1 {
		t.Error(count)
	}
	h.open("newer", mine.Name, 0, updated) // from the version before
	h.expect("save", 0)
	if from, err := os.ReadFile(mine.Path); err != nil || int64(len(from)) != mine.Size {
		t.Error("the first one has changed", err)
	}
}

// A file whose content is gone from the disk is in no backup, and whoever saves or chooses one has to know that.
func TestABackupSaysWhichFilesWereMissing(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	h.expect("save", 0, "Files:2 Missing:0")
	uploads, _ := filepath.Glob(filepath.Join(h.folder, "files", "*-*"))
	if err := os.Remove(uploads[0]); err != nil {
		t.Fatal(err)
	}
	h.expect("save", 0, "Files:1 Missing:1")
	h.expect("newer", 0, updated)
	count := map[string]int{}
	for _, one := range h.list() {
		count[fmt.Sprint(one.Why, one.Files, one.Missing)]++
	}
	if len(count) != 3 || count["saved2 0"] != 1 || count["saved1 1"] != 1 || count["update1 1"] != 1 {
		t.Error(count)
	}
}

func TestSavingABackupThatFails(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	nothing := func(why string) {
		t.Helper()
		if left, _ := filepath.Glob(filepath.Join(h.folder, "backups", "*")); len(left) != 0 {
			t.Errorf("%s: %v is left", why, left)
		}
	}
	h.expect("save-full", 1, "MB are missing", asBefore)
	nothing("no space")

	for _, moment := range []time.Duration{100, 200, 300, 400, 500} {
		program, _ := h.begin("save")
		time.Sleep(moment * time.Millisecond)
		program.Process.Signal(syscall.SIGKILL)
		program.Wait()
		h.expect("start", 0, asBefore)
		if halves, _ := filepath.Glob(filepath.Join(h.folder, "backups", "half-*")); len(halves) != 0 {
			t.Errorf("after %d ms: %v is left", moment, halves)
		}
	}
	for _, one := range h.list() {
		h.open("start", one.Name, 0, asBefore)
	}
}

// One that doesn't open is listed too. Otherwise somebody would rely on a backup that they don't have.
func TestTheListSaysWhatDoesNotOpen(t *testing.T) {
	t.Parallel()
	h, week := wentBack(t)
	path := filepath.Join(h.folder, "backups", saved+"20261201-120000.000000.tar")
	if err := os.WriteFile(path, []byte("nothing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.folder, "backups", unused+beforeUpdate+"1.tar"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	found := map[string]Backup{}
	for _, one := range h.list() {
		found[one.Name] = one
	}
	if len(found) != 3 || found[week].Opens || !found[week].Newer || found[filepath.Base(path)].Opens || found[filepath.Base(path)].Newer {
		t.Errorf("%+v", found)
	}
	for name, one := range found {
		if strings.HasPrefix(name, beforeUpdate) && !one.Opens {
			t.Errorf("%+v", one)
		}
	}
}
