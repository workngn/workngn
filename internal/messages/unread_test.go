package messages_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/unread"
	"workbench/internal/workspaces"
)

// news describes what is unread for a person, such as "#general 1-3" or "thread 1 4-4": the first
// and the newest message that they haven't read.
func (s setup) news(t *testing.T, person string) string {
	t.Helper()
	places, err := unread.Load(t.Context(), s.pool, s.acme, person)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, place := range places {
		var name, thread, first, newest string
		if err := s.pool.QueryRow(t.Context(), `SELECT c.name,
			coalesce(ltrim(right($2, 12), '0'), ''),
			(SELECT text FROM messages WHERE workspace_id = $3 AND number = $4),
			(SELECT text FROM messages WHERE workspace_id = $3 AND number = $5)
			FROM channels AS c WHERE id = $1`, place.ChannelID, place.ThreadID, s.acme, place.First, place.Newest).Scan(&name, &thread, &first, &newest); err != nil {
			t.Fatal(err)
		}
		where := "#" + name
		if thread != "" {
			where = "thread " + thread
		}
		line := fmt.Sprintf("%s %s-%s", where, first, newest)
		if place.Mention != 0 {
			var text string
			if err := s.pool.QueryRow(t.Context(), "SELECT text FROM messages WHERE workspace_id = $1 AND number = $2", s.acme, place.Mention).Scan(&text); err != nil {
				t.Fatal(err)
			}
			line += " @" + strings.Fields(text)[0]
		}
		all = append(all, line)
	}
	return strings.Join(all, ", ")
}

func (s setup) wantNews(t *testing.T, person, want string) {
	t.Helper()
	if got := s.news(t, person); got != want {
		t.Errorf("unread: %q, want %q", got, want)
	}
}

func (s setup) read(t *testing.T, person, channel, first string, upTo int64) {
	t.Helper()
	if err := s.MarkRead(t.Context(), s.acme, channel, first, person, upTo); err != nil {
		t.Fatal(err)
	}
}

func TestUnreadChannels(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.wantNews(t, s.bo, "")
	s.send(t, s.ana, 1, "one")
	two := s.send(t, s.ana, 2, "two")
	s.wantNews(t, s.bo, "#general one-two")
	s.wantNews(t, s.ana, "") // her own

	s.send(t, s.bo, 3, "mine") // writing doesn't mean that Bo has read what came before
	s.wantNews(t, s.bo, "#general one-two")
	s.wantNews(t, s.ana, "#general mine-mine")

	s.read(t, s.bo, s.general, "", two.Number-1)
	s.wantNews(t, s.bo, "#general two-two")
	s.read(t, s.bo, s.general, "", two.Number)
	s.wantNews(t, s.bo, "")
	s.send(t, s.ana, 4, "four")
	s.wantNews(t, s.bo, "#general four-four")

	// A deleted message is nothing new, and neither is what stays of one that has replies.
	s.remove(t, 4)
	s.wantNews(t, s.bo, "")
	s.send(t, s.ana, 5, "five")
	s.reply(t, s.ana, 5, 6, "six")
	s.remove(t, 5)
	s.wantNews(t, s.bo, "")
}

