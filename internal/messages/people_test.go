package messages_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

func TestAddingSomeone(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	open := s.channel(t, "open")
	hidden, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "hidden")
	if err != nil {
		t.Fatal(err)
	}
	for channel, line := range map[string]string{
		open:      "ana added bo.",
		hidden.ID: "ana added bo, who can now read the earlier messages too.",
	} {
		if err := s.AddPerson(t.Context(), s.acme, channel, s.ana, s.cy); !errors.Is(err, channels.ErrNoSuchPerson) {
			t.Errorf("someone from another workspace: %v", err)
		}
		if err := s.AddPerson(t.Context(), s.acme, channel, s.ana, "not an ID"); !errors.Is(err, channels.ErrNoSuchPerson) {
			t.Errorf("not an ID: %v", err)
		}
		if err := s.AddPerson(t.Context(), s.acme, channel, s.bo, s.bo); err == nil {
			t.Error("Bo added himself from outside")
		}
		for _, bo := range []string{s.bo, strings.ToUpper(s.bo)} { // the second time, nothing changes
			if err := s.AddPerson(t.Context(), s.acme, channel, s.ana, bo); err != nil {
				t.Fatal(err)
			}
		}
		page, err := s.List(t.Context(), s.acme, channel, s.bo, 0)
		if err != nil || texts(page) != line || !page.Messages[0].Notice {
			t.Errorf("%q %v, want one notice: %s", texts(page), err, line)
		}
	}
	if _, err := s.channels.Archive(t.Context(), s.acme, hidden.ID, s.ana); err != nil {
		t.Fatal(err)
	}
	if err := s.AddPerson(t.Context(), s.acme, hidden.ID, s.ana, s.bo); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("archived: %v", err)
	}
}

