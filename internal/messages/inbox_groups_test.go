package messages_test

import (
	"fmt"
	"strings"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/inbox"
	"workbench/internal/messages"
)

// rows describes a person's inbox with the number of messages in each row, such as "direct 3 x2".
func (s setup) rows(t *testing.T, person string) (string, []messages.InboxItem) {
	t.Helper()
	page, err := s.Inbox(t.Context(), s.acme, person, false, "")
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, item := range page.Items {
		all = append(all, fmt.Sprintf("%s %s x%d", item.Kind, strings.TrimLeft(item.MessageID[24:], "0"), item.Count))
	}
	return strings.Join(all, ", "), page.Items
}

func TestAConversationIsOneRow(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	want := func(want string) []messages.InboxItem {
		t.Helper()
		got, items := s.rows(t, s.bo)
		if got != want {
			t.Errorf("inbox: %q, want %q", got, want)
		}
		// People compare the number in the menu with the rows that they see.
		if open, _, err := inbox.Summary(t.Context(), s.pool, s.acme, s.bo); err != nil || open != len(items) {
			t.Errorf("%d wait in %d rows, %v", open, len(items), err)
		}
		return items
	}
	done := func(item messages.InboxItem, done bool) {
		t.Helper()
		must(t, s.SetDone(t.Context(), s.acme, s.bo, item.ID, done))
	}
	talk, group := s.direct(t, s.ana, s.bo), s.direct(t, s.ana, s.bo, s.person(t, "dee"))
	talk.send(t, s.ana, 1, "one")
	talk.send(t, s.ana, 2, "two "+at(s.bo)) // a mention keeps its own row
	group.send(t, s.ana, 3, "three")
	talk.send(t, s.ana, 4, "four")
	first := want("direct 4 x2, direct 3 x1, mention 2 x1")
	if first[0].OldestID == first[0].ID || first[1].OldestID != first[1].ID {
		t.Errorf("the oldest ones are %+v", first)
	}

	// A message that comes before the click isn't marked with the others.
	talk.send(t, s.ana, 5, "five")
	done(first[0], true)
	want("direct 5 x1, direct 3 x1, mention 2 x1")
	// Taking it back brings back these, and not what was done before.
	done(first[0], false)
	second := want("direct 5 x3, direct 3 x1, mention 2 x1")
	done(second[0], true)
	want("direct 3 x1, mention 2 x1")
	talk.send(t, s.ana, 6, "six")
	third := want("direct 6 x1, direct 3 x1, mention 2 x1")
	done(third[0], true)
	done(third[0], false)
	want("direct 6 x1, direct 3 x1, mention 2 x1")

	// "Mark all as done" and then taking one row back.
	must(t, s.clearTo(t, s.bo, third[0].ID))
	want("")
	done(third[1], false)
	want("direct 3 x1")
}

// Whoever is asked and answered several times in one thread has one row for it.
func TestAThreadIsOneRow(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	want := func(want string) []messages.InboxItem {
		t.Helper()
		got, items := s.rows(t, s.bo)
		if got != want {
			t.Errorf("inbox: %q, want %q", got, want)
		}
		if open, _, err := inbox.Summary(t.Context(), s.pool, s.acme, s.bo); err != nil || open != len(items) {
			t.Errorf("%d wait in %d rows, %v", open, len(items), err)
		}
		return items
	}
	first := func(item messages.InboxItem, message, mentions int) {
		t.Helper()
		if item.FirstID != id(message) || item.Mentions != mentions {
			t.Errorf("it opens %s with %d mentions, want %s and %d", item.FirstID, item.Mentions, id(message), mentions)
		}
	}
	s.send(t, s.ana, 1, at(s.bo)+" one")
	s.send(t, s.ana, 2, at(s.bo)+" another thread")
	three := s.reply(t, s.ana, 1, 3, "three")
	s.reply(t, s.ana, 1, 4, at(s.bo)+" four")
	five := s.reply(t, s.ana, 1, 5, "five")
	s.wantNews(t, s.bo, "#general "+at(s.bo)+" one-"+at(s.bo)+" another thread @"+at(s.bo)+", thread 1 three-five @"+at(s.bo))
	all := want("reply 5 x4, mention 2 x1")
	first(all[0], 1, 2)

	// Reading a part opens the next one. A mention that he has read still waits.
	s.read(t, s.bo, s.general, "", five.Number)
	s.read(t, s.bo, s.general, id(1), three.Number)
	first(want("reply 5 x3, mention 2 x1")[0], 4, 2)
	s.read(t, s.bo, s.general, id(1), five.Number)
	s.wantNews(t, s.bo, "")
	first(want("mention 4 x2, mention 2 x1")[0], 1, 2)

	// What comes before the click isn't done with the others, and taking back brings back the same ones.
	seen := want("mention 4 x2, mention 2 x1")[0]
	s.reply(t, s.ana, 1, 6, at(s.bo)+" six")
	must(t, s.SetDone(t.Context(), s.acme, s.bo, seen.ID, true))
	first(want("mention 6 x1, mention 2 x1")[0], 6, 1)
	must(t, s.SetDone(t.Context(), s.acme, s.bo, seen.ID, false))
	want("mention 6 x3, mention 2 x1")
}

