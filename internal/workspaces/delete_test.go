package workspaces

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestADeletedWorkspaceComesBack(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cem, dee := addUser(t, pool, "Ana"), addUser(t, pool, "Bo"), addUser(t, pool, "Cem"), addUser(t, pool, "Dee")
	acme, other := create(t, service, ana, "Acme"), create(t, service, ana, "Other")
	for _, person := range []string{bo, cem} {
		addMember(t, pool, acme.ID, person)
	}
	if err := service.Remove(t.Context(), acme, ana, cem); err != nil { // before the end, so he doesn't come back
		t.Fatal(err)
	}
	_, code := invite(t, service, acme, ana)

	if err := service.Delete(t.Context(), acme, ana, " Acme "); err != nil {
		t.Fatal(err)
	}
	for name, person := range map[string]string{"Ana": ana, "Bo": bo, "Cem": cem} {
		if _, err := service.Access(t.Context(), acme.ID, person); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s still gets in: %v", name, err)
		}
	}
	if list, err := service.List(t.Context(), ana); err != nil || len(list) != 1 || list[0].ID != other.ID {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := service.Rename(t.Context(), acme, ana, "Late"); !errors.Is(err, ErrNotFound) { // a request from before
		t.Error(err)
	}
	if _, err := service.Join(t.Context(), code, dee); !errors.Is(err, ErrInvitationEnded) {
		t.Error(err)
	}
	for person, may := range map[string]bool{ana: true, bo: false} {
		list, err := service.ListDeleted(t.Context(), person)
		if err != nil || len(list) != 1 || list[0].ID != acme.ID || list[0].Name != "Acme" || list[0].DeletedBy != "Ana" || list[0].MayRestore != may {
			t.Fatalf("%+v %v", list, err)
		}
		if left := time.Until(list[0].Until); left < 30*24*time.Hour-time.Hour || left > 30*24*time.Hour+time.Hour {
			t.Errorf("%v left", left)
		}
	}
	for name, try := range map[string]struct {
		id, who string
		want    error
	}{
		"a member": {acme.ID, bo, ErrOwnersOnly}, "removed before": {acme.ID, cem, ErrNotFound}, "a stranger": {acme.ID, dee, ErrNotFound},
		"not deleted": {other.ID, ana, ErrNotFound}, "no ID": {"x", ana, ErrNotFound},
	} {
		if _, err := service.Restore(t.Context(), try.id, try.who); !errors.Is(err, try.want) {
			t.Errorf("%s: %v, want %v", name, err, try.want)
		}
	}
	for _, person := range []string{cem, dee} {
		if list, err := service.ListDeleted(t.Context(), person); err != nil || len(list) != 0 {
			t.Errorf("an outsider learns about it: %+v %v", list, err)
		}
	}

	back, err := service.Restore(t.Context(), acme.ID, ana)
	if err != nil || back.Name != "Acme" || back.Role != Owner {
		t.Fatalf("%+v %v", back, err)
	}
	if got := roles(t, service, acme); got != "Ana:owner Bo:member" {
		t.Error(got)
	}
	if list, err := service.ListDeleted(t.Context(), ana); err != nil || len(list) != 0 {
		t.Errorf("%+v %v", list, err)
	}
	if _, err := service.Join(t.Context(), code, dee); !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("an old link works again: %v", err)
	}
}

func TestDeletingIsRefused(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, dee := addUser(t, pool, "Ana"), addUser(t, pool, "Bo"), addUser(t, pool, "Dee")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	_, code := invite(t, service, acme, ana)
	for name, try := range map[string]struct {
		who, name string
		want      error
	}{
		"a member": {bo, "Acme", ErrOwnersOnly}, "a stranger": {dee, "Acme", ErrNotFound},
		"another name": {ana, "Other", ErrWrongName}, "in small letters": {ana, "acme", ErrWrongName}, "no name": {ana, "", ErrWrongName},
	} {
		if err := service.Delete(t.Context(), acme, try.who, try.name); !errors.Is(err, try.want) {
			t.Errorf("%s: %v, want %v", name, err, try.want)
		}
	}
	if got := roles(t, service, acme); got != "Ana:owner Bo:member" {
		t.Error(got)
	}
	if _, err := service.LookUp(t.Context(), code); err != nil {
		t.Errorf("a refused try deleted the link: %v", err)
	}
}

