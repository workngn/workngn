//go:build !windows

package local

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"workbench/internal/accounts"
	"workbench/internal/backup"
	"workbench/internal/database"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/porttest"
	"workbench/internal/workspaces"
)

// Each step is a program of its own: this one, with the step's name in this setting. Some are killed. The names
// that begin with "newer" know one more change of the database than this program does.
const stepName = "TEST_UPDATE_STEP"

func TestMain(m *testing.M) {
	step := os.Getenv(stepName)
	if step == "" {
		os.Exit(m.Run())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := takeStep(ctx, step, os.Getenv("TEST_UPDATE_FOLDER"), os.Getenv("TEST_LOCAL_POSTGRES")); err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

func takeStep(ctx context.Context, step, folder, programs string) (err error) {
	if strings.HasPrefix(step, "newer") {
		latest = func() int64 { return database.Latest() + 1 }
		migrate = func(ctx context.Context, address string) error {
			conn, err := pgx.Connect(ctx, address)
			if err != nil {
				return err
			}
			defer conn.Close(context.WithoutCancel(ctx))
			if version, err := database.Version(ctx, conn); err != nil || version == latest() {
				return err
			}
			if _, err := conn.Exec(ctx, "CREATE TABLE novelty (id int); UPDATE users SET name = name || ' the newer'"); err != nil {
				return err
			}
			switch step {
			case "newer-broken":
				return errors.New("a change that doesn't work")
			case "newer-slow":
				fmt.Println("changing")
				time.Sleep(time.Second)
			}
			_, err = conn.Exec(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)", latest())
			return err
		}
	}
	if strings.HasSuffix(step, "-full") {
		spareSpace = math.MaxInt64 / 2
	}
	port, _ := strconv.Atoi(os.Getenv("TEST_UPDATE_PORT"))
	place, err := Open(folder, port, func() (func(), error) { return func() {}, nil })
	if err != nil {
		return err
	}
	defer place.Close()
	d, err := place.StartDatabase(ctx, programs)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.Stop()) }()
	switch step {
	case "half": // a first start is cut off while it makes the tables
		return halfMade(ctx, d)
	case "lose": // somebody else's hands
		return d.exec(ctx, "ALTER DATABASE "+user+" RENAME TO "+pastName)
	case "forget": // a program from before the note made this database
		return d.exec(ctx, "COMMENT ON DATABASE "+user+" IS NULL")
	case "back":
		err = d.GoBack(ctx, os.Stdout)
	case "save", "save-full":
		var made Backup
		made, err = d.SaveBackup(ctx, os.Stdout)
		fmt.Printf("saved: %+v\n", made)
	case "look":
	default:
		if name := os.Getenv("TEST_UPDATE_OPEN"); name != "" {
			err = d.OpenBackup(ctx, name, os.Stdout)
		} else {
			err = d.Update(ctx, os.Stdout)
		}
	}
	if err == nil && step == "fill" {
		err = fill(ctx, d)
	}
	if name := map[string]string{"newer-write": "Ana, later", "write": "Ana, after"}[step]; err == nil && name != "" {
		err = d.on(ctx, user, func(conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "UPDATE users SET name = $1", name)
			return err
		})
	}
	return errors.Join(err, d.on(context.WithoutCancel(ctx), user, func(conn *pgx.Conn) error {
		var name string
		var isNew bool
		var databases []string
		err := conn.QueryRow(context.Background(), `SELECT (SELECT name FROM users), to_regclass('novelty') IS NOT NULL,
			(SELECT array_agg(datname::text) FROM pg_database WHERE datname LIKE 'workngn%')`).Scan(&name, &isNew, &databases)
		fmt.Printf("state: %s, new: %v, databases: %v\n", name, isNew, databases)
		return err
	}))
}

func halfMade(ctx context.Context, d *Database) error {
	config, err := pgx.ParseConfig(d.Address)
	if err != nil {
		return err
	}
	db := stdlib.OpenDB(*config)
	defer db.Close()
	made, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../database/migrations"))
	if err == nil {
		_, err = made.UpTo(ctx, 20)
	}
	return err
}

