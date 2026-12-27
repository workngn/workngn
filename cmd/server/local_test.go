//go:build !windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/database"
	"workbench/internal/local"
	"workbench/internal/porttest"
	"workbench/internal/runner/area"
	"workbench/internal/runner/keyplaces"
)

// The tests kill the whole program, so they start it as a program of its own: this one, with a folder and a port in these
// settings.
const (
	localFolder, localPort, localAsApp = "TEST_LOCAL_FOLDER", "TEST_LOCAL_PORT", "TEST_LOCAL_APP"
	localBack                          = "TEST_LOCAL_BACK" // it only brings back what was there before an update
	localOpen                          = "TEST_LOCAL_OPEN" // it only opens the backup with this name. The app goes on after that
	localSave                          = "TEST_LOCAL_SAVE" // it only saves a backup
)

func TestMain(m *testing.M) {
	folder := os.Getenv(localFolder)
	if folder == "" {
		os.Exit(m.Run())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	port, _ := strconv.Atoi(os.Getenv(localPort))
	args := []string{"local", os.Getenv("TEST_LOCAL_POSTGRES")}
	if os.Getenv(localBack) != "" {
		args[0] = "local-back"
	} else if os.Getenv(localSave) != "" {
		args[0] = "local-save-backup"
	} else if name := os.Getenv(localOpen); name != "" && os.Getenv(localAsApp) == "" {
		args = []string{"local-open-backup", args[1], name}
	}
	work := func(ctx context.Context, app *localApp) error {
		return localCommand(ctx, keyplaces.Place{Folder: folder, Port: port}, args, noAgents(keyplaces.Runners(filepath.Dir(folder))), app, os.Stdout)
	}
	if os.Getenv(localAsApp) != "" {
		app := newLocalApp(os.Stdin, os.Stdout)
		app.chosen = os.Getenv(localOpen)
		os.Stdout = os.Stderr
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
		if app.run(ctx, func(ctx context.Context) error { return work(ctx, app) }) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if err := work(ctx, nil); err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// postgresFolder has a folder bin with Postgres.
func postgresFolder(t *testing.T) string {
	t.Helper()
	if folder := os.Getenv("TEST_LOCAL_POSTGRES"); folder != "" {
		return folder
	}
	initdb, err := exec.LookPath("initdb")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("no Postgres for these tests: ", err)
		}
		t.Skip("no Postgres for these tests: ", err)
	}
	return filepath.Dir(filepath.Dir(initdb))
}

// aHome returns a folder that doesn't exist yet. The space is as in "Application Support", and the path is
// short, because the one of a socket can't be long.
func aHome(t *testing.T) string {
	t.Helper()
	above, err := os.MkdirTemp("/tmp", "l ")
	if err != nil {
		t.Fatal(err)
	}
	above, _ = filepath.EvalSymlinks(above)
	t.Cleanup(func() { os.RemoveAll(above) })
	return filepath.Join(above, "it's here")
}

// aFolder is one that already has its port, so that every start gets the same one.
func aFolder(t *testing.T) string {
	t.Helper()
	folder, port := aHome(t), fmt.Sprintln(porttest.Free(t))
	if err := errors.Join(os.Mkdir(folder, 0o700), os.WriteFile(filepath.Join(folder, "port"), []byte(port), 0o600)); err != nil {
		t.Fatal(err)
	}
	return folder
}

type started struct {
	*testing.T
	folder  string
	program *exec.Cmd
	said    string // the file with what it says
	ended   chan struct{}
}

func begin(t *testing.T, folder string, more ...string) *started {
	t.Helper()
	return beginWith(t, folder, func(program *exec.Cmd) { program.Env = append(program.Env, more...) })
}

func beginWith(t *testing.T, folder string, change func(*exec.Cmd)) *started {
	t.Helper()
	s := &started{t, folder, exec.Command(os.Args[0]), "", make(chan struct{})}
	out, err := os.Create(filepath.Join(filepath.Dir(folder), fmt.Sprint("said-", time.Now().UnixNano())))
	if err != nil {
		t.Fatal(err)
	}
	port, err := os.ReadFile(filepath.Join(filepath.Dir(folder), "its port"))
	if err != nil {
		port, err = os.ReadFile(filepath.Join(folder, "port"))
	}
	if err != nil {
		port = fmt.Append(nil, porttest.Free(t))
	}
	s.program.Env = append(os.Environ(), localFolder+"="+folder, localPort+"="+strings.TrimSpace(string(port)), "TEST_LOCAL_POSTGRES="+postgresFolder(t), "PGPORT=1", "PGUSER=nobody")
	s.program.Stdout, s.program.Stderr = out, out
	change(s.program)
	if err := s.program.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		s.program.Wait()
		close(s.ended)
	}()
	t.Cleanup(func() {
		s.program.Process.Kill()
		<-s.ended
		if pid := s.postgres(); pid > 0 && strings.Contains(command(pid), folder) {
			// Not a kill: that leaves shared memory taken, and a Mac has little of it.
			for syscall.Kill(pid, syscall.SIGQUIT) == nil {
				time.Sleep(50 * time.Millisecond)
			}
		}
		out.Close()
	})
	s.said = out.Name()
	return s
}

