package files_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/workspaces"
)

// The content decides, and the name never does.
func TestTheContentDecidesTheType(t *testing.T) {
	t.Parallel()
	s := setUp(t, 10_000)
	for _, try := range []struct{ name, content, want string }{
		{"photo.html", pngOf(3, 2), "image/png"},
		{"a.jpg", jpegOf(3, 2, nil), "image/jpeg"},
		{"a.gif", gifOf(3, 2), "image/gif"},
		{"a.webp", webpOf("VP8 ", "\x00\x00\x00\x9d\x01\x2a\x03\x00\x02\x00"), "image/webp"},
		{"a.pdf", "%PDF-1.7", "application/pdf"},
		{"photo.png", "<!DOCTYPE html><script>alert(1)</script>", files.Unknown},
		{"photo.png", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, files.Unknown},
		{"photo.png", `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"/>`, files.Unknown},
		{"photo.png", " %PDF-1.7", files.Unknown},
		{"broken.png", "\x89PNG\r\n\x1a\n and nothing else", files.Unknown},
		{"icon.png", "\x00\x00\x01\x00", files.Unknown},
		{"empty.pdf", "", files.Unknown},
	} {
		if got := s.upload(t, try.name, try.content); got.Type != try.want || got.Name != try.name || got.Size != int64(len(try.content)) {
			t.Errorf("%q: %+v, want %s", try.content, got, try.want)
		}
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	s := setUp(t, 1000)
	for name, want := range map[string]string{
		"": "file", "Zoë's plan (2).txt": "Zoë's plan (2).txt", "../../etc/passwd": "passwd", `C:\secret\plan.txt`: "plan.txt",
		"a\r\nSet-Cookie: x.txt": "a Set-Cookie: x.txt", "evil\u202egnp.exe": "evilgnp.exe", "..": "file", "folder/": "file",
	} {
		if got := s.upload(t, name, "x"); got.Name != want {
			t.Errorf("%q became %q, want %q", name, got.Name, want)
		}
	}
	if _, err := s.Upload(t.Context(), s.acme, s.ana, strings.Repeat("x", 256), 1, strings.NewReader("x")); !errors.Is(err, files.ErrBadName) {
		t.Errorf("a long name: %v", err)
	}
}

// An upload that fails leaves nothing behind, and its place is free again.
func TestFailedUploadsLeaveNothing(t *testing.T) {
	t.Parallel()
	s := setUp(t, 10)
	for name, try := range map[string]struct {
		size    int64
		content io.Reader
		want    error
	}{
		"the line breaks":     {10, io.MultiReader(strings.NewReader("half"), broken{}), files.ErrIncomplete},
		"less than announced": {10, strings.NewReader("half"), files.ErrIncomplete},
		"more than announced": {4, strings.NewReader("more than four"), files.ErrIncomplete},
		"no size":             {-1, strings.NewReader("x"), files.ErrIncomplete},
		"too large":           {files.SizeLimit + 1, strings.NewReader("x"), files.ErrTooLarge},
		"no space":            {11, strings.NewReader("eleven char"), files.ErrFull},
	} {
		if _, err := s.Upload(t.Context(), s.acme, s.ana, "a", try.size, try.content); !errors.Is(err, try.want) {
			t.Errorf("%s: %v, want %v", name, err, try.want)
		}
		if lines, contents := s.count(t); lines != 0 || contents != 0 {
			t.Fatalf("%s: %d lines and %d contents are left", name, lines, contents)
		}
	}
	s.upload(t, "a", "ten chars!")
}

func TestAPictureWithTooManyNotesIsRefused(t *testing.T) {
	t.Parallel()
	s := setUp(t, 1<<30)
	content := gifOf(3, 2) + strings.Repeat("<GPS ", 1001)
	_, err := s.Upload(t.Context(), s.acme, s.ana, "a.gif", int64(len(content)), strings.NewReader(content))
	if !errors.Is(err, files.ErrTooManyNotes) {
		t.Fatalf("got %v", err)
	}
	if lines, contents := s.count(t); lines != 0 || contents != 0 {
		t.Errorf("%d lines and %d contents stayed", lines, contents)
	}
}

// The browser leaves in the middle. The clean-up after that must not depend on the same request.
func TestAnUploadThatIsCancelled(t *testing.T) {
	t.Parallel()
	s := setUp(t, 100)
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := s.Upload(ctx, s.acme, s.ana, "a", 10, readerFunc(func([]byte) (int, error) {
		cancel()
		return 0, context.Canceled
	})); err == nil {
		t.Fatal("it worked")
	}
	if lines, contents := s.count(t); lines != 0 || contents != 0 {
		t.Fatalf("%d lines and %d contents are left", lines, contents)
	}
}

// Many people upload at once, and only three files have space. An upload counts before it has arrived.
func TestUploadsAtOnceStayBelowTheLimit(t *testing.T) {
	t.Parallel()
	s := setUp(t, 35)
	const people = 12
	results := make(chan error, people)
	// Counting works, but writing waits. So without a lock of their own, several would count the same.
	hold, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(context.Background())
	var everyone []string
	for range people { // different ones, because the same person's uploads wait for each other anyway
		var person string
		if err := s.pool.QueryRow(t.Context(), `
			WITH person AS (INSERT INTO users (name, email, password_hash) VALUES ('Bo', gen_random_uuid() || '@example.com', '-') RETURNING id)
			INSERT INTO members (workspace_id, user_id, role) SELECT $1, id, 'member' FROM person RETURNING user_id::text`, s.acme).Scan(&person); err != nil {
			t.Fatal(err)
		}
		everyone = append(everyone, person)
	}
	if _, err := hold.Exec(t.Context(), "LOCK TABLE files IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	for _, person := range everyone {
		go func() {
			_, err := s.Upload(t.Context(), s.acme, person, "a", 10, strings.NewReader("ten chars!"))
			results <- err
		}()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for waiting := 0; waiting < 4; time.Sleep(10 * time.Millisecond) { // all of the pool's other connections
		if err := hold.QueryRow(ctx, "SELECT count(*) FROM pg_locks WHERE NOT granted AND (database IS NULL OR database = (SELECT oid FROM pg_database WHERE datname = current_database()))").Scan(&waiting); err != nil {
			t.Fatalf("waiting for four blocked uploads, saw %d: %v", waiting, err)
		}
	}
	if err := hold.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved := 0
	for range people {
		if err := <-results; err == nil {
			saved++
		} else if !errors.Is(err, files.ErrFull) {
			t.Error(err)
		}
	}
	if lines, contents := s.count(t); saved != 3 || lines != 3 || contents != 3 {
		t.Fatalf("saved %d, with %d lines and %d contents", saved, lines, contents)
	}
}

// Files that were never sent go after a day, whether they arrived completely or not. A sent one stays.
func TestCleanUp(t *testing.T) {
	t.Parallel()
	s := setUp(t, 1000)
	old, fresh, sent := s.upload(t, "old", "old"), s.upload(t, "fresh", "fresh"), s.upload(t, "sent", "sent")
	half := s.upload(t, "half", "half")
	s.exec(t, "INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text) SELECT $1, $2, id, $3, 1, '' FROM channels WHERE workspace_id = $1", s.acme, sent.ID, s.ana)
	s.exec(t, "UPDATE files SET message_id = id, place = 0 WHERE id = $1", sent.ID)
	s.exec(t, "UPDATE files SET type = NULL WHERE id = $1", half.ID)
	s.exec(t, "UPDATE files SET created_at = now() - interval '25 hours' WHERE id <> $1", fresh.ID)
	if err := s.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lines, contents := s.count(t); lines != 2 || contents != 2 {
		t.Fatalf("%d lines and %d contents are left", lines, contents)
	}
	for _, file := range []files.File{fresh, sent} {
		if got := s.read(t, file.ID); got != file.Name {
			t.Errorf("%s has %q", file.Name, got)
		}
	}
	if _, _, err := s.Open(t.Context(), s.acme, s.ana, old.ID); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the old one: %v", err)
	}
}

// A content that is already gone, because the server stopped in the middle, doesn't hold up the rest.
func TestCleanUpGoesOnAfterAStop(t *testing.T) {
	t.Parallel()
	s := setUp(t, 1000)
	one, _ := s.upload(t, "one", "one"), s.upload(t, "two", "two")
	s.exec(t, "UPDATE files SET removed_at = now()")
	if err := os.Remove(s.folder + "/" + one.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lines, contents := s.count(t); lines != 0 || contents != 0 {
		t.Fatalf("%d lines and %d contents are left", lines, contents)
	}
}

// One person can't fill the server with files that they never send. What waits for more than an hour
// gives way, because it's probably from a page that was closed.
func TestUnsentFilesOfOnePerson(t *testing.T) {
	t.Parallel()
	s := setUp(t, 1000)
	first := s.upload(t, "first", "x")
	for range files.UnsentLimit - 1 {
		s.upload(t, "a", "x")
	}
	refused := func() {
		t.Helper()
		if _, err := s.Upload(t.Context(), s.acme, s.ana, "a", 1, strings.NewReader("x")); !errors.Is(err, files.ErrUnsent) {
			t.Fatalf("one too many: %v", err)
		}
	}
	refused()
	if err := s.Delete(t.Context(), s.acme, s.ana, first.ID); err != nil {
		t.Fatal(err)
	}
	old := s.upload(t, "old", "x")
	refused()
	s.exec(t, "UPDATE files SET created_at = now() - interval '61 minutes' WHERE id = $1", old.ID)
	s.upload(t, "new", "x")
	refused()
	if _, _, err := s.Open(t.Context(), s.acme, s.ana, old.ID); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the old one: %v", err)
	}
}

// Without a folder there are no files, and the rest of the server works.
func TestWithoutAFolder(t *testing.T) {
	t.Parallel()
	s := setUp(t, 1000)
	off := files.New(s.pool, nil, 0)
	_, uploadErr := off.Upload(t.Context(), s.acme, s.ana, "a", 1, strings.NewReader("a"))
	_, _, openErr := off.Open(t.Context(), s.acme, s.ana, s.upload(t, "a", "a").ID)
	if !errors.Is(uploadErr, files.ErrNotSetUp) || !errors.Is(openErr, files.ErrNotSetUp) || off.CleanUp(t.Context()) != nil {
		t.Errorf("upload: %v, open: %v", uploadErr, openErr)
	}
}

type setup struct {
	*files.Service
	pool      *pgxpool.Pool
	folder    string
	acme, ana string
}

// setUp makes a workspace of Ana's, and space for so many bytes.
func setUp(t *testing.T, limit int64) setup {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := setup{pool: pool, folder: t.TempDir() + "/files"}
	folder, err := files.OpenFolder(s.folder)
	if err != nil {
		t.Fatal(err)
	}
	s.Service = files.New(pool, folder, limit)
	if err := pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ('Ana', 'ana@example.com', '-') RETURNING id::text").Scan(&s.ana); err != nil {
		t.Fatal(err)
	}
	acme, err := workspaces.New(pool, events.New(pool)).Create(t.Context(), s.ana, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	s.acme = acme.ID
	return s
}

func (s setup) upload(t *testing.T, name, content string) files.File {
	t.Helper()
	file, err := s.Upload(t.Context(), s.acme, s.ana, name, int64(len(content)), strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func (s setup) read(t *testing.T, id string) string {
	t.Helper()
	_, content, err := s.Open(t.Context(), s.acme, s.ana, id)
	if err != nil {
		t.Fatal(err)
	}
	defer content.Close()
	var all bytes.Buffer
	if _, err := io.Copy(&all, content); err != nil {
		t.Fatal(err)
	}
	return all.String()
}

func (s setup) exec(t *testing.T, sql string, values ...any) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), sql, values...); err != nil {
		t.Fatal(err)
	}
}

func (s setup) count(t *testing.T) (lines, contents int) {
	t.Helper()
	rows, _ := s.pool.Query(t.Context(), "SELECT count(*) FROM files")
	lines, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadDir(s.folder)
	if err != nil {
		t.Fatal(err)
	}
	return lines, len(list)
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errors.New("the line broke") }

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }
