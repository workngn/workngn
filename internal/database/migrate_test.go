package database

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3/lock"

	"workbench/internal/dbtest"
)

func TestMigrateEmptyDatabase(t *testing.T) {
	address := dbtest.Empty(t)
	for range 2 { // the second run must change nothing
		if err := Migrate(t.Context(), address); err != nil {
			t.Fatal(err)
		}
	}
	if !dbtest.ExtensionExists(t, address, "citext") {
		t.Fatal("citext is missing")
	}
}

// Going back to an older version after an update would write into tables that it doesn't know.
func TestMigrateRefusesANewerDatabase(t *testing.T) {
	address := dbtest.Empty(t)
	if err := Migrate(t.Context(), address); err != nil {
		t.Fatal(err)
	}
	conn := dbtest.Connect(t, address)
	defer conn.Close(context.Background())
	if version, err := Version(t.Context(), conn); err != nil || version != Latest() || version < 42 {
		t.Fatalf("version %d, latest %d, %v", version, Latest(), err)
	}
	if _, err := conn.Exec(t.Context(), "INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)", Latest()+1); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), address); !errors.Is(err, ErrNewer) {
		t.Errorf("%v", err)
	}
}

func TestMigrationsCanBeUndone(t *testing.T) {
	address := dbtest.Empty(t)
	db, provider, err := newProvider(address) // the same one Migrate uses
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	if dbtest.ExtensionExists(t, address, "citext") {
		t.Fatal("citext is still there after undoing")
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !dbtest.ExtensionExists(t, address, "citext") {
		t.Fatal("citext is missing after redoing")
	}
}

// Undoing all of them drops whole tables, which hides what a single one forgets on an older table.
func TestUndoingAgentsLeavesNothing(t *testing.T) {
	t.Parallel()
	db, provider, err := newProvider(dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	found := 0
	for _, change := range provider.ListSources() {
		if !strings.HasSuffix(change.Path, "_agents.sql") && !strings.HasSuffix(change.Path, "_agent_users.sql") {
			continue
		}
		found++
		for range 2 {
			if _, err := provider.UpTo(t.Context(), change.Version); err != nil {
				t.Fatal(err)
			}
			if _, err := provider.DownTo(t.Context(), change.Version-1); err != nil {
				t.Fatal(err)
			}
		}
	}
	if found != 3 {
		t.Errorf("found %d changes about agents", found)
	}
}

func TestExistingWorkspacesGetGeneral(t *testing.T) {
	t.Parallel()
	address := dbtest.Empty(t)
	db, provider, err := newProvider(address)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.UpTo(t.Context(), 4); err != nil { // before channels existed
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO users (name, email, password_hash) VALUES ('ana', 'ana@example.com', '-'), ('gone', 'gone@example.com', '-');
		INSERT INTO workspaces (name) VALUES ('Acme'), ('Empty');
		INSERT INTO members (workspace_id, user_id, role, removed_at)
		SELECT w.id, u.id, 'owner', CASE WHEN u.name = 'gone' THEN now() END
		FROM workspaces AS w, users AS u WHERE w.name = 'Acme'`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got string
	err = db.QueryRowContext(t.Context(), `
		SELECT string_agg(w.name || ' #' || c.name || ' ' || coalesce(u.name, '-'), ', ' ORDER BY w.name)
		FROM workspaces AS w JOIN channels AS c ON c.workspace_id = w.id
		LEFT JOIN channel_members AS m ON m.channel_id = c.id LEFT JOIN users AS u ON u.id = m.user_id`).Scan(&got)
	if want := "Acme #general ana, Empty #general -"; err != nil || got != want {
		t.Fatalf("%q %v, want %q", got, err, want)
	}
}

// After the update that brings unread marks, nobody finds a whole history that is suddenly new.
func TestWhatWasThereBeforeReadMarksIsRead(t *testing.T) {
	t.Parallel()
	address := dbtest.Empty(t)
	db, provider, err := newProvider(address)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.UpTo(t.Context(), 12); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO users (name, email, password_hash) VALUES ('ana', 'ana@example.com', '-'), ('bo', 'bo@example.com', '-');
		INSERT INTO workspaces (name, last_number) VALUES ('Acme', 7);
		INSERT INTO members (workspace_id, user_id, role) SELECT w.id, u.id, 'owner' FROM workspaces AS w, users AS u;
		INSERT INTO channels (workspace_id, name) SELECT id, 'general' FROM workspaces;
		INSERT INTO channel_members (workspace_id, channel_id, user_id)
		SELECT c.workspace_id, c.id, u.id FROM channels AS c, users AS u WHERE u.name = 'ana';
		INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text)
		SELECT c.workspace_id, gen_random_uuid(), c.id, u.id, 7, 'x' FROM channels AS c, users AS u WHERE u.name = 'ana';
		INSERT INTO thread_followers (workspace_id, thread_id, user_id, following)
		SELECT m.workspace_id, m.id, u.id, u.name = 'bo' FROM messages AS m, users AS u`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got string
	err = db.QueryRowContext(t.Context(), `
		SELECT string_agg(u.name || CASE WHEN r.thread_id IS NULL THEN ' channel ' ELSE ' thread ' END || r.read_to, ', ' ORDER BY u.name)
		FROM read_marks AS r JOIN users AS u ON u.id = r.user_id`).Scan(&got)
	if want := "ana channel 7, bo thread 7"; err != nil || got != want {
		t.Fatalf("%q %v, want %q", got, err, want)
	}
}

// The board starts with the newest ticket on top, as in the list.
func TestTicketsFromBeforeTheBoardGetAPlace(t *testing.T) {
	t.Parallel()
	address := dbtest.Empty(t)
	db, provider, err := newProvider(address)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.UpTo(t.Context(), 21); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO users (name, email, password_hash) VALUES ('ana', 'ana@example.com', '-');
		INSERT INTO workspaces (name) VALUES ('Acme');
		INSERT INTO members (workspace_id, user_id, role) SELECT w.id, u.id, 'owner' FROM workspaces AS w, users AS u;
		INSERT INTO channels (workspace_id, name) SELECT id, 'general' FROM workspaces;
		INSERT INTO projects (workspace_id, id, name, prefix, home_channel_id)
		SELECT workspace_id, gen_random_uuid(), 'Web', 'WEB', id FROM channels;
		INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text)
		SELECT c.workspace_id, gen_random_uuid(), c.id, u.id, n, 'x' FROM channels AS c, users AS u, generate_series(1, 1500) AS n;
		INSERT INTO tickets (workspace_id, id, project_id, number, title, description, creator_id, thread_id, status)
		SELECT m.workspace_id, gen_random_uuid(), p.id, m.number, 'x', '', m.author_id, m.id, CASE WHEN m.number % 2 = 0 THEN 'done' ELSE 'todo' END
		FROM messages AS m, projects AS p`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var good int
	err = db.QueryRowContext(t.Context(), `
		SELECT count(*) FROM (
			SELECT place ~ '^[a-z]{8}$' AND row_number() OVER (PARTITION BY status ORDER BY place) = row_number() OVER (PARTITION BY status ORDER BY number DESC)
			FROM tickets) AS t (good) WHERE good`).Scan(&good)
	if err != nil || good != 1500 {
		t.Errorf("%d of 1500 tickets are in the right place, %v", good, err)
	}
}

func TestTwoServersMigrateTogether(t *testing.T) {
	t.Parallel()
	address := dbtest.Empty(t)
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- Migrate(t.Context(), address) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

func TestMigrateWaitsForAnotherServer(t *testing.T) {
	t.Parallel()
	address := dbtest.Empty(t)
	other := dbtest.Connect(t, address) // plays a server that is busy updating
	defer other.Close(context.Background())
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- Migrate(t.Context(), address) }()
	select {
	case err := <-done:
		t.Fatalf("it didn't wait: err=%v", err)
	case <-time.After(500 * time.Millisecond): // The other server holds the migration lock. A retry may be asleep between attempts.
	}

	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_unlock($1)", lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !dbtest.ExtensionExists(t, address, "citext") {
		t.Fatal("citext is missing")
	}
}

func TestOpen(t *testing.T) {
	pool, err := Open(t.Context(), dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var one int
	if err := pool.QueryRow(t.Context(), "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("one=%d err=%v", one, err)
	}
}

func TestErrorsAreQuickAndHideThePassword(t *testing.T) {
	addresses := map[string]string{
		"nothing is listening": "postgres://someone:hunter2@localhost/x?sslmode=disable&host=" + url.QueryEscape(t.TempDir()),
		"address is malformed": "postgres://someone:hunter2@127.0.0.1:notaport/x",
		"malformed password":   "postgres://someone:hunter2%zz@127.0.0.1:1/x",
	}
	calls := map[string]func(context.Context, string) error{
		"Open": func(ctx context.Context, address string) error {
			pool, err := Open(ctx, address)
			if err == nil {
				pool.Close()
			}
			return err
		},
		"Migrate": Migrate,
	}
	for callName, call := range calls {
		for addressName, address := range addresses {
			t.Run(callName+", "+addressName, func(t *testing.T) {
				start := time.Now()
				err := call(t.Context(), address)
				if err == nil {
					t.Fatal("expected an error")
				}
				if !strings.Contains(err.Error(), "DATABASE_URL") {
					t.Error("missing DATABASE_URL")
				}
				if strings.Contains(err.Error(), "hunter2") {
					t.Error("the error shows the password")
				}
				if took := time.Since(start); took > 6*time.Second {
					t.Errorf("took %v", took)
				}
			})
		}
	}
}

// Undoing private channels would show them to everyone, so it stops while there are any.
func TestPrivateChannelsAreNeverShownByUndoing(t *testing.T) {
	t.Parallel()
	address := dbtest.Empty(t)
	db, provider, err := newProvider(address)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO workspaces (name) VALUES ('Acme');
		INSERT INTO channels (workspace_id, name, private) SELECT id, 'secret', true FROM workspaces`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(t.Context(), 12); err == nil {
		t.Error("it was undone")
	}
	var private bool
	if err := db.QueryRowContext(t.Context(), "SELECT private FROM channels").Scan(&private); err != nil || !private {
		t.Errorf("private=%v %v", private, err)
	}
}

// Without its key, a conversation would be a private channel, and its people could add others.
func TestDirectMessagesAreNeverOpenedByUndoing(t *testing.T) {
	t.Parallel()
	address := dbtest.Empty(t)
	db, provider, err := newProvider(address)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO workspaces (name) VALUES ('Acme');
		INSERT INTO channels (workspace_id, name, private, direct_key) SELECT id, '', true, 'a,b' FROM workspaces`); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]string{
		"public": "private = false", "archived": "archived_at = now()", "with a name": "name = 'x'",
	} {
		if _, err := db.ExecContext(t.Context(), "UPDATE channels SET "+change); err == nil {
			t.Errorf("a conversation can be %s", name)
		}
	}
	if _, err := provider.DownTo(t.Context(), 21); err == nil {
		t.Error("it was undone")
	}
	if _, err := db.ExecContext(t.Context(), "DELETE FROM channels"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(t.Context(), 21); err != nil {
		t.Errorf("without any, it can be undone: %v", err)
	}
}

// What computers said about Claude Code stays, in both directions.
func TestCodingToolsTakeOverWhatIsThere(t *testing.T) {
	t.Parallel()
	db, provider, err := newProvider(dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var change int64
	for _, one := range provider.ListSources() {
		if strings.HasSuffix(one.Path, "_computer_coding_tools.sql") {
			change = one.Version
		}
	}
	if _, err := provider.UpTo(t.Context(), change-1); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO users (name, email, password_hash) VALUES ('bo', 'bo@example.com', '-');
		INSERT INTO workspaces (name) VALUES ('Acme');
		INSERT INTO members (workspace_id, user_id, role) SELECT w.id, u.id, 'owner' FROM workspaces AS w, users AS u;
		INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash) SELECT w.id, u.id, 'Laptop', 'macOS', '1', '\x01' FROM workspaces AS w, users AS u;
		INSERT INTO computer_tools (computer_id, git, claude, claude_version, key, checked_at) SELECT id, 'ready', 'tooOld', '2.1.99', 'missing', now() FROM computers`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := db.QueryRowContext(t.Context(), "SELECT string_agg(tool || ' ' || state || ' ' || version || ' ' || key, ',') FROM computer_coding_tools").Scan(&got); err != nil || got != "claude tooOld 2.1.99 missing" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := provider.DownTo(t.Context(), change-1); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), "SELECT claude || ' ' || claude_version || ' ' || key FROM computer_tools").Scan(&got); err != nil || got != "tooOld 2.1.99 missing" {
		t.Errorf("%q %v", got, err)
	}
}

