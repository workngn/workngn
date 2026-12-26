package messages_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

func TestReplies(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "Login fails")
	first := s.reply(t, s.bo, 1, 2, "\nWhich browser? ")
	if first.ThreadID != id(1) || first.Text != "Which browser?" || first.AuthorName != "bo" || first.AlsoInChannel || first.ReplyCount != 0 {
		t.Errorf("%+v", first)
	}
	s.send(t, s.bo, 3, "Lunch?")
	last, err := s.SendReply(t.Context(), s.acme, s.general, s.ana, id(1), id(4), "Firefox", true)
	if err != nil || !last.AlsoInChannel {
		t.Fatalf("%+v %v", last, err)
	}

	// The channel shows only the reply that was also sent to it.
	page := s.list(t, 0)
	if got := texts(page); got != "Login fails|Lunch?|Firefox" {
		t.Errorf("the channel shows %q", got)
	}
	start := page.Messages[0]
	if start.ReplyCount != 2 || start.LastReplyAt == nil || !start.LastReplyAt.Equal(last.SentAt) || start.ThreadID != "" {
		t.Errorf("%+v", start)
	}
	if other := page.Messages[1]; other.ReplyCount != 0 || other.LastReplyAt != nil {
		t.Errorf("no replies: %+v", other)
	}
	if shown := page.Messages[2]; shown.ThreadID != id(1) || !shown.AlsoInChannel {
		t.Errorf("%+v", shown)
	}
	thread := s.thread(t, 1, 0)
	if texts(thread.Page) != "Which browser?|Firefox" || thread.Earlier || thread.First.Text != "Login fails" || thread.First.ReplyCount != 2 {
		t.Errorf("%+v", thread)
	}

	// Replies change like other messages.
	if got, err := s.Edit(t.Context(), s.acme, s.general, id(2), s.bo, "Which one?"); err != nil || got.ThreadID != id(1) || got.EditedAt == nil {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := s.Edit(t.Context(), s.acme, s.general, id(2), s.ana, "x"); !errors.Is(err, messages.ErrNotYours) {
		t.Errorf("someone else's reply: err=%v", err)
	}
	if got, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "Login is broken"); err != nil || got.ReplyCount != 2 || got.LastReplyAt == nil {
		t.Errorf("editing the first message: %+v %v", got, err)
	}
	s.remove(t, 4)
	if got := texts(s.list(t, 0)); got != "Login is broken|Lunch?" {
		t.Errorf("after deleting, the channel shows %q", got)
	}
	thread = s.thread(t, 1, 0)
	if texts(thread.Page) != "Which one?" || thread.First.ReplyCount != 1 || !thread.First.LastReplyAt.Equal(first.SentAt) {
		t.Errorf("after deleting: %+v", thread)
	}
}

func TestADeletedFirstMessageStaysWhileItHasReplies(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "secret")
	s.reply(t, s.bo, 1, 2, "one")
	s.remove(t, 1)
	placeholder := func(message messages.Message) {
		t.Helper()
		if !message.Deleted || message.Text != "" || message.ID != id(1) || message.AuthorName != "ana" {
			t.Errorf("%+v", message)
		}
	}
	placeholder(s.list(t, 0).Messages[0])
	placeholder(s.thread(t, 1, 0).First)
	if found, err := s.Find(t.Context(), s.acme, []string{id(1)}); err != nil {
		t.Error(err)
	} else {
		placeholder(found[id(1)])
	}

	// The conversation can go on, but the deleted message can't come back.
	s.reply(t, s.ana, 1, 3, "two")
	if got := s.list(t, 0).Messages[0]; got.ReplyCount != 2 {
		t.Errorf("%+v", got)
	}
	if _, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "back"); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("edit: err=%v", err)
	}
	if err := s.Delete(t.Context(), s.acme, s.general, id(1), s.ana); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("delete twice: err=%v", err)
	}
	if _, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(1), "secret"); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("send again: err=%v", err)
	}

	// Without its last reply, nothing is left to show.
	s.remove(t, 2)
	s.remove(t, 3)
	if got := s.list(t, 0); len(got.Messages) != 0 {
		t.Errorf("still there: %+v", got)
	}
	if _, err := s.Replies(t.Context(), s.acme, s.general, s.ana, id(1), 0); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("the empty thread: err=%v", err)
	}
}

