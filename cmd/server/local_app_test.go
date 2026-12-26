//go:build !windows

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/database"
	"workbench/internal/local"
	"workbench/internal/porttest"
)

// inApp is the command with this test in the place of the app.
type inApp struct {
	*started
	to    io.WriteCloser
	lines chan map[string]string // closed when nobody holds the other end any more
}

func beginApp(t *testing.T, folder string, more ...string) *inApp {
	t.Helper()
	in, to, err := os.Pipe()
	from, out, err2 := os.Pipe()
	if err := errors.Join(err, err2); err != nil {
		t.Fatal(err)
	}
	a := &inApp{to: to, lines: make(chan map[string]string, 100)}
	a.started = beginWith(t, folder, func(program *exec.Cmd) {
		program.Env = append(append(program.Env, localAsApp+"=1"), more...)
		program.Stdin, program.Stdout = in, out
	})
	in.Close()
	out.Close()
	t.Cleanup(func() { to.Close() })
	go func() {
		defer from.Close()
		defer close(a.lines)
		lines := bufio.NewScanner(from)
		for lines.Scan() {
			var line map[string]string
			if err := json.Unmarshal(lines.Bytes(), &line); err != nil {
				line = map[string]string{"kind": "not JSON: " + lines.Text()}
			}
			a.lines <- line
		}
	}()
	return a
}

// next is the next line, which must be of this kind. An empty kind means that no line comes any more.
func (a *inApp) next(kind string) map[string]string {
	a.Helper()
	select {
	case line := <-a.lines:
		if line["kind"] != kind {
			a.Fatalf("got %v instead of %q; log: %s", line, kind, a.output())
		}
		return line
	case <-time.After(90 * time.Second):
		a.Fatalf("no %q; log: %s", kind, a.output())
		return nil
	}
}

func (a *inApp) send(line string) { io.WriteString(a.to, line+"\n") }