func fill(ctx context.Context, d *Database) error {
	pool, err := pgxpool.New(ctx, d.Address)
	if err != nil {
		return err
	}
	defer pool.Close()
	ana, _, err := accounts.New(pool, true).SignUp(ctx, "Ana", "ana@example.com", "correct horse battery")
	if err != nil {
		return err
	}
	workspace, err := workspaces.New(pool, events.New(pool)).Create(ctx, ana.ID, "Acme")
	if err != nil {
		return err
	}
	folder, err := files.OpenFolder(d.place.Files())
	if err != nil {
		return err
	}
	for _, text := range []string{"the plan", "the drawing"} {
		if _, err := files.New(pool, folder, 1<<20).Upload(ctx, workspace.ID, ana.ID, "plan.txt", int64(len(text)), strings.NewReader(text)); err != nil {
			return err
		}
	}
	return nil
}

const (
	asBefore = "state: Ana, new: false, databases: [workngn]\n"
	updated  = "state: Ana the newer, new: true, databases: [workngn]\n"
	later    = "state: Ana, later, new: true, databases: [workngn]\n"
	after    = "state: Ana, after, new: false, databases: [workngn]\n"
)

type home struct {
	*testing.T
	folder, postgres string
	port             int
	backup           string // the step opens this one instead of starting
}

// aWorkngn has an account and two uploaded files, and isn't running.
func aWorkngn(t *testing.T) home {
	t.Helper()
	h := aFolder(t)
	h.expect("fill", 0, asBefore)
	return h
}

func aFolder(t *testing.T) home {
	t.Helper()
	postgres := os.Getenv("TEST_LOCAL_POSTGRES")
	if postgres == "" {
		initdb, err := exec.LookPath("initdb")
		if err != nil && os.Getenv("CI") != "" {
			t.Fatal("no Postgres for these tests: ", err)
		} else if err != nil {
			t.Skip("no Postgres for these tests: ", err)
		}
		postgres = filepath.Dir(filepath.Dir(initdb))
	}
	above, err := os.MkdirTemp("/tmp", "u ") // the path of a socket can't be long
	if err != nil {
		t.Fatal(err)
	}
	above, _ = filepath.EvalSymlinks(above)
	t.Cleanup(func() { os.RemoveAll(above) })
	return home{T: t, folder: filepath.Join(above, "it's a+b"), postgres: postgres, port: porttest.Free(t)}
}

func (h home) begin(step string) (*exec.Cmd, *strings.Builder) {
	h.Helper()
	program, said := exec.Command(os.Args[0]), &strings.Builder{}
	program.Env = append(os.Environ(), stepName+"="+step, "TEST_UPDATE_FOLDER="+h.folder, "TEST_UPDATE_PORT="+strconv.Itoa(h.port), "TEST_LOCAL_POSTGRES="+h.postgres, "TEST_UPDATE_OPEN="+h.backup,
		"PATH="+filepath.Join(h.postgres, "bin")+":"+os.Getenv("PATH"))
	program.Stdout, program.Stderr = said, said
	program.WaitDelay = 5 * time.Second // a killed one leaves its Postgres, which has the output too
	if err := program.Start(); err != nil {
		h.Fatal(err)
	}
	return program, said
}

func (h home) expect(step string, code int, want ...string) {
	h.Helper()
	program, said := h.begin(step)
	program.Wait()
	for _, one := range want {
		if program.ProcessState.ExitCode() != code || !strings.Contains(said.String(), one) {
			h.Fatalf("%s ended with %d, and not with %d and %q: %s", step, program.ProcessState.ExitCode(), code, one, said)
		}
	}
}

// open is a step that opens a backup.
func (h home) open(step, backup string, code int, want ...string) {
	h.Helper()
	h.backup = backup
	h.expect(step, code, want...)
}

