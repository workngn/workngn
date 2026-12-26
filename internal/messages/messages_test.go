package messages_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/channels"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

func TestSendAndRead(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(1), "\r\n  Morning\r\nall \n")
	if err != nil || first.ID != id(1) || first.Text != "  Morning\nall" || first.AuthorName != "ana" || first.EditedAt != nil || time.Since(first.SentAt) > time.Minute {
		t.Fatalf("%+v %v", first, err)
	}
	s.send(t, s.bo, 2, "Hi")
	page := s.list(t, 0)
	if got := texts(page); got != "  Morning\nall|Hi" || page.Earlier || !reflect.DeepEqual(page.Messages[0], first) || page.Messages[1].AuthorID != s.bo {
		t.Fatalf("%+v", page)
	}
}

func TestTexts(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, strings.Repeat("😀", 10_000))
	for _, bad := range []string{"", " \n\t ", "a\x00b", strings.Repeat("é", 10_001)} {
		if _, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(2), bad); !errors.Is(err, messages.ErrInvalidText) {
			t.Errorf("send %.10q: err=%v", bad, err)
		}
		if _, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, bad); !errors.Is(err, messages.ErrInvalidText) {
			t.Errorf("edit %.10q: err=%v", bad, err)
		}
	}
	for _, bad := range []string{"", "nope"} {
		if _, err := s.Send(t.Context(), s.acme, s.general, s.ana, bad, "x"); !errors.Is(err, messages.ErrInvalidID) {
			t.Errorf("ID %q: err=%v", bad, err)
		}
	}
}

func TestReadingBack(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	for n := 1; n <= 120; n++ {
		s.send(t, s.ana, n, fmt.Sprint(n))
		if n%10 == 0 { // other channels use numbers too
			if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(1000+n), "elsewhere"); err != nil {
				t.Fatal(err)
			}
		}
	}
	var all []string
	before := int64(0)
	for _, want := range []struct {
		count   int
		earlier bool
	}{{50, true}, {50, true}, {20, false}} {
		page := s.list(t, before)
		if len(page.Messages) != want.count || page.Earlier != want.earlier {
			t.Fatalf("%d messages, earlier=%v, want %+v", len(page.Messages), page.Earlier, want)
		}
		all = append([]string{texts(page)}, all...)
		before = page.Messages[0].Number
	}
	var want []string
	for n := 1; n <= 120; n++ {
		want = append(want, fmt.Sprint(n))
	}
	if got := strings.Join(all, "|"); got != strings.Join(want, "|") {
		t.Errorf("got %s", got)
	}
}

func TestSendingAgainNeverPostsTwice(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	results := make(chan error, 10)
	for range 10 {
		go func() {
			got, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(1), "once")
			if err == nil && got.Text != "once" {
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
	if got := texts(s.list(t, 0)); got != "once" {
		t.Fatalf("got %q", got)
	}

	// The page may try again long after the first try arrived.
	app := s.channel(t, "app")
	if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(2), "late"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.channels.Archive(t.Context(), s.acme, app, s.ana); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Send(t.Context(), s.acme, app, s.ana, id(2), "late"); err != nil || got.Text != "late" {
		t.Errorf("after archiving: %+v %v", got, err)
	}
	if err := s.Delete(t.Context(), s.acme, s.general, id(1), s.ana); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(1), "once"); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("a deleted message came back: err=%v", err)
	}

	// An ID that someone else used, or that was used in another channel, shows nothing.
	if got, err := s.Send(t.Context(), s.acme, app, s.bo, id(2), "x"); !errors.Is(err, messages.ErrIDTaken) || !reflect.DeepEqual(got, messages.Message{}) {
		t.Errorf("someone else's ID: %+v %v", got, err)
	}
	if _, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(2), "x"); !errors.Is(err, messages.ErrIDTaken) {
		t.Errorf("an ID from another channel: err=%v", err)
	}
	if _, err := s.Send(t.Context(), s.other, s.otherGeneral, s.cy, id(2), "x"); err != nil {
		t.Errorf("another workspace may use the same ID: %v", err)
	}
}