// Bo follows a public thread without being in the channel, and wrote the first message of another.
// When the channel becomes private, he must not hear about either any more, also after new replies.
func TestLosingSightEndsFollowing(t *testing.T) {
	t.Parallel()
	following := func(s setup, person string) (list string) {
		err := s.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(right(thread_id::text, 1) || CASE WHEN following THEN '+' ELSE '-' END, ' ' ORDER BY thread_id), '')
			FROM thread_followers WHERE user_id = $1`, person).Scan(&list)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	for name, hide := range map[string]func(s setup, app string) error{
		"made private": func(s setup, app string) error {
			_, err := s.channels.Leave(t.Context(), s.acme, app, s.bo) // he still sees and follows everything
			if got := following(s, s.bo); got != "1+ 2+ 3-" {
				t.Errorf("after leaving a public channel, he follows %q", got)
			}
			_, err2 := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana)
			return errors.Join(err, err2)
		},
		"removed": func(s setup, app string) error {
			_, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana)
			return errors.Join(err, s.channels.RemovePerson(t.Context(), s.acme, app, s.ana, s.bo))
		},
		"left": func(s setup, app string) error {
			_, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana)
			_, err2 := s.channels.Leave(t.Context(), s.acme, app, s.bo)
			return errors.Join(err, err2)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			app := s.channel(t, "app")
			reply := func(person string, first, n int) {
				t.Helper()
				if _, err := s.SendReply(t.Context(), s.acme, app, person, id(first), id(n), "reply", false); err != nil {
					t.Fatal(err)
				}
			}
			_, err := s.channels.Join(t.Context(), s.acme, app, s.bo)
			for n, author := range []string{s.ana, s.bo, s.ana} {
				_, err2 := s.Send(t.Context(), s.acme, app, author, id(n+1), "first")
				err = errors.Join(err, err2)
			}
			err = errors.Join(err, s.Follow(t.Context(), s.acme, app, id(1), s.bo, true),
				s.Follow(t.Context(), s.acme, app, id(2), s.bo, true), s.Follow(t.Context(), s.acme, app, id(3), s.bo, false))
			// The same in a channel that stays public.
			_, err3 := s.Send(t.Context(), s.acme, s.general, s.ana, id(9), "first")
			if err := errors.Join(err, err3, s.Follow(t.Context(), s.acme, app, id(1), s.ana, true)); err != nil {
				t.Fatal(err)
			}
			if err := hide(s, app); err != nil {
				t.Fatal(err)
			}
			if got := following(s, s.bo); got != "3-" { // he had stopped by himself, and that stays
				t.Errorf("Bo follows %q", got)
			}
			if got := following(s, s.ana); got != "1+" {
				t.Errorf("Ana follows %q", got)
			}
			reply(s.ana, 2, 11) // to Bo's message
			if got := following(s, s.bo); got != "3-" {
				t.Errorf("after a reply, Bo follows %q", got)
			}
			if err := s.AddPerson(t.Context(), s.acme, app, s.ana, s.bo); err != nil {
				t.Fatal(err)
			}
			reply(s.ana, 2, 12) // now he can see it again, and it's his message
			if got := following(s, s.bo); got != "2+ 3-" {
				t.Errorf("back again, Bo follows %q", got)
			}
		})
	}
}

// Bo is being removed, or the channel is becoming private, and that isn't saved yet. Whatever he
// starts in this moment waits. Afterwards there is no such channel for him.
func TestChangesWaitForLosingSight(t *testing.T) {
	t.Parallel()
	hiding := map[string]func(s setup, app string) (before, during func() error){
		"removed": func(s setup, app string) (before, during func() error) {
			return func() error { _, err := s.pool.Exec(t.Context(), makePrivate); return err },
				func() error { return s.channels.RemovePerson(t.Context(), s.acme, app, s.ana, s.bo) }
		},
		"made private": func(s setup, app string) (before, during func() error) {
			return func() error { _, err := s.channels.Leave(t.Context(), s.acme, app, s.bo); return err },
				func() error { _, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana); return err }
		},
	}
	changes := map[string]func(s setup, app string) error{
		"send": func(s setup, app string) error {
			_, err := s.Send(t.Context(), s.acme, app, s.bo, id(5), "x")
			return err
		},
		"again": func(s setup, app string) error {
			_, err := s.Send(t.Context(), s.acme, app, s.bo, id(3), "Bo's")
			return err
		},
		"reply": func(s setup, app string) error {
			_, err := s.SendReply(t.Context(), s.acme, app, s.bo, id(1), id(5), "x", false)
			return err
		},
		"edit": func(s setup, app string) error {
			_, err := s.Edit(t.Context(), s.acme, app, id(3), s.bo, "x")
			return err
		},
		"delete": func(s setup, app string) error { return s.Delete(t.Context(), s.acme, app, id(3), s.bo) },
		"react":  func(s setup, app string) error { return s.React(t.Context(), s.acme, app, id(1), s.bo, "👍", true) },
		"follow": func(s setup, app string) error { return s.Follow(t.Context(), s.acme, app, id(1), s.bo, true) },
		"add":    func(s setup, app string) error { return s.AddPerson(t.Context(), s.acme, app, s.bo, s.bo) },
		"join":   func(s setup, app string) error { _, err := s.channels.Join(t.Context(), s.acme, app, s.bo); return err },
		"remove": func(s setup, app string) error { return s.channels.RemovePerson(t.Context(), s.acme, app, s.bo, s.ana) },
	}
	for name, hide := range hiding {
		for what, change := range changes {
			t.Run(name+"/"+what, func(t *testing.T) {
				t.Parallel()
				s := setUp(t)
				app := s.channel(t, "app")
				_, err1 := s.channels.Join(t.Context(), s.acme, app, s.bo)
				_, err2 := s.Send(t.Context(), s.acme, app, s.ana, id(1), "Ana's")
				_, err3 := s.Send(t.Context(), s.acme, app, s.bo, id(3), "Bo's")
				before, during := hide(s, app)
				if err := errors.Join(err1, err2, err3, before()); err != nil {
					t.Fatal(err)
				}
				counter := s.begin(t, "SELECT 1 FROM workspaces FOR UPDATE") // every change needs it last
				hidden, changed := make(chan error, 1), make(chan error, 1)
				go func() { hidden <- during() }()
				s.waiting(t, 1)
				go func() { changed <- change(s, app) }()
				s.waiting(t, 2)
				if err := errors.Join(counter.Commit(t.Context()), <-hidden); err != nil {
					t.Fatal(err)
				}
				if err := <-changed; !errors.Is(err, channels.ErrNotFound) {
					t.Errorf("err=%v, want ErrNotFound", err)
				}
			})
		}
	}
}

// Bo reads, writes and reacts without a pause while Ana removes him and then writes something. He
// never gets that text, and nothing of his is saved after the removal.
func TestABusyPersonIsRemovedFromAPrivateChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for round := range 10 {
		app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
		if err != nil {
			t.Fatal(err)
		}
		first := id(round*100_000 + 1)
		_, err = s.Send(t.Context(), s.acme, app.ID, s.ana, first, "first")
		if err := errors.Join(err, s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo)); err != nil {
			t.Fatal(err)
		}
		var removed atomic.Bool
		var done atomic.Int64
		var busy sync.WaitGroup
		for name, do := range map[string]func(n int) (messages.Page, error){
			"read": func(int) (messages.Page, error) { return s.List(t.Context(), s.acme, app.ID, s.bo, 0) },
			"thread": func(int) (messages.Page, error) {
				thread, err := s.Replies(t.Context(), s.acme, app.ID, s.bo, first, 0)
				return messages.Page{Messages: append(thread.Messages, thread.First)}, err
			},
			"send": func(n int) (messages.Page, error) {
				_, err := s.Send(t.Context(), s.acme, app.ID, s.bo, id(round*100_000+10+n), "Bo's")
				return messages.Page{}, err
			},
			"react": func(n int) (messages.Page, error) {
				return messages.Page{}, s.React(t.Context(), s.acme, app.ID, first, s.bo, "👍", n%2 == 0)
			},
		} {
			busy.Go(func() {
				for n := 0; !t.Failed(); n++ {
					late := removed.Load()
					page, err := do(n)
					if strings.Contains(texts(page), "secret") {
						t.Errorf("%s: he got the new text", name)
					}
					if late && !errors.Is(err, channels.ErrNotFound) {
						t.Errorf("%s: after the removal, err=%v", name, err)
						return
					}
					if errors.Is(err, channels.ErrNotFound) {
						return
					}
					if err != nil {
						t.Errorf("%s: %v", name, err)
						return
					}
					done.Add(1)
				}
			})
		}
		for end := time.Now().Add(20 * time.Second); done.Load() < 20 && !t.Failed(); {
			if time.Now().After(end) {
				t.Errorf("waiting for 20 channel operations, saw %d", done.Load())
				busy.Wait()
				return
			}
			time.Sleep(time.Millisecond)
		}
		if err := s.channels.RemovePerson(t.Context(), s.acme, app.ID, s.ana, s.bo); err != nil {
			t.Fatal(err)
		}
		removed.Store(true)
		_, err1 := s.Send(t.Context(), s.acme, app.ID, s.ana, id(round*100_000+2), "secret")
		_, err2 := s.Edit(t.Context(), s.acme, app.ID, first, s.ana, "secret")
		if err := errors.Join(err1, err2); err != nil {
			t.Fatal(err)
		}
		busy.Wait()
		page, err := s.List(t.Context(), s.acme, app.ID, s.ana, 0)
		if err != nil || page.Messages[len(page.Messages)-1].Text != "secret" {
			t.Errorf("something came after the removal: %q %v", texts(page), err)
		}
	}
}

// Two people are left in a private channel. Both go, or each removes the other, at the same moment.
// One must stay, or nobody could ever open the channel again.
func TestSomeoneAlwaysStays(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	leave := func(app, person, _ string) error {
		_, err := s.channels.Leave(t.Context(), s.acme, app, person)
		return err
	}
	remove := func(app, person, other string) error {
		return s.channels.RemovePerson(t.Context(), s.acme, app, person, other)
	}
	for name, go1 := range map[string]func(app, person, other string) error{"leave": leave, "remove": remove} {
		for range 10 {
			app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
			if err := errors.Join(err, s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo)); err != nil {
				t.Fatal(err)
			}
			results := make(chan error, 2)
			go func() { results <- go1(app.ID, s.ana, s.bo) }()
			go func() { results <- go1(app.ID, s.bo, s.ana) }()
			one, two := <-results, <-results
			var left int
			if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM channel_members WHERE channel_id = $1", app.ID).Scan(&left); err != nil {
				t.Fatal(err)
			}
			if left != 1 || (one == nil) == (two == nil) {
				t.Fatalf("%s: %d people are left, %v, %v", name, left, one, two)
			}
		}
	}
}

// Bo is removed from the workspace at the moment when someone adds him to a private channel. He must
// not stay in it, because he would be there again as soon as he comes back to the workspace.
func TestAddingSomeoneWhoIsBeingRemoved(t *testing.T) {
	t.Parallel()
	for _, addFirst := range []bool{true, false} {
		t.Run(fmt.Sprint("add first: ", addFirst), func(t *testing.T) {
			t.Parallel()
			s := setUp(t)
			app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
			if err != nil {
				t.Fatal(err)
			}
			added, removed := make(chan error, 1), make(chan error, 1)
			add := func() { added <- s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo) }
			remove := func() {
				removed <- workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme, Role: members.Owner}, s.ana, s.bo)
			}
			counter := s.begin(t, "SELECT 1 FROM workspaces FOR UPDATE")
			one, two, want := add, remove, error(nil)
			if !addFirst {
				one, two, want = remove, add, channels.ErrNoSuchPerson
			}
			go one()
			s.waiting(t, 1)
			go two()
			s.waiting(t, 2)
			if err := errors.Join(counter.Commit(t.Context()), <-removed); err != nil {
				t.Fatal(err)
			}
			if err := <-added; !errors.Is(err, want) {
				t.Errorf("err=%v, want %v", err, want)
			}
			var there bool
			if err := s.pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM channel_members WHERE user_id = $1)", s.bo).Scan(&there); err != nil || there {
				t.Errorf("he is still in a channel: %v %v", there, err)
			}
		})
	}
}

// If someone new adds Bo to a private channel while he is being removed from the workspace, he must
// not stay in it.
func TestSomeoneNewAddsWhoIsBeingRemoved(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	err := s.whileBoIsRemoved(t, func(dee string) error {
		app, err := s.channels.CreatePrivate(t.Context(), s.acme, dee, "app")
		if err != nil {
			return err
		}
		return s.AddPerson(t.Context(), s.acme, app.ID, dee, s.bo)
	})
	if !errors.Is(err, channels.ErrNoSuchPerson) {
		t.Errorf("err=%v, want ErrNoSuchPerson", err)
	}
	var there bool
	if err := s.pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM channel_members WHERE user_id = $1)", s.bo).Scan(&there); err != nil || there {
		t.Errorf("he is still in a channel: %v %v", there, err)
	}
}

// whileBoIsRemoved lets Dee do something that must wait for the end of a removal. Dee joins after the
// removal has started, so it hasn't locked her.
func (s setup) whileBoIsRemoved(t *testing.T, do func(dee string) error) error {
	t.Helper()
	var dee string
	if err := s.pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ('dee', 'dee@example.com', '-') RETURNING id::text").Scan(&dee); err != nil {
		t.Fatal(err)
	}
	held := s.begin(t, "SELECT 1 FROM channel_members WHERE user_id = '"+s.bo+"' FOR UPDATE") // the removal needs this after its locks
	done, removed := make(chan error, 1), make(chan error, 1)
	go func() {
		removed <- workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme, Role: members.Owner}, s.ana, s.bo)
	}()
	s.waiting(t, 1)
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", s.acme, dee); err != nil {
		t.Fatal(err)
	}
	go func() { done <- do(dee) }()
	s.waiting(t, 2)
	if err := errors.Join(held.Commit(t.Context()), <-removed); err != nil {
		t.Fatal(err)
	}
	return <-done
}

// Ana adds Bo to her channel while Bo adds Ana to his. Each needs both of them, and neither may wait
// for the other forever.
func TestTwoPeopleAddEachOther(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	anas, err1 := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "anas")
	bos, err2 := s.channels.CreatePrivate(t.Context(), s.acme, s.bo, "bos")
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	s.bothWait(t, func(person, other string) error {
		return s.AddPerson(t.Context(), s.acme, map[string]string{s.ana: anas.ID, s.bo: bos.ID}[person], person, other)
	})
}

// bothWait lets Ana and Bo do something with each other at the same moment. Both must wait for the one
// with the first ID. If the second one held their own line already, the first one would need it next,
// and they would wait for each other.
func (s setup) bothWait(t *testing.T, do func(person, other string) error) {
	t.Helper()
	one, two := min(s.ana, s.bo), max(s.ana, s.bo)
	held := s.begin(t, "SELECT 1 FROM members WHERE user_id = '"+one+"' FOR UPDATE")
	results := make(chan error, 2)
	go func() { results <- do(one, two) }()
	s.waiting(t, 1)
	go func() { results <- do(two, one) }()
	s.waiting(t, 2)
	if err := errors.Join(held.Commit(t.Context()), <-results, <-results); err != nil {
		t.Fatal(err)
	}
}

// waiting returns when this many changes wait for the database.
func (s setup) waiting(t *testing.T, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for got := 0; got < want; time.Sleep(5 * time.Millisecond) {
		if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&got); err != nil {
			t.Fatalf("%d changes wait, want %d: %v", got, want, err)
		}
	}
}
