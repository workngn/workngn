package messages_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

func at(person string) string { return "<@person:" + person + ">" }

const atChannel = "<@channel>"

// clearTo marks everything in a person's inbox as done, up to an item.
func (s setup) clearTo(t *testing.T, person, upTo string) error {
	t.Helper()
	_, err := s.ClearInbox(t.Context(), s.acme, person, upTo)
	return err
}

// inbox describes what is in a person's inbox, newest first, such as "reply 2 x2".
func (s setup) inbox(t *testing.T, person string) string {
	t.Helper()
	page, err := s.Inbox(t.Context(), s.acme, person, false, "")
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, item := range page.Items {
		what := item.Kind + " " + strings.TrimLeft(item.MessageID[max(0, len(item.MessageID)-12):], "0")
		if item.Count > 1 && item.Kind != inbox.Direct {
			what += fmt.Sprintf(" x%d", item.Count) // all of one thread
		}
		if item.Text != "" {
			what = item.Kind + " " + item.Text
		}
		if item.MessageID != "" && (item.Message == nil || item.Message.ID != item.MessageID) {
			t.Errorf("%s has no message: %+v", what, item.Message)
		}
		all = append(all, what)
	}
	return strings.Join(all, ", ")
}

func (s setup) wantInbox(t *testing.T, person, want string) {
	t.Helper()
	if got := s.inbox(t, person); got != want {
		t.Errorf("inbox: %q, want %q", got, want)
	}
}

func (s setup) edit(t *testing.T, person string, n int, text string) messages.Message {
	t.Helper()
	edited, err := s.Edit(t.Context(), s.acme, s.general, id(n), person, text)
	if err != nil {
		t.Fatal(err)
	}
	return edited
}

func names(people []messages.Person) string {
	var all []string
	for _, person := range people {
		all = append(all, person.Name)
	}
	return strings.Join(all, " ")
}

func TestMentions(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	unknown := id(77)
	sent := s.send(t, s.ana, 1, at(s.bo)+" and "+at(s.bo)+", "+at(s.ana)+", "+at(s.cy)+", "+at(unknown)+": look")
	s.wantInbox(t, s.bo, "mention 1")
	s.wantInbox(t, s.ana, "") // nobody tells themselves
	// Cy is in another workspace, so nothing here may give their name.
	if names(sent.Mentions) != "ana bo" || len(sent.Unreached) != 0 {
		t.Errorf("mentions %v, unreached %v", sent.Mentions, sent.Unreached)
	}
	if got := s.list(t, 0).Messages[0]; names(got.Mentions) != "ana bo" {
		t.Errorf("in the list: %v", got.Mentions)
	}
	s.send(t, s.ana, 1, sent.Text) // again, after a lost answer
	s.wantInbox(t, s.bo, "mention 1")
	s.send(t, s.ana, 2, "bo, @bo, <@person:bo>, <@person:"+strings.ToUpper(s.bo)+">")
	s.wantInbox(t, s.bo, "mention 1")

	// Everyone in the channel, whether they are named too or not.
	s.send(t, s.bo, 3, atChannel+" "+at(s.ana))
	s.wantInbox(t, s.ana, "mention 3")
	app := s.channel(t, "app") // only Ana is in it
	for n, text := range map[int]string{4: atChannel, 5: at(s.bo)} {
		if _, err := s.Send(t.Context(), s.acme, app, s.ana, id(n), text); err != nil {
			t.Fatal(err)
		}
	}
	s.wantInbox(t, s.bo, "mention 5, mention 1") // he can see #app, but isn't in it

	// A notice has names in it, and someone can choose any name.
	if err := s.notice(t, s.ana, s.general, "", at(s.bo)+atChannel); err != nil {
		t.Fatal(err)
	}
	s.wantInbox(t, s.bo, "mention 5, mention 1")
	if got := s.list(t, 0).Messages; len(got[len(got)-1].Mentions) != 0 {
		t.Errorf("a notice mentions %v", got[len(got)-1].Mentions)
	}
}

