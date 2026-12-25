package messages_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/files"
	"workbench/internal/messages"
)

func fitsAlways(messages.ThreadLine) bool { return true }

// text reads a thread the way package ai does, while the channel can't change.
func (s setup) text(t *testing.T, channel, person, first string, fits func(messages.ThreadLine) bool) (thread messages.ThreadText, err error) {
	t.Helper()
	err = pgx.BeginFunc(t.Context(), s.pool, func(tx pgx.Tx) (err error) {
		if _, err = channels.Find(t.Context(), tx, s.acme, channel, person, channels.KeepOpen); err != nil {
			return err
		}
		thread, err = messages.ReadThread(t.Context(), tx, s.acme, channel, person, first, fits)
		return err
	})
	return thread, err
}

// lines writes a thread as short text, such as "ana: one|bo: two".
func lines(thread messages.ThreadText) string {
	var all []string
	for _, line := range thread.Messages {
		all = append(all, line.AuthorName+": "+line.Text)
	}
	return strings.Join(all, "|")
}

func TestReadThread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	s.reply(t, s.bo, 1, 2, "two")
	s.reply(t, s.bo, 1, 3, "a deleted text")
	last := s.reply(t, s.ana, 1, 4, "four")
	s.send(t, s.ana, 5, "outside")
	s.remove(t, 3)
	if _, err := s.Edit(t.Context(), s.acme, s.general, id(2), s.bo, "two, edited"); err != nil {
		t.Fatal(err)
	}
	got, err := s.text(t, s.general, s.bo, id(1), fitsAlways)
	if err != nil || lines(got) != "ana: one|bo: two, edited|ana: four" || got.Replies != 2 || !got.Public {
		t.Fatalf("%+v %v", got, err)
	}
	first, reply := got.Messages[0], got.Messages[2]
	if first.ID != id(1) || first.Reply || !reply.Reply || reply.ID != last.ID || reply.AuthorID != s.ana || reply.Number != last.Number || !reply.SentAt.Equal(last.SentAt) {
		t.Errorf("%+v %+v", first, reply)
	}
}

// Workbench wrote a notice, although a person is stored as its author. So it must never look like
// that person's words.
func TestReadThreadLeavesOutNotices(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	if err := s.notice(t, s.bo, s.general, id(1), "bo created APP-12"); err != nil {
		t.Fatal(err)
	}
	asked := ""
	see := func(line messages.ThreadLine) bool { asked += line.Text + "|"; return true }
	got, err := s.text(t, s.general, s.ana, id(1), see)
	if err != nil || lines(got) != "ana: one" || got.Replies != 0 || asked != "one|" {
		t.Errorf("%+v %v, asked about %s", got, err, asked)
	}

	// A thread under a notice has only its replies.
	if err := s.notice(t, s.ana, s.general, "", "ana created APP-13"); err != nil {
		t.Fatal(err)
	}
	page := s.list(t, 0)
	notice := page.Messages[len(page.Messages)-1]
	if _, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, notice.ID, id(2), "Good", false); err != nil {
		t.Fatal(err)
	}
	if got, err = s.text(t, s.general, s.ana, notice.ID, fitsAlways); err != nil || lines(got) != "bo: Good" || got.Replies != 1 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestReadThreadWithoutTheFirstMessage(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "secret")
	s.reply(t, s.bo, 1, 2, "two")
	s.remove(t, 1)
	calls := 0
	got, err := s.text(t, s.general, s.ana, id(1), func(messages.ThreadLine) bool { calls++; return true })
	if err != nil || lines(got) != "bo: two" || got.Replies != 1 || calls != 1 {
		t.Errorf("%+v %v after %d calls", got, err, calls)
	}
	s.remove(t, 2)
	if _, err := s.text(t, s.general, s.ana, id(1), fitsAlways); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("nothing is left: err=%v", err)
	}
}

// The first message comes first, then the newest replies. One that doesn't fit ends it, also if an
// older one would fit. The long thread needs several looks into the database.
func TestReadThreadUntilItIsFull(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "first")
	const replies = 230
	want := []string{"ana: first"}
	for n := range replies {
		text := fmt.Sprintf("reply %d", n)
		s.reply(t, s.bo, 1, 100+n, text)
		want = append(want, "bo: "+text)
	}
	for _, room := range []int{0, 1, 2, 100, 101, 102, 201, replies, replies + 1, 1000} {
		var asked []string
		got, err := s.text(t, s.general, s.ana, id(1), func(line messages.ThreadLine) bool {
			asked = append(asked, line.Text)
			return len(asked) <= room
		})
		fit := min(room, replies+1)
		expected := append(slices.Clone(want[:min(fit, 1)]), want[len(want)-max(fit-1, 0):]...)
		if err != nil || lines(got) != strings.Join(expected, "|") || got.Replies != replies {
			t.Errorf("room for %d: %d messages of %d, %v", room, len(got.Messages), got.Replies, err)
		}
		if len(asked) != min(room+1, replies+1) || asked[0] != "first" {
			t.Errorf("room for %d: asked %d times", room, len(asked))
		}
	}
}

