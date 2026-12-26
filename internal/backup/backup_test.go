package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/channels"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

// The way back: everything is there again, in a new place, and people can go on.
func TestRoundTrip(t *testing.T) {
	t.Parallel()
	old := newPlace(t)
	old.fill()
	copied, report := old.backUp()
	if report != (Report{Files: 2}) {
		t.Errorf("backup: %+v", report)
	}
	before := old.content()

	fresh := emptyPlace(t)
	if report, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(copied)); err != nil || report.Files != 2 {
		t.Fatalf("%+v, %v", report, err)
	}
	if after := fresh.content(); after != before {
		t.Errorf("something is different.\nbefore:\n%s\nafter:\n%s", before, after)
	}
	fresh.open()
	if _, _, err := fresh.people.SignIn(t.Context(), "ana@example.com", password, "127.0.0.1"); err != nil {
		t.Error(err)
	}
	fresh.workspace, fresh.channel, fresh.ana = old.workspace, old.channel, old.ana
	fresh.say("after the restore", "a new file")
	// The next start updates the database.
	if err := database.Migrate(t.Context(), fresh.address); err != nil {
		t.Error(err)
	}
}

// Someone writes while the backup runs. It holds one moment: all of a message, or nothing of it.
func TestBackupIsOneMoment(t *testing.T) {
	t.Parallel()
	old := newPlace(t)
	old.fill()
	before := old.content()
	var copied bytes.Buffer
	first := true
	if _, err := Write(t.Context(), old.address, old.folder, writerFunc(func(p []byte) (int, error) {
		if first {
			first = false
			old.say("too late", "for this backup")
		}
		return copied.Write(p)
	})); err != nil {
		t.Fatal(err)
	}
	fresh := emptyPlace(t)
	if _, err := Restore(t.Context(), fresh.address, fresh.folder, &copied); err != nil {
		t.Fatal(err)
	}
	if after := fresh.content(); after != before || old.content() == before {
		t.Error("the backup holds more than its first moment, or the message wasn't written")
	}
}

func TestRestoreNeverOverwrites(t *testing.T) {
	t.Parallel()
	old := newPlace(t)
	old.fill()
	copied, _ := old.backUp()

	used := newPlace(t)
	used.fill()
	before := used.content()
	if _, err := Restore(t.Context(), used.address, used.folder, bytes.NewReader(copied)); !errors.Is(err, ErrDatabaseUsed) {
		t.Errorf("a used database: %v", err)
	}
	if used.content() != before {
		t.Error("the used database or its folder changed")
	}
	// A database that was only prepared counts too.
	prepared := newPlace(t)
	if _, err := Restore(t.Context(), prepared.address, prepared.folder, bytes.NewReader(copied)); !errors.Is(err, ErrDatabaseUsed) {
		t.Errorf("a prepared database: %v", err)
	}
	fresh := emptyPlace(t)
	if _, err := Restore(t.Context(), fresh.address, used.folder, bytes.NewReader(copied)); !errors.Is(err, ErrFolderUsed) {
		t.Errorf("a used folder: %v", err)
	}
	if _, err := Restore(t.Context(), fresh.address, nil, bytes.NewReader(copied)); !errors.Is(err, ErrNoFolder) {
		t.Errorf("no folder: %v", err)
	}
	fresh.expectNothing("after refusing")
	if used.content() != before {
		t.Error("the used folder changed")
	}
}

// A copy that is cut off or damaged must leave nothing, so that the next try can work.
func TestBrokenBackups(t *testing.T) {
	t.Parallel()
	old := newPlace(t)
	old.fill()
	copied, _ := old.backUp()
	fresh := emptyPlace(t)
	restore := func(name string, content []byte) {
		t.Helper()
		if _, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(content)); err == nil {
			t.Fatalf("%s: it says that all is well", name)
		}
		if _, err := Check(bytes.NewReader(content)); err == nil {
			t.Errorf("%s: the check says that all is well", name)
		}
		fresh.expectNothing(name)
	}
	restore("empty", nil)
	restore("something else", []byte(strings.Repeat("not a backup ", 100)))
	end := bytes.LastIndex(copied, []byte(lastName))
	for part := 1; part < 12; part++ {
		restore(fmt.Sprintf("cut off after %d of 12 parts", part), copied[:end*part/12])
	}
	restore("only the end is missing", copied[:end])
	for _, text := range []string{"the plan as text", "PGDMP"} { // in a file, and in the database
		place := bytes.Index(copied, []byte(text))
		if place < 0 {
			t.Fatalf("%q isn't in the backup", text)
		}
		damaged := bytes.Clone(copied)
		damaged[place+3] ^= 1
		restore("damaged at "+text, damaged)
	}
	// One wrong bit in the database's last piece, which can be as short as one byte. Behind it, the tar file is filled up with
	// zeros that belong to nothing, and there a wrong bit changes nothing.
	short, last := shortLastPiece(t, copied)
	damaged := bytes.Clone(short)
	damaged[last] ^= 1
	restore("damaged in the last piece", damaged)

	// The whole database has arrived, but the line is slow, and only the end shows that a file is damaged.
	damaged = bytes.Clone(copied)
	damaged[bytes.Index(copied, []byte("the plan as text"))] ^= 1
	slow := io.MultiReader(bytes.NewReader(damaged[:end]), readerFunc(func([]byte) (int, error) {
		time.Sleep(time.Second)
		return 0, io.EOF
	}), bytes.NewReader(damaged[end:]))
	if _, err := Restore(t.Context(), fresh.address, fresh.folder, slow); !errors.Is(err, errDamaged) {
		t.Errorf("a slow and damaged one: %v", err)
	}
	fresh.expectNothing("a slow and damaged one")

	if _, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(copied)); err != nil {
		t.Errorf("the whole one doesn't work afterwards: %v", err)
	}
}