func TestRepliesInTheInbox(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start")
	s.reply(t, s.bo, 1, 2, "two")
	s.wantInbox(t, s.ana, "reply 2")
	s.wantInbox(t, s.bo, "")
	s.reply(t, s.ana, 1, 3, "three "+at(s.bo)) // one item, although he follows the thread too
	s.wantInbox(t, s.bo, "mention 3")
	if err := s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, false); err != nil {
		t.Fatal(err)
	}
	s.reply(t, s.ana, 1, 4, "four")
	s.wantInbox(t, s.bo, "mention 3")
	s.reply(t, s.ana, 1, 5, at(s.bo)) // he is told, but it doesn't make him follow again
	s.reply(t, s.ana, 1, 6, "six")
	s.wantInbox(t, s.bo, "mention 5 x2")
	if err := s.notice(t, s.ana, s.general, id(1), "Ana created APP-1"); err != nil { // only its team knows whom to tell
		t.Fatal(err)
	}
	s.wantInbox(t, s.bo, "mention 5 x2")

	// Whoever reads the thread has seen its replies. A mention stays until they say it's done.
	s.reply(t, s.bo, 1, 7, "seven")
	last := s.reply(t, s.bo, 1, 8, "eight "+at(s.ana))
	nine := s.reply(t, s.bo, 1, 9, "nine")
	s.wantInbox(t, s.ana, "reply 9 x4")
	s.read(t, s.ana, s.general, id(1), last.Number)
	s.wantInbox(t, s.ana, "reply 9 x2")
	s.read(t, s.ana, s.general, id(1), nine.Number) // up to and including it
	s.wantInbox(t, s.ana, "mention 8")
}

// Being mentioned in a thread, or in the message that starts it, makes people follow it.
func TestMentionsFollow(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start "+at(s.bo))
	s.send(t, s.ana, 2, "another")
	s.send(t, s.ana, 3, atChannel)
	s.reply(t, s.ana, 1, 4, "four")
	s.reply(t, s.ana, 2, 5, "five")
	s.reply(t, s.ana, 2, 6, "six "+at(s.bo))
	s.reply(t, s.ana, 2, 7, "seven")
	s.reply(t, s.ana, 3, 8, "eight") // for everyone, that would be too much
	s.wantInbox(t, s.bo, "reply 7 x2, reply 4 x2, mention 3")
	if got := s.news(t, s.bo); !strings.Contains(got, "thread 1 four-four, thread 2 six "+at(s.bo)+"-seven") {
		t.Errorf("unread: %q", got)
	}
}