func TestTwoPeopleAtTheSameMoment(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	results := make(chan error, 2)
	for i, person := range []string{s.ana, s.bo} {
		go func() {
			var err error
			for n := range 25 {
				_, sendErr := s.Send(t.Context(), s.acme, s.general, person, id(100*i+n), fmt.Sprintf("%d-%02d", i, n))
				err = errors.Join(err, sendErr)
			}
			results <- err
		}()
	}
	if err := errors.Join(<-results, <-results); err != nil {
		t.Fatal(err)
	}
	next, last := [2]int{}, int64(0)
	for _, message := range s.list(t, 0).Messages {
		var person, n int
		if _, err := fmt.Sscanf(message.Text, "%d-%d", &person, &n); err != nil {
			t.Fatal(err)
		}
		if n != next[person] || message.Number <= last {
			t.Fatalf("%q has number %d after %d", message.Text, message.Number, last)
		}
		next[person]++
		last = message.Number
	}
	if next != [2]int{25, 25} {
		t.Errorf("arrived: %v", next)
	}
}

// The invite link took number 1, and Bo's joining 2 and 3. Someone else is saving number 4 and hasn't finished. The next message must wait for it.
func TestNumbersAppearInOrder(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	saving, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer saving.Rollback(t.Context())
	if _, err := saving.Exec(t.Context(), "UPDATE workspaces SET last_number = last_number + 1 WHERE id = $1", s.acme); err != nil {
		t.Fatal(err)
	}
	s.mustWait(t, func() error {
		got, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(1), "second")
		if err == nil && got.Number != 5 {
			err = fmt.Errorf("number %d, want 5", got.Number)
		}
		return err
	}, func() error { return saving.Commit(t.Context()) })
}

// A channel is being archived while someone sends. The message must wait, and then be refused.
func TestSendingWaitsForArchiving(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	archiving, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer archiving.Rollback(t.Context())
	if _, err := archiving.Exec(t.Context(), "UPDATE channels SET archived_at = now() WHERE id = $1", app); err != nil {
		t.Fatal(err)
	}
	s.mustWait(t, func() error {
		if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(1), "too late"); !errors.Is(err, channels.ErrArchived) {
			return fmt.Errorf("err=%v, want ErrArchived", err)
		}
		return nil
	}, func() error { return archiving.Commit(t.Context()) })
}

func TestEditAndDelete(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	sent := s.send(t, s.bo, 1, "Helo")
	if got, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.bo, "\nHelo "); err != nil || got.EditedAt != nil {
		t.Errorf("the same text isn't an edit: %+v %v", got, err)
	}
	if _, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "Changed"); !errors.Is(err, messages.ErrNotYours) {
		t.Errorf("not even an owner can change someone's words: err=%v", err)
	}
	edited, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.bo, "Hello")
	if err != nil || edited.Text != "Hello" || edited.EditedAt == nil || edited.Number != sent.Number {
		t.Fatalf("%+v %v", edited, err)
	}
	if got := s.list(t, 0).Messages[0]; got.Text != "Hello" || got.EditedAt == nil {
		t.Errorf("saved: %+v", got)
	}

	s.send(t, s.ana, 2, "Mine")
	if err := s.Delete(t.Context(), s.acme, s.general, id(2), s.bo); !errors.Is(err, messages.ErrNotYours) {
		t.Errorf("a member deleted someone's message: err=%v", err)
	}
	if err := s.Delete(t.Context(), s.acme, s.general, id(1), s.ana); err != nil {
		t.Errorf("an owner can delete any message: %v", err)
	}
	if err := s.Delete(t.Context(), s.acme, s.general, id(2), s.ana); err != nil {
		t.Error(err)
	}
	if got := s.list(t, 0); len(got.Messages) != 0 {
		t.Errorf("still there: %+v", got)
	}
	var left int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM messages WHERE text <> ''").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d deleted texts are still stored, err=%v", left, err)
	}
	if _, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.bo, "Back"); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("edit after deleting: err=%v", err)
	}
	if err := s.Delete(t.Context(), s.acme, s.general, id(1), s.bo); !errors.Is(err, messages.ErrNotFound) {
		t.Errorf("delete twice: err=%v", err)
	}
}