func (s *started) output() string {
	all, _ := os.ReadFile(s.said)
	return string(all)
}

// ready waits for the page, and returns its address and the code for the first account.
func (s *started) ready() (address, code string) {
	s.Helper()
	for until := time.Now().Add(90 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		said := s.output()
		if _, rest, found := strings.Cut(said, "Listening on "); found && strings.HasSuffix(said, "\n") {
			address, _, _ = strings.Cut(rest, "\n")
			if reply, err := visitor.Get(address + "/api/v1/health"); err == nil {
				reply.Body.Close()
				if reply.StatusCode == 200 {
					_, code, _ = strings.Cut(s.output(), "Setup code for the first person: ") // it comes after the address
					code, _, _ = strings.Cut(code, "\n")
					return address, strings.TrimSpace(code)
				}
			}
		}
		select {
		case <-s.ended:
			s.Fatalf("it ended: %s", s.output())
		default:
		}
	}
	s.Fatalf("not ready: %s", s.output())
	return "", ""
}

// end waits until the program is over, and returns its exit code.
func (s *started) end(signals ...os.Signal) int {
	s.Helper()
	for _, one := range signals {
		s.program.Process.Signal(one)
	}
	select {
	case <-s.ended:
	case <-time.After(60 * time.Second):
		s.Fatalf("it doesn't end: %s", s.output())
	}
	return s.program.ProcessState.ExitCode()
}

// postgres returns the number in the lock file of Postgres, or 0.
func (s *started) postgres() int {
	text, _ := os.ReadFile(filepath.Join(s.folder, "data", "postmaster.pid"))
	line, _, _ := strings.Cut(string(text), "\n")
	pid, _ := strconv.Atoi(line)
	return pid
}

func command(pid int) string {
	ps := exec.Command("ps", "-ww", "-o", "command=", "-p", strconv.Itoa(pid))
	ps.Env = append(os.Environ(), "LC_ALL=en_US.UTF-8")
	out, _ := ps.Output()
	return string(out)
}

func hasInitdb(folder string) bool {
	out, _ := exec.Command("ps", "-axww", "-o", "command=").Output()
	return strings.Contains(string(out), " "+folder)
}

