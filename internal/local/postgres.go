package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	user        = "workngn" // also the name of the database
	socketFile  = ".s.PGSQL.5432"
	socketLimit = 103 // characters that the path of a socket file can have on a Mac
)

var (
	startLimit = time.Minute      // until Postgres answers. After a crash it first repairs its data
	stopLimit  = 30 * time.Second // to save everything
	// orphanLimit is how long an initdb can go on whose start was cut off.
	orphanLimit = 2 * time.Minute
)

// Database is our own Postgres. It has no port: only programs that may open the folder reach it.
type Database struct {
	Address string // for DATABASE_URL
	Ended   <-chan struct{}
	before  int64 // what the log held before this start
	place   *Place
	program *exec.Cmd
}

// CheckPrograms says whether this folder has a Postgres. Ask before Open: once our folder is there, agents have to
// stay away from it, and some don't work any more.
func CheckPrograms(programs string) error {
	for _, name := range []string{"postgres", "initdb", "pg_dump", "pg_restore"} { // the last two are for backups
		if _, err := os.Stat(filepath.Join(programs, "bin", name)); err != nil {
			return fmt.Errorf("there is no Postgres in %s: %w", programs, err)
		}
	}
	return nil
}

// StartDatabase starts the Postgres in the folder programs, which has a folder bin. It makes the database if
// there is none, and first ends a Postgres that an earlier start left running.
func (p *Place) StartDatabase(ctx context.Context, programs string) (*Database, error) {
	postgres, initdb := filepath.Join(programs, "bin", "postgres"), filepath.Join(programs, "bin", "initdb")
	data, run := p.path("data"), p.path("run")
	if len(filepath.Join(run, socketFile)) > socketLimit {
		return nil, fmt.Errorf("the path of the folder is too long for Postgres: %s", p.Folder)
	}
	if err := os.MkdirAll(run, 0o700); err != nil {
		return nil, p.reason("make a folder", err)
	}
	if !isThere(data) {
		if err := p.makeData(ctx, initdb, data); err != nil {
			return nil, err
		}
	}
	p.clearHalves()
	if err := checkVersion(ctx, postgres, data); err != nil {
		return nil, err
	}
	if err := endOld(ctx, data, run); err != nil {
		return nil, err
	}
	for try := 1; ; try++ {
		d, err := p.start(ctx, postgres, data, run)
		if err == nil {
			err = d.prepare(ctx)
		}
		if err == nil {
			return d, nil
		}
		// The rest of a killed Postgres can hold its memory for another moment.
		if fault, ok := errors.AsType[*Fault](err); !ok || fault.Reason != "crashed" || try == 3 || ctx.Err() != nil {
			return nil, err
		}
		pause(ctx, time.Second)
	}
}

// makeData makes the database in a folder with a name of its own, and renames it when it's complete. If a start
// is cut off, its initdb can go on for a while, but it never gets in the way of the next one.
func (p *Place) makeData(ctx context.Context, initdb, data string) error {
	if p.space() < firstSpace {
		return &Fault{"diskFull", fmt.Sprintf("the first start needs %d MB on the disk. Make space, then start again", firstSpace>>20)}
	}
	half, err := os.MkdirTemp(p.Folder, "data.new-")
	if err != nil {
		return p.reason("make a folder", err)
	}
	program := exec.CommandContext(ctx, initdb, "-D", half, "-U", user, "--auth=trust", "--encoding=UTF8",
		"--locale=C", "--locale-provider=builtin", "--builtin-locale=C.UTF-8")
	program.Env = environment()
	apart(program)
	said, err := program.CombinedOutput()
	p.log(said)
	if err == nil {
		if err = os.Rename(half, data); err == nil {
			err = syncFolder(p.Folder)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		} else if noMemory(said) {
			err = errMemory
		} else {
			err = p.reason("make the database", fmt.Errorf("%w. The reason is in %s", err, p.path("postgres.log")))
		}
		os.RemoveAll(half)
	}
	return err
}

// clearHalves deletes what starts left that were cut off while they made a database. Nobody ever used these. The
// newest ones wait for a later start: their initdb can still be at work, and if it breaks, it leaves some of the
// system's shared memory taken.
func (p *Place) clearHalves() {
	halves, _ := filepath.Glob(filepath.Join(quoteGlob(p.Folder), "data.new-*"))
	for _, half := range halves {
		if info, err := os.Stat(half); err == nil && time.Since(info.ModTime()) > orphanLimit {
			os.RemoveAll(half)
		}
	}
}