func TestEditingMentions(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "start")
	s.edit(t, s.ana, 1, "start "+at(s.bo))
	s.wantInbox(t, s.bo, "mention 1")
	s.clear(t, s.bo)
	s.edit(t, s.ana, 1, "a better start "+at(s.bo)) // he knows already
	s.wantInbox(t, s.bo, "")
	s.edit(t, s.ana, 1, "start "+at(s.bo)+atChannel) // and this doesn't tell him again
	s.wantInbox(t, s.bo, "")

	s.send(t, s.ana, 2, "oops "+at(s.bo))
	s.edit(t, s.ana, 2, "oops")
	s.wantInbox(t, s.bo, "")
	s.send(t, s.ana, 3, atChannel)
	s.edit(t, s.ana, 3, at(s.bo))
	s.wantInbox(t, s.bo, "mention 3")
	s.edit(t, s.ana, 3, "nobody")
	s.wantInbox(t, s.bo, "")

	// He follows this thread, so the reply is news for him with or without the mention.
	s.reply(t, s.ana, 1, 4, "four")
	s.wantInbox(t, s.bo, "reply 4")
	s.clear(t, s.bo)
	s.edit(t, s.ana, 4, "four "+at(s.bo))
	s.wantInbox(t, s.bo, "mention 4")
	s.edit(t, s.ana, 4, "four")
	s.wantInbox(t, s.bo, "reply 4")

	// What is done stays done, also if the mention goes and comes back.
	s.send(t, s.ana, 9, at(s.bo)) // in a thread that he doesn't follow
	must(t, s.Follow(t.Context(), s.acme, s.general, id(9), s.bo, false))
	s.edit(t, s.ana, 4, "four "+at(s.bo))
	s.clear(t, s.bo)
	for _, n := range []int{4, 9} {
		s.edit(t, s.ana, n, "oops")
		s.edit(t, s.ana, n, "back "+at(s.bo))
		s.edit(t, s.ana, n, "and for everyone "+atChannel)
	}
	s.wantInbox(t, s.bo, "")
	s.reply(t, s.ana, 1, 10, "ten")

	// Whoever came later isn't told either when the text gets better.
	app := s.channel(t, "app")
	_, err1 := s.Send(t.Context(), s.acme, app, s.ana, id(20), "hi "+atChannel)
	err2 := s.AddPerson(t.Context(), s.acme, app, s.ana, s.bo)
	_, err3 := s.Edit(t.Context(), s.acme, app, id(20), s.ana, "hello "+atChannel)
	must(t, errors.Join(err1, err2, err3))
	s.wantInbox(t, s.bo, "reply 10")

	// Whoever is mentioned later in an old thread doesn't have to catch up with it.
	s.send(t, s.ana, 5, "old")
	s.reply(t, s.ana, 5, 6, "six")
	s.reply(t, s.ana, 5, 7, "seven")
	s.edit(t, s.ana, 6, at(s.bo))
	if got := s.news(t, s.bo); strings.Contains(got, "thread 5") {
		t.Errorf("unread: %q", got)
	}
	s.reply(t, s.ana, 5, 8, "eight")
	if got := s.news(t, s.bo); !strings.Contains(got, "thread 5 eight-eight") {
		t.Errorf("unread: %q", got)
	}
}

func TestDeletingEndsItems(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, at(s.bo))
	s.reply(t, s.ana, 1, 2, "two")
	s.reply(t, s.ana, 1, 3, "three")
	if got := s.whoHears(t, func() error { return s.Delete(t.Context(), s.acme, s.general, id(3), s.ana) }); !strings.Contains(got, "bo") {
		t.Errorf("%q hear it", got)
	}
	s.wantInbox(t, s.bo, "reply 2 x2")
	s.remove(t, 1) // its thread stays
	s.wantInbox(t, s.bo, "reply 2")
}