// What was written before is found without its accents too, and undoing it brings them back.
func TestOldTextsAreFoundWithoutAccents(t *testing.T) {
	t.Parallel()
	const change = 71
	db, provider, err := newProvider(dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.UpTo(t.Context(), change-1); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO users (email, name, password_hash) VALUES ('ana@example.com', 'Ana', 'x');
		INSERT INTO workspaces (name) VALUES ('Acme');
		INSERT INTO members (workspace_id, user_id, role) SELECT w.id, u.id, 'owner' FROM workspaces AS w, users AS u;
		INSERT INTO channels (workspace_id, name) SELECT id, 'old' FROM workspaces;
		INSERT INTO messages (id, workspace_id, channel_id, author_id, number, text) SELECT uuidv7(), w.id, c.id, u.id, 1, 'Die Übersicht' FROM workspaces AS w, channels AS c, users AS u WHERE c.name = 'old'`)
	if err != nil {
		t.Fatal(err)
	}
	want := func(words string) {
		t.Helper()
		var got string
		if err := db.QueryRowContext(t.Context(), "SELECT words::text FROM messages").Scan(&got); err != nil || got != words {
			t.Errorf("%q %v, want %q", got, err, words)
		}
	}
	want("'die':1 'übersicht':2")
	if _, err := provider.UpTo(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	want("'die':1 'ubersicht':2")
	if _, err := provider.DownTo(t.Context(), change-1); err != nil {
		t.Fatal(err)
	}
	want("'die':1 'übersicht':2")
}

// Undoing the change keeps what a computer found, but never calls an old Git ready.
func TestAnOldGitWithoutItsColumn(t *testing.T) {
	t.Parallel()
	const change = 73
	db, provider, err := newProvider(dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.UpTo(t.Context(), change-1); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO users (name, email, password_hash) VALUES ('bo', 'bo@example.com', '-');
		INSERT INTO workspaces (name) VALUES ('Acme');
		INSERT INTO members (workspace_id, user_id, role) SELECT w.id, u.id, 'owner' FROM workspaces AS w, users AS u;
		INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash) SELECT w.id, u.id, 'Laptop', 'macOS', '1', '\x01' FROM workspaces AS w, users AS u;
		INSERT INTO computer_tools (computer_id, git, checked_at) SELECT id, 'ready', now() FROM computers`)
	if err != nil {
		t.Fatal(err)
	}
	want := func(words string) {
		t.Helper()
		var got string
		if err := db.QueryRowContext(t.Context(), "SELECT git FROM computer_tools").Scan(&got); err != nil || got != words {
			t.Errorf("%q %v, want %q", got, err, words)
		}
	}
	if _, err := provider.UpTo(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	want("ready")
	if _, err := db.ExecContext(t.Context(), "UPDATE computer_tools SET git = 'tooOld', git_version = '2.30.0'"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(t.Context(), change-1); err != nil {
		t.Fatal(err)
	}
	want("unknown")
}

func TestSearchKeepsNumbersInOldTexts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	const change = 89
	db, provider, err := newProvider(dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := provider.UpTo(ctx, change-1); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO users (name, email, password_hash) VALUES ('Ana', 'ana@example.com', 'x');
		INSERT INTO workspaces (name) VALUES ('Acme');
		INSERT INTO members (workspace_id, user_id, role) SELECT w.id, u.id, 'owner' FROM workspaces w, users u;
		INSERT INTO channels (workspace_id, name) SELECT id, 'shop' FROM workspaces;
		INSERT INTO projects (workspace_id, id, name, prefix, home_channel_id)
			SELECT workspace_id, uuidv7(), 'Web', 'WEB', id FROM channels WHERE name = 'shop';
		INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text)
			SELECT workspace_id, uuidv7(), home_channel_id, u.id, 1, 'Room １２' FROM projects, users u;
		INSERT INTO tickets (workspace_id, id, project_id, number, title, description, creator_id, thread_id, place)
			SELECT m.workspace_id, uuidv7(), p.id, 1, 'Check', 'Room １２', m.author_id, m.id, 'nnnnnnnn'
			FROM messages m, projects p;
		INSERT INTO files (workspace_id, uploader_id, name, size, type, message_id, place)
			SELECT workspace_id, author_id, 'room_１２.pdf', 10, 'application/pdf', id, 1 FROM messages`)
	if err != nil {
		t.Fatal(err)
	}
	// What the old parser kept depends on the database locale.
	stored := func() string {
		t.Helper()
		var snapshot string
		err := db.QueryRowContext(ctx, `SELECT json_build_array(m.text, m.words, t.description, t.words, f.name, search_words(f.name))::text
			FROM messages m JOIN tickets t ON t.thread_id = m.id JOIN files f ON f.message_id = m.id`).Scan(&snapshot)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	before := stored()
	if _, err := provider.UpTo(ctx, change); err != nil {
		t.Fatal(err)
	}
	// Use the file name index too. A sequential scan would hide a stale entry.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"SELECT count(*) FROM messages WHERE text = 'Room １２' AND words @@ 'room & 12'::tsquery",
		"SELECT count(*) FROM tickets WHERE description = 'Room １２' AND words @@ 'room & 12'::tsquery",
		"SELECT count(*) FROM files WHERE message_id IS NOT NULL AND removed_at IS NULL AND search_words(name) @@ 'room & 12'::tsquery",
	} {
		var count int
		if err := tx.QueryRowContext(ctx, query).Scan(&count); err != nil || count != 1 {
			t.Errorf("%s: got %d, %v", query, count, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, change-1); err != nil {
		t.Fatal(err)
	}
	if after := stored(); after != before {
		t.Errorf("undoing the change left %s, want %s", after, before)
	}
}