func TestAMarkOnlyMovesForward(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	one, two := s.send(t, s.ana, 1, "one"), s.send(t, s.ana, 2, "two")
	s.read(t, s.bo, s.general, "", two.Number)
	s.read(t, s.bo, s.general, "", one.Number) // a slow device
	s.wantNews(t, s.bo, "")

	// Nobody can read what isn't there yet, or messages from the future would never be new.
	s.read(t, s.bo, s.general, "", 1<<62)
	s.send(t, s.ana, 3, "three")
	s.wantNews(t, s.bo, "#general three-three")
	for _, upTo := range []int64{0, -1} {
		if err := s.MarkRead(t.Context(), s.acme, s.general, "", s.bo, upTo); !errors.Is(err, messages.ErrInvalidNumber) {
			t.Errorf("up to %d: err=%v", upTo, err)
		}
	}

	// Two devices at the same time, in any order.
	var all sync.WaitGroup
	last := int64(0)
	for n := range 20 {
		last = s.send(t, s.ana, 10+n, "x").Number
	}
	for n := range 20 {
		all.Go(func() {
			if err := s.MarkRead(t.Context(), s.acme, s.general, "", s.bo, last-int64((n*7)%20)); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	s.wantNews(t, s.bo, "")
}

func TestUnreadThreads(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start")
	s.read(t, s.bo, s.general, "", 1000)
	s.reply(t, s.bo, 1, 2, "two")
	s.wantNews(t, s.ana, "thread 1 two-two") // the writer of the first message follows by herself
	s.wantNews(t, s.bo, "")
	three := s.reply(t, s.ana, 1, 3, "three")
	s.wantNews(t, s.bo, "thread 1 three-three")
	s.wantNews(t, s.ana, "thread 1 two-two") // replying doesn't mean that she has read it

	// The channel and the thread are read separately.
	s.read(t, s.bo, s.general, "", three.Number)
	s.wantNews(t, s.bo, "thread 1 three-three")
	s.read(t, s.bo, s.general, id(1), three.Number)
	s.wantNews(t, s.bo, "")
	if _, err := s.SendReply(t.Context(), s.acme, s.general, s.ana, id(1), id(4), "both", true); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "#general both-both, thread 1 both-both")
	s.remove(t, 4)
	s.wantNews(t, s.bo, "")

	// Only followed threads count.
	s.reply(t, s.ana, 1, 5, "five")
	if err := s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, false); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "")
	// Whoever starts to follow starts from now, by asking for it or with a reply.
	if err := s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, true); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "")
	s.reply(t, s.ana, 1, 6, "six")
	s.wantNews(t, s.bo, "thread 1 six-six")
	if err := s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, true); err != nil { // already
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "thread 1 six-six")

	s.send(t, s.ana, 7, "another")
	s.reply(t, s.ana, 7, 8, "eight")
	s.reply(t, s.bo, 7, 9, "nine")
	s.wantNews(t, s.bo, "#general another-another, thread 1 six-six")
}

func TestReadingAThreadThatIsNone(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start")
	s.reply(t, s.bo, 1, 2, "two")
	for first, want := range map[string]error{id(2): messages.ErrIsReply, id(9): messages.ErrNotFound, "x": messages.ErrNotFound} {
		if err := s.MarkRead(t.Context(), s.acme, s.general, first, s.bo, 1); !errors.Is(err, want) {
			t.Errorf("%s: err=%v, want %v", first, err, want)
		}
	}
	if err := s.MarkRead(t.Context(), s.acme, s.otherGeneral, "", s.bo, 1); !errors.Is(err, channels.ErrNotFound) {
		t.Errorf("another workspace's channel: err=%v", err)
	}
	if err := s.MarkRead(t.Context(), s.acme, s.general, "", s.cy, 1); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("a stranger: err=%v", err)
	}
}

func TestUnreadInChannelsThatComeAndGo(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	say := func(n int, text string) {
		t.Helper()
		if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(n), text); err != nil {
			t.Fatal(err)
		}
	}
	do := func(change func() (channels.Channel, error)) {
		t.Helper()
		if _, err := change(); err != nil {
			t.Fatal(err)
		}
	}
	join := func() (channels.Channel, error) { return s.channels.Join(t.Context(), s.acme, app, s.bo) }
	leave := func() (channels.Channel, error) { return s.channels.Leave(t.Context(), s.acme, app, s.bo) }

	say(1, "one")
	s.wantNews(t, s.bo, "") // he isn't in it
	do(join)
	s.wantNews(t, s.bo, "") // what was there before isn't new
	say(2, "two")
	s.wantNews(t, s.bo, "#app two-two")
	do(join) // again, which changes nothing
	s.wantNews(t, s.bo, "#app two-two")

	do(func() (channels.Channel, error) { return s.channels.Archive(t.Context(), s.acme, app, s.ana) })
	s.wantNews(t, s.bo, "")
	do(func() (channels.Channel, error) { return s.channels.Restore(t.Context(), s.acme, app, s.ana) })
	s.wantNews(t, s.bo, "#app two-two")

	do(leave)
	s.wantNews(t, s.bo, "")
	say(3, "three")
	do(join)
	s.wantNews(t, s.bo, "")

	// Only what he can see counts, also in threads.
	if _, err := s.SendReply(t.Context(), s.acme, app, s.bo, id(3), id(4), "four", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendReply(t.Context(), s.acme, app, s.ana, id(3), id(5), "five", true); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "#app five-five, thread 3 five-five")
	hide := `CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid)
		LANGUAGE sql STABLE AS $$ SELECT id FROM channels WHERE workspace_id = workspace AND name <> 'app' $$`
	if _, err := s.pool.Exec(t.Context(), hide); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "")
}

