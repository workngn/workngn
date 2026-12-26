package messages_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/messages"
)

func TestNotices(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app") // Bo isn't in it, and that's fine
	if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(1), "Login fails"); err != nil {
		t.Fatal(err)
	}
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.notice(t, s.bo, app, "", "Bo created APP-1"), s.notice(t, s.bo, app, id(1), "Bo created APP-2")); err != nil {
		t.Fatal(err)
	}

	page, err := s.List(t.Context(), s.acme, app, s.ana, 0)
	if err != nil || texts(page) != "Login fails|Bo created APP-1" {
		t.Fatalf("%+v %v", page, err)
	}
	first, start := page.Messages[0], page.Messages[1]
	if !start.Notice || start.AuthorID != s.bo || start.ThreadID != "" || first.Notice || first.ReplyCount != 0 || first.LastReplyAt != nil {
		t.Errorf("%+v", page)
	}
	thread, err := s.Replies(t.Context(), s.acme, app, s.bo, id(1), 0)
	if err != nil || texts(thread.Page) != "Bo created APP-2" || !thread.Messages[0].Notice || thread.Messages[0].ThreadID != id(1) || thread.Following {
		t.Errorf("%+v %v", thread, err)
	}
	list, err := s.log.After(t.Context(), s.acme, before)
	if err != nil || len(list) != 3 || list[0].MessageID != start.ID || list[1].MessageID != thread.Messages[0].ID || list[2].MessageID != id(1) {
		t.Errorf("recorded: %+v %v", list, err)
	}

	// Only what people wrote counts as a reply, also for the time of the last one.
	written, err := s.SendReply(t.Context(), s.acme, app, s.ana, id(1), id(3), "Since when?", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.notice(t, s.bo, app, id(1), "Mark finished APP-2"); err != nil {
		t.Fatal(err)
	}
	if thread, err := s.Replies(t.Context(), s.acme, app, s.bo, id(1), 0); err != nil || len(thread.Messages) != 3 ||
		thread.First.ReplyCount != 1 || thread.First.LastReplyAt == nil || !thread.First.LastReplyAt.Equal(written.SentAt) {
		t.Errorf("%+v %v", thread, err)
	}
	if err := s.Delete(t.Context(), s.acme, app, id(3), s.ana); err != nil {
		t.Fatal(err)
	}

	// Nobody can change them, not even the writer or an owner.
	for _, person := range []string{s.ana, s.bo} {
		_, editErr := s.Edit(t.Context(), s.acme, app, start.ID, person, "x")
		deleteErr := s.Delete(t.Context(), s.acme, app, start.ID, person)
		if !errors.Is(editErr, messages.ErrIsNotice) || !errors.Is(deleteErr, messages.ErrIsNotice) {
			t.Errorf("edit err=%v, delete err=%v", editErr, deleteErr)
		}
	}
	for _, sql := range []string{"UPDATE messages SET text = 'x', edited_at = now() WHERE notice", "UPDATE messages SET text = '', deleted_at = now() WHERE notice"} {
		if _, err := s.pool.Exec(t.Context(), sql); err == nil {
			t.Errorf("the database accepted: %s", sql)
		}
	}

	// People can talk below a notice, and its writer then follows, like for every first message.
	if _, err := s.SendReply(t.Context(), s.acme, app, s.ana, start.ID, id(2), "Thanks", false); err != nil {
		t.Fatal(err)
	}
	if thread, err := s.Replies(t.Context(), s.acme, app, s.bo, start.ID, 0); err != nil || !thread.Following {
		t.Errorf("%+v %v", thread, err)
	}

	// A deleted first message stays, because the notice is still there.
	if err := s.Delete(t.Context(), s.acme, app, id(1), s.ana); err != nil {
		t.Fatal(err)
	}
	if err := s.notice(t, s.ana, app, id(1), "APP-2 is done"); err != nil {
		t.Errorf("below a deleted first message: %v", err)
	}
}

func TestWhereNoticesAreRefused(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app, archived := s.channel(t, "app"), s.channel(t, "archived")
	if _, err := s.channels.Archive(t.Context(), s.acme, archived, s.ana); err != nil {
		t.Fatal(err)
	}
	s.send(t, s.ana, 1, "one")
	s.reply(t, s.ana, 1, 2, "a reply")
	for name, try := range map[string]struct {
		channel, first, text string
		want                 error
	}{
		"an archived channel":   {archived, "", "x", channels.ErrArchived},
		"a missing channel":     {id(1), "", "x", channels.ErrNotFound},
		"someone else's":        {s.otherGeneral, "", "x", channels.ErrNotFound},
		"another channel's one": {app, id(1), "x", messages.ErrNotFound},
		"a reply":               {s.general, id(2), "x", messages.ErrIsReply},
		"no text":               {s.general, "", " ", messages.ErrInvalidText},
		"too much text":         {s.general, id(1), strings.Repeat("x", 10_001), messages.ErrInvalidText},
	} {
		if err := s.notice(t, s.ana, try.channel, try.first, try.text); !errors.Is(err, try.want) {
			t.Errorf("%s: err=%v, want %v", name, err, try.want)
		}
	}
}

// Only a member can be the person of a notice. The caller may have forgotten to check.
func TestNoticesNeedAMember(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	if _, err := s.pool.Exec(t.Context(), "UPDATE members SET removed_at = now() WHERE user_id = $1", s.bo); err != nil {
		t.Fatal(err)
	}
	for name, person := range map[string]string{"removed": s.bo, "never a member": s.cy} {
		err := s.log.Save(t.Context(), s.acme, func(tx pgx.Tx) error {
			place, err := messages.LockPlace(t.Context(), tx, s.acme, s.general, person, "")
			if err != nil {
				return err
			}
			_, err = place.PostNotice(t.Context(), "x")
			return err
		})
		if !errors.Is(err, members.ErrNotFound) {
			t.Errorf("%s: err=%v, want members.ErrNotFound", name, err)
		}
	}
	if got := s.list(t, 0); len(got.Messages) != 0 {
		t.Errorf("%+v", got)
	}
}

// A notice is part of the caller's change. If that fails, the notice was never there.
func TestANoticeIsSavedWithTheCallersChange(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	failed := errors.New("the caller's own problem")
	err := s.log.Save(t.Context(), s.acme, func(tx pgx.Tx) error {
		place, err := messages.LockPlace(t.Context(), tx, s.acme, s.general, s.ana, "")
		if err != nil {
			return err
		}
		if posted, err := place.PostNotice(t.Context(), "x"); err != nil || len(posted) != len(id(1)) {
			t.Errorf("%q %v", posted, err)
		}
		return failed
	})
	if got := s.list(t, 0); !errors.Is(err, failed) || len(got.Messages) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

// notice posts a notice the way other packages do: lock the person, then the place, then post last.
func (s setup) notice(t *testing.T, person, channel, first, text string) error {
	return s.log.Save(t.Context(), s.acme, func(tx pgx.Tx) error {
		if _, err := members.Lock(t.Context(), tx, s.acme, person); err != nil {
			return err
		}
		place, err := messages.LockPlace(t.Context(), tx, s.acme, channel, person, first)
		if err != nil {
			return err
		}
		_, err = place.PostNotice(t.Context(), text)
		return err
	})
}
