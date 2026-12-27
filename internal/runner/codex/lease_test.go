//go:build darwin || linux

package codex

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type leaseFolders struct {
	root, generation, profile, home, session string
}

func leaseExample(t *testing.T) leaseFolders {
	t.Helper()
	root, id := aFolder(t), strings.Repeat("a", 64)
	dir := filepath.Join(root, "profiles", id)
	f := leaseFolders{root, id, dir, filepath.Join(dir, "home"), filepath.Join(root, "one")}
	writeFile(t, filepath.Join(f.home, "auth.json"), "{}") // empty stand-in, no credentials
	writeFile(t, filepath.Join(dir, "connection"), strings.Repeat("d", 64))
	writeFile(t, filepath.Join(dir, "generation"), id)
	if err := os.Link(filepath.Join(dir, "generation"), filepath.Join(root, "profiles", "current")); err != nil {
		t.Fatal(err)
	}
	for _, run := range []string{"one", "two"} {
		base := filepath.Join(root, run)
		writeFile(t, filepath.Join(base, "ticket"), strings.Repeat("b", 64))
		writeFile(t, filepath.Join(base, "account"), strings.Repeat("c", 64))
		writeFile(t, filepath.Join(base, "profile"), id)
	}
	return f
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected file or folder")
	}
}

func TestProfileLease(t *testing.T) {
	t.Parallel()
	f := leaseExample(t)
	credential := filepath.Join(f.home, "auth.json")
	before, err := os.Lstat(credential)
	if err != nil {
		t.Fatal(err)
	}
	roll := filepath.Join("sessions", "2026", "12", "31", "one.jsonl")
	writeFile(t, filepath.Join(f.session, roll), "previous")
	home, release, err := borrowProfile(f.root, f.generation, f.session)
	if err != nil || home != f.home {
		t.Fatalf("first borrow: %v", err)
	}
	absent(t, filepath.Join(f.session, "sessions"))
	for _, marker := range []string{"ticket", "profile", "account"} {
		absent(t, filepath.Join(home, marker))
		if _, err := os.Lstat(filepath.Join(f.session, marker)); err != nil {
			t.Fatal("ticket marker moved")
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, roll)); err != nil || string(data) != "previous" {
		t.Fatal("the ticket lost its earlier work")
	}
	writeFile(t, filepath.Join(home, roll), "continued")
	writeFile(t, filepath.Join(home, "config.toml"), "settings")
	writeFile(t, filepath.Join(home, "state.sqlite"), "state")
	writeFile(t, filepath.Join(home, "logs", "one"), "log")
	if err := os.Symlink(filepath.Join(f.root, "two"), filepath.Join(home, "cache")); err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(f.session, roll)); err != nil || string(data) != "continued" {
		t.Fatal("session did not return to the first ticket")
	}
	after, err := os.Lstat(credential)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("replaced the login")
	}
	other := filepath.Join(f.root, "two")
	home, finish, err := borrowProfile(f.root, f.generation, other)
	if err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(home); err != nil || len(files) != 1 || files[0].Name() != "auth.json" {
		t.Fatal("another ticket's data was left in the home")
	}
	writeFile(t, filepath.Join(home, roll), "new")
	_ = release() // a duplicate release must not undo the new lease
	if _, err := lockProfile(f.root, f.generation); err == nil {
		t.Fatal("a later lease lost its lock")
	}
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(other, roll)); err != nil || string(data) != "new" {
		t.Fatal("the new session was lost")
	}
}

func TestProfileExclusive(t *testing.T) {
	t.Parallel()
	f := leaseExample(t)
	winners := make(chan func() error, 10)
	var group sync.WaitGroup
	for i := range 10 {
		group.Go(func() {
			var done func() error
			var err error
			if i%2 == 0 {
				done, err = lockProfile(f.root, f.generation)
			} else {
				_, done, err = borrowProfile(f.root, f.generation, f.session)
			}
			if err == nil {
				winners <- done
			}
		})
	}
	group.Wait()
	if len(winners) != 1 {
		t.Fatalf("%d simultaneous users", len(winners))
	}
	writeFile(t, filepath.Join(f.home, "config.toml"), "probe")
	if err := (<-winners)(); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(f.home, "config.toml"))
	absent(t, filepath.Join(f.profile, "busy"))
}