// Everything about a thread that isn't there, or that isn't a thread.
func TestWhatHasNoThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	s.send(t, s.ana, 1, "one")
	s.reply(t, s.ana, 1, 2, "a reply")
	s.send(t, s.ana, 3, "deleted")
	s.remove(t, 3)
	for name, try := range map[string]struct {
		workspace, channel, person, first string
		want                              error
	}{
		"a deleted message":       {s.acme, s.general, s.ana, id(3), messages.ErrNotFound},
		"a missing message":       {s.acme, s.general, s.ana, id(99), messages.ErrNotFound},
		"not an ID":               {s.acme, s.general, s.ana, "nope", messages.ErrNotFound},
		"from another channel":    {s.acme, app, s.ana, id(1), messages.ErrNotFound},
		"a reply elsewhere":       {s.acme, app, s.ana, id(2), messages.ErrNotFound},
		"from another workspace":  {s.other, s.otherGeneral, s.cy, id(1), messages.ErrNotFound},
		"a reply":                 {s.acme, s.general, s.ana, id(2), messages.ErrIsReply},
		"another workspace's one": {s.other, s.general, s.cy, id(1), channels.ErrNotFound},
	} {
		_, replyErr := s.SendReply(t.Context(), try.workspace, try.channel, try.person, try.first, id(50), "x", false)
		_, readErr := s.Replies(t.Context(), try.workspace, try.channel, try.person, try.first, 0)
		followErr := s.Follow(t.Context(), try.workspace, try.channel, try.first, try.person, true)
		for what, err := range map[string]error{"reply": replyErr, "read": readErr, "follow": followErr} {
			if !errors.Is(err, try.want) {
				t.Errorf("%s, %s: err=%v, want %v", name, what, err, try.want)
			}
		}
	}
	// Even if our code had a mistake, the database refuses to mix workspaces.
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text, thread_id)
		VALUES ($1, $2, $3, $4, 9, 'x', $5)`, s.other, id(9), s.otherGeneral, s.cy, id(1)); err == nil {
		t.Error("the database accepted a reply to a message in another workspace")
	}
}

func TestWhoCanReply(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	in := func(person string, n int) error {
		_, err := s.SendReply(t.Context(), s.acme, app, person, id(1), id(n), "x", false)
		return err
	}
	if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(1), "Hi"); err != nil {
		t.Fatal(err)
	}
	if err := in(s.bo, 2); !errors.Is(err, messages.ErrNotJoined) {
		t.Errorf("without joining: err=%v", err)
	}
	if _, err := s.channels.Join(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	if err := in(s.bo, 2); err != nil {
		t.Errorf("after joining: %v", err)
	}
	if _, err := s.channels.Leave(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	if err := in(s.bo, 3); !errors.Is(err, messages.ErrNotJoined) {
		t.Errorf("after leaving: err=%v", err)
	}
	if thread, err := s.Replies(t.Context(), s.acme, app, s.bo, id(1), 0); err != nil || len(thread.Messages) != 1 {
		t.Errorf("reading needs no joining: %+v %v", thread, err)
	}

	if _, err := s.channels.Archive(t.Context(), s.acme, app, s.ana); err != nil {
		t.Fatal(err)
	}
	if err := in(s.ana, 4); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("in an archived channel: err=%v", err)
	}
	if err := in(s.bo, 2); err != nil {
		t.Errorf("sent again after archiving: %v", err)
	}
	if err := s.Delete(t.Context(), s.acme, app, id(2), s.ana); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("deleting a reply in an archived channel: err=%v", err)
	}
	if thread, err := s.Replies(t.Context(), s.acme, app, s.ana, id(1), 0); err != nil || len(thread.Messages) != 1 {
		t.Errorf("archived threads stay readable: %+v %v", thread, err)
	}
	if err := s.Follow(t.Context(), s.acme, app, id(1), s.ana, false); err != nil {
		t.Errorf("following is a person's own choice, also in an archived channel: %v", err)
	}

	s.send(t, s.ana, 5, "general")
	if err := workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme, Role: workspaces.Owner}, s.ana, s.bo); err != nil {
		t.Fatal(err)
	}
	_, replyErr := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(5), id(6), "x", false)
	followErr := s.Follow(t.Context(), s.acme, s.general, id(5), s.bo, true)
	if !errors.Is(replyErr, members.ErrNotFound) || !errors.Is(followErr, members.ErrNotFound) {
		t.Errorf("after removal: reply err=%v, follow err=%v", replyErr, followErr)
	}
}

func TestReadingALongThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start")
	s.send(t, s.ana, 2, "another thread")
	var want []string
	for n := 1; n <= 120; n++ {
		s.reply(t, s.ana, 1, 1000+n, fmt.Sprint(n))
		want = append(want, fmt.Sprint(n))
		if n%10 == 0 {
			s.reply(t, s.bo, 2, 2000+n, "elsewhere")
			s.send(t, s.bo, 3000+n, "in the channel")
		}
	}
	var all []string
	before := int64(0)
	for _, part := range []struct {
		count   int
		earlier bool
	}{{50, true}, {50, true}, {20, false}} {
		thread := s.thread(t, 1, before)
		if len(thread.Messages) != part.count || thread.Earlier != part.earlier || thread.First.Text != "start" || thread.First.ReplyCount != 120 {
			t.Fatalf("%d replies, earlier=%v, first %+v, want %+v", len(thread.Messages), thread.Earlier, thread.First, part)
		}
		all = append([]string{texts(thread.Page)}, all...)
		before = thread.Messages[0].Number
	}
	if got := strings.Join(all, "|"); got != strings.Join(want, "|") {
		t.Errorf("got %s", got)
	}
}

func TestReplyingAgainNeverPostsTwice(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	s.send(t, s.ana, 2, "two")
	results := make(chan error, 10)
	for range 10 {
		go func() {
			got, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(1), id(3), "once", true)
			if err == nil && (got.Text != "once" || got.ThreadID != id(1)) {
				err = fmt.Errorf("got %+v", got)
			}
			results <- err
		}()
	}
	for range 10 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if thread := s.thread(t, 1, 0); texts(thread.Page) != "once" || thread.First.ReplyCount != 1 {
		t.Errorf("%+v", thread)
	}

	// The same ID for something else isn't a repeat.
	_, otherThread := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(2), id(3), "once", true)
	_, noThread := s.Send(t.Context(), s.acme, s.general, s.bo, id(3), "once")
	_, itself := s.SendReply(t.Context(), s.acme, s.general, s.ana, id(1), id(1), "one", false)
	for name, err := range map[string]error{"in another thread": otherThread, "outside a thread": noThread, "to itself": itself} {
		if !errors.Is(err, messages.ErrIDTaken) {
			t.Errorf("%s: err=%v", name, err)
		}
	}
	s.remove(t, 3)
	if _, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(1), id(3), "once", true); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("a deleted reply came back: err=%v", err)
	}
}

func TestFollowing(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	check := func(when string, ana, bo bool) {
		t.Helper()
		for person, want := range map[string]bool{s.ana: ana, s.bo: bo} {
			thread, err := s.Replies(t.Context(), s.acme, s.general, person, id(1), 0)
			if err != nil || thread.Following != want {
				t.Errorf("%s: following=%v err=%v, want %v", when, thread.Following, err, want)
			}
		}
	}
	follow := func(person string, following bool) {
		t.Helper()
		for range 2 { // the second time changes nothing
			if err := s.Follow(t.Context(), s.acme, s.general, id(1), person, following); err != nil {
				t.Fatal(err)
			}
		}
	}
	check("before any reply", false, false)
	s.reply(t, s.bo, 1, 2, "x")
	check("after Bo's reply", true, true)
	follow(s.ana, false)
	follow(s.bo, false)
	check("after stopping", false, false)
	s.reply(t, s.bo, 1, 3, "x")
	check("Bo replied again, but Ana stopped", false, true)
	follow(s.ana, true)
	check("Ana follows again", true, true)
	s.remove(t, 1)
	follow(s.ana, false)
	check("a deleted message with replies is still a thread", false, true)
}

func TestThreadChangesAreRecorded(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	sent := s.reply(t, s.bo, 1, 2, "x")
	s.reply(t, s.bo, 1, 2, "x") // sent again
	if err := s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, false); err != nil {
		t.Fatal(err) // nobody else's business, so it isn't recorded
	}
	if _, err := s.Edit(t.Context(), s.acme, s.general, id(2), s.bo, "y"); err != nil {
		t.Fatal(err)
	}
	s.remove(t, 2)
	list, err := s.log.After(t.Context(), s.acme, before)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, event := range list {
		got = append(got, fmt.Sprint(event.Kind, " ", event.MessageID[len(event.MessageID)-1:]))
	}
	// The first message changes with every reply that comes or goes, because its count does.
	want := []string{"message_sent 2", "message_changed 1", "message_changed 2", "message_deleted 2", "message_changed 1"}
	if !slices.Equal(got, want) || list[0].Number != sent.Number {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Many people reply, delete, edit, follow and add notices in one thread at once. The count is right at every
// moment, and nobody waits forever.
func TestABusyThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "0")
	const workers, rounds = 8, 25
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	watching := make(chan error, 1)
	go func() {
		for ctx.Err() == nil {
			page, err := s.List(t.Context(), s.acme, s.general, s.ana, 0)
			if err != nil || len(page.Messages) != 1 || page.Messages[0].ReplyCount > workers*rounds {
				watching <- fmt.Errorf("%+v %w", page, err)
				return
			}
		}
		watching <- nil
	}()
	results := make(chan error, workers+4)
	repeat := func(do func(n int) error) {
		go func() {
			var err error
			for n := 0; n < rounds && err == nil; n++ {
				err = do(n)
			}
			results <- err
		}()
	}
	for worker := range workers {
		repeat(func(n int) error {
			person, reply := []string{s.ana, s.bo}[worker%2], id(1000*(worker+1)+n)
			if _, err := s.SendReply(t.Context(), s.acme, s.general, person, id(1), reply, "x", false); err != nil || n%2 == 0 {
				return err
			}
			return s.Delete(t.Context(), s.acme, s.general, reply, person)
		})
	}
	repeat(func(n int) error {
		_, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, fmt.Sprint(n+1))
		return err
	})
	repeat(func(n int) error { return s.Follow(t.Context(), s.acme, s.general, id(1), s.ana, n%2 == 0) })
	repeat(func(n int) error { return s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, n%2 == 0) })
	repeat(func(n int) error { return s.notice(t, s.bo, s.general, id(1), "x") })
	for range workers + 4 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	stop()
	if err := <-watching; err != nil {
		t.Error(err)
	}
	const left = workers * (rounds/2 + 1) // the notices are no replies
	if got := s.list(t, 0).Messages[0]; got.ReplyCount != left || got.Text != fmt.Sprint(rounds) {
		t.Errorf("%+v, want %d replies", got, left)
	}
}

// The first message is being deleted while someone replies. The reply must wait, and then be refused.
func TestReplyingWaitsForDeleting(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	deleting, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer deleting.Rollback(t.Context())
	if _, err := deleting.Exec(t.Context(), "UPDATE messages SET text = '', deleted_at = now() WHERE id = $1", id(1)); err != nil {
		t.Fatal(err)
	}
	s.mustWait(t, func() error {
		if _, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(1), id(2), "too late", false); !errors.Is(err, messages.ErrNotFound) {
			return fmt.Errorf("err=%v, want ErrNotFound", err)
		}
		return nil
	}, func() error { return deleting.Commit(t.Context()) })
}

// Ana follows a thread at the moment when a reply makes her follow it too. If following didn't lock
// the first message, each of the two would wait for the other.
func TestFollowingWhileAReplyIsSaved(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	replying, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer replying.Rollback(t.Context())
	if _, err := replying.Exec(t.Context(), "SELECT 1 FROM messages WHERE id = $1 FOR UPDATE", id(1)); err != nil {
		t.Fatal(err)
	}
	s.mustWait(t, func() error {
		return s.Follow(t.Context(), s.acme, s.general, id(1), s.ana, true)
	}, func() error {
		_, err := replying.Exec(t.Context(), "INSERT INTO thread_followers (workspace_id, thread_id, user_id, following) VALUES ($1, $2, $3, true)", s.acme, id(1), s.ana)
		return errors.Join(err, replying.Commit(t.Context()))
	})
}

// A reply is saved while someone edits the first message. The answer to the edit must count it,
// or it would put an old count on the page.
func TestEditingCountsRepliesThatCameMeanwhile(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	s.reply(t, s.bo, 1, 2, "x")
	saving, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer saving.Rollback(t.Context())
	// Deleting a reply holds the workspace's counter, but not the first message.
	for _, sql := range []string{
		"UPDATE messages SET text = '', deleted_at = now() WHERE text = 'x'",
		"UPDATE workspaces SET last_number = last_number + 1 WHERE name = 'Acme'",
	} {
		if _, err := saving.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	s.mustWait(t, func() error {
		got, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "two")
		if err == nil && (got.ReplyCount != 0 || got.Text != "two" || got.EditedAt == nil) {
			err = fmt.Errorf("got %+v", got)
		}
		return err
	}, func() error { return saving.Commit(t.Context()) })
}

// The last reply of a deleted first message is being deleted while someone replies. The new reply
// must be refused, or the finished thread would come back.
func TestAFinishedThreadStaysAway(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	s.reply(t, s.bo, 1, 2, "last")
	s.remove(t, 1)
	deleting := s.begin(t,
		"UPDATE messages SET text = '', deleted_at = now() WHERE text = 'last'",
		"UPDATE workspaces SET last_number = last_number + 1 WHERE name = 'Acme'")
	s.mustWait(t, func() error {
		if _, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(1), id(3), "too late", false); !errors.Is(err, messages.ErrNotFound) {
			return fmt.Errorf("err=%v, want ErrNotFound", err)
		}
		return nil
	}, func() error { return deleting.Commit(t.Context()) })
	if got := s.list(t, 0); len(got.Messages) != 0 {
		t.Errorf("it came back: %+v", got)
	}
}

// A first reply is saved while someone else waits to do something with the first message.
// Whoever waited must see that reply.
func TestWaitingShowsTheNewestReplies(t *testing.T) {
	t.Parallel()
	const lock = "SELECT 1 FROM messages WHERE text = 'one' FOR UPDATE"
	const reply = `INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text, thread_id)
		SELECT workspace_id, gen_random_uuid(), channel_id, author_id, 1000, 'x', id FROM messages WHERE text = 'one'`
	t.Run("saving an edit without changes", func(t *testing.T) {
		t.Parallel()
		s := setUp(t)
		s.send(t, s.ana, 1, "one")
		replying := s.begin(t, lock, reply)
		s.mustWait(t, func() error {
			got, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "one")
			if err == nil && (got.ReplyCount != 1 || got.EditedAt != nil) {
				err = fmt.Errorf("got %+v", got)
			}
			return err
		}, func() error { return replying.Commit(t.Context()) })
	})
	t.Run("replying to a message that was then deleted", func(t *testing.T) {
		t.Parallel()
		s := setUp(t)
		s.send(t, s.ana, 1, "one")
		replying := s.begin(t, lock, reply, "UPDATE messages SET text = '', deleted_at = now() WHERE text = 'one'")
		s.mustWait(t, func() error { // the thread has a reply, so it goes on
			_, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(1), id(2), "y", false)
			return err
		}, func() error { return replying.Commit(t.Context()) })
	})
}

// A message is being deleted while someone edits it, or deletes it too. The second must wait, and find nothing.
func TestChangingWaitsForDeleting(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(s setup) error{
		"edit": func(s setup) error {
			_, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "two")
			return err
		},
		"delete": func(s setup) error { return s.Delete(t.Context(), s.acme, s.general, id(1), s.ana) },
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			s.send(t, s.ana, 1, "one")
			deleting := s.begin(t, "UPDATE messages SET text = '', deleted_at = now() WHERE text = 'one'")
			s.mustWait(t, func() error {
				if err := change(s); !errors.Is(err, messages.ErrNotFound) {
					return fmt.Errorf("err=%v, want ErrNotFound", err)
				}
				return nil
			}, func() error { return deleting.Commit(t.Context()) })
		})
	}
}

func TestOnlyRepliesAreAlsoInTheChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	if _, err := s.pool.Exec(t.Context(), "UPDATE messages SET also_in_channel = true"); err == nil {
		t.Error("the database accepted it for a message that isn't a reply")
	}
}

// begin runs some changes that aren't saved until the test commits them.
func (s setup) begin(t *testing.T, changes ...string) pgx.Tx {
	t.Helper()
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) }) // does nothing after a commit
	for _, sql := range changes {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	return tx
}

func (s setup) reply(t *testing.T, person string, first, n int, text string) messages.Message {
	t.Helper()
	sent, err := s.SendReply(t.Context(), s.acme, s.general, person, id(first), id(n), text, false)
	if err != nil {
		t.Fatal(err)
	}
	return sent
}

func (s setup) thread(t *testing.T, first int, before int64) messages.Thread {
	t.Helper()
	thread, err := s.Replies(t.Context(), s.acme, s.general, s.ana, id(first), before)
	if err != nil {
		t.Fatal(err)
	}
	return thread
}

// remove deletes a message as Ana, who may delete any.
func (s setup) remove(t *testing.T, n int) {
	t.Helper()
	if err := s.Delete(t.Context(), s.acme, s.general, id(n), s.ana); err != nil {
		t.Fatal(err)
	}
}