// While Delete waits for the members, someone makes a link. It must not work after the workspace came back.
func TestALinkMadeDuringADeletionStaysDead(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, dee := addUser(t, pool, "Ana"), addUser(t, pool, "Dee")
	acme := create(t, service, ana, "Acme")
	slow, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Rollback(context.Background())
	if err := lockOwner(t.Context(), slow, acme.ID, ana); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- service.Delete(t.Context(), acme, ana, "Acme") }()
	waitForLock(t, pool, finished)
	if _, err := slow.Exec(t.Context(), "INSERT INTO invitations (workspace_id, code_hash, created_by, created_at, expires_at) VALUES ($1, $2, $3, clock_timestamp(), now() + interval '1 day')", acme.ID, hashCode("late"), ana); err != nil {
		t.Fatal(err)
	}
	if err := slow.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if _, err := service.Join(t.Context(), "late", dee); !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("deleted: %v", err)
	}
	if _, err := service.Restore(t.Context(), acme.ID, ana); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Join(t.Context(), "late", dee); !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("back again: %v", err)
	}
}

// Dee's joining isn't saved yet when Ana deletes the workspace, so the deletion can't see her.
func TestSomeoneWhoIsJoiningIsClosedOutToo(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, dee := addUser(t, pool, "Ana"), addUser(t, pool, "Dee")
	acme := create(t, service, ana, "Acme")
	_, code := invite(t, service, acme, ana)
	finished := make(chan error, 1)
	err := service.JoinDuring(code, func(join JoinFunc) error {
		return pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			if err := join(t.Context(), tx, dee); err != nil {
				return err
			}
			go func() { finished <- service.Delete(t.Context(), acme, ana, "Acme") }()
			waitForLock(t, pool, finished)
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if _, err := service.Access(t.Context(), acme.ID, dee); !errors.Is(err, ErrNotFound) {
		t.Errorf("Dee is in a deleted workspace: %v", err)
	}
	if _, err := service.Restore(t.Context(), acme.ID, ana); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, service, acme); got != "Ana:owner Dee:member" {
		t.Error(got)
	}
}

// A link that was made while the deletion waited for the members still works for a moment. Whoever uses it then
// waits for the deletion, which can't see them yet.
func TestALateLinkLeadsNobodyIntoADeletedWorkspace(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, dee := addUser(t, pool, "Ana"), addUser(t, pool, "Dee")
	acme := create(t, service, ana, "Acme")
	_, code := invite(t, service, acme, ana)
	finished := make(chan error, 1)
	// The last steps of Delete, which has already deleted the links that it saw.
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `WITH w AS (UPDATE workspaces SET deleted_at = now(), deleted_by = $2 WHERE id = $1 RETURNING deleted_at)
			UPDATE members SET removed_at = w.deleted_at FROM w WHERE workspace_id = $1`, acme.ID, ana); err != nil {
			return err
		}
		go func() {
			_, err := service.Join(t.Context(), code, dee)
			finished <- err
		}()
		waitForLock(t, pool, finished)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-finished; !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("Dee joined: %v", err)
	}
	if _, err := service.Access(t.Context(), acme.ID, dee); !errors.Is(err, ErrNotFound) {
		t.Errorf("Dee is in a deleted workspace: %v", err)
	}
}