func TestClearingTheInboxIsTakenBack(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for n := range 60 {
		s.send(t, s.ana, 1+n, at(s.bo))
	}
	page, err := s.Inbox(t.Context(), s.acme, s.bo, false, "")
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.SetDone(t.Context(), s.acme, s.bo, page.Items[1].ID, true))
	moment, err := s.ClearInbox(t.Context(), s.acme, s.bo, page.Items[0].ID)
	must(t, err)
	s.send(t, s.ana, 61, at(s.bo))
	count := func(want int) {
		t.Helper()
		if open, _, err := inbox.Summary(t.Context(), s.pool, s.acme, s.bo); err != nil || open != want {
			t.Errorf("%d wait, %v; want %d", open, err, want)
		}
	}
	count(1)
	must(t, s.UnclearInbox(t.Context(), s.acme, s.ana, moment)) // hers, which is empty
	count(1)
	must(t, s.UnclearInbox(t.Context(), s.acme, s.bo, moment))
	count(60) // without the one that was done before
	must(t, s.UnclearInbox(t.Context(), s.acme, s.bo, moment))
	count(60)
}

// More messages than a page holds. The number counts all of them, and so does "done".
func TestALongConversationInTheInbox(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, at(s.bo))
	talk := s.direct(t, s.ana, s.bo)
	for n := range 60 {
		talk.send(t, s.ana, 2+n, "hi")
	}
	got, items := s.rows(t, s.bo)
	if got != "direct 61 x60, mention 1 x1" {
		t.Fatalf("inbox: %q", got)
	}
	page, err := s.Inbox(t.Context(), s.acme, s.bo, false, items[0].ID)
	if err != nil || len(page.Items) != 1 || page.Items[0].Kind != "mention" {
		t.Errorf("below: %+v %v", page.Items, err)
	}
	must(t, s.SetDone(t.Context(), s.acme, s.bo, items[0].ID, true))
	s.wantInbox(t, s.bo, "mention 1")
}

// Done items stay for 30 days, so that someone can find one and take it back.
func TestDoneItemsAreAList(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	list := func(done bool, want string) []messages.InboxItem {
		t.Helper()
		page, err := s.Inbox(t.Context(), s.acme, s.bo, done, "")
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, item := range page.Items {
			all = append(all, fmt.Sprintf("%s %s x%d", item.Kind, strings.TrimLeft(item.MessageID[24:], "0"), item.Count))
		}
		if got := strings.Join(all, ", "); got != want {
			t.Errorf("done %v: %q, want %q", done, got, want)
		}
		return page.Items
	}
	finish := func(item messages.InboxItem, done bool) {
		t.Helper()
		must(t, s.SetDone(t.Context(), s.acme, s.bo, item.ID, done))
	}
	talk := s.direct(t, s.ana, s.bo)
	s.send(t, s.ana, 1, at(s.bo))
	talk.send(t, s.ana, 2, "two")
	talk.send(t, s.ana, 3, "three")
	list(true, "")
	finish(list(false, "direct 3 x2, mention 1 x1")[0], true)
	talk.send(t, s.ana, 4, "four")
	finish(list(false, "direct 4 x1, mention 1 x1")[0], true)

	// Each row stands for what became done together, and brings back just that.
	done := list(true, "direct 4 x1, direct 3 x2")
	finish(done[1], false)
	list(true, "direct 4 x1")
	list(false, "direct 3 x2, mention 1 x1")
	if page, err := s.Inbox(t.Context(), s.acme, s.ana, true, ""); err != nil || len(page.Items) != 0 {
		t.Errorf("ana sees %+v, %v", page.Items, err)
	}
}

func TestLeavingAChannelEndsItsNews(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s // the same people, in another channel
	app.general = s.channel(t, "app")
	if _, err := s.channels.Join(t.Context(), s.acme, app.general, s.bo); err != nil {
		t.Fatal(err)
	}
	s.choose(t, app.general, s.bo, channels.NotifyAll)
	s.choose(t, s.general, s.bo, channels.NotifyAll)
	s.send(t, s.ana, 1, "elsewhere")
	app.send(t, s.bo, 2, "his thread")
	app.send(t, s.ana, 3, "three")
	app.send(t, s.ana, 4, "four "+at(s.bo))
	app.reply(t, s.ana, 2, 5, "a reply")
	s.wantInbox(t, s.bo, "reply 5, mention 4, message 3, message 1")
	if _, err := s.channels.Leave(t.Context(), s.acme, app.general, s.bo); err != nil {
		t.Fatal(err)
	}
	s.wantInbox(t, s.bo, "mention 4, message 1") // somebody may wait for an answer to the mention
}
