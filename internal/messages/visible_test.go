package messages_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/messages"
)

// What private channels promise: nothing gets through after losing sight.

const makePrivate = "UPDATE channels SET private = true WHERE name = 'app'"

// The rule for private channels, but it waits while another transaction holds pg_advisory_xact_lock(1).
const slowRule = `CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid)
	RETURNS TABLE (channel_id uuid) LANGUAGE plpgsql STABLE AS $$ BEGIN
	PERFORM pg_advisory_xact_lock_shared(1);
	RETURN QUERY SELECT m.channel_id FROM channel_members AS m WHERE m.workspace_id = $1 AND m.user_id = $2;
	END $$`

const bosMembership = "DELETE FROM channel_members USING users WHERE users.id = user_id AND users.name = 'bo'"

// privateApp makes #app, with Ana and Bo in it and a message from Ana. Then it runs hide.
func (s setup) privateApp(t *testing.T, hide string) (app string) {
	t.Helper()
	app = s.channel(t, "app")
	_, err1 := s.channels.Join(t.Context(), s.acme, app, s.bo)
	_, err2 := s.Send(t.Context(), s.acme, app, s.ana, id(1), "one")
	_, err3 := s.SendReply(t.Context(), s.acme, app, s.ana, id(1), id(2), "a reply", false)
	_, err4 := s.pool.Exec(t.Context(), hide)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		t.Fatal(err)
	}
	return app
}

// Bo loses his view of a channel while he waits to change it. Then there is no such channel for him.
func TestLosingSightWhileWaiting(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(s setup, app string) error{
		"send": func(s setup, app string) error {
			_, err := s.Send(t.Context(), s.acme, app, s.bo, id(3), "too late")
			return err
		},
		"react": func(s setup, app string) error {
			return s.React(t.Context(), s.acme, app, id(1), s.bo, "👍", true)
		},
		"rename": func(s setup, app string) error {
			_, err := s.channels.Rename(t.Context(), s.acme, app, s.bo, "new")
			return err
		},
		"edit": func(s setup, app string) error {
			_, err := s.Edit(t.Context(), s.acme, app, id(4), s.bo, "too late")
			return err
		},
		"delete": func(s setup, app string) error { return s.Delete(t.Context(), s.acme, app, id(4), s.bo) },
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			app := s.privateApp(t, makePrivate)
			if _, err := s.Send(t.Context(), s.acme, app, s.bo, id(4), "Bo's own"); err != nil {
				t.Fatal(err)
			}
			removing := s.begin(t, "SELECT 1 FROM channels WHERE name = 'app' FOR UPDATE", bosMembership)
			s.mustWait(t, func() error {
				if err := change(s, app); !errors.Is(err, channels.ErrNotFound) {
					return fmt.Errorf("err=%v, want ErrNotFound", err)
				}
				return nil
			}, func() error { return removing.Commit(t.Context()) })
		})
	}
}

// Someone else is changing a channel that Bo can't see. If he had to wait for that, he would
// notice that the channel exists.
func TestAHiddenChannelMakesNobodyWait(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.privateApp(t, makePrivate)
	if _, err := s.pool.Exec(t.Context(), bosMembership); err != nil {
		t.Fatal(err)
	}
	s.begin(t, "SELECT 1 FROM channels WHERE name = 'app' FOR UPDATE")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, archiveErr := s.channels.Archive(ctx, s.acme, app, s.bo)
	_, sendErr := s.Send(ctx, s.acme, app, s.bo, id(3), "x")
	followErr := s.Follow(ctx, s.acme, app, id(1), s.bo, true)
	reactErr := s.React(ctx, s.acme, app, id(1), s.bo, "👍", true)
	for name, err := range map[string]error{"archive": archiveErr, "send": sendErr, "follow": followErr, "react": reactErr} {
		if !errors.Is(err, channels.ErrNotFound) {
			t.Errorf("%s: err=%v, want ErrNotFound", name, err)
		}
	}
}

// Whoever follows a thread, reacts or posts a notice keeps the channel as it is until they're done. So
// nobody can lose sight of it, and it can't be archived, while they wait for something else.
func TestTheChannelStaysWhileItIsUsed(t *testing.T) {
	t.Parallel()
	mustBeLocked := func(t *testing.T, s setup) {
		t.Helper()
		if _, err := s.pool.Exec(t.Context(), "SELECT 1 FROM channels WHERE name = 'app' FOR UPDATE NOWAIT"); err == nil {
			t.Error("the channel could be changed")
		}
	}
	for name, change := range map[string]func(s setup, app string) error{
		"follow": func(s setup, app string) error { return s.Follow(t.Context(), s.acme, app, id(1), s.bo, true) },
		"react":  func(s setup, app string) error { return s.React(t.Context(), s.acme, app, id(1), s.bo, "👍", true) },
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			app := s.privateApp(t, makePrivate)
			editing := s.begin(t, "SELECT 1 FROM messages WHERE text = 'one' FOR UPDATE")
			s.mustWait(t, func() error { return change(s, app) }, func() error {
				mustBeLocked(t, s)
				return editing.Commit(t.Context())
			})
		})
	}
	t.Run("notice", func(t *testing.T) {
		t.Parallel()
		s := setUp(t)
		app := s.privateApp(t, makePrivate)
		err := s.log.Save(t.Context(), s.acme, func(tx pgx.Tx) error {
			_, err := messages.LockPlace(t.Context(), tx, s.acme, app, s.bo, "")
			mustBeLocked(t, s)
			return err
		})
		if err != nil {
			t.Error(err)
		}
	})
}

