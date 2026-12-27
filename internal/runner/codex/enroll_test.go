package codex

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOneLoginPerTicket(t *testing.T) {
	root := t.TempDir()
	id := strings.Repeat("a", 64)
	path := filepath.Join(root, "pending", id)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, "auth.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", "../outside", strings.Repeat("b", 64)} {
		if claimLogin(root, wrong, "run") == nil {
			t.Fatalf("accepted %q", wrong)
		}
	}
	for _, bad := range []string{".", "..", "pending", "../elsewhere", "/absolute"} {
		if claimLogin(root, id, bad) == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	var winners atomic.Int32
	var group sync.WaitGroup
	for _, run := range []string{"one", "two"} {
		group.Go(func() {
			if claimLogin(root, id, run) == nil {
				winners.Add(1)
			}
		})
	}
	group.Wait()
	if winners.Load() != 1 {
		t.Fatal(winners.Load())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("login can be reused")
	}
}
func TestLoginRefusesSharedFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "auth.json")
	if err := os.Symlink("elsewhere", file); err != nil {
		t.Fatal(err)
	}
	if privateLogin(root) {
		t.Fatal("accepted link")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if privateLogin(root) {
		t.Fatal("accepted readable file")
	}
}
func TestReservationLifetime(t *testing.T) {
	root := t.TempDir()
	id := strings.Repeat("a", 64)
	path := filepath.Join(root, "pending", id)
	create := func() {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]string{"auth.json": "{}", "ticket": id} {
			if err := os.WriteFile(filepath.Join(path, k), []byte(v), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	create()
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if claimLogin(root, id, "run") == nil {
		t.Fatal("claimed expired login")
	}
	if err := ClearPending(root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("left expired login")
	}
	create()
	if err := ClearPending(root, false); err != nil {
		t.Fatal(err)
	}
	if err := CancelPending(root, id); err != nil {
		t.Fatal(err)
	}
	if err := CancelPending(root, id); err == nil {
		t.Fatal("cancelled twice")
	}
	create()
	if err := ClearPending(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("left unused login")
	}
}