// clear marks everything as done that a person has in their inbox.
func (s setup) clear(t *testing.T, person string) {
	t.Helper()
	page, err := s.Inbox(t.Context(), s.acme, person, false, "")
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("nothing to clear: %v", err)
	}
	if err := s.clearTo(t, person, page.Items[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestDoneItems(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for n := range 3 {
		s.send(t, s.ana, n+1, atChannel)
	}
	page, err := s.Inbox(t.Context(), s.acme, s.bo, false, "")
	if err != nil || len(page.Items) != 3 {
		t.Fatal(page, err)
	}
	newest, middle := page.Items[0].ID, page.Items[1].ID
	set := func(person, item string, done bool) func() error {
		return func() error { return s.SetDone(t.Context(), s.acme, person, item, done) }
	}
	for _, tt := range []struct {
		name        string
		change      func() error
		hears, want string
	}{
		{"done", set(s.bo, middle, true), "bo", "mention 3, mention 1"},
		{"done again", set(s.bo, middle, true), "", "mention 3, mention 1"},
		{"back", set(s.bo, middle, false), "bo", "mention 3, mention 2, mention 1"},
		{"back again", set(s.bo, middle, false), "", "mention 3, mention 2, mention 1"},
		{"clear what was there", func() error { return s.clearTo(t, s.bo, middle) }, "bo", "mention 3"},
		{"clear again", func() error { return s.clearTo(t, s.bo, middle) }, "", "mention 3"},
	} {
		if got := s.whoHears(t, tt.change); got != tt.hears {
			t.Errorf("%s: %q hear it, want %q", tt.name, got, tt.hears)
		}
		if got := s.inbox(t, s.bo); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
	// Someone else's item, a missing one and nonsense look the same.
	for _, item := range []string{newest, id(1), "x", ""} {
		if err := set(s.ana, item, true)(); !errors.Is(err, messages.ErrNoItem) {
			t.Errorf("item %q: %v", item, err)
		}
	}
	if err := s.clearTo(t, s.bo, "x"); !errors.Is(err, messages.ErrInvalidID) {
		t.Error(err)
	}
	if _, err := s.Inbox(t.Context(), s.acme, s.bo, false, "x"); !errors.Is(err, messages.ErrInvalidID) {
		t.Error(err)
	}
	s.wantInbox(t, s.bo, "mention 3")

	// Done items leave after 30 days, and open ones stay.
	if _, err := s.pool.Exec(t.Context(), "UPDATE inbox_items SET created_at = now() - interval '1 year', done_at = done_at - interval '31 days'"); err != nil {
		t.Fatal(err)
	}
	if err := inbox.CleanUp(t.Context(), s.pool); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox_items").Scan(&left); err != nil || left != 1 {
		t.Errorf("%d items left, want 1: %v", left, err)
	}
}

func TestInboxPages(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for n := range 60 {
		s.send(t, s.ana, n+1, fmt.Sprintf("%d %s", n+1, atChannel))
	}
	first, err1 := s.Inbox(t.Context(), s.acme, s.bo, false, "")
	if err1 != nil || len(first.Items) != 50 || !first.Earlier {
		t.Fatalf("%d items, earlier %v, err %v", len(first.Items), first.Earlier, err1)
	}
	second, err2 := s.Inbox(t.Context(), s.acme, s.bo, false, first.Items[49].ID)
	if err2 != nil || len(second.Items) != 10 || second.Earlier || second.Items[9].Message.Text != "1 "+atChannel {
		t.Fatalf("%d items, earlier %v, err %v", len(second.Items), second.Earlier, err2)
	}
	open, mark, err := inbox.Summary(t.Context(), s.pool, s.acme, s.bo)
	if err != nil || open != 60 || mark == "" {
		t.Errorf("%d open, %q, %v", open, mark, err)
	}
}

// The mark tells pages when to load the list again, also if the number stays the same.
func TestInboxMark(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	summary := func() string {
		open, mark, err := inbox.Summary(t.Context(), s.pool, s.acme, s.bo)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(open, " ", mark)
	}
	seen := []string{summary()}
	for name, change := range []func(){
		func() { s.send(t, s.ana, 1, at(s.bo)) },
		func() { s.remove(t, 1); s.send(t, s.ana, 2, at(s.bo)) },
		func() { s.clear(t, s.bo); s.reply(t, s.ana, 2, 3, "a reply") },
		func() { s.edit(t, s.ana, 3, at(s.bo)) },
		func() { s.edit(t, s.ana, 3, "only a reply again") },
	} {
		change()
		now := summary()
		if slices.Contains(seen, now) {
			t.Errorf("change %d: the state is the same as before: %s", name, now)
		}
		seen = append(seen, now)
	}
	s.send(t, s.ana, 4, "nothing for him")
	if summary() != seen[len(seen)-1] {
		t.Error("it changed for nothing")
	}
}

// Only people who can see a channel can be told about it. Everything that takes it away from
// someone also takes what they were told, and their pages hear that at once.
func TestLosingAChannelEndsItsItems(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(t *testing.T, s setup, app string) func() error{
		"made private": func(t *testing.T, s setup, app string) func() error { // he was mentioned from outside
			return func() error { _, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana); return err }
		},
		"removed": func(t *testing.T, s setup, app string) func() error {
			must(t, s.AddPerson(t.Context(), s.acme, app, s.ana, s.bo))
			_, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana)
			must(t, err)
			return func() error { return s.channels.RemovePerson(t.Context(), s.acme, app, s.ana, s.bo) }
		},
		"left": func(t *testing.T, s setup, app string) func() error {
			must(t, s.AddPerson(t.Context(), s.acme, app, s.ana, s.bo))
			_, err := s.channels.MakePrivate(t.Context(), s.acme, app, s.ana)
			must(t, err)
			return func() error { _, err := s.channels.Leave(t.Context(), s.acme, app, s.bo); return err }
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			app := s.channel(t, "app")
			_, err := s.Send(t.Context(), s.acme, app, s.ana, id(1), at(s.bo))
			must(t, err)
			_, err = s.SendReply(t.Context(), s.acme, app, s.ana, id(1), id(2), "x", false)
			must(t, err)
			_, err = s.Send(t.Context(), s.acme, app, s.ana, id(3), at(s.bo))
			must(t, err)
			s.send(t, s.ana, 4, at(s.bo))
			during := lose(t, s, app)
			s.wantInbox(t, s.bo, "mention 4, mention 3, reply 2 x2")
			items, err := s.Inbox(t.Context(), s.acme, s.bo, false, "")
			must(t, err)
			must(t, s.SetDone(t.Context(), s.acme, s.bo, items.Items[1].ID, true))
			must(t, s.Follow(t.Context(), s.acme, app, id(1), s.bo, false)) // so only his items can be why he hears it
			if got := s.whoHears(t, during); !strings.Contains(got, "bo") {
				t.Errorf("%q hear it, want Bo too", got)
			}
			if name == "removed" {
				s.readRemoval(t, "app")
			}
			s.wantInbox(t, s.bo, "mention 4")
			if err := s.SetDone(t.Context(), s.acme, s.bo, items.Items[1].ID, false); !errors.Is(err, messages.ErrNoItem) {
				t.Errorf("a done item came back: %v", err)
			}

			// From now on, he can't be reached there. The writer is told, also after an edit or a repeat.
			sent, err1 := s.Send(t.Context(), s.acme, app, s.ana, id(5), at(s.bo)+at(s.ana)+atChannel)
			again, err2 := s.Send(t.Context(), s.acme, app, s.ana, id(5), at(s.bo)+at(s.ana)+atChannel)
			edited, err3 := s.Edit(t.Context(), s.acme, app, id(1), s.ana, "x "+at(s.bo))
			_, err4 := s.SendReply(t.Context(), s.acme, app, s.ana, id(1), id(6), at(s.bo), false)
			must(t, errors.Join(err1, err2, err3, err4))
			for _, message := range []messages.Message{sent, again, edited} {
				if names(message.Unreached) != "bo" {
					t.Errorf("unreached: %v", message.Unreached)
				}
			}
			s.wantInbox(t, s.bo, "mention 4")
			must(t, s.AddPerson(t.Context(), s.acme, app, s.ana, s.bo))
			s.wantInbox(t, s.bo, "mention 4") // he starts from now
			_, err = s.SendReply(t.Context(), s.acme, app, s.ana, id(5), id(7), "x", false)
			must(t, err)
			s.wantInbox(t, s.bo, "mention 4") // and the mention from while he was away doesn't make him follow
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestLeavingTheWorkspaceEndsItems(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	places, acme := workspaces.New(s.pool, s.log), workspaces.Workspace{ID: s.acme}
	s.send(t, s.ana, 1, at(s.bo))
	must(t, places.Remove(t.Context(), acme, s.ana, s.bo))
	if sent := s.send(t, s.ana, 2, at(s.bo)); names(sent.Unreached) != "bo" || names(sent.Mentions) != "bo" {
		t.Errorf("%+v", sent)
	}
	_, code, err := places.Invite(t.Context(), acme, s.ana, "")
	must(t, err)
	_, err = places.Join(t.Context(), code, s.bo)
	must(t, err)
	s.wantInbox(t, s.bo, "")
	s.send(t, s.ana, 3, at(s.bo))
	s.wantInbox(t, s.bo, "mention 3")
}

// Even if an item was left behind by a mistake, reading asks the rule again.
func TestAHiddenItemStaysHidden(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "secret")
	must(t, err)
	_, err = s.pool.Exec(t.Context(), "INSERT INTO inbox_items (id, workspace_id, user_id, kind, channel_id, text) VALUES ($1, $2, $3, 'ticket', $4, 'secret')", id(9), s.acme, s.bo, app.ID)
	must(t, err)
	s.wantInbox(t, s.bo, "")
	if open, _, err := inbox.Summary(t.Context(), s.pool, s.acme, s.bo); err != nil || open != 0 {
		t.Errorf("%d open, %v", open, err)
	}
	if err := s.SetDone(t.Context(), s.acme, s.bo, id(9), true); !errors.Is(err, messages.ErrNoItem) {
		t.Error(err)
	}
}

// Other packages add items inside their own step, for people of their choice.
func TestItemsOfOtherTeams(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	secret, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "secret")
	must(t, err)
	add := func(news inbox.News) func() error {
		return func() error {
			return s.log.Save(t.Context(), s.acme, func(tx pgx.Tx) error {
				if _, err := members.Lock(t.Context(), tx, s.acme, s.ana); err != nil {
					return err
				}
				if news.ChannelID != "" {
					if _, err := channels.Find(t.Context(), tx, s.acme, news.ChannelID, s.ana, channels.KeepOpen); err != nil {
						return err
					}
				}
				return inbox.Add(t.Context(), tx, s.acme, news)
			})
		}
	}
	assigned := inbox.News{Kind: "ticket_assigned", People: []string{s.ana, s.bo, s.bo, s.cy, id(5)}, By: s.ana, About: "APP-12", Text: "APP-12"}
	if got := s.whoHears(t, add(assigned)); got != "bo" { // no number is needed for this
		t.Errorf("%q hear it, want only Bo", got)
	}
	must(t, add(assigned)()) // assigned to him once more, later
	s.wantInbox(t, s.bo, "ticket_assigned APP-12, ticket_assigned APP-12")
	s.wantInbox(t, s.ana, "")
	page, err := s.Inbox(t.Context(), s.acme, s.bo, false, "")
	if err != nil || page.Items[0].About != "APP-12" || page.Items[0].Message != nil {
		t.Errorf("%+v, %v", page.Items, err)
	}
	s.clear(t, s.bo)

	hidden := inbox.News{Kind: "ticket_assigned", People: []string{s.ana, s.bo}, ChannelID: secret.ID, Text: "hidden"} // by nobody, such as a timer
	if got := s.whoHears(t, add(hidden)); got != "ana" {
		t.Errorf("%q hear it, want only Ana", got)
	}
	s.wantInbox(t, s.bo, "")
	s.wantInbox(t, s.ana, "ticket_assigned hidden")

	// Deleting a message ends what it said itself, not what others say about it.
	s.send(t, s.ana, 1, at(s.bo))
	must(t, add(inbox.News{Kind: "run_failed", People: []string{s.bo}, ChannelID: s.general, MessageID: id(1), Text: "failed"})())
	s.reply(t, s.ana, 1, 2, "x")
	s.remove(t, 1)
	s.wantInbox(t, s.bo, "reply 2, run_failed failed")

	for name, wrong := range map[string]inbox.News{
		"no kind": {People: []string{s.bo}, Text: "x"},
		"no text": {Kind: "x", People: []string{s.bo}},
		"long":    {Kind: "x", People: []string{s.bo}, Text: strings.Repeat("ä", 501)},
	} {
		if err := add(wrong)(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	must(t, add(inbox.News{Kind: "x", People: []string{s.bo}, Text: strings.Repeat("ä", 500)})())
}

// Bo is losing a private channel at the very moment when Ana mentions him there.
func TestAMentionWaitsForLosingTheChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
	must(t, err)
	must(t, s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo))
	losing := s.begin(t, "SELECT 1 FROM channels WHERE id = '"+app.ID+"' FOR UPDATE",
		"DELETE FROM channel_members WHERE channel_id = '"+app.ID+"' AND user_id = '"+s.bo+"'")
	s.mustWait(t, func() error {
		sent, err := s.Send(t.Context(), s.acme, app.ID, s.ana, id(1), at(s.bo)+atChannel)
		if names(sent.Unreached) != "bo" {
			t.Errorf("unreached: %v", sent.Unreached)
		}
		return err
	}, func() error { return losing.Commit(t.Context()) })
	var items int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox_items").Scan(&items); err != nil || items != 0 {
		t.Errorf("%d items, %v", items, err)
	}
}

// Someone's items come after every other lock, even after the workspace's counter. Whoever waits for
// anything else must not hold one. Otherwise the change that has the counter may need that item.
func TestNobodyHoldsAnItemWhileTheyWait(t *testing.T) {
	t.Parallel()
	const counter = "SELECT 1 FROM workspaces FOR UPDATE"
	for name, test := range map[string]struct {
		held string
		do   func(ctx context.Context, s setup, app, open string) error
	}{
		"delete": {counter, func(ctx context.Context, s setup, app, open string) error {
			return s.Delete(ctx, s.acme, app, id(1), s.ana)
		}},
		"edit": {counter, func(ctx context.Context, s setup, app, open string) error {
			_, err := s.Edit(ctx, s.acme, app, id(1), s.ana, "nobody")
			return err
		}},
		"take someone out": {counter, func(ctx context.Context, s setup, app, open string) error {
			return s.channels.RemovePerson(ctx, s.acme, app, s.ana, s.bo)
		}},
		"leave": {counter, func(ctx context.Context, s setup, app, open string) error {
			_, err := s.channels.Leave(ctx, s.acme, app, s.bo)
			return err
		}},
		"make private": {counter, func(ctx context.Context, s setup, app, open string) error {
			_, err := s.channels.MakePrivate(ctx, s.acme, open, s.ana)
			return err
		}},
		"remove from the workspace": {counter, func(ctx context.Context, s setup, app, open string) error {
			return workspaces.New(s.pool, s.log).Remove(ctx, workspaces.Workspace{ID: s.acme}, s.ana, s.bo)
		}},
		"read a thread": {"SELECT 1 FROM channels FOR UPDATE", func(ctx context.Context, s setup, app, open string) error { // storing a mark looks at the channel
			return s.MarkRead(ctx, s.acme, app, id(1), s.bo, 1000)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
			must(t, err)
			must(t, s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo))
			open := s.channel(t, "open")
			for n, channel := range map[int]string{1: app.ID, 3: open} {
				_, err1 := s.Send(t.Context(), s.acme, channel, s.ana, id(n), at(s.bo))
				_, err2 := s.SendReply(t.Context(), s.acme, channel, s.ana, id(n), id(n+1), "x", false)
				must(t, errors.Join(err1, err2))
			}
			_, err = s.pool.Exec(t.Context(), "DELETE FROM read_marks") // so that he looks for the first time
			must(t, err)
			items := func() (all string) {
				must(t, s.pool.QueryRow(t.Context(), "SELECT coalesce(string_agg(kind || coalesce(done_at::text, ''), ' ' ORDER BY id), '') FROM inbox_items").Scan(&all))
				return all
			}
			before := items()
			held := s.begin(t, test.held)
			s.mustWait(t, func() error { return test.do(t.Context(), s, app.ID, open) }, func() error {
				var free int
				err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM (SELECT 1 FROM inbox_items FOR UPDATE SKIP LOCKED) AS items").Scan(&free)
				if free != 4 {
					t.Errorf("it holds %d of 4 items while it waits", 4-free)
				}
				return errors.Join(err, held.Commit(t.Context()))
			})
			if items() == before {
				t.Error("it changed nothing, so this proves nothing")
			}
		})
	}
}