func TestANoticeIsNew(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start")
	s.reply(t, s.bo, 1, 2, "two")
	s.read(t, s.ana, s.general, id(1), 1000)
	s.read(t, s.bo, s.general, "", 1000)
	if err := errors.Join(s.notice(t, s.bo, s.general, "", "Bo created APP-1"), s.notice(t, s.bo, s.general, id(1), "Bo created APP-2")); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.ana, "#general Bo created APP-1-Bo created APP-1, thread 1 Bo created APP-2-Bo created APP-2")
	s.wantNews(t, s.bo, "") // it's about what he did himself
}

// Whoever joins a workspace starts from now too.
func TestSomeoneNewHasNothingUnread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	err := s.log.Save(t.Context(), s.acme, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", s.acme, s.cy); err != nil {
			return err
		}
		return channels.JoinGeneral(t.Context(), tx, s.acme, s.cy)
	})
	if err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.cy, "")
	s.send(t, s.ana, 2, "two")
	s.wantNews(t, s.cy, "#general two-two")
}

// whoHears returns who gets their own state again because of a change: "ana", "bo" or "ana bo".
// "all" means that every open page in the workspace looks for something new.
func (s setup) whoHears(t *testing.T, change func() error) string {
	t.Helper()
	everyone, stop := s.log.Subscribe(s.acme)
	defer stop()
	ana, stopAna := s.log.SubscribeState(s.acme, s.ana)
	defer stopAna()
	bo, stopBo := s.log.SubscribeState(s.acme, s.bo)
	defer stopBo()
	<-ana // the first signal is for the current state
	<-bo
	if err := change(); err != nil {
		t.Fatal(err)
	}
	var heard []string
	for i, signals := range []<-chan struct{}{ana, bo, everyone} {
		if len(signals) > 0 {
			heard = append(heard, []string{"ana", "bo", "all"}[i])
		}
	}
	return strings.Join(heard, " ")
}

func TestRepeatingWakesNobody(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	one := s.send(t, s.ana, 1, "one")
	mark := func() error { return s.MarkRead(t.Context(), s.acme, s.general, "", s.bo, one.Number) }
	follow := func() error { return s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, true) }
	for name, change := range map[string]func() error{"mark": mark, "follow": follow} {
		if got := s.whoHears(t, change); got != "bo" {
			t.Errorf("%s: %q hear it, want only Bo", name, got)
		}
		if got := s.whoHears(t, change); got != "" {
			t.Errorf("%s again: %q hear it, want nobody", name, got)
		}
	}
}

// A reply can be new in its thread, in its channel, or in both. Bo is only in the channel.
func TestWhoHearsAboutAReply(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start")
	reply := func(n int, alsoInChannel bool) func() error {
		return func() error {
			_, err := s.SendReply(t.Context(), s.acme, s.general, s.ana, id(1), id(n), "x", alsoInChannel)
			return err
		}
	}
	remove := func(n int) func() error {
		return func() error { return s.Delete(t.Context(), s.acme, s.general, id(n), s.ana) }
	}
	for _, tt := range []struct {
		name   string
		change func() error
		want   string
	}{
		{"send in the thread", reply(2, false), "all"},
		{"delete it", remove(2), "all"},
		{"send in the channel too", reply(3, true), "bo all"},
		{"delete that", remove(3), "bo all"},
	} {
		if got := s.whoHears(t, tt.change); got != tt.want {
			t.Errorf("%s: %q hear it, want %q", tt.name, got, tt.want)
		}
	}
}

// Someone can follow a thread without being in its channel.
func TestArchivingTellsWhoFollowsAThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(1), "start"); err != nil {
		t.Fatal(err)
	}
	if err := s.Follow(t.Context(), s.acme, app, id(1), s.bo, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendReply(t.Context(), s.acme, app, s.ana, id(1), id(2), "two", false); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "thread 1 two-two")
	archive := func() error { _, err := s.channels.Archive(t.Context(), s.acme, app, s.ana); return err }
	restore := func() error { _, err := s.channels.Restore(t.Context(), s.acme, app, s.ana); return err }
	if got := s.whoHears(t, archive); got != "ana bo all" {
		t.Errorf("archive: %q hear it", got)
	}
	s.wantNews(t, s.bo, "")
	if got := s.whoHears(t, restore); got != "ana bo all" {
		t.Errorf("restore: %q hear it", got)
	}
	s.wantNews(t, s.bo, "thread 1 two-two")
}