func quoteGlob(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}

// checkVersion says plainly that another main version of Postgres can't open this data.
func checkVersion(ctx context.Context, postgres, data string) error {
	made, err := os.ReadFile(filepath.Join(data, "PG_VERSION"))
	if err != nil {
		return broken("the database isn't whole. Nothing was changed: %v", err)
	}
	said, err := exec.CommandContext(ctx, postgres, "--version").Output() // postgres (PostgreSQL) 19.0
	if err != nil {
		return fmt.Errorf("can't start Postgres: %w", err)
	}
	words := strings.Fields(string(said))
	was := strings.TrimSpace(string(made))
	if len(words) < 3 || !strings.HasPrefix(words[2]+".", was+".") {
		reason := "error"
		if len(words) > 2 && mainNumber(was) > mainNumber(words[2]) {
			reason = "tooNew"
		}
		return &Fault{reason, fmt.Sprintf("the database was made with Postgres %s, and this is %s. Nothing was changed. Use a Workngn with Postgres %s", was, strings.TrimSpace(string(said)), was)}
	}
	return nil
}

func mainNumber(version string) int {
	before, _, _ := strings.Cut(version, ".")
	number, _ := strconv.Atoi(before)
	return number
}

// endOld ends the Postgres of a start that was killed. Its lock file names a number, but after a restart of the
// computer that number can belong to anybody. So a program is ended only if it was started for this very folder, or
// if it is a Postgres and somebody still answers in our folder.
//
// Two Postgres on the same data can destroy it, and the lock is what keeps a second one away. So the lock goes only
// when nobody answers.
func endOld(ctx context.Context, data, run string) error {
	lockFile := filepath.Join(data, "postmaster.pid")
	text, err := os.ReadFile(lockFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("can't read the lock file of Postgres: %w", err)
	}
	line, _, _ := strings.Cut(string(text), "\n")
	pid, broken := strconv.Atoi(strings.TrimSpace(line))
	var command string
	if broken == nil && pid > 0 {
		if command, err = commandOf(pid); err != nil {
			return fmt.Errorf("can't see whether an old Postgres still runs: %w", err)
		}
	}
	answers, err := somebodyAnswers(run)
	if err != nil {
		return fmt.Errorf("can't see whether an old Postgres still runs: %w", err)
	}
	// The path in its command can differ from ours, for example if the folder was moved since.
	if strings.Contains(command+" ", "postgres -D "+data+" ") || answers && strings.Contains(command, "postgres -D ") {
		if err := end(ctx, pid, func() bool { return !isRunning(pid) }); err != nil {
			return err
		}
		answers, err = somebodyAnswers(run)
	}
	switch {
	case err != nil || answers:
		return errOldRuns
	case text == nil, command == "" && broken == nil && pid > 0:
		return nil // Postgres itself knows what to do with it
	}
	// A cut-off start wrote only half of it, or the number belongs to another program now. Postgres would refuse.
	if err := os.Remove(lockFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

var errOldRuns = errors.New("an old Postgres still works on the messages of this Workngn, and it can't be ended safely. Nothing was changed. Restart the computer, then start again")

// somebodyAnswers says whether a Postgres works in our folder. Its socket moves together with the folder.
func somebodyAnswers(run string) (bool, error) {
	conn, err := net.DialTimeout("unix", filepath.Join(run, socketFile), 5*time.Second)
	if err == nil {
		conn.Close()
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) || isRefused(err) {
		return false, nil
	}
	return false, err
}

// end stops a Postgres so that everything is saved, and if that takes too long, as a power cut would.
func end(ctx context.Context, pid int, ended func() bool) error {
	for _, stop := range []func(int) error{stopFast, stopImmediately} {
		if err := stop(pid); err != nil && !ended() {
			return fmt.Errorf("can't stop Postgres: %w", err)
		}
		for until := time.Now().Add(stopLimit); time.Now().Before(until); pause(ctx, 10*time.Millisecond) {
			if ended() {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
	return fmt.Errorf("the old Postgres (%d) doesn't stop. Restart the computer, then start again", pid)
}

func (p *Place) start(ctx context.Context, postgres, data, run string) (*Database, error) {
	log, err := p.openLog()
	if err != nil {
		return nil, err
	}
	defer log.Close() // Postgres has its own copy
	var before int64
	if info, err := log.Stat(); err == nil {
		before = info.Size()
	}
	program := exec.Command(postgres, "-D", data, "-c", "listen_addresses=", "-c", `unix_socket_directories="`+run+`"`,
		"-c", "unix_socket_permissions=0700", "-c", "dynamic_shared_memory_type=mmap", "-c", "max_connections=60", "-c", "shared_buffers=32MB")
	program.Env, program.Stdout, program.Stderr = environment(), log, log
	apart(program)
	program.Cancel = nil // it ends with Stop, never by a kill
	if err := program.Start(); err != nil {
		return nil, fmt.Errorf("can't start Postgres: %w", err)
	}
	ended := make(chan struct{})
	go func() {
		program.Wait()
		close(ended)
	}()
	return &Database{address(run, user), ended, before, p, program}, nil
}

// prepare waits until Postgres answers, and makes the database inside it.
func (d *Database) prepare(ctx context.Context) (err error) {
	defer func() {
		if err != nil {
			d.Stop()
		}
	}()
	limit, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	var conn *pgx.Conn
	for {
		if conn, err = pgx.Connect(limit, address(d.place.path("run"), "postgres")); err == nil {
			break
		}
		select {
		case <-d.Ended:
			return d.Why()
		case <-limit.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("Postgres doesn't answer. Its log is %s: %w", d.place.path("postgres.log"), err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var found bool
	if err := conn.QueryRow(limit, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", user).Scan(&found); err != nil {
		return d.place.reason("look into the database", err)
	}
	if !found {
		// An update renames both databases in one step, so this can't come from one that was cut off.
		var left bool
		err := conn.QueryRow(limit, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname IN ($1, $2))", nextName, pastName).Scan(&left)
		if err != nil {
			return d.place.reason("look into the database", err)
		}
		if left {
			return broken("the database %s is missing, but another one from an update is there. Nothing was changed. Your backups are in %s", user, d.place.path("backups"))
		}
		if _, err := conn.Exec(limit, "CREATE DATABASE "+user); err != nil {
			return d.place.reason("make the database", err)
		}
	}
	return nil
}

// Why says why Postgres ended although nobody stopped it.
func (d *Database) Why() error {
	if d.place.space() < littleSpace {
		return errFull
	}
	if log, err := os.ReadFile(d.place.path("postgres.log")); err == nil && noMemory(log[min(d.before, int64(len(log))):]) {
		return errMemory
	}
	return &Fault{"crashed", "Postgres ended by itself. Its log is " + d.place.path("postgres.log")}
}

// Stop returns when Postgres has saved everything and ended.
func (d *Database) Stop() error {
	return end(context.Background(), d.program.Process.Pid, func() bool {
		select {
		case <-d.Ended:
			return true
		default:
			return false
		}
	})
}

func (p *Place) log(said []byte) {
	if log, err := p.openLog(); err == nil {
		log.Write(said)
		log.Close()
	}
}

// openLog keeps at most two logs, so that they never fill the disk.
func (p *Place) openLog() (*os.File, error) {
	path := p.path("postgres.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 5<<20 {
		os.Rename(path, path+".old")
	}
	log, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, p.reason("open the log of Postgres", err)
	}
	return log, nil
}

// address has the form that the programs for backups need too. "Application Support" has a space.
func address(run, database string) string {
	quoted := strings.ReplaceAll(url.QueryEscape(run), "+", "%20")
	return fmt.Sprintf("postgres:///%s?host=%s&port=5432&user=%s&sslmode=disable", database, quoted, user)
}

// environment has nothing of the person's own, whose settings for another Postgres would apply to ours too.
// Without LC_ALL, Postgres doesn't start on a Mac.
func environment() []string { return []string{"LC_ALL=C", "PATH=/usr/bin:/bin"} }

// noMemory knows how Postgres says that the system gives it no shared memory.
func noMemory(said []byte) bool {
	return bytes.Contains(said, []byte("could not create shared memory segment: No space left on device"))
}

func pause(ctx context.Context, long time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(long):
	}
}
