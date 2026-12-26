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
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
			var all map[string]any
			line := map[string]string{}
			if err := json.Unmarshal(lines.Bytes(), &all); err != nil {
				line["kind"] = "not JSON: " + lines.Text()
			}
			for name, value := range all {
				text, ok := value.(string)
				if !ok {
					inside, _ := json.Marshal(value)
					text = string(inside)
				}
				line[name] = text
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

func TestTheAppHelpsAfterAForgottenPassword(t *testing.T) {
	t.Parallel()
	app := beginApp(t, aFolder(t))
	app.next("starting")
	address := app.next("ready")["address"]
	codeOf := func(link, page string) string {
		t.Helper()
		code, ok := strings.CutPrefix(link, address+page+"#")
		if !ok || len(code) < 20 || strings.Contains(app.output(), code) {
			t.Fatalf("link %q, log: %s", link, app.output())
		}
		return `{"code":"` + code + `"`
	}
	const once, reset = "/api/v1/one-time-sign-in", "/api/v1/password-resets/use"
	for _, kind := range []string{"openAccount", "newPassword"} {
		app.send(`{"kind":"` + kind + `"}`)
		if line := app.next("notForgotten"); line["reason"] != "noAccount" || !strings.HasPrefix(line["text"], "No account with a password belongs") {
			t.Error(line)
		}
	}
	app.send(`{"kind":"signIn","name":"Ana"}`)
	jar, _ := cookiejar.New(nil)
	page := &http.Client{Transport: visitor.Transport, Timeout: visitor.Timeout, Jar: jar}
	inPage := func(path, body string) {
		t.Helper()
		reply, err := page.Post(address+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		if reply.StatusCode != 200 {
			t.Fatal(path, reply.StatusCode)
		}
	}
	inPage(once, codeOf(app.next("signIn")["link"], "/open")+"}")
	inPage("/api/v1/me/password", signIn)
	if account := app.next("account")["account"]; account != "password" {
		t.Error(account)
	}

	app.send(`{"kind":"signIn"}`) // no click, so the password counts
	app.next("passwordNeeded")
	app.send(`{"kind":"openAccount"}`)
	open := codeOf(app.next("forgotten")["link"], "/open") + "}"
	if first, again := send(t, address, once, open), send(t, address, once, open); first != 200 || again == 200 {
		t.Errorf("%d, then %d", first, again)
	}
	app.send(`{"kind":"newPassword"}`)
	change := codeOf(app.next("forgotten")["link"], "/reset-password") + `,"password":"another good password"}`
	if first, again := send(t, address, reset, change), send(t, address, reset, change); first != 204 || again == 204 {
		t.Errorf("%d, then %d", first, again)
	}
	if got := send(t, address, session, signIn); got != 401 {
		t.Errorf("the forgotten password: %d", got)
	}
	if got := send(t, address, session, strings.Replace(signIn, "correct horse battery", "another good password", 1)); got != 200 {
		t.Errorf("the new password: %d", got)
	}
}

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
	inDatabase(t, folder, "DELETE FROM goose_db_version WHERE version_id >= $1", 80) // it adds columns, which fails a second time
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
	slow, began := slowPostgres(t)
	stopped := beginApp(t, folder, "TEST_LOCAL_POSTGRES="+slow)
	stopped.next("starting")
	stopped.next("updating")
	began()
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

// slowPostgres is a Postgres whose program for backups never comes to an end. began waits until it runs.
func slowPostgres(t *testing.T) (folder string, began func()) {
	t.Helper()
	folder = t.TempDir()
	if err := os.Mkdir(filepath.Join(folder, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"postgres", "initdb", "pg_restore"} {
		if err := os.Symlink(filepath.Join(postgresFolder(t), "bin", name), filepath.Join(folder, "bin", name)); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(folder, "bin", "pg_dump")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch \"$0-began\"\nexec sleep 600\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return folder, func() {
		t.Helper()
		for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(program + "-began"); err == nil {
				return
			}
		}
		t.Fatal("nobody began to save")
	}
}

// People save a backup while they work, and come back to it later.
func TestLocalBackupsForTheApp(t *testing.T) {
	t.Parallel()
	folder := aFolder(t)
	type kept struct {
		Name, Path, Why string
		Made, Size      int64
		Files, Missing  int
		Opens, Newer    bool
	}
	read := func(text string, into any) {
		t.Helper()
		if err := json.Unmarshal([]byte(text), into); err != nil {
			t.Fatal(text, err)
		}
	}
	list := func(a *inApp) (all []kept) {
		t.Helper()
		a.send(`{"kind":"backups"}`)
		line := a.next("backups")
		if line["kept"] != "3" {
			t.Error(line)
		}
		read(line["backups"], &all)
		return all
	}
	name := func(want string) {
		t.Helper()
		inDatabase(t, folder, "DO $$ BEGIN IF NOT EXISTS (SELECT FROM users WHERE name = '"+want+"') THEN RAISE 'somebody else'; END IF; END $$")
	}
	first := beginApp(t, folder)
	first.next("starting")
	first.next("ready")
	first.send(`{"kind":"signIn","name":"Ana"}`)
	first.next("signIn")
	if all := list(first); len(all) != 0 {
		t.Error(all)
	}
	first.send(`{"kind":"saveBackup"}`)
	first.send(`{"kind":"saveBackup"}`) // twice, like a double click
	var one kept
	read(first.next("backupSaved")["backup"], &one)
	if info, err := os.Stat(one.Path); err != nil || info.Size() != one.Size || info.Mode().Perm() != 0o600 || filepath.Dir(one.Path) != filepath.Join(folder, "backups") ||
		one.Why != "saved" || !one.Opens || time.Since(time.UnixMilli(one.Made)) > time.Minute {
		t.Errorf("%+v, %v", one, err)
	}
	first.next("backups")
	if all := list(first); len(all) != 1 || all[0] != one || one.Files != 0 || one.Missing != 0 {
		t.Errorf("%+v", all)
	}
	inDatabase(t, folder, `WITH acme AS (INSERT INTO workspaces (name) VALUES ('Acme') RETURNING id),
		ana AS (INSERT INTO members (workspace_id, user_id, role) SELECT acme.id, users.id, 'owner' FROM acme, users RETURNING workspace_id, user_id)
		INSERT INTO files (workspace_id, uploader_id, name, size, type) SELECT workspace_id, user_id, 'gone.pdf', 1, 'application/pdf' FROM ana`)
	first.send(`{"kind":"saveBackup"}`)
	var less kept
	if read(first.next("backupSaved")["backup"], &less); less.Files != 0 || less.Missing != 1 {
		t.Errorf("a file that isn't there any more: %+v", less)
	}
	first.next("backups")
	if all := list(first); !slices.Contains(all, less) {
		t.Errorf("%+v", all)
	}
	if err := os.Remove(less.Path); err != nil {
		t.Fatal(err)
	}

	// Somebody at a terminal, while the app runs.
	beside := begin(t, folder, localSave+"=1")
	if code := beside.end(); code != 0 || !strings.Contains(beside.output(), "Saved everything") {
		t.Errorf("%d %s", code, beside.output())
	}
	if all := list(first); len(all) != 2 {
		t.Errorf("%+v", all)
	}

	// An older version saves what a newer one wrote. That backup is whole, although this version can't open it.
	inDatabase(t, folder, "INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)", database.Latest()+1)
	older := begin(t, folder, localSave+"=1")
	if code := older.end(); code != 0 || !strings.Contains(older.output(), "Saved everything") || !strings.Contains(older.output(), "newer version") {
		t.Errorf("%d %s", code, older.output())
	}
	all := list(first)
	i := slices.IndexFunc(all, func(one kept) bool { return one.Newer && !one.Opens })
	if len(all) != 3 || i < 0 {
		t.Fatalf("%+v", all)
	}
	if err := os.Remove(all[i].Path); err != nil {
		t.Fatal(err)
	}
	inDatabase(t, folder, "DELETE FROM goose_db_version WHERE version_id = $1", database.Latest()+1)

	inDatabase(t, folder, "UPDATE users SET name = 'Ana, later'")
	first.send(`{"kind":"stop"}`)
	first.next("stopping")
	first.next("ended")
	second := beginApp(t, folder, localOpen+"="+one.Name)
	second.next("starting")
	second.next("opening")
	second.next("backupOpened")
	if ready := second.next("ready"); ready["account"] != "name" {
		t.Error(ready)
	}
	name("Ana")
	all = list(second)
	if len(all) != 3 || all[0].Why != "opening" {
		t.Fatalf("what was there before isn't saved: %+v", all)
	}
	second.send(`{"kind":"signIn"}`)
	second.next("signIn")
	second.send(`{"kind":"stop"}`)
	second.next("stopping")
	second.next("ended")

	// One that can't be opened changes nothing, and Workngn opens as it is.
	if err := os.Truncate(one.Path, one.Size/2); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{one.Name, "../port", "gone.tar"} {
		third := beginApp(t, folder, localOpen+"="+wrong)
		third.next("starting")
		third.next("opening")
		if line := third.next("backupNotOpened"); !strings.Contains(strings.ToLower(line["text"]), "nothing was changed") {
			t.Error(line)
		}
		third.next("ready")
		name("Ana")
		third.send(`{"kind":"stop"}`)
		third.next("stopping")
		third.next("ended")
	}
	back := beginApp(t, folder, localOpen+"="+all[0].Name)
	back.next("starting")
	back.next("opening")
	back.next("backupOpened")
	back.next("ready")
	name("Ana, later")
	back.send(`{"kind":"stop"}`)
	back.next("stopping")
	back.next("ended")

	// Somebody quits while a backup is saved. Half a one isn't left.
	slow, began := slowPostgres(t)
	quits := beginApp(t, folder, "TEST_LOCAL_POSTGRES="+slow)
	quits.next("starting")
	quits.next("ready")
	quits.send(`{"kind":"saveBackup"}`)
	began()
	quits.send(`{"kind":"stop"}`)
	quits.next("stopping")
	if line := quits.next("ended"); line["reason"] != "stopped" {
		t.Error(line)
	}
	if halves, _ := filepath.Glob(filepath.Join(folder, "backups", "half-*")); len(halves) != 0 {
		t.Error(halves)
	}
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