func TestLocalForTheApp(t *testing.T) {
	t.Parallel()
	folder := aFolder(t)
	first := beginApp(t, folder)
	first.next("starting")
	ready := first.next("ready")
	address := ready["address"]
	if ready["account"] != "none" || !strings.HasPrefix(address, "http://127.0.0.1:") {
		t.Fatal(ready)
	}
	first.send(`{"kind":"signIn","name":" "}`)
	if text := first.next("nameAgain")["text"]; !strings.Contains(text, "name") {
		t.Error(text)
	}
	first.send(`{"kind":"signIn","name":"` + strings.Repeat("x", 3*longestLine) + `"}`) // counts as nothing
	first.send(`no JSON`)
	first.send(`{"kind":"from a newer app"}`)
	first.send(`{"kind":"signIn","name":"Ana"}`)
	open := func(link string) (again int) {
		t.Helper()
		code, ok := strings.CutPrefix(link, address+"/open#")
		if !ok || len(code) < 20 {
			t.Fatalf("link %q", link)
		}
		if got := send(t, address, "/api/v1/one-time-sign-in", `{"code":"`+code+`"}`); got != 200 {
			t.Errorf("the link: %d", got)
		}
		if strings.Contains(first.output(), code) {
			t.Error("the code is in the log")
		}
		return send(t, address, "/api/v1/one-time-sign-in", `{"code":"`+code+`"}`)
	}
	if again := open(first.next("signIn")["link"]); again == 200 {
		t.Error("the link works twice")
	}
	if said := first.output(); strings.Contains(strings.ToLower(said), "setup code") {
		t.Error(said)
	}

	// It serves already, so a second one only says where.
	second := beginApp(t, folder)
	second.next("starting")
	if got := second.next("running")["address"]; got != address {
		t.Error(got)
	}
	second.next("")
	if code := second.end(); code != 0 {
		t.Error(code)
	}

	// The app is gone. A new one that comes while the old one saves waits by itself.
	postgres := first.postgres()
	first.to.Close()
	first.next("stopping")
	third := beginApp(t, folder)
	third.next("starting")
	if reason := first.next("ended")["reason"]; reason != "stopped" {
		t.Error(reason)
	}
	first.next("")
	if code := first.end(); code != 0 || syscall.Kill(postgres, 0) == nil {
		t.Errorf("exit code %d, or Postgres goes on", code)
	}
	if ready := third.next("ready"); ready["account"] != "name" || ready["address"] != address {
		t.Error(ready)
	}
	third.send(`{"kind":"signIn"}`)
	open(third.next("signIn")["link"])

	// Killed, its Postgres goes on. Even so the app hears at once that nobody is there any more.
	third.end(syscall.SIGKILL)
	third.next("")
	if syscall.Kill(third.postgres(), 0) != nil {
		t.Fatal("no Postgres is left, so this shows nothing")
	}
	last := beginApp(t, folder)
	last.next("starting")
	last.next("ready")
	syscall.Kill(last.postgres(), syscall.SIGQUIT)
	last.next("stopping") // the page is gone
	if line := last.next("ended"); line["reason"] != "crashed" || !strings.Contains(line["text"], "Postgres ended by itself") {
		t.Error(line)
	}
	last.next("")

	// An update that fails, because its change is there already. Everything stays as it was.
	before := beginApp(t, folder)
	before.next("starting")
	before.next("ready")
	inDatabase(t, folder, "DELETE FROM goose_db_version WHERE version_id = $1", database.Latest())
	before.send(`{"kind":"stop"}`)
	before.next("stopping")
	before.next("ended")
	update := beginApp(t, folder)
	update.next("starting")
	update.next("updating")
	if line := update.next("ended"); line["reason"] != "error" || !strings.Contains(line["text"], "Nothing was changed") {
		t.Error(line)
	}
	update.next("")

	// Somebody quits while the backup is written. This one never gets ready.
	slow := t.TempDir()
	if err := os.Mkdir(filepath.Join(slow, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"postgres", "initdb", "pg_restore"} {
		if err := os.Symlink(filepath.Join(postgresFolder(t), "bin", name), filepath.Join(slow, "bin", name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(slow, "bin", "pg_dump"), []byte("#!/bin/sh\ntouch \"$0-began\"\nexec sleep 600\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	stopped := beginApp(t, folder, "TEST_LOCAL_POSTGRES="+slow)
	stopped.next("starting")
	stopped.next("updating")
	for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(slow, "bin", "pg_dump-began")); err == nil {
			break
		}
	}
	stopped.send(`{"kind":"stop"}`)
	stopped.next("stopping")
	if line := stopped.next("ended"); line["reason"] != "stopped" {
		t.Error(line)
	}

	// Somebody quits while Postgres is asked for its version. That ends the question by force, which is no fault.
	asks := filepath.Join(slow, "bin", "postgres")
	if err := errors.Join(os.Remove(asks), os.WriteFile(asks, []byte("#!/bin/sh\ntouch \"$0-began\"\nexec sleep 600\n"), 0o700)); err != nil {
		t.Fatal(err)
	}
	asked := beginApp(t, folder, "TEST_LOCAL_POSTGRES="+slow)
	asked.next("starting")
	for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(asks + "-began"); err == nil {
			break
		}
	}
	asked.send(`{"kind":"stop"}`)
	asked.next("stopping")
	if line := asked.next("ended"); line["reason"] != "stopped" {
		t.Error(line)
	}

	// Somebody quits while it still starts.
	early := beginApp(t, folder)
	early.next("starting")
	early.send(`{"kind":"stop"}`)
	for line := range early.lines {
		if line["kind"] == "ended" && line["reason"] != "stopped" {
			t.Error(line)
		}
	}
	if code := early.end(); code != 0 {
		t.Error(code, early.output())
	}
}

// The app closes its page at "stopping", so that comes before "ended" on every way out. A new start that comes then
// must wait, and not be sent to the page that goes away.
func TestLocalSaysThatThePageGoes(t *testing.T) {
	t.Parallel()
	folder := aHome(t)
	place, err := local.Open(folder, porttest.Free(t), func() (func(), error) { return func() {}, nil })
	if err != nil {
		t.Fatal(err)
	}
	defer place.Close()
	for name, work := range map[string]func(context.Context) error{
		"crashed": func(context.Context) error { return errors.New("the database is gone") },
		"stopped": func(ctx context.Context) error { <-ctx.Done(); return nil },
	} {
		for range 100 {
			in, to := io.Pipe()
			said := &heard{folder: folder}
			a := newLocalApp(in, said)
			a.run(t.Context(), func(ctx context.Context) error {
				a.opens(place)
				a.tell("ready", nil)
				if name == "stopped" {
					to.Close()
				}
				return work(ctx)
			})
			to.Close()
			if got := strings.Join(said.lines, ", "); got != "starting, ready serves, stopping, ended" {
				t.Fatalf("%s: %s", name, got)
			}
		}
	}
}

// heard keeps the kind of each line, and whether another start would have been sent to the page at that moment.
type heard struct {
	folder string
	lines  []string
}

func (h *heard) Write(line []byte) (int, error) {
	var message struct{ Kind string }
	err := json.Unmarshal(line, &message)
	lock, err2 := os.ReadFile(filepath.Join(h.folder, "lock"))
	h.lines = append(h.lines, strings.TrimSpace(message.Kind+" "+string(lock)))
	return len(line), errors.Join(err, err2)
}

func TestLocalReasons(t *testing.T) {
	t.Parallel()
	taken := listen(t)
	defer taken.Close()
	for reason, before := range map[string]func(folder string) error{
		"portsTaken": func(folder string) error {
			return os.WriteFile(filepath.Join(folder, "port"), fmt.Append(nil, taken.Addr().(*net.TCPAddr).Port), 0o600)
		},
		"agentsWork": func(folder string) error {
			runner := filepath.Join(filepath.Dir(folder), "workbench-runner-beta")
			if err := errors.Join(os.Remove(filepath.Join(folder, "port")), os.Mkdir(runner, 0o700)); err != nil {
				return err
			}
			unlock, err := local.Lock(filepath.Join(runner, "lock"))
			if err == nil {
				t.Cleanup(unlock)
			}
			return err
		},
		"noRights": func(folder string) error {
			t.Cleanup(func() { os.Chmod(filepath.Join(folder, "lock"), 0o600) })
			return os.WriteFile(filepath.Join(folder, "lock"), nil, 0o000)
		},
		"tooNew": func(folder string) error {
			return errors.Join(os.Mkdir(filepath.Join(folder, "data"), 0o700), os.WriteFile(filepath.Join(folder, "data", "PG_VERSION"), []byte("99\n"), 0o600))
		},
		"broken": func(folder string) error { return os.Mkdir(filepath.Join(folder, "data"), 0o700) },
	} {
		folder := aFolder(t)
		if err := before(folder); err != nil {
			t.Fatal(reason, err)
		}
		a := beginApp(t, folder)
		a.next("starting")
		if line := a.next("ended"); line["reason"] != reason || !strings.HasSuffix(line["text"], ".") {
			t.Errorf("%s: %v", reason, line)
		}
		if code := a.end(); code != 1 {
			t.Errorf("%s: %d", reason, code)
		}
	}
	if got := reasonOf(fmt.Errorf("start: %w", database.ErrNewer)); got != "tooNew" {
		t.Error(got)
	}
}