// shortLastPiece writes the same backup again, with only one byte in the database's last piece, and says where that byte is.
func shortLastPiece(t *testing.T, copied []byte) (short []byte, at int) {
	t.Helper()
	var out bytes.Buffer
	to := &writer{tar: tar.NewWriter(&out), sum: sha256.New()}
	var data []byte
	add := func(name string, content []byte) {
		if err := to.add(name, int64(len(content)), bytes.NewReader(content)); err != nil {
			t.Fatal(err)
		}
	}
	from := tar.NewReader(bytes.NewReader(copied))
	for {
		entry, err := from.Next()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(from)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasPrefix(entry.Name, databaseName):
			data = append(data, content...)
		case entry.Name != lastName:
			add(entry.Name, content)
		default:
			end := len(data) - 1
			add(databaseName+"000001", data[:end/2])
			add(databaseName+"000002", data[end/2:end])
			add(databaseName+"000003", data[end:])
			at = out.Len() - 1
			if err := to.addJSON(lastName, trailer{SHA256: hex.EncodeToString(to.sum.Sum(nil))}); err != nil {
				t.Fatal(err)
			}
			if err := to.tar.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := Check(bytes.NewReader(out.Bytes())); err != nil {
				t.Fatalf("the backup with a short last piece: %v", err)
			}
			return out.Bytes(), at
		}
	}
}

// Two people restore into the same empty place at once. The one who is too late must not delete what the
// other one saved.
func TestTwoRestoresAtOnce(t *testing.T) {
	t.Parallel()
	source := newPlace(t)
	source.fill()
	copied, _ := source.backUp()
	target := emptyPlace(t)
	at := bytes.Index(copied, []byte("files/")) // the first file begins here, after the look whether the place is empty
	id := string(copied[at+len("files/"):][:36])
	other := readerFunc(func([]byte) (int, error) {
		if _, err := target.folder.Save(id, strings.NewReader("saved by the other one")); err != nil {
			t.Error(err)
		}
		return 0, io.EOF
	})
	if _, err := Restore(t.Context(), target.address, target.folder, io.MultiReader(bytes.NewReader(copied[:at]), other, bytes.NewReader(copied[at:]))); err == nil {
		t.Error("it restored over the other one's file")
	}
	if got, err := os.ReadFile(filepath.Join(target.path, id)); err != nil || string(got) != "saved by the other one" {
		t.Errorf("%q, %v", got, err)
	}
}

func TestABackupFromANewerVersion(t *testing.T) {
	t.Parallel()
	old := newPlace(t)
	old.exec("INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)")
	copied, _ := old.backUp()
	fresh := emptyPlace(t)
	if _, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(copied)); !errors.Is(err, database.ErrNewer) {
		t.Errorf("%v", err)
	}
	if _, err := Check(bytes.NewReader(copied)); !errors.Is(err, database.ErrNewer) {
		t.Errorf("the check: %v", err)
	}
	fresh.expectNothing("a newer backup")
}