func (h home) backups(kind string) []string {
	return (&Place{Folder: h.folder}).backups(kind)
}

func (h home) uploads() (paths []string) {
	paths, _ = filepath.Glob(filepath.Join(h.folder, "files", "*-*"))
	return paths
}

func TestAnUpdateAndTheWayBack(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	h.expect("start", 0, asBefore)
	if _, err := os.Stat(filepath.Join(h.folder, "backups")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a start without an update made a backup: %v", err)
	}
	h.expect("back", 1, "nothing was changed", asBefore) // there was no update

	h.expect("newer", 0, "The backup is "+h.folder, updated)
	saved := h.backups(beforeUpdate)
	if len(saved) != 1 {
		t.Fatalf("backups: %v", saved)
	}
	from, err := os.Open(saved[0])
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	if report, err := backup.Check(from); err != nil || report.Files != 2 {
		t.Errorf("%+v, %v", report, err)
	}
	for _, path := range []string{saved[0], filepath.Dir(saved[0])} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("others can open %s: %v, %v", path, info, err)
		}
	}
	h.expect("newer", 0, updated) // the next start changes nothing
	if again := h.backups(beforeUpdate); !slices.Equal(again, saved) {
		t.Errorf("a start without an update made a backup: %v", again)
	}

	h.expect("newer-write", 0, "Ana, later")
	h.expect("start", 1, database.ErrNewer.Error(), "Ana, later")
	// Since then, one file was deleted, and one was cut off by an earlier try.
	uploads := h.uploads()
	if err := errors.Join(os.Remove(uploads[0]), os.Truncate(uploads[1], 3)); err != nil {
		t.Fatal(err)
	}
	h.expect("back", 0, "Everything is as it was on", asBefore)
	var texts []string
	for _, path := range h.uploads() {
		text, _ := os.ReadFile(path)
		texts = append(texts, string(text))
	}
	if slices.Sort(texts); !slices.Equal(texts, []string{"the drawing", "the plan"}) {
		t.Errorf("uploaded files after going back: %q", texts)
	}
	present := h.backups(beforeBack)
	if len(present) != 1 {
		t.Fatalf("what came after the update isn't saved: %v", present)
	}
	later, err := os.Open(present[0])
	if err != nil {
		t.Fatal(err)
	}
	defer later.Close()
	if _, err := backup.CheckNewerToo(later); err != nil {
		t.Error(err)
	}
	h.expect("start", 0, asBefore)
	h.expect("newer", 0, updated)
}

// wentBack has a week that somebody wrote with the newer version, in a backup, and is as it was before the update.
func wentBack(t *testing.T) (h home, week string) {
	t.Helper()
	h = aWorkngn(t)
	h.expect("newer", 0, updated)
	h.expect("newer-write", 0, later)
	h.expect("back", 0, asBefore, "run this command with it: server local-open-backup POSTGRES-FOLDER "+beforeBack)
	return h, filepath.Base(h.backups(beforeBack)[0])
}

func TestOpeningWhatWasWrittenBeforeGoingBack(t *testing.T) {
	t.Parallel()
	h, week := wentBack(t)
	h.expect("newer", 0, updated)
	uploads := h.uploads()
	if err := os.Remove(uploads[0]); err != nil {
		t.Fatal(err)
	}
	h.open("newer", week, 0, "Everything is as it was on", "server local-open-backup POSTGRES-FOLDER "+beforeOpen, later)
	if again := h.uploads(); !slices.Equal(again, uploads) {
		t.Errorf("uploaded files: %q, and not %q", again, uploads)
	}
	h.expect("newer", 0, later)

	// What it replaced comes back in the same way, also with the whole path.
	h.open("newer", h.backups(beforeOpen)[0], 0, updated)
	h.expect("back", 0, asBefore)

	// Without another update first, opening is one. So the way back finds what people wrote in between.
	h.expect("write", 0, after)
	h.open("newer", week, 0, later)
	h.expect("back", 0, after)
}