func TestProfileRefusesUnsafeState(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"root link", "generation", "sibling", "shared", "wrong profile", "missing ticket", "shared marker", "state", "stale", "revoked", "directory link", "session link", "nested link", "residual sessions", "public login"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := leaseExample(t)
			var err error
			switch kind {
			case "root link":
				link := filepath.Join(aFolder(t), "linked")
				err = os.Symlink(f.root, link)
				f.root, f.session = link, filepath.Join(link, "one")
			case "generation":
				f.generation = "../" + f.generation
			case "sibling":
				f.session = filepath.Join(aFolder(t), "elsewhere")
				err = os.Rename(filepath.Join(f.root, "one"), f.session)
			case "shared":
				err = os.Chmod(f.session, 0755)
			case "wrong profile":
				writeFile(t, filepath.Join(f.session, "profile"), strings.Repeat("d", 64))
			case "missing ticket":
				err = os.Remove(filepath.Join(f.session, "ticket"))
			case "shared marker":
				err = os.Link(filepath.Join(f.session, "ticket"), filepath.Join(f.root, "other"))
			case "state":
				writeFile(t, filepath.Join(f.home, "config.toml"), "residue")
			case "stale":
				err = os.Mkdir(filepath.Join(f.profile, "busy"), 0700)
			case "revoked":
				writeFile(t, filepath.Join(f.profile, "revoked"), "")
			case "directory link":
				err = os.Rename(f.session, filepath.Join(f.root, "other"))
				if err == nil {
					err = os.Symlink("other", f.session)
				}
			case "session link":
				err = os.Symlink(filepath.Join(f.root, "two"), filepath.Join(f.session, "sessions"))
			case "nested link":
				writeFile(t, filepath.Join(f.session, "sessions", "one"), "rollout")
				err = os.Symlink(filepath.Join(f.root, "two"), filepath.Join(f.session, "sessions", "two"))
			case "residual sessions":
				writeFile(t, filepath.Join(f.home, "sessions", "two"), "residue")
			case "public login":
				err = os.Chmod(filepath.Join(f.home, "auth.json"), 0644)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := borrowProfile(f.root, f.generation, f.session); err == nil {
				t.Fatal("unsafe lease")
			}
		})
	}
}

func TestProfileReleasePreservesCollision(t *testing.T) {
	t.Parallel()
	f := leaseExample(t)
	_, finish, err := borrowProfile(f.root, f.generation, f.session)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.home, "sessions", "ours"), "ours")
	writeFile(t, filepath.Join(f.session, "sessions", "theirs"), "theirs")
	if finish() == nil {
		t.Fatal("overwrote another session")
	}
	for _, path := range []string{filepath.Join(f.home, "sessions", "ours"), filepath.Join(f.session, "sessions", "theirs"), filepath.Join(f.profile, "busy")} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatal("lost data or released an unsafe home")
		}
	}
}

func TestProfileRevokedDuringUse(t *testing.T) {
	t.Parallel()
	f := leaseExample(t)
	_, finish, err := borrowProfile(f.root, f.generation, f.session)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.home, "sessions", "ours"), "ours")
	if err := ForgetProfile(f.root); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(f.root, "profiles", strings.Repeat("d", 64), "connection")
	writeFile(t, other, "other")
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	absent(t, f.profile)
	for _, path := range []string{other, filepath.Join(f.session, "sessions", "ours")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("lost another profile or the ticket's session")
		}
	}
}

func TestProfileProbe(t *testing.T) {
	t.Parallel()
	f := leaseExample(t)
	writeFile(t, filepath.Join(f.home, "config.toml"), "first login")
	writeFile(t, filepath.Join(f.home, "state", "first"), "first login")
	if err := resetProfileHome(f.home); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockProfile(f.root, f.generation)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.home, "config.toml"), "settings")
	writeFile(t, filepath.Join(f.home, "state", "second"), "probe")
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(f.home); err != nil || len(files) != 1 || files[0].Name() != "auth.json" {
		t.Fatal("probe left files in the reusable home")
	}
	if !activeProfile(f.root, f.generation, strings.Repeat("d", 64)) {
		t.Fatal("probe disturbed the current connection")
	}
}

func TestProfileCannotReturnHistoryToAnotherTicket(t *testing.T) {
	t.Parallel()
	for _, trouble := range []string{"swapped", "lost", "marker", "shared history"} {
		t.Run(trouble, func(t *testing.T) {
			t.Parallel()
			f := leaseExample(t)
			writeFile(t, filepath.Join(f.session, "sessions", "prior"), "prior")
			_, finish, err := borrowProfile(f.root, f.generation, f.session)
			if err != nil {
				t.Fatal(err)
			}
			switch trouble {
			case "swapped":
				err = os.Rename(f.session, filepath.Join(f.root, "old"))
				if err == nil {
					err = os.Rename(filepath.Join(f.root, "two"), f.session)
				}
			case "lost":
				err = os.Rename(filepath.Join(f.home, "sessions"), filepath.Join(f.root, "elsewhere"))
			case "marker":
				writeFile(t, filepath.Join(f.session, "account"), strings.Repeat("d", 64))
			case "shared history":
				err = os.Link(filepath.Join(f.home, "sessions", "prior"), filepath.Join(f.root, "other"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if finish() == nil {
				t.Fatal("failed to quarantine an unsafe handoff")
			}
			if _, err := lockProfile(f.root, f.generation); err == nil {
				t.Fatal("borrowed a generation with unaccounted history")
			}
			absent(t, filepath.Join(f.session, "sessions"))
		})
	}
}