// A lost file must not stop the backup of everything else, but someone has to hear about it.
func TestAMissingFile(t *testing.T) {
	t.Parallel()
	old := newPlace(t)
	old.fill()
	names, err := os.ReadDir(old.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(old.path, names[0].Name())); err != nil {
		t.Fatal(err)
	}
	copied, report := old.backUp()
	if report != (Report{Files: 1, Missing: 1}) {
		t.Errorf("backup: %+v", report)
	}
	if report, err := Check(bytes.NewReader(copied)); err != nil || report != (Report{Files: 1, Missing: 1}) {
		t.Errorf("check: %+v, %v", report, err)
	}
	if missing, err := Missing(bytes.NewReader(copied)); err != nil || missing != 1 {
		t.Errorf("at its end: %d, %v", missing, err)
	}
	for _, size := range []int{0, 100, len(copied) - 1, len(copied) - 512} {
		if _, err := Missing(bytes.NewReader(copied[:size])); err == nil {
			t.Errorf("only %d bytes of it are enough", size)
		}
	}
	fresh := emptyPlace(t)
	if report, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(copied)); err != nil || report != (Report{Files: 1, Missing: 1}) {
		t.Errorf("%+v, %v", report, err)
	}
	if _, err := Write(t.Context(), old.address, nil, &bytes.Buffer{}); !errors.Is(err, ErrNoFolder) {
		t.Errorf("without a folder: %v", err)
	}
	if _, err := Write(t.Context(), emptyPlace(t).address, nil, &bytes.Buffer{}); err == nil {
		t.Error("it backs up a database with nothing in it")
	}
}

// The database's programs show their settings to everyone on the computer, so no password goes there.
func TestThePasswordIsNotShown(t *testing.T) {
	arguments, environment, err := connection("postgres://ana:secret%2F1@db.example.com:5433/work?sslmode=disable&pool_max_conns=5")
	if err != nil || arguments != "postgres://ana@db.example.com:5433/work?sslmode=disable" || environment != "PGPASSWORD=secret/1" {
		t.Errorf("%q %q %v", arguments, environment, err)
	}
	if _, _, err := connection("host=db.example.com password=secret"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("%v", err)
	}
}