// A program from before the note was cut off on the way back, right after the step that counts. Then this backup is the
// only copy of what people wrote.
func TestABackupInUseWithoutANoteStays(t *testing.T) {
	t.Parallel()
	h, week := wentBack(t)
	h.expect("forget", 0)
	folder := filepath.Join(h.folder, "backups")
	if err := os.Rename(filepath.Join(folder, week), filepath.Join(folder, unused+week)); err != nil {
		t.Fatal(err)
	}
	h.expect("newer", 0, updated)
	h.expect("back", 0, asBefore)
	h.open("newer", week, 0, later)
}

func TestLookingIntoSeveralBackupsLosesNothing(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	h.expect("newer", 0, updated)
	h.expect("newer-write", 0, later)
	first := filepath.Base(h.backups(beforeUpdate)[0])
	h.open("newer", first, 0, updated)
	present := filepath.Base(h.backups(beforeOpen)[0])
	for range kept {
		h.open("newer", first, 0, updated)
	}
	h.open("newer", present, 0, later)
}

func TestOpeningABackupThatFails(t *testing.T) {
	t.Parallel()
	h, week := wentBack(t)
	first := filepath.Base(h.backups(beforeUpdate)[0])
	h.open("start", week, 1, "only a newer version", asBefore)
	h.open("newer", "../"+week, 1, "there is no backup", "This version can open:\n  "+first, week, asBefore)
	h.open("newer-full", week, 1, "nothing was changed", "MB are missing", asBefore)
	h.open("newer-broken", first, 1, "nothing was changed", "a change that doesn't work", asBefore)
	h.open("newer", week, 0, later)
	h.open("start", first, 1, "from a newer version", later)

	path := filepath.Join(h.folder, "backups", week)
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, whole[:len(whole)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	h.open("newer", week, 1, "nothing was changed", "damaged", later)
	h.expect("newer", 0, later)
}

// Before and after the step that counts, the database can have the same version. Whatever was there is never lost.
func TestOpeningABackupThatIsCutOff(t *testing.T) {
	t.Parallel()
	h, week := wentBack(t)
	first := filepath.Base(h.backups(beforeUpdate)[0])
	h.open("newer", week, 0, later)
	for number, moment := range []time.Duration{300, 700, 1100, 1500, 1800, 2100} {
		h.backup = first
		program, said := h.begin("newer-slow")
		time.Sleep(moment * time.Millisecond)
		program.Process.Signal([]os.Signal{syscall.SIGKILL, os.Interrupt}[number%2])
		program.Wait()
		h.backup = ""
		look, state := h.begin("newer")
		look.Wait()
		t.Logf("after %d ms: %q, then %q", moment, said, state)
		switch {
		case strings.Contains(state.String(), later):
		case strings.Contains(state.String(), updated):
			h.open("newer", h.backups(beforeOpen)[0], 0, later)
		default:
			t.Errorf("cut off after %d ms: %s\nthen: %s", moment, said, state)
		}
	}

	// Cut off right after that step: the only backup of what was there still has the name of a try.
	h.open("newer", first, 0, updated)
	saved := h.backups(beforeOpen)[0]
	if err := os.Rename(saved, filepath.Join(filepath.Dir(saved), unused+filepath.Base(saved))); err != nil {
		t.Fatal(err)
	}
	h.open("newer-broken", first, 1, "a change that doesn't work", updated)
	h.open("newer", saved, 0, later)
}

// Somebody lost their computer. They bring the backup to a new one before Workngn has ever started there.
func TestABackupOnANewComputer(t *testing.T) {
	t.Parallel()
	old, h := aWorkngn(t), aFolder(t)
	old.expect("write", 0, after)
	old.expect("save", 0, "saved: ")
	saved := old.backups("")[0]
	whole, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(h.folder, "backups")
	if err := errors.Join(os.MkdirAll(backups, 0o755), os.WriteFile(filepath.Join(h.folder, ".DS_Store"), nil, 0o644),
		os.WriteFile(filepath.Join(backups, filepath.Base(saved)), whole, 0o644)); err != nil {
		t.Fatal(err)
	}
	h.expect("fill", 0, asBefore)
	h.open("start", filepath.Base(saved), 0, after)
	h.expect("start", 0, after)
}

func TestAFirstStartThatWasCutOffGoesOn(t *testing.T) {
	t.Parallel()
	h := aFolder(t)
	h.expect("half", 0, "")
	h.expect("fill", 0, asBefore)
	if _, err := os.Stat(filepath.Join(h.folder, "backups")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("it made a backup of nothing: %v", err)
	}
}

// Workngn and Workngn Beta can run at the same computer. Each has a folder of its own.
func TestAnUpdateOfOneAppLeavesTheOther(t *testing.T) {
	t.Parallel()
	stable, beta := aWorkngn(t), aWorkngn(t)
	stable.expect("newer", 0, updated)
	beta.expect("start", 0, asBefore)
	if made := beta.backups(""); len(made) != 0 {
		t.Errorf("the other app has %v", made)
	}
	beta.expect("newer", 0, updated)
	beta.expect("back", 0, asBefore)
	stable.expect("newer", 0, updated)
	if made := stable.backups(""); len(made) != 1 || !strings.HasPrefix(made[0], stable.folder) {
		t.Errorf("the first app has %v", made)
	}
}

// The start neither makes an empty database nor deletes the only one that is left.
func TestAMissingDatabaseIsRefused(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	h.expect("lose", 0, "")
	h.expect("start", 1, "is missing, but another one")
	h.expect("newer", 1, "is missing, but another one")
	program := exec.Command(filepath.Join(h.postgres, "bin", "postgres"), "--single", "-D", filepath.Join(h.folder, "data"), "postgres")
	program.Env, program.Stdin = append(os.Environ(), "LC_ALL=C"), strings.NewReader("ALTER DATABASE "+pastName+" RENAME TO "+user+"\n")
	if out, err := program.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	h.expect("start", 0, asBefore)
}

// Whatever fails, the program from before finds everything as it was.
func TestAnUpdateThatFails(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	unchanged := func(why string) {
		t.Helper()
		h.expect("start", 0, asBefore)
		if halves, _ := filepath.Glob(filepath.Join(h.folder, "backups", "half-*")); len(halves) > 0 {
			t.Errorf("%s: %v is still there", why, halves)
		}
	}
	h.expect("newer-full", 1, "the update didn't begin", "MB are missing", asBefore)
	unchanged("no space")

	backups := filepath.Join(h.folder, "backups")
	os.RemoveAll(backups)
	if err := os.WriteFile(backups, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.expect("newer", 1, "the update didn't begin", asBefore)
	os.Remove(backups)

	// Postgres's program for backups stops in the middle.
	whole := h.postgres
	h.postgres = filepath.Join(filepath.Dir(h.folder), "broken")
	if err := errors.Join(os.MkdirAll(filepath.Join(h.postgres, "bin"), 0o700),
		os.WriteFile(filepath.Join(h.postgres, "bin", "pg_dump"), []byte("#!/bin/sh\necho half\nexit 1\n"), 0o700)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"postgres", "initdb", "pg_restore"} {
		if err := os.WriteFile(filepath.Join(h.postgres, "bin", name), []byte("#!/bin/sh\nexec '"+filepath.Join(whole, "bin", name)+"' \"$@\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h.expect("newer", 1, "the update didn't begin", asBefore)
	h.postgres = whole
	if saved := h.backups(""); len(saved) != 0 {
		t.Errorf("half a backup counts as one: %v", saved)
	}
	unchanged("a broken backup")

	// The disk fills up while the backup is loaded, and has space again once that is cleaned up.
	h.postgres = filepath.Join(filepath.Dir(h.folder), "broken")
	for name, script := range map[string]string{
		"pg_dump":    "exec '" + filepath.Join(whole, "bin", "pg_dump") + "' \"$@\"",
		"pg_restore": "echo 'pg_restore: error: could not extend file \"base/1/2\": No space left on device' >&2\nexit 1",
	} {
		if err := os.WriteFile(filepath.Join(h.postgres, "bin", name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h.expect("newer", 1, "the update didn't work", errFull.Error(), asBefore)
	h.postgres = whole
	unchanged("a full disk")

	h.expect("newer-broken", 1, "the update didn't work", "a change that doesn't work", asBefore)
	unchanged("a broken change")
	for range 3 {
		h.expect("newer-broken", 1, "the update didn't work")
	}
	if failed := h.backups(unused); len(failed) != 1 {
		t.Errorf("after four tries, there are %d backups of them", len(failed))
	}

	// Good backups outlive any number of failed tries, on the way back too.
	h.expect("newer", 0, updated)
	good := h.backups(beforeUpdate)
	if len(good) != 1 || len(h.backups(unused)) != 0 {
		t.Fatalf("%v, and of failed tries %v", good, h.backups(unused))
	}
	h.expect("back", 0, asBefore)
	for range 4 {
		h.expect("newer-broken", 1, "the update didn't work")
	}
	if still := h.backups(beforeUpdate); !slices.Equal(still, good) {
		t.Errorf("failed tries changed %v to %v", good, still)
	}

	// Cut off right after the step that counts: the backup is in use, only its name is old.
	h.expect("newer", 0, updated)
	newest := h.backups(beforeUpdate)[0]
	if err := os.Rename(newest, filepath.Join(backups, unused+filepath.Base(newest))); err != nil {
		t.Fatal(err)
	}
	h.expect("start", 1, database.ErrNewer.Error())
	if again := h.backups(beforeUpdate); len(again) != 2 || again[0] != newest {
		t.Errorf("the last way back isn't among %v", again)
	}
	h.expect("back", 0, asBefore)
}

// Wherever an update is cut off, either the old or the new program finds everything.
func TestAnUpdateThatIsCutOff(t *testing.T) {
	t.Parallel()
	h := aWorkngn(t)
	for number, moment := range []time.Duration{0, 200, 400, 600, 800, 1000, 1300, 1600, 2000} {
		signal := os.Signal(syscall.SIGKILL)
		if number%3 == 2 {
			signal = os.Interrupt
		}
		program, said := h.begin("newer-slow")
		time.Sleep(moment * time.Millisecond)
		program.Process.Signal(signal)
		program.Wait()
		t.Logf("after %d ms: %q", moment, said)
		look, state := h.begin("start")
		look.Wait()
		switch {
		case strings.Contains(state.String(), asBefore) && look.ProcessState.Success():
		case strings.Contains(state.String(), updated) && strings.Contains(state.String(), database.ErrNewer.Error()):
			h.expect("back", 0, asBefore)
		default:
			t.Errorf("cut off after %d ms: %s\nthen: %s", moment, said, state)
		}
	}
	h.expect("newer", 0, updated)
}

func TestOnlyTheNewestBackupsStay(t *testing.T) {
	t.Parallel()
	p := &Place{Folder: t.TempDir()}
	if err := os.Mkdir(p.path("backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	name := func(day int, kind string) string {
		return p.path("backups", fmt.Sprintf("%s202612%02d-120000.000000.tar", kind, day))
	}
	for day := 10; day <= 15; day++ {
		for _, path := range []string{name(day, beforeUpdate), name(day, beforeBack), p.path("backups", fmt.Sprint("my own ", day, ".tar"))} {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.deleteOld(beforeUpdate, name(10, beforeUpdate)) // it's the newest, but the clock was wrong
	if got, want := p.backups(beforeUpdate), []string{name(15, beforeUpdate), name(14, beforeUpdate), name(10, beforeUpdate)}; !slices.Equal(got, want) {
		t.Errorf("%v stay, not %v", got, want)
	}
	if others := append(p.backups(beforeBack), p.backups("my own ")...); len(others) != 12 {
		t.Errorf("only %d of 12 others are left", len(others))
	}
}