// Someone who can't see a channel must not even learn that something happened there. Bo follows a
// thread. When he loses the channel, he hears that once, and his marks in it are gone.
func TestLosingAChannelEndsItsMarks(t *testing.T) {
	t.Parallel()
	for name, hide := range map[string]func(s setup, app string) (before, during func() error){
		"made private": func(s setup, app string) (before, during func() error) { // he follows it from outside
			return func() error { _, err := s.channels.Leave(t.Context(), s.acme, app, s.bo); return err },
				func() error { _, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana); return err }
		},
		"removed": func(s setup, app string) (before, during func() error) {
			return func() error { _, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana); return err },
				func() error { return s.channels.RemovePerson(t.Context(), s.acme, app, s.ana, s.bo) }
		},
		"left": func(s setup, app string) (before, during func() error) {
			return func() error { _, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana); return err },
				func() error { _, err := s.channels.Leave(t.Context(), s.acme, app, s.bo); return err }
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			app := s.channel(t, "app")
			reply := func(n int) func() error {
				return func() error {
					_, err := s.SendReply(t.Context(), s.acme, app, s.ana, id(1), id(n), fmt.Sprint(n), true)
					return err
				}
			}
			_, err1 := s.channels.Join(t.Context(), s.acme, app, s.bo)
			_, err2 := s.Send(t.Context(), s.acme, app, s.ana, id(1), "1")
			err3 := s.Follow(t.Context(), s.acme, app, id(1), s.bo, true)
			before, during := hide(s, app)
			if err := errors.Join(err1, err2, err3, before(), reply(2)()); err != nil {
				t.Fatal(err)
			}
			if got := s.news(t, s.bo); !strings.Contains(got, "thread 1 2-2") {
				t.Fatalf("unread: %q, so this proves nothing", got)
			}
			if got := s.whoHears(t, during); !strings.Contains(got, "bo") {
				t.Errorf("%q hear it, want Bo too", got)
			}
			s.wantNews(t, s.bo, "")
			for what, change := range map[string]func() error{
				"send":   reply(3),
				"delete": func() error { return s.Delete(t.Context(), s.acme, app, id(2), s.ana) },
			} {
				if got := s.whoHears(t, change); strings.Contains(got, "bo") {
					t.Errorf("%s: %q hear it", what, got)
				}
			}
			archive := func() error { _, err := s.channels.Archive(t.Context(), s.acme, app, s.ana); return err }
			if got := s.whoHears(t, archive); strings.Contains(got, "bo") {
				t.Errorf("archive: %q hear it", got)
			}
			s.wantNews(t, s.bo, "")
		})
	}
}

// Bo looks at a thread for the first time while Ana replies in it. Both change his mark there, and
// neither may wait for the other forever.
func TestLookingAtAThreadDuringAReply(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first := s.send(t, s.bo, 1, "first") // so that the reply gives him a mark
	replied, read := make(chan error, 1), make(chan error, 1)
	counter := s.begin(t, "SELECT 1 FROM workspaces FOR UPDATE")
	go func() {
		_, err := s.SendReply(t.Context(), s.acme, s.general, s.ana, id(1), id(2), "reply", false)
		replied <- err
	}()
	s.waiting(t, 1) // the reply holds the first message now
	go func() { read <- s.MarkRead(t.Context(), s.acme, s.general, id(1), s.bo, first.Number) }()
	s.waiting(t, 2)
	if err := errors.Join(counter.Commit(t.Context()), <-replied, <-read); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "thread 1 reply-reply")
}

// Whoever loses sight of a channel stops following its threads. If that ever failed, a new reply must
// still not tell their pages that something happened in a channel they can't see.
func TestWhoCantSeeAChannelNeverHearsOfIt(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), s.acme, app.ID, s.ana, id(1), "1"); err != nil {
		t.Fatal(err)
	}
	left := "INSERT INTO thread_followers (workspace_id, thread_id, user_id, following) VALUES ($1, $2, $3, true)"
	if _, err := s.pool.Exec(t.Context(), left, s.acme, id(1), s.bo); err != nil {
		t.Fatal(err)
	}
	reply := func() error {
		_, err := s.SendReply(t.Context(), s.acme, app.ID, s.ana, id(1), id(2), "2", false)
		return err
	}
	if got := s.whoHears(t, reply); strings.Contains(got, "bo") {
		t.Errorf("%q hear it", got)
	}
}