func send(t *testing.T, address, path, body string) int {
	t.Helper()
	reply, err := visitor.Post(address+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	reply.Body.Close()
	return reply.StatusCode
}

const (
	ana     = `{"name":"Ana","email":"ana@example.com","password":"correct horse battery","setupCode":"`
	signIn  = `{"email":"ana@example.com","password":"correct horse battery"}`
	session = "/api/v1/session"
)

func TestLocalStartsStopsAndStartsAgain(t *testing.T) {
	t.Parallel()
	folder := aFolder(t)
	first := begin(t, folder)
	address, code := first.ready()
	if got := send(t, address, "/api/v1/accounts", ana+code+`"}`); got != 201 {
		t.Fatalf("the first account: %d", got)
	}
	for _, name := range []string{".", "data", "run", "files", "secrets-key", "postgres.log", "port", "lock"} {
		if info, err := os.Stat(filepath.Join(folder, name)); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("others can open %s: %v, %v", name, info, err)
		}
	}
	if log, _ := os.ReadFile(filepath.Join(folder, "postgres.log")); len(code) < 20 || bytes.Contains(log, []byte(code)) {
		t.Error("the code for the first account is in a log")
	}
	key, _ := os.ReadFile(filepath.Join(folder, "secrets-key"))
	if _, port, _ := net.SplitHostPort(strings.TrimPrefix(address, "http://")); send(t, "http://localhost:"+port, session, signIn) != 421 {
		t.Error("it answers under another name")
	}

	second := begin(t, folder)
	if code := second.end(); code != 1 || !strings.Contains(second.output(), "already runs on this computer. Open "+address) {
		t.Errorf("a second start: %d %s", code, second.output())
	}
	if got := send(t, address, session, signIn); got != 200 {
		t.Errorf("after a second start, the first one answers %d", got)
	}

	postgres := first.postgres()
	if code := first.end(syscall.SIGHUP); code != 0 { // somebody closes the window
		t.Errorf("exit code %d", code)
	}
	if said := command(postgres); postgres == 0 || said != "" {
		t.Errorf("Postgres %d still runs: %s", postgres, said)
	}
	third := begin(t, folder)
	if again, code := third.ready(); again != address || code != "" || send(t, again, session, signIn) != 200 {
		t.Errorf("the next start is at %s, before at %s, or the account is gone", again, address)
	}
	if after, _ := os.ReadFile(filepath.Join(folder, "secrets-key")); len(key) < 40 || !bytes.Equal(key, after) {
		t.Error("the key has changed")
	}

	// Without its database, the program ends and says so.
	syscall.Kill(third.postgres(), syscall.SIGKILL)
	if code := third.end(); code != 1 || !strings.Contains(third.output(), "Postgres ended by itself") {
		t.Errorf("after the end of Postgres: %d %s", code, third.output())
	}
	last := begin(t, folder)
	if address, _ := last.ready(); send(t, address, session, signIn) != 200 {
		t.Error("the account is gone after a crash of Postgres")
	}

	// Only the program is killed, so its Postgres goes on. The next start ends that one.
	postgres = last.postgres()
	last.end(syscall.SIGKILL)
	if !strings.Contains(command(postgres), folder) {
		t.Fatal("no Postgres is left, so this shows nothing")
	}
	after := begin(t, folder)
	if address, _ := after.ready(); send(t, address, session, signIn) != 200 || strings.Contains(command(postgres), folder) {
		t.Error("the old Postgres still runs, or the account is gone")
	}
}

// Wherever a first start is cut off, the next one works. Only the program is killed, so its Postgres goes on.
func TestLocalAfterCutOffStarts(t *testing.T) {
	t.Parallel()
	moments := []time.Duration{0, 150, 500, 1000, 2000}
	if text := os.Getenv("TEST_LOCAL_MOMENTS"); text != "" { // a longer series by hand
		moments = nil
		for number := range strings.FieldsSeq(text) {
			one, _ := strconv.Atoi(number)
			moments = append(moments, time.Duration(one))
		}
	}
	for _, moment := range moments {
		folder := aHome(t)
		first := begin(t, folder)
		time.Sleep(moment * time.Millisecond)
		first.end(syscall.SIGKILL)
		left := first.postgres()
		second := begin(t, folder)
		address, code := second.ready()
		if left != 0 && left != second.postgres() && strings.Contains(command(left), folder) {
			t.Errorf("cut off after %d ms: the old Postgres still runs", moment)
		}
		if got := send(t, address, "/api/v1/accounts", ana+code+`"}`); got != 201 {
			t.Errorf("cut off after %d ms: the first account: %d", moment, got)
		}
		if code := second.end(os.Interrupt); code != 0 {
			t.Errorf("cut off after %d ms: exit code %d: %s", moment, code, second.output())
		}
		// Whatever the first start began to make goes away with a later one.
		halves, _ := filepath.Glob(filepath.Join(folder, "data.new-*"))
		for _, half := range halves {
			for until := time.Now().Add(30 * time.Second); hasInitdb(half) && time.Now().Before(until); {
				time.Sleep(100 * time.Millisecond)
			}
			os.Chtimes(half, time.Time{}, time.Now().Add(-time.Hour))
		}
		third := begin(t, folder)
		third.ready()
		third.end(os.Interrupt)
		if left, _ := filepath.Glob(filepath.Join(folder, "data.new-*")); len(left) > 0 {
			t.Errorf("cut off after %d ms: %v is still there", moment, left)
		}
	}
}

