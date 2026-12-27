package codex

import (
	"fmt"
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

func TestEnrollmentRejectsSystemSettings(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "etc")
	c := Tool{system: dir, Find: func(string) (string, error) {
		t.Fatal("looked for Codex before checking the computer's settings")
		return "", nil
	}}
	if err := checkSystemSettings(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := checkSystemSettings(dir); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "rules")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, file} {
		c.system = path
		if _, err := c.Program(t.Context()); err == nil {
			t.Fatal("accepted system settings or an unreadable directory")
		}
	}
}

func TestEnrollmentChecksBeforeReadingAccount(t *testing.T) {
	const home = "/private/runner/sign-in"
	const agent = "workbench_runner/0.180.0 (Mac OS 27.2.0; arm64) unknown"
	id := strings.Repeat("b", 64)
	for name, test := range map[string]struct {
		agent, folder string
		allowed       bool
	}{
		"supported":        {agent, home, true},
		"newer":            {"workbench_runner/0.181.0 (pretend)", home, true},
		"too old":          {"workbench_runner/0.179.0 (pretend)", home, false},
		"missing version":  {"", home, false},
		"missing folder":   {agent, "", false},
		"different folder": {agent, "/somewhere/else", false},
	} {
		t.Run(name, func(t *testing.T) {
			replies := fmt.Sprintf("{\"id\":%d,\"result\":{\"userAgent\":%q,\"codexHome\":%q}}\n", hello, test.agent, test.folder)
			replies += fmt.Sprintf("{\"id\":%d,\"result\":{\"account\":{\"type\":\"chatgpt\",\"email\":\"ana@example.test\"},\"requiresOpenaiAuth\":true}}\n", signIn)
			var sent strings.Builder
			got := readAccount(&sent, strings.NewReader(replies), home, id)
			want := ""
			if test.allowed {
				want = accountMark(id, "ana@example.test")
			}
			if got != want || strings.Contains(sent.String(), "account/read") != test.allowed {
				t.Fatal("unexpected account check")
			}
		})
	}
}