func TestTwoOwnersAtOnce(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "Ana"), addUser(t, pool, "Bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	if _, err := service.ChangeRole(t.Context(), acme, ana, bo, Owner); err != nil {
		t.Fatal(err)
	}
	both := func(first, second func() error) (one, two error) {
		var all sync.WaitGroup
		all.Go(func() { one = first() })
		all.Go(func() { two = second() })
		all.Wait()
		return one, two
	}
	for range 10 {
		one, two := both(
			func() error { return service.Delete(t.Context(), acme, ana, "Acme") },
			func() error { return service.Delete(t.Context(), acme, bo, "Acme") })
		if (one == nil) == (two == nil) || !errors.Is(errors.Join(one, two), ErrNotFound) {
			t.Fatalf("both delete: %v, %v", one, two)
		}
		one, two = both(
			func() error { _, err := service.Restore(t.Context(), acme.ID, ana); return err },
			func() error { _, err := service.Restore(t.Context(), acme.ID, bo); return err })
		if (one == nil) == (two == nil) || !errors.Is(errors.Join(one, two), ErrNotFound) {
			t.Fatalf("both bring it back: %v, %v", one, two)
		}
		one, two = both(
			func() error { return service.Delete(t.Context(), acme, ana, "Acme") },
			func() error { _, err := service.Rename(t.Context(), acme, bo, "Shop"); return err })
		if (one == nil) == (two == nil) || !(errors.Is(one, ErrWrongName) || errors.Is(two, ErrNotFound)) {
			t.Fatalf("one deletes, one renames: %v, %v", one, two)
		}
		if one == nil {
			if _, err := service.Restore(t.Context(), acme.ID, bo); err != nil {
				t.Fatal(err)
			}
		} else if _, err := service.Rename(t.Context(), acme, bo, "Acme"); err != nil {
			t.Fatal(err)
		}
		if got := roles(t, service, acme); got != "Ana:owner Bo:owner" {
			t.Fatal(got)
		}
	}
}

func TestErasingGoesOnAfterAStop(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana := addUser(t, pool, "Ana")
	acme, young, open := create(t, service, ana, "Acme"), create(t, service, ana, "Young"), create(t, service, ana, "Open")
	fill(t, pool, acme.ID, ana, 20)
	fill(t, pool, open.ID, ana, 20)
	for _, workspace := range []Workspace{acme, young} {
		if err := service.Delete(t.Context(), workspace, ana, workspace.Name); err != nil {
			t.Fatal(err)
		}
	}
	sweep := func(ctx context.Context) error {
		_, err := pool.Exec(ctx, "DELETE FROM files WHERE removed_at IS NOT NULL")
		return err
	}
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	age := func(id string, days int) {
		t.Helper()
		// Everybody's moment moves with it, as if all of it had happened then.
		if _, err := pool.Exec(t.Context(), `WITH w AS (UPDATE workspaces SET deleted_at = now() - make_interval(days => $2) WHERE id = $1 RETURNING deleted_at)
			UPDATE members SET removed_at = w.deleted_at FROM w WHERE workspace_id = $1`, id, days); err != nil {
			t.Fatal(err)
		}
	}
	age(acme.ID, 29)
	if err := service.Erase(t.Context(), sweep); err != nil || count("SELECT count(*) FROM workspaces") != 3 {
		t.Fatalf("erased too early: %v", err)
	}
	age(acme.ID, 31)
	if _, err := service.Restore(t.Context(), acme.ID, ana); !errors.Is(err, ErrNotFound) {
		t.Errorf("after 31 days, before anything was erased: %v", err)
	}
	// The server stops before the contents are gone.
	broken := errors.New("stopped")
	if err := service.Erase(t.Context(), func(context.Context) error { return broken }); !errors.Is(err, broken) {
		t.Fatal(err)
	}
	if count("SELECT count(*) FROM workspaces") != 3 || count("SELECT count(*) FROM files WHERE removed_at IS NOT NULL") != 1 {
		t.Fatal("something is gone although a file is left")
	}
	age(acme.ID, 1) // even so, half of it must not come back
	if _, err := service.Restore(t.Context(), acme.ID, ana); !errors.Is(err, ErrNotFound) {
		t.Errorf("it came back while it was being erased: %v", err)
	}
	if list, err := service.ListDeleted(t.Context(), ana); err != nil || len(list) != 1 || list[0].ID != young.ID {
		t.Errorf("%+v %v", list, err)
	}
	for range 2 { // the second one finds nothing to do
		if err := service.Erase(t.Context(), sweep); err != nil {
			t.Fatal(err)
		}
	}
	if n := count("SELECT count(*) FROM workspaces"); n != 2 {
		t.Errorf("%d workspaces", n)
	}
	if n := count("SELECT count(*) FROM messages"); n != 20 {
		t.Errorf("%d messages, want those of the open workspace", n)
	}
	if n := count("SELECT count(*) FROM files"); n != 1 {
		t.Errorf("%d files, want that of the open workspace", n)
	}
	if count("SELECT count(*) FROM users") != 1 {
		t.Error("the account is gone")
	}
}