// Ana takes Bo out of a channel while he clears his inbox. Both need the same items, and must take
// them in the same order, whoever starts first.
func TestItemsAreLockedInOneOrder(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"clear", "take out"} {
		t.Run(first+" first", func(t *testing.T) {
			s := setUp(t)
			app, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "app")
			must(t, err)
			must(t, s.AddPerson(t.Context(), s.acme, app.ID, s.ana, s.bo))
			for n := range 3 {
				_, err := s.Send(t.Context(), s.acme, app.ID, s.ana, id(n+1), at(s.bo))
				must(t, err)
			}
			page, err := s.Inbox(t.Context(), s.acme, s.bo, false, "")
			must(t, err)
			both := []func() error{
				func() error { return s.clearTo(t, s.bo, page.Items[0].ID) },
				func() error { return s.channels.RemovePerson(t.Context(), s.acme, app.ID, s.ana, s.bo) },
			}
			if first == "take out" {
				slices.Reverse(both)
			}
			held := s.begin(t, "SELECT 1 FROM inbox_items WHERE id = '"+page.Items[2].ID+"' FOR UPDATE") // the oldest
			results := make(chan error, 2)
			for i, do := range both {
				go func() { results <- do() }()
				s.waiting(t, i+1)
			}
			must(t, errors.Join(held.Commit(t.Context()), <-results, <-results))
			s.readRemoval(t, "app")
			s.wantInbox(t, s.bo, "")
		})
	}
}