// On a Mac, programs keep their data in "Application Support". A server on one computer reaches its database there.
func TestASocketInAFolderWithASpaceAndAPlus(t *testing.T) {
	t.Parallel()
	old, fresh := newPlace(t), emptyPlace(t)
	old.fill()
	before := old.content()
	old.address, fresh.address = throughSocket(t, old.address), throughSocket(t, fresh.address)
	copied, _ := old.backUp()
	if _, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(copied)); err != nil {
		t.Fatal(err)
	}
	if after := fresh.content(); after != before {
		t.Errorf("something is different.\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestEverySettingOfTheAddressArrives(t *testing.T) {
	const folder = "/Users/ana/Application Support/a+b"
	want := "postgres:///workngn?host=" + strings.ReplaceAll(url.QueryEscape(folder), "+", "%20") + "&sslmode=disable&user=workngn"
	for _, address := range []string{ // a plus sign can be written in both ways
		"postgres:///workngn?host=/Users/ana/Application%20Support/a%2Bb&user=workngn&sslmode=disable&password=a%20b%2Bc",
		"postgres:///workngn?host=/Users/ana/Application%20Support/a+b&user=workngn&sslmode=disable&password=a%20b+c",
	} {
		arguments, environment, err := connection(address)
		if err != nil || arguments != want || environment != "PGPASSWORD=a b+c" {
			t.Errorf("%q %q %v, want %q", arguments, environment, err, want)
		}
	}
}

// throughSocket makes a way to the same database through a socket file, in a folder with a space and a plus.
func throughSocket(t *testing.T, address string) string {
	t.Helper()
	to, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := os.MkdirTemp("", "a b+c") // t.TempDir is too long for a socket file
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	listener, err := net.Listen("unix", filepath.Join(folder, ".s.PGSQL.5432"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	server := to.Host
	go func() {
		for {
			from, err := listener.Accept()
			if err != nil {
				return
			}
			database, err := net.Dial("tcp", server)
			if err != nil {
				from.Close()
				continue
			}
			go func() { io.Copy(database, from); database.Close() }()
			go func() { io.Copy(from, database); from.Close() }()
		}
	}()
	settings := to.Query()
	settings.Set("host", folder)
	settings.Set("port", "5432")
	to.Host, to.RawQuery = "", strings.ReplaceAll(settings.Encode(), "+", "%20")
	return to.String()
}

const password = "correct horse battery"

// place is a server's database and folder.
type place struct {
	t             *testing.T
	address, path string
	folder        *files.Folder

	db                      *pgxpool.Pool
	people                  *accounts.Service
	uploads                 *files.Service
	chat                    *messages.Service
	workspace, channel, ana string
}

func emptyPlace(t *testing.T) *place {
	t.Helper()
	p := &place{t: t, address: dbtest.Empty(t), path: t.TempDir()}
	folder, err := files.OpenFolder(p.path)
	if err != nil {
		t.Fatal(err)
	}
	p.folder = folder
	return p
}

func newPlace(t *testing.T) *place {
	t.Helper()
	p := emptyPlace(t)
	if err := database.Migrate(t.Context(), p.address); err != nil {
		t.Fatal(err)
	}
	p.open()
	return p
}

func (p *place) open() {
	p.t.Helper()
	pool, err := database.Open(p.t.Context(), dbtest.Pooled(p.address))
	p.check(err)
	p.t.Cleanup(pool.Close)
	p.db, p.people = pool, accounts.New(pool, true)
	p.uploads, p.chat = files.New(pool, p.folder, 1<<30), messages.New(pool, events.New(pool))
}

// fill writes enough that the database's part has several pieces.
func (p *place) fill() {
	p.t.Helper()
	ana, _, err := p.people.SignUp(p.t.Context(), "Ana", "ana@example.com", password)
	p.check(err)
	log := events.New(p.db)
	workspace, err := workspaces.New(p.db, log).Create(p.t.Context(), ana.ID, "Acme")
	p.check(err)
	list, err := channels.New(p.db, log).List(p.t.Context(), workspace.ID, ana.ID)
	p.check(err)
	p.ana, p.workspace, p.channel = ana.ID, workspace.ID, list[0].ID
	for range 30 {
		p.say("Zoë says 你好 \\ ' \" \t "+rand.Text()+rand.Text(), "")
	}
	p.say("the plan", "the plan as text")
	p.say("", "\x00\x01 not text")
}

func (p *place) say(text, file string) {
	p.t.Helper()
	var ids []string
	if file != "" {
		uploaded, err := p.uploads.Upload(p.t.Context(), p.workspace, p.ana, "plan.txt", int64(len(file)), strings.NewReader(file))
		p.check(err)
		ids = append(ids, uploaded.ID)
	}
	var id string
	p.check(p.db.QueryRow(p.t.Context(), "SELECT uuidv7()::text").Scan(&id))
	_, err := p.chat.Send(p.t.Context(), p.workspace, p.channel, p.ana, id, text, ids...)
	p.check(err)
}

func (p *place) backUp() ([]byte, Report) {
	p.t.Helper()
	var copied bytes.Buffer
	report, err := Write(p.t.Context(), p.address, p.folder, &copied)
	p.check(err)
	return copied.Bytes(), report
}

// content describes every line of every table, every counter and every file.
func (p *place) content() string {
	p.t.Helper()
	conn := dbtest.Connect(p.t, p.address)
	defer conn.Close(context.Background())
	rows, _ := conn.Query(p.t.Context(), "SELECT relname::text, relkind::text FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'S') ORDER BY 1")
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Name, Kind string }])
	p.check(err)
	if len(tables) < 20 {
		p.t.Fatalf("only %d tables", len(tables))
	}
	var all strings.Builder
	for _, table := range tables {
		what := "t"
		if table.Kind == "S" {
			what = "t.last_value"
		}
		var lines int
		var sum string
		p.check(conn.QueryRow(p.t.Context(), fmt.Sprintf(`SELECT count(*), coalesce(md5(string_agg(%[1]s::text, E'\n' ORDER BY %[1]s::text)), '') FROM %[2]s AS t`,
			what, pgx.Identifier{table.Name}.Sanitize())).Scan(&lines, &sum))
		fmt.Fprintln(&all, table.Name, lines, sum)
	}
	names, err := os.ReadDir(p.path)
	p.check(err)
	for _, name := range names {
		content, err := os.ReadFile(filepath.Join(p.path, name.Name()))
		p.check(err)
		fmt.Fprintf(&all, "%s %q\n", name.Name(), content)
	}
	return all.String()
}

func (p *place) expectNothing(when string) {
	p.t.Helper()
	conn := dbtest.Connect(p.t, p.address)
	defer conn.Close(context.Background())
	var things int
	p.check(conn.QueryRow(p.t.Context(), "SELECT count(*) FROM pg_class WHERE relnamespace = 'public'::regnamespace").Scan(&things))
	names, err := os.ReadDir(p.path)
	p.check(err)
	if things != 0 || len(names) != 0 {
		p.t.Fatalf("%s: %d things in the database and %d files are left", when, things, len(names))
	}
}

func (p *place) exec(sql string) {
	p.t.Helper()
	_, err := p.db.Exec(p.t.Context(), sql)
	p.check(err)
}

func (p *place) check(err error) {
	p.t.Helper()
	if err != nil {
		p.t.Fatal(err)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestMain(m *testing.M) {
	pieceSize = 5000 // so that small tests have several pieces too
	os.Exit(m.Run())
}