func TestWhatReadThreadRefuses(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	s.send(t, s.ana, 1, "one")
	s.reply(t, s.ana, 1, 2, "a reply")
	for name, tt := range map[string]struct {
		channel, person, first string
		want                   error
	}{
		"a reply":           {s.general, s.ana, id(2), messages.ErrIsReply},
		"no such message":   {s.general, s.ana, id(9), messages.ErrNotFound},
		"no ID":             {s.general, s.ana, "x", messages.ErrNotFound},
		"another channel":   {app, s.ana, id(1), messages.ErrNotFound},
		"no such channel":   {id(9), s.ana, id(1), channels.ErrNotFound},
		"another workspace": {s.otherGeneral, s.cy, id(1), channels.ErrNotFound},
	} {
		// Without the look of the helper, so that ReadThread has to refuse by itself.
		err := pgx.BeginFunc(t.Context(), s.pool, func(tx pgx.Tx) error {
			got, err := messages.ReadThread(t.Context(), tx, s.acme, tt.channel, tt.person, tt.first, fitsAlways)
			if len(got.Messages) != 0 {
				t.Errorf("%s: %+v", name, got)
			}
			return err
		})
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: err=%v, want %v", name, err, tt.want)
		}
	}
}

func TestReadThreadInAPrivateChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.privateApp(t, makePrivate)
	if got, err := s.text(t, app, s.ana, id(1), fitsAlways); err != nil || got.Public || lines(got) != "ana: one|ana: a reply" {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := s.pool.Exec(t.Context(), bosMembership); err != nil {
		t.Fatal(err)
	}
	if got, err := s.text(t, app, s.bo, id(1), fitsAlways); !errors.Is(err, channels.ErrNotFound) || len(got.Messages) != 0 {
		t.Errorf("Bo isn't in it: %+v %v", got, err)
	}
}

func TestCompareThread(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(t *testing.T, s setup)
		want   messages.Changes
	}{
		"nothing":            {func(*testing.T, setup) {}, messages.Changes{}},
		"a new reply":        {func(t *testing.T, s setup) { s.reply(t, s.bo, 1, 5, "new") }, messages.Changes{Newer: true}},
		"outside the thread": {func(t *testing.T, s setup) { s.send(t, s.bo, 5, "new") }, messages.Changes{}},
		"a notice": {func(t *testing.T, s setup) {
			if err := s.notice(t, s.bo, s.general, id(1), "bo created APP-12"); err != nil {
				t.Fatal(err)
			}
		}, messages.Changes{}},
		"an edit": {func(t *testing.T, s setup) {
			if _, err := s.Edit(t.Context(), s.acme, s.general, id(3), s.bo, "new"); err != nil {
				t.Fatal(err)
			}
		}, messages.Changes{Edited: true}},
		"the first is deleted":        {func(t *testing.T, s setup) { s.remove(t, 1) }, messages.Changes{Gone: true}},
		"a reply is deleted":          {func(t *testing.T, s setup) { s.remove(t, 3) }, messages.Changes{Gone: true}},
		"one that didn't fit is gone": {func(t *testing.T, s setup) { s.remove(t, 2) }, messages.Changes{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := setUp(t)
			s.send(t, s.ana, 1, "one")
			s.reply(t, s.bo, 1, 2, "too long")
			s.reply(t, s.bo, 1, 3, "three")
			read, err := s.text(t, s.general, s.ana, id(1), func(line messages.ThreadLine) bool { return line.Text != "too long" })
			if err != nil || lines(read) != "ana: one|bo: three" {
				t.Fatalf("%+v %v", read, err)
			}
			tt.change(t, s)
			err = pgx.BeginFunc(t.Context(), s.pool, func(tx pgx.Tx) error {
				now, err := messages.CompareThread(t.Context(), tx, s.acme, id(1), read.Messages)
				if now != tt.want {
					t.Errorf("%+v", now)
				}
				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
}

// A message can have files and no text. Then their names stand for it, and never what is in them.
func TestReadThreadNamesTheFiles(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	folder, err := files.OpenFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	uploads := files.New(s.pool, folder, 1000)
	var ids []string
	for _, name := range []string{"plan.txt", "photo.png", "reply.txt"} {
		file, err := uploads.Upload(t.Context(), s.acme, s.ana, name, 6, strings.NewReader("hidden"))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, file.ID)
	}
	_, err1 := s.Send(t.Context(), s.acme, s.general, s.ana, id(1), "", ids[1], ids[0])
	_, err2 := s.SendReply(t.Context(), s.acme, s.general, s.ana, id(1), id(2), "", false, ids[2])
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(t.Context(), s.pool, func(tx pgx.Tx) error {
		thread, err := messages.ReadThread(t.Context(), tx, s.acme, s.general, s.ana, id(1), func(messages.ThreadLine) bool { return true })
		if err != nil {
			return err
		}
		if len(thread.Messages) != 2 || strings.Join(thread.Messages[0].Files, "|") != "photo.png|plan.txt" || strings.Join(thread.Messages[1].Files, "|") != "reply.txt" {
			t.Errorf("%+v", thread.Messages)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