// Dee joins after Bo's removal has started, so it hasn't locked her. Whatever she tells him at that
// moment must not wait for him until he comes back.
func TestSomeoneNewTellsWhoIsBeingRemoved(t *testing.T) {
	t.Parallel()
	for name, add := range map[string]func(ctx context.Context, s setup, tx pgx.Tx) error{
		"with an event": func(ctx context.Context, s setup, tx pgx.Tx) error {
			_, err := events.Record(ctx, tx, s.acme, events.Event{Kind: events.WorkspaceChanged})
			return err
		},
		"without one": func(context.Context, setup, pgx.Tx) error { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			dee := s.person(t, "dee")
			s.goAway(t, dee)
			early := s.begin(t, "SELECT 1 FROM channel_members WHERE user_id = '"+s.bo+"' FOR UPDATE") // the removal needs this after its locks
			removed := make(chan error, 1)
			go func() {
				removed <- workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme}, s.ana, s.bo)
			}()
			s.waiting(t, 1)
			_, err := s.pool.Exec(t.Context(), "UPDATE members SET removed_at = NULL WHERE user_id = $1", dee)
			must(t, err)
			must(t, s.log.Save(t.Context(), s.acme, func(tx pgx.Tx) error {
				if _, err := members.Lock(t.Context(), tx, s.acme, dee); err != nil {
					return err
				}
				if err := add(t.Context(), s, tx); err != nil {
					return err
				}
				if err := inbox.Add(t.Context(), tx, s.acme, inbox.News{Kind: "x", People: []string{s.bo}, Text: "x"}); err != nil {
					return err
				}
				must(t, early.Commit(t.Context())) // the removal goes on, as far as it can before this is saved
				select {
				case err := <-removed:
					removed <- err
				case <-time.After(300 * time.Millisecond): // Without an event, removal may finish or wait for this transaction.
				}
				return nil
			}))
			must(t, <-removed)
			var left int
			must(t, s.pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox_items").Scan(&left))
			if left != 0 {
				t.Errorf("%d items are waiting for him", left)
			}
		})
	}
}

func TestDoneItemStaysFor29Days(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, at(s.bo))
	s.clear(t, s.bo)
	_, err := s.pool.Exec(t.Context(), "UPDATE inbox_items SET created_at = now() - interval '1 year', done_at = done_at - interval '29 days' WHERE user_id = $1", s.bo)
	must(t, err)
	must(t, inbox.CleanUp(t.Context(), s.pool))
	page, err := s.Inbox(t.Context(), s.acme, s.bo, true, "")
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].MessageID != id(1) {
		t.Fatalf("done after 29 days: %+v", page.Items)
	}
	must(t, s.SetDone(t.Context(), s.acme, s.bo, page.Items[0].ID, false))
	s.wantInbox(t, s.bo, "mention 1")
}