// Two Postgres on the same data can destroy it. So the old one ends first, also if the list of programs shows
// another name for its folder.
func TestLocalNeverHasTwoDatabases(t *testing.T) {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} { // as for an app that was opened in the Finder
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	for name, move := range map[string]bool{"José": false, "moved": true, "مجلد": true} {
		folder := filepath.Join(filepath.Dir(aHome(t)), name)
		first := begin(t, folder)
		address, code := first.ready()
		if got := send(t, address, "/api/v1/accounts", ana+code+`"}`); got != 201 {
			t.Fatal(got)
		}
		old := first.postgres()
		first.end(syscall.SIGKILL)
		if move {
			if err := os.Rename(folder, folder+"-2"); err != nil {
				t.Fatal(err)
			}
			folder += "-2"
		}
		next := begin(t, folder)
		address, _ = next.ready()
		if syscall.Kill(old, 0) == nil {
			t.Errorf("%s: two databases on the same data", name)
			syscall.Kill(old, syscall.SIGQUIT)
		}
		if got := send(t, address, session, signIn); got != 200 {
			t.Errorf("%s: the account is gone: %d", name, got)
		}
		if move {
			next.end(os.Interrupt)
			continue
		}
		// Without the lock, we don't know whom to end. So nothing starts, and nothing is changed.
		old = next.postgres()
		next.end(syscall.SIGKILL)
		if err := os.Remove(filepath.Join(folder, "data", "postmaster.pid")); err != nil {
			t.Fatal(err)
		}
		last := begin(t, folder)
		if code := last.end(); code != 1 || !strings.Contains(last.output(), "an old Postgres still works") || syscall.Kill(old, 0) != nil {
			t.Errorf("%d %s", code, last.output())
		}
		for syscall.Kill(old, syscall.SIGQUIT) == nil {
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// Whoever starts it twice at the same moment, for the first time, reads that and nothing about agents.
func TestLocalTwoFirstStarts(t *testing.T) {
	t.Parallel()
	folder := aHome(t)
	if err := os.Mkdir(filepath.Join(filepath.Dir(folder), "workbench-runner"), 0o700); err != nil {
		t.Fatal(err)
	}
	both := []*started{begin(t, folder), begin(t, folder)}
	select {
	case <-both[0].ended:
	case <-both[1].ended:
		both[0], both[1] = both[1], both[0]
	case <-time.After(30 * time.Second):
		t.Fatal("both go on")
	}
	if said := both[0].output(); !strings.Contains(said, "on this computer") || strings.Contains(said, "agents") {
		t.Error(said)
	}
	both[1].ready()
	if code := both[1].end(os.Interrupt); code != 0 {
		t.Error(code, both[1].output())
	}
}

// After a restart of the computer, the number in the lock file can belong to any program. It goes on.
func TestLocalLeavesOtherProgramsAlone(t *testing.T) {
	t.Parallel()
	folder := aFolder(t)
	first := begin(t, folder)
	first.ready()
	first.end(os.Interrupt)
	// It looks like the Postgres of somebody else.
	other := exec.Command("/bin/sh", "-c", "sleep 600; :", "postgres", "-D", folder+"-2/data")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { other.Wait(); close(ended) }()
	defer func() { other.Process.Kill(); <-ended }()
	for _, text := range []string{fmt.Sprintf("%d\n%s/data\n1\n5432\n\n\n", other.Process.Pid, folder), "1\n", ""} {
		if err := os.WriteFile(filepath.Join(folder, "data", "postmaster.pid"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		next := begin(t, folder)
		next.ready()
		if code := next.end(syscall.SIGTERM); code != 0 {
			t.Errorf("exit code %d", code)
		}
	}
	select {
	case <-ended:
		t.Error("another program was ended")
	default:
	}
}

func inDatabase(t *testing.T, folder, sql string, values ...any) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), "host='"+strings.ReplaceAll(folder, "'", `\'`)+"/run' port=5432 user=workngn dbname=workngn")
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(t.Context(), sql, values...)
	if err := errors.Join(err, conn.Close(t.Context())); err != nil {
		t.Fatal(err)
	}
}

// The tests of internal/local go through a whole update. This is what the command says around it.
func TestLocalNamesTheWayBack(t *testing.T) {
	t.Parallel()
	folder := aHome(t)
	for _, command := range []string{localBack + "=1", localOpen + "=a.tar"} {
		nothing := begin(t, folder, command)
		if code := nothing.end(); code != 1 || !strings.Contains(nothing.output(), "no Workngn on this computer yet") {
			t.Errorf("%s without a Workngn: %d %s", command, code, nothing.output())
		}
	}
	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("it made a folder: %v", err)
	}
	folder = aFolder(t)
	first := begin(t, folder)
	first.ready()
	during := begin(t, folder, localOpen+"=a.tar")
	if code := during.end(); code != 1 || !strings.Contains(during.output(), "Workngn already runs") {
		t.Errorf("a backup is opened while Workngn runs: %d %s", code, during.output())
	}
	inDatabase(t, folder, "INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)", database.Latest()+1)
	first.end(os.Interrupt)
	older := begin(t, folder)
	if code := older.end(); code != 1 || !strings.Contains(older.output(), "a newer version of this program") || !strings.Contains(older.output(), "server local-back \"/") {
		t.Errorf("an older version: %d %s", code, older.output())
	}
	back := begin(t, folder, localBack+"=1")
	if code := back.end(); code != 1 || !strings.Contains(back.output(), "there is no backup in") {
		t.Errorf("going back without a backup: %d %s", code, back.output())
	}
	open := begin(t, folder, localOpen+"=a.tar")
	if code := open.end(); code != 1 || !strings.Contains(open.output(), "from a newer version of Workngn") {
		t.Errorf("an older version opens a backup: %d %s", code, open.output())
	}
}

// Our folder closes this computer for some agents. So it isn't made for nothing.
func TestLocalWithoutPostgres(t *testing.T) {
	folder := aHome(t)
	err := startLocal(t.Context(), keyplaces.Place{Folder: folder, Port: 1}, t.TempDir(), noAgents(nil), nil, io.Discard)
	if _, there := os.Stat(folder); err == nil || !strings.Contains(err.Error(), "there is no Postgres in") || !errors.Is(there, fs.ErrNotExist) {
		t.Errorf("%v, %v", err, there)
	}
}

// When something is in the way, it says so and changes nothing.
func TestLocalRefuses(t *testing.T) {
	t.Parallel()
	taken := listen(t)
	defer taken.Close() // it also keeps Go from closing it earlier
	port := fmt.Sprintln(taken.Addr().(*net.TCPAddr).Port)
	for name, tt := range map[string]struct {
		before func(folder string) error
		want   string
	}{
		"a taken port": {func(folder string) error {
			return errors.Join(os.Mkdir(folder, 0o700), os.WriteFile(filepath.Join(folder, "port"), []byte(port), 0o600))
		}, "another program uses port"},
		"a folder of somebody else": {func(folder string) error {
			return errors.Join(os.Mkdir(folder, 0o755), os.WriteFile(filepath.Join(folder, "letter.txt"), nil, 0o644))
		}, `has no file "port"`},
		"the folder of another app": {func(folder string) error {
			return errors.Join(os.Mkdir(folder, 0o700), os.WriteFile(filepath.Join(folder, "port"), []byte("8472"), 0o600), os.WriteFile(filepath.Join(filepath.Dir(folder), "its port"), []byte("8471"), 0o600))
		}, "must hold the number 8471"},
		"a file in its place": {func(folder string) error { return os.WriteFile(folder, nil, 0o600) }, "can't open the folder"},
		"a runner at work": {func(folder string) error {
			runner := filepath.Join(filepath.Dir(folder), "workbench-runner-canary")
			if err := errors.Join(os.Mkdir(runner, 0o700), os.Mkdir(filepath.Join(filepath.Dir(folder), "workbench-runner"), 0o700)); err != nil {
				return err
			}
			unlock, err := local.Lock(filepath.Join(runner, "lock"))
			if err == nil {
				t.Cleanup(unlock)
			}
			return err
		}, "quit the Workngn app"},
		"data of another Postgres": {func(folder string) error {
			return errors.Join(os.MkdirAll(filepath.Join(folder, "data"), 0o700), os.WriteFile(filepath.Join(folder, "port"), []byte("8488"), 0o600),
				os.WriteFile(filepath.Join(folder, "data", "PG_VERSION"), []byte("9\n"), 0o600))
		}, "made with Postgres 9"},
	} {
		folder := aHome(t)
		if err := tt.before(folder); err != nil {
			t.Fatal(name, err)
		}
		s := begin(t, folder)
		if code := s.end(); code != 1 || !strings.Contains(s.output(), tt.want) {
			t.Errorf("%s: %d %s", name, code, s.output())
		}
		if _, err := os.Stat(filepath.Join(folder, "run")); name != "data of another Postgres" && err == nil {
			t.Errorf("%s: something was made", name)
		}
		if _, err := os.Stat(folder); name == "a runner at work" && !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the folder is there while agents may work: %v", err)
		}
	}
}