// Leaving a private channel changes several lines, and takes the workspace's counter after all of
// them. Everyone in the workspace needs the counter, so nobody may hold it while waiting for a line.
func TestLeavingTakesTheCounterLast(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(s setup, app string) error{
		"left": func(s setup, app string) error {
			_, err := s.channels.Leave(t.Context(), s.acme, app, s.bo)
			return err
		},
		"removed": func(s setup, app string) error { return s.channels.RemovePerson(t.Context(), s.acme, app, s.ana, s.bo) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := setUp(t)
			app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
			if err != nil {
				t.Fatal(err)
			}
			_, err1 := s.Send(t.Context(), s.acme, app.ID, s.ana, id(1), "1")
			err2 := s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo)
			err3 := s.Follow(t.Context(), s.acme, app.ID, id(1), s.bo, true)
			if err := errors.Join(err1, err2, err3); err != nil {
				t.Fatal(err)
			}
			follows := s.begin(t, "SELECT 1 FROM thread_followers WHERE user_id = '"+s.bo+"' FOR UPDATE")
			done := make(chan error, 1)
			go func() { done <- leave(s, app.ID) }()
			s.waiting(t, 1)
			if _, err := s.pool.Exec(t.Context(), "SELECT 1 FROM workspaces FOR UPDATE NOWAIT"); err != nil {
				t.Errorf("the counter is taken while this still waits for something else: %v", err)
			}
			if err := errors.Join(follows.Commit(t.Context()), <-done); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Bo wrote two messages in a private channel. He is removed, and later added again. What was
// written in between counts as read, but the next reply to him is new.
func TestAddedAgainStartsFromNow(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
	if err != nil {
		t.Fatal(err)
	}
	add := func() error { return s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo) }
	send := func(person string, n int) error {
		_, err := s.Send(t.Context(), s.acme, app.ID, person, id(n), fmt.Sprint(n))
		return err
	}
	reply := func(person string, first, n int) error {
		_, err := s.SendReply(t.Context(), s.acme, app.ID, person, id(first), id(n), fmt.Sprint(n), false)
		return err
	}
	if err := errors.Join(add(), send(s.bo, 1), send(s.bo, 2), reply(s.ana, 1, 3)); err != nil {
		t.Fatal(err)
	}
	added := "ana added bo, who can now read the earlier messages too."
	s.wantNews(t, s.bo, "#app "+added+"-"+added+", thread 1 3-3") // the first reply to him is new
	err = errors.Join(s.channels.RemovePerson(t.Context(), s.acme, app.ID, s.ana, s.bo), send(s.ana, 4), reply(s.ana, 1, 5), reply(s.ana, 2, 6), add())
	if err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "#app "+added+"-"+added)
	if err := errors.Join(reply(s.ana, 1, 7), reply(s.ana, 2, 8), send(s.ana, 9)); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "#app "+added+"-9, thread 1 7-7, thread 2 8-8")
}

// Whoever was removed and comes back starts from now everywhere, like someone new. They still
// follow their threads, so the next reply is new again.
func TestComingBackToAWorkspace(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	places := workspaces.New(s.pool, s.log)
	acme := workspaces.Workspace{ID: s.acme}
	s.send(t, s.ana, 1, "start")
	s.reply(t, s.bo, 1, 2, "two") // from now on he follows it
	s.send(t, s.bo, 3, "his own") // nobody replied yet, so he has no mark there
	if err := places.Remove(t.Context(), acme, s.ana, s.bo); err != nil {
		t.Fatal(err)
	}
	s.reply(t, s.ana, 1, 4, "four")
	s.reply(t, s.ana, 3, 5, "five")
	s.send(t, s.ana, 6, "six")
	_, code, err := places.Invite(t.Context(), acme, s.ana, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := places.Join(t.Context(), code, s.bo); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "")
	s.reply(t, s.ana, 1, 7, "seven")
	s.reply(t, s.ana, 3, 8, "eight")
	s.wantNews(t, s.bo, "thread 1 seven-seven, thread 3 eight-eight")

	// Using a link again, without having been away, reads nothing.
	if _, err := places.Join(t.Context(), code, s.bo); err != nil {
		t.Fatal(err)
	}
	s.wantNews(t, s.bo, "thread 1 seven-seven, thread 3 eight-eight")
}