func TestChangesAreRecorded(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	sent := s.send(t, s.ana, 1, "Helo")
	s.send(t, s.ana, 1, "Helo") // sent again
	for range 2 {               // the second time, nothing changes
		if _, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "Hello"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Delete(t.Context(), s.acme, s.general, id(1), s.ana); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), s.acme, s.general, id(1), s.ana); err == nil {
		t.Fatal("deleted twice")
	}
	list, err := s.log.After(t.Context(), s.acme, before)
	if err != nil || len(list) != 3 || list[0].Number != sent.Number {
		t.Fatalf("%+v %v", list, err)
	}
	for i, kind := range []events.Kind{events.MessageSent, events.MessageChanged, events.MessageDeleted} {
		if got := list[i]; got.Kind != kind || got.ChannelID != s.general || got.MessageID != id(1) {
			t.Errorf("event %d: %+v, want %s", i, got, kind)
		}
	}
}

// Sending a message again while it is edited must not make the two wait for each other forever.
func TestSendingAgainWhileEditing(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "0")
	results := make(chan error, 2)
	repeat := func(change func(n int) error) {
		for n := range 100 {
			if err := change(n); err != nil {
				results <- err
				return
			}
		}
		results <- nil
	}
	go repeat(func(int) error {
		_, err := s.Send(t.Context(), s.acme, s.general, s.ana, id(1), "0")
		return err
	})
	go repeat(func(n int) error {
		_, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, fmt.Sprint(n+1))
		return err
	})
	if err := errors.Join(<-results, <-results); err != nil {
		t.Fatal(err)
	}
}

func TestFind(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first := s.send(t, s.ana, 1, "one")
	s.send(t, s.bo, 2, "two")
	if err := s.Delete(t.Context(), s.acme, s.general, id(2), s.bo); err != nil {
		t.Fatal(err)
	}
	found, err := s.Find(t.Context(), s.acme, []string{id(1), id(2), id(3)})
	if err != nil || len(found) != 1 || !reflect.DeepEqual(found[id(1)], first) {
		t.Errorf("%+v %v", found, err)
	}
	if found, err := s.Find(t.Context(), s.other, []string{id(1)}); err != nil || len(found) != 0 {
		t.Errorf("from another workspace: %+v %v", found, err)
	}
}

func TestWhoCanWriteWhere(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(1), "Hi"); err != nil {
		t.Fatal(err)
	}
	if page, err := s.List(t.Context(), s.acme, app, s.ana, 0); err != nil || len(page.Messages) != 1 {
		t.Errorf("reading needs no joining: %+v %v", page, err)
	}
	if _, err := s.Send(t.Context(), s.acme, app, s.bo, id(2), "Hi"); !errors.Is(err, messages.ErrNotJoined) {
		t.Errorf("writing without joining: err=%v", err)
	}
	if _, err := s.channels.Archive(t.Context(), s.acme, app, s.ana); err != nil {
		t.Fatal(err)
	}
	_, sendErr := s.Send(t.Context(), s.acme, app, s.ana, id(3), "Hi")
	_, editErr := s.Edit(t.Context(), s.acme, app, id(1), s.ana, "Bye")
	deleteErr := s.Delete(t.Context(), s.acme, app, id(1), s.ana)
	for name, err := range map[string]error{"send": sendErr, "edit": editErr, "delete": deleteErr} {
		if !errors.Is(err, channels.ErrArchived) {
			t.Errorf("%s in an archived channel: err=%v", name, err)
		}
	}
	if page, err := s.List(t.Context(), s.acme, app, s.ana, 0); err != nil || len(page.Messages) != 1 {
		t.Errorf("archived channels stay readable: %+v %v", page, err)
	}
}