// Twenty people write in #app without a pause. Someone who wants to leave it still gets a turn.
func TestABusyChannelCanBeChanged(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	if _, err := s.channels.Join(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.pool.Query(t.Context(), `
		WITH people AS (
			INSERT INTO users (name, email, password_hash) SELECT 'p' || n, 'p' || n || '@example.com', 'x' FROM generate_series(1, 20) AS n RETURNING id
		), joined AS (
			INSERT INTO members (workspace_id, user_id, role) SELECT $1, id, 'member' FROM people RETURNING user_id
		)
		INSERT INTO channel_members (workspace_id, channel_id, user_id) SELECT $1, $2, user_id FROM joined RETURNING user_id::text`, s.acme, app)
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	var busy sync.WaitGroup
	defer busy.Wait()
	defer stop()
	var sent, started atomic.Int64
	for sender, person := range people {
		busy.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				if _, err := s.Send(ctx, s.acme, app, person, id((sender+1)*100_000+n), "x"); err != nil && ctx.Err() == nil {
					t.Error(err)
					return
				}
				sent.Add(1)
				if n == 0 {
					started.Add(1)
				}
			}
		})
	}
	for end := time.Now().Add(20 * time.Second); started.Load() < 20; time.Sleep(5 * time.Millisecond) {
		if t.Failed() || time.Now().After(end) {
			t.Fatalf("waiting for all 20 writers to send a message, got %d", started.Load())
		}
	}
	longest := time.Duration(0)
	for n := range 20 {
		change := s.channels.Leave
		if n%2 == 1 {
			change = s.channels.Join
		}
		limit, cancel := context.WithTimeout(ctx, 30*time.Second)
		start := time.Now()
		_, err := change(limit, s.acme, app, s.bo)
		cancel()
		if err != nil {
			t.Fatalf("change %d, after %v: %v", n, time.Since(start), err)
		}
		longest = max(longest, time.Since(start))
	}
	t.Logf("%d messages, and the longest wait was %v", sent.Load(), longest)
	if longest > 10*time.Second {
		t.Errorf("a change waited %v", longest)
	}
}

// Bo reads a channel or a thread. In the middle of that, he loses sight of it, and Ana writes
// something new. He may get what was there before, but never the new text.
func TestReadingShowsNothingNewAfterLosingSight(t *testing.T) {
	t.Parallel()
	for name, read := range map[string]func(s setup, app string) (messages.Page, error){
		"channel": func(s setup, app string) (messages.Page, error) {
			return s.List(t.Context(), s.acme, app, s.bo, 0)
		},
		"thread": func(s setup, app string) (messages.Page, error) {
			thread, err := s.Replies(t.Context(), s.acme, app, s.bo, id(1), 0)
			thread.Messages = append(thread.Messages, thread.First)
			return thread.Page, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			app := s.privateApp(t, slowRule)
			writing := s.begin(t, "SELECT pg_advisory_xact_lock(1)", bosMembership, "UPDATE messages SET text = 'secret'")
			s.mustWait(t, func() error {
				page, err := read(s, app)
				for _, message := range page.Messages {
					if message.Text == "secret" {
						return errors.New("he saw the new text")
					}
				}
				if err == nil && len(page.Messages) == 0 {
					return errors.New("he got nothing, so this test proves nothing")
				}
				return err
			}, func() error { return writing.Commit(t.Context()) })
		})
	}
}

// The same for the list of people. In the middle of reading it, Bo is removed, and then a name changes.
func TestReadingPeopleShowsNothingNewAfterLosingSight(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.privateApp(t, slowRule)
	writing := s.begin(t, "SELECT pg_advisory_xact_lock(1)", bosMembership, "UPDATE users SET name = 'secret' WHERE name = 'ana'")
	s.mustWait(t, func() error {
		people, err := s.channels.People(t.Context(), s.acme, app, s.bo)
		if err == nil && (len(people) != 2 || people[0].Name != "ana") {
			return fmt.Errorf("he saw %+v", people)
		}
		return err
	}, func() error { return writing.Commit(t.Context()) })
}