// Whoever tries a pull request has data of its own there, apart from the usual one and from every other pull request. The
// outer folder has its file "port" first, because the runner starts nothing beside a folder without it.
func TestLocalOfAPullRequest(t *testing.T) {
	home := t.TempDir()
	all := keyplaces.Local(home, "pull")
	refused := errors.New("an agent works")
	place, may := ofPull(all, "549", func() (func(), error) { return nil, refused })
	if place.Folder != filepath.Join(all.Folder, "549") || place.Port != 8473 {
		t.Errorf("%+v", place)
	}
	if _, err := may(); !errors.Is(err, refused) {
		t.Error(err)
	}
	if _, err := os.Stat(all.Folder); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the folder is there, although an agent works that doesn't know it:", err)
	}
	// Also after a start that was cut off, and left an empty file.
	if err := errors.Join(os.MkdirAll(all.Folder, 0o700), os.WriteFile(filepath.Join(all.Folder, "port"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if _, err := area.Find(home); err == nil && runtime.GOOS == "darwin" { // agents have to stay away only there
		t.Error("an agent could start beside a folder that doesn't say its port")
	}
	ended := 0
	_, may = ofPull(all, "549", func() (func(), error) { return func() { ended++ }, nil })
	done, err := may()
	if err != nil {
		t.Fatal(err)
	}
	if ended != 0 {
		t.Error("agents may start before the folder is ready")
	}
	done()
	if port, err := os.ReadFile(filepath.Join(all.Folder, "port")); string(port) != "8473\n" || ended != 1 {
		t.Errorf("%q, %v, %d", port, err, ended)
	}
	if found, err := area.Find(home); runtime.GOOS == "darwin" && (err != nil || found == nil || len(found.Folders) != 1) {
		t.Errorf("%+v, %v", found, err)
	}
	for version, want := range map[string]string{
		"dev": "Workngn Local", "0.1.0": "Workngn Local", "0.1.0-canary.549": "Workngn Local Canary",
		"0.1.0-pull.549": "Workngn Local Pull/549", "0.1.0-pull.550": "Workngn Local Pull/550", "0.1.0-pull.": "", "0.1.0-pull.x": "",
	} {
		at, _, err := ofVersion(home, version, nil)
		if want == "" {
			if err == nil {
				t.Errorf("%s starts in %s", version, at.Folder)
			}
		} else if err != nil || at.Folder != filepath.Join(filepath.Dir(all.Folder), want) {
			t.Errorf("%s: %s, %v", version, at.Folder, err)
		}
	}
}