// For each line that goes, the database looks for others that point at it. If it can't use an index for
// that, the time grows with the square, and a large workspace is never erased.
func TestALargeWorkspaceIsErasedInTime(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana := addUser(t, pool, "Ana")
	acme := create(t, service, ana, "Acme")
	fill(t, pool, acme.ID, ana, 30_000)
	if err := service.Delete(t.Context(), acme, ana, "Acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE workspaces SET erasing_at = now()"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	began := time.Now()
	err := service.Erase(ctx, func(ctx context.Context) error {
		_, err := pool.Exec(ctx, "DELETE FROM files")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%v", time.Since(began))
}

// fill adds messages, half of them in one thread, a ticket with a run for every tenth, and a file. Each run continues the one before.
func fill(t *testing.T, pool *pgxpool.Pool, workspace, person string, messages int) {
	t.Helper()
	for _, sql := range []string{
		`INSERT INTO messages (workspace_id, channel_id, author_id, number, text, id, thread_id)
			SELECT $1, c.id, $2, 1000 + n, 'Hello', md5($1::text || n)::uuid, CASE WHEN n > $3 / 2 THEN md5($1::text || 1)::uuid END
			FROM channels AS c, generate_series(1, $3::int) AS n WHERE c.workspace_id = $1`,
		`INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
			SELECT $1, $2, channel_id, id, 1 FROM messages WHERE workspace_id = $1 AND thread_id IS NULL AND $3 > 0`,
		`INSERT INTO reactions (workspace_id, message_id, user_id, emoji, number) SELECT $1, id, $2, '👍', 1 FROM messages WHERE workspace_id = $1 AND $3 > 0`,
		`INSERT INTO files (workspace_id, uploader_id, name, size, type, message_id, place)
			SELECT $1, $2, 'plan.pdf', 1, 'application/pdf', md5($1::text || 1)::uuid, 0 WHERE $3 > 0`,
		`INSERT INTO projects (id, workspace_id, name, prefix, home_channel_id) SELECT md5($1::text || 'p')::uuid, $1, 'App', 'APP', id FROM channels WHERE workspace_id = $1 AND $2 <> '' AND $3 > 0`,
		`INSERT INTO tickets (workspace_id, id, project_id, number, title, description, creator_id, thread_id, place)
			SELECT $1, md5($1::text || 't' || n)::uuid, md5($1::text || 'p')::uuid, n, 'Fix it', '', $2, md5($1::text || n)::uuid, translate(lpad(n::text, 8, '0'), '0123456789', 'abcdefghij')
			FROM generate_series(1, $3::int / 10) AS n`,
		`INSERT INTO ticket_changes (workspace_id, ticket_id, number, person_id, field) SELECT $1, id, 1, $2, 'title' FROM tickets WHERE workspace_id = $1 AND $3 > 0`,
		`INSERT INTO computers (id, workspace_id, user_id, name, system, version, key_hash) SELECT md5($1::text || 'c')::uuid, $1, $2, 'mac', 'macOS', '1', sha256($1::text::bytea) WHERE $3 > 0`,
		`INSERT INTO agents (id, workspace_id, owner_id, computer_id, name, instructions) SELECT md5($1::text || 'a')::uuid, $1, $2, md5($1::text || 'c')::uuid, 'Helper', '' WHERE $3 > 0`,
		`INSERT INTO runs (id, workspace_id, ticket_id, project_id, number, agent_id, starter_id, state, told, most_minutes, most_cost, ended_at, continues_id)
			SELECT md5($1::text || 'r' || n)::uuid, $1, md5($1::text || 't' || n)::uuid, md5($1::text || 'p')::uuid, 1, md5($1::text || 'a')::uuid, $2, 'finished', 'finished', 10, 1, now(),
				CASE WHEN n > 1 THEN md5($1::text || 'r' || n - 1)::uuid END
			FROM generate_series(1, $3::int / 10) AS n`,
		`UPDATE messages SET agent_id = md5($1::text || 'a')::uuid, run_id = md5($1::text || 'r1')::uuid WHERE workspace_id = $1 AND number % 7 = 0 AND $2 <> '' AND $3 > 0`,
	} {
		if _, err := pool.Exec(t.Context(), sql, pgx.QueryExecModeSimpleProtocol, workspace, person, messages); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
}

// Someone adds a table later. If it wouldn't go together with its workspace, erasing fails or leaves lines.
func TestEveryTableGoesWithItsWorkspace(t *testing.T) {
	t.Parallel()
	_, pool := newService(t)
	forAll := []string{"users", "sessions", "sign_in_attempts", "password_resets", "email_changes", "goose_db_version"} // people keep their accounts
	rows, _ := pool.Query(t.Context(), `
		WITH RECURSIVE links AS (
			SELECT conrelid AS child, confrelid AS parent, confdeltype AS kind, condeferrable AS late, conname,
				NOT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = conrelid AND attnum = ANY(conkey) AND NOT attnotnull) AS always
			FROM pg_constraint WHERE contype = 'f' AND connamespace = 'public'::regnamespace
		), goes AS (
			SELECT 'workspaces'::regclass::oid AS its_table
			UNION SELECT l.child FROM links AS l JOIN goes AS g ON g.its_table = l.parent WHERE l.kind = 'c' AND l.always
		)
		SELECT 'stays: ' || relname FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace
			AND oid NOT IN (SELECT its_table FROM goes) AND relname <> ALL($1) AND relname <> 'files' -- Erase looks after those itself
			AND relname <> 'pairings' -- a code belongs to no workspace until someone enters it, and ends soon
		UNION ALL
		SELECT 'must be DEFERRABLE: ' || conname FROM links WHERE parent <> 'users'::regclass AND kind IN ('a', 'r') AND NOT late`, forAll)
	problems, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(problems) > 0 {
		t.Errorf("%v %v", problems, err)
	}
}

// People write, join, delete and bring back at the same time. At the end, nobody is in a deleted workspace.
func TestDeletingInAStorm(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "Ana"), addUser(t, pool, "Bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	expected := func(err error) bool {
		return err == nil || ctx.Err() != nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvitationEnded) || errors.Is(err, ErrOwnersOnly)
	}
	var all sync.WaitGroup
	work := func(name string, do func(n int) error) {
		all.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				if err := do(n); !expected(err) {
					t.Errorf("%s: %v", name, err)
					return
				}
			}
		})
	}
	work("delete", func(int) error { return service.Delete(ctx, acme, ana, "Acme") })
	work("restore", func(int) error { _, err := service.Restore(ctx, acme.ID, ana); return err })
	work("rename", func(int) error { _, err := service.Rename(ctx, acme, ana, "Acme"); return err })
	work("roles", func(n int) error {
		_, err := service.ChangeRole(ctx, acme, ana, bo, []Role{Owner, Member}[n%2])
		return err
	})
	people := make([]string, 200)
	for n := range people {
		people[n] = addUser(t, pool, fmt.Sprintf("p%d", n))
	}
	work("join", func(n int) error {
		_, code, err := service.Invite(ctx, acme, ana, "")
		if err != nil {
			return err
		}
		_, err = service.Join(ctx, code, people[n%len(people)])
		return err
	})
	work("look", func(int) error {
		var strays int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM members AS m JOIN workspaces AS w ON w.id = m.workspace_id
			WHERE w.deleted_at IS NOT NULL AND (m.removed_at IS NULL OR m.removed_at <> w.deleted_at)`).Scan(&strays)
		if err == nil && strays > 0 {
			return fmt.Errorf("%d people are still in a deleted workspace", strays)
		}
		return err
	})
	all.Wait()
	if _, err := service.Restore(t.Context(), acme.ID, ana); err != nil && !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	var out int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM members WHERE removed_at IS NOT NULL").Scan(&out); err != nil || out != 0 {
		t.Errorf("%d people didn't come back (%v)", out, err)
	}
}