// Cy is an owner, but of another workspace.
func TestOtherWorkspacesSeeNothing(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "secret")
	for _, channel := range []string{s.general, "00000000-0000-0000-0000-000000000000", "not an ID"} {
		_, listErr := s.List(t.Context(), s.other, channel, s.cy, 0)
		_, sendErr := s.Send(t.Context(), s.other, channel, s.cy, id(2), "x")
		_, editErr := s.Edit(t.Context(), s.other, channel, id(1), s.cy, "x")
		deleteErr := s.Delete(t.Context(), s.other, channel, id(1), s.cy)
		for name, err := range map[string]error{"list": listErr, "send": sendErr, "edit": editErr, "delete": deleteErr} {
			if !errors.Is(err, channels.ErrNotFound) {
				t.Errorf("%s in %q: err=%v", name, channel, err)
			}
		}
	}
	app := s.channel(t, "app")
	for _, try := range [][3]string{{s.other, s.otherGeneral, id(1)}, {s.acme, app, id(1)}, {s.acme, s.general, "nope"}} {
		person := map[string]string{s.acme: s.ana, s.other: s.cy}[try[0]]
		_, editErr := s.Edit(t.Context(), try[0], try[1], try[2], person, "x")
		deleteErr := s.Delete(t.Context(), try[0], try[1], try[2], person)
		if !errors.Is(editErr, messages.ErrNotFound) || !errors.Is(deleteErr, messages.ErrNotFound) {
			t.Errorf("%v: edit err=%v, delete err=%v", try, editErr, deleteErr)
		}
	}
	// Even if our code had a mistake, the database refuses to mix workspaces.
	for name, who := range map[string][2]string{"channel": {s.general, s.cy}, "author": {s.otherGeneral, s.ana}} {
		if _, err := s.pool.Exec(t.Context(), "INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text) VALUES ($1, $2, $3, $4, 9, 'x')", s.other, id(9), who[0], who[1]); err == nil {
			t.Errorf("the database accepted a %s from another workspace", name)
		}
	}
}

// Ana owns Acme, and Bo is a member. Cy owns another workspace.
type setup struct {
	*messages.Service
	channels                 *channels.Service
	pool                     *pgxpool.Pool
	log                      *events.Log
	acme, other, ana, bo, cy string
	general, otherGeneral    string
}

func setUp(t *testing.T) setup {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := events.New(pool)
	s := setup{log: log, Service: messages.New(pool, log), channels: channels.New(pool, log), pool: pool}
	for name, person := range map[string]*string{"ana": &s.ana, "bo": &s.bo, "cy": &s.cy} {
		if err := pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id::text", name).Scan(person); err != nil {
			t.Fatal(err)
		}
	}
	places := workspaces.New(pool, log)
	acme, err1 := places.Create(t.Context(), s.ana, "Acme")
	other, err2 := places.Create(t.Context(), s.cy, "Other")
	_, code, err3 := places.Invite(t.Context(), acme, s.ana, "")
	_, err4 := places.Join(t.Context(), code, s.bo)
	list, err5 := s.channels.List(t.Context(), acme.ID, s.ana)
	otherList, err6 := s.channels.List(t.Context(), other.ID, s.cy)
	if err := errors.Join(err1, err2, err3, err4, err5, err6); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM messages"); err != nil { // "bo joined"
		t.Fatal(err)
	}
	s.acme, s.other, s.general, s.otherGeneral = acme.ID, other.ID, list[0].ID, otherList[0].ID
	return s
}

// id returns a message ID that is easy to recognise.
func id(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func (s setup) channel(t *testing.T, name string) (id string) {
	t.Helper()
	created, err := s.channels.Create(t.Context(), s.acme, s.ana, name)
	if err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func (s setup) send(t *testing.T, person string, n int, text string) messages.Message {
	t.Helper()
	sent, err := s.Send(t.Context(), s.acme, s.general, person, id(n), text)
	if err != nil {
		t.Fatal(err)
	}
	return sent
}

func (s setup) list(t *testing.T, before int64) messages.Page {
	t.Helper()
	page, err := s.List(t.Context(), s.acme, s.general, s.ana, before)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func texts(page messages.Page) string {
	var all []string
	for _, message := range page.Messages {
		all = append(all, message.Text)
	}
	return strings.Join(all, "|")
}

// mustWait checks that do waits for the database until release is called, and then works.
func (s setup) mustWait(t *testing.T, do, release func() error) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- do() }()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-result:
			t.Fatalf("it didn't wait: err=%v", err)
		default:
		}
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatalf("waiting for the database lock: %v", err)
		}
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
