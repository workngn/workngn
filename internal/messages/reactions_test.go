package messages_test

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/messages"
)

func TestReactions(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	s.send(t, s.ana, 2, "two")
	s.reply(t, s.bo, 1, 3, "a reply")
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	s.react(t, s.bo, 1, "👍")
	s.react(t, s.ana, 1, "🎉")
	s.react(t, s.ana, 1, "👍")
	s.react(t, s.ana, 3, "👀")

	// Every way to read a message shows them, in the order they came.
	const want = "👍 bo ana, 🎉 ana"
	list, thread := s.list(t, 0), s.thread(t, 1, 0)
	found, err := s.Find(t.Context(), s.acme, []string{id(1), id(3)})
	if err != nil {
		t.Fatal(err)
	}
	for place, message := range map[string]messages.Message{"list": list.Messages[0], "thread": thread.First, "live": found[id(1)]} {
		if got := reactions(message); got != want {
			t.Fatalf("%s: got %q, want %q", place, got, want)
		}
	}
	if bo := list.Messages[0].Reactions[0].People[0]; bo.ID != s.bo {
		t.Errorf("%+v isn't Bo", bo)
	}
	if got := reactions(list.Messages[1]); got != "" {
		t.Errorf("the other message has %q", got)
	}
	if got := reactions(thread.Messages[0]); got != "👀 ana" || reactions(found[id(3)]) != got {
		t.Errorf("the reply has %q", got)
	}
	// An edit answers with the message, so it must know them too.
	if edited, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, "uno"); err != nil || reactions(edited) != want {
		t.Errorf("edited: %+v %v", edited, err)
	}

	recorded, err := s.log.After(t.Context(), s.acme, before)
	if err != nil || len(recorded) != 5 {
		t.Fatalf("%+v %v", recorded, err)
	}
	for i, n := range []int{1, 1, 1, 3} {
		if recorded[i].Kind != events.MessageChanged || recorded[i].MessageID != id(n) || recorded[i].ChannelID != s.general {
			t.Errorf("change %d: %+v", i, recorded[i])
		}
	}

	// Bo takes his back, and then Ana was the first with 👍, after her 🎉.
	s.takeBack(t, s.bo, 1, "👍")
	if got := reactions(s.list(t, 0).Messages[0]); got != "🎉 ana, 👍 ana" {
		t.Errorf("got %q", got)
	}
	s.takeBack(t, s.ana, 1, "👍")
	if got := reactions(s.list(t, 0).Messages[0]); got != "🎉 ana" {
		t.Errorf("taking back one of two: got %q", got)
	}
	s.takeBack(t, s.ana, 1, "🎉")
	if got := reactions(s.list(t, 0).Messages[0]); got != "" {
		t.Errorf("got %q", got)
	}
}

// The page sends a reaction again if the answer got lost. That changes nothing, and nobody hears of it.
func TestReactingAgainChangesNothing(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	last := func() int64 {
		number, err := s.log.Last(t.Context(), s.acme)
		if err != nil {
			t.Fatal(err)
		}
		return number
	}
	start := last()
	s.takeBack(t, s.bo, 1, "❤️") // it was never there
	if got := last(); got != start {
		t.Errorf("taking back nothing moved the number by %d", got-start)
	}
	results := make(chan error, 10)
	for range 10 {
		go func() { results <- s.React(t.Context(), s.acme, s.general, id(1), s.bo, "❤️", true) }()
	}
	for range 10 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	s.react(t, s.bo, 1, "❤") // the same one, as some keyboards write it
	if got := reactions(s.list(t, 0).Messages[0]); got != "❤️ bo" || last() != start+1 {
		t.Errorf("got %q, and the number moved by %d", got, last()-start)
	}
	s.takeBack(t, s.bo, 1, "❤")
	s.takeBack(t, s.bo, 1, "❤️")
	if got := reactions(s.list(t, 0).Messages[0]); got != "" || last() != start+2 {
		t.Errorf("got %q, and the number moved by %d", got, last()-start)
	}
}

func TestWhatIsAnEmoji(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	for _, good := range []string{
		"👍", "👍🏽", "❤️", "☺️", "1️⃣", "#️⃣", "©️",
		"👩🏽‍💻", "🧑🏿‍🤝‍🧑🏻", "👨‍👩‍👧‍👦", "👩🏻‍❤️‍💋‍👨🏿", "🫱🏻‍🫲🏿", "🏃🏾‍♀️‍➡️", "🏳️‍🌈", "👁️‍🗨️",
		"🇳🇱", "🏴󠁧󠁢󠁳󠁣󠁴󠁿", "🫩",
	} {
		s.react(t, s.bo, 1, good)
		// Some keyboards leave out the invisible character that asks for color. It's still the same one.
		s.react(t, s.ana, 1, strings.ReplaceAll(good, "\ufe0f", ""))
		if got := reactions(s.list(t, 0).Messages[0]); got != good+" bo ana" {
			t.Errorf("%s: got %q", good, got)
		}
		s.takeBack(t, s.bo, 1, good)
		s.takeBack(t, s.ana, 1, good)
	}
	for _, bad := range []string{
		"", " ", "a", "1", "#", ":+1:", "👍 ", " 👍", "👍👍", "👍a", "ok👍", "👍\u200d👍", "👍\x00", "\ufe0f", "\u200d", "\u20e3",
		"🏽", "❤🏽", "🇳", "🇽🇽", "👩‍", "\xff", "<b>", strings.Repeat("👍", 10_000),
	} {
		for _, wanted := range []bool{true, false} {
			if err := s.React(t.Context(), s.acme, s.general, id(1), s.bo, bad, wanted); !errors.Is(err, messages.ErrNotAnEmoji) {
				t.Errorf("%.20q, wanted=%v: err=%v", bad, wanted, err)
			}
		}
	}
}

// scripts/emoji.mjs makes the list by trying everything. Unicode 17 has 3,953 emoji, and 5 of
// them are bare skin tones, which nobody can react with.
func TestTheListOfEmojiIsComplete(t *testing.T) {
	t.Parallel()
	list, err := os.ReadFile("emoji.txt")
	if err != nil {
		t.Fatal(err)
	}
	different := map[string]bool{}
	for _, emoji := range strings.Fields(string(list)) {
		different[strings.ReplaceAll(emoji, "\ufe0f", "")] = true
	}
	if len(different) != 3948 {
		t.Errorf("%d different emoji, want 3948", len(different))
	}
}

func TestWhoCanReact(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app, archived := s.channel(t, "app"), s.channel(t, "archived")
	s.send(t, s.ana, 1, "one")
	_, err1 := s.Send(t.Context(), s.acme, app, s.ana, id(2), "two")
	_, err2 := s.Send(t.Context(), s.acme, archived, s.ana, id(3), "three")
	err3 := s.React(t.Context(), s.acme, archived, id(3), s.ana, "👍", true)
	_, err4 := s.channels.Archive(t.Context(), s.acme, archived, s.ana)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		t.Fatal(err)
	}
	check := func(name, workspace, channel, message, person string, want error) {
		t.Helper()
		for _, wanted := range []bool{true, false} {
			if err := s.React(t.Context(), workspace, channel, message, person, "👍", wanted); !errors.Is(err, want) {
				t.Errorf("%s, wanted=%v: err=%v, want %v", name, wanted, err, want)
			}
		}
	}
	check("without joining", s.acme, app, id(2), s.bo, messages.ErrNotJoined)
	if _, err := s.channels.Join(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	check("after joining", s.acme, app, id(2), s.bo, nil)
	if _, err := s.channels.Leave(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	check("after leaving", s.acme, app, id(2), s.bo, messages.ErrNotJoined)
	check("an archived channel", s.acme, archived, id(3), s.ana, channels.ErrArchived)
	check("another channel's message", s.acme, app, id(1), s.ana, messages.ErrNotFound)
	check("a missing message", s.acme, s.general, id(9), s.ana, messages.ErrNotFound)
	check("not an ID", s.acme, s.general, "x", s.ana, messages.ErrNotFound)
	check("a missing channel", s.acme, id(1), id(1), s.ana, channels.ErrNotFound)
	check("an outsider", s.acme, s.general, id(1), s.cy, members.ErrNotFound)
	check("through another workspace", s.other, s.general, id(1), s.cy, channels.ErrNotFound)

	page, err := s.List(t.Context(), s.acme, archived, s.bo, 0)
	if err != nil || reactions(page.Messages[0]) != "👍 ana" {
		t.Errorf("everyone still sees them in an archived channel: %+v %v", page, err)
	}
	if _, err := s.pool.Exec(t.Context(), "UPDATE members SET removed_at = now() WHERE user_id = $1", s.bo); err != nil {
		t.Fatal(err)
	}
	check("after removal", s.acme, s.general, id(1), s.bo, members.ErrNotFound)
}

func TestReactingToNotices(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	if err := s.notice(t, s.ana, s.general, "", "Ana created APP-1"); err != nil {
		t.Fatal(err)
	}
	notice := s.list(t, 0).Messages[0]
	if err := s.React(t.Context(), s.acme, s.general, notice.ID, s.bo, "🎉", true); !errors.Is(err, messages.ErrIsNotice) {
		t.Errorf("reacting to a notice: %v, want ErrIsNotice", err)
	}
	if got := reactions(s.list(t, 0).Messages[0]); got != "" {
		t.Errorf("got %q", got)
	}
}

// Deleting a message deletes its reactions too, also if it stays for its replies. Nobody can add new ones.
func TestDeletedMessagesHaveNoReactions(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	s.send(t, s.ana, 4, "other")
	s.reply(t, s.bo, 1, 2, "a reply")
	s.reply(t, s.bo, 1, 3, "another")
	for _, n := range []int{1, 2, 3, 4} {
		s.react(t, s.bo, n, "👍")
	}
	s.remove(t, 1)
	s.remove(t, 2)
	if got := s.thread(t, 1, 0); reactions(got.First) != "" || len(got.Messages) != 1 || reactions(got.Messages[0]) != "👍 bo" {
		t.Errorf("%+v", got)
	}
	for _, n := range []int{1, 2} {
		if err := s.React(t.Context(), s.acme, s.general, id(n), s.bo, "👍", true); !errors.Is(err, messages.ErrNotFound) {
			t.Errorf("message %d: err=%v", n, err)
		}
	}
	var left int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM reactions").Scan(&left); err != nil || left != 2 {
		t.Errorf("%d lines are left, want 2: %v", left, err)
	}
}

// The pages choose the IDs, so two workspaces can have a message with the same ID. Bo is in both, and
// reacts to both with the same emoji. Whatever happens in one must never show or change the other.
func TestReactionsStayInTheirWorkspace(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", s.other, s.bo); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3)", s.other, s.otherGeneral, s.bo); err != nil {
		t.Fatal(err)
	}
	s.send(t, s.ana, 1, "one")
	s.send(t, s.ana, 2, "two")
	for n, text := range map[int]string{1: "their one", 2: "their two"} {
		if _, err := s.Send(t.Context(), s.other, s.otherGeneral, s.cy, id(n), text); err != nil {
			t.Fatal(err)
		}
	}
	inOther := func(person string, n int) {
		t.Helper()
		if err := s.React(t.Context(), s.other, s.otherGeneral, id(n), person, "👍", true); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{1, 2} {
		s.react(t, s.bo, n, "👍")
		inOther(s.cy, n)
		inOther(s.bo, n)
	}
	check := func(when, want string) {
		t.Helper()
		var got []string
		for _, message := range s.list(t, 0).Messages {
			got = append(got, message.Text+": "+reactions(message))
		}
		theirs, err := s.List(t.Context(), s.other, s.otherGeneral, s.cy, 0)
		if err != nil {
			t.Fatal(err)
		}
		if all := strings.Join(got, "; "); all != want {
			t.Errorf("%s: got %q, want %q", when, all, want)
		}
		for _, message := range theirs.Messages {
			if reactions(message) != "👍 cy bo" {
				t.Errorf("%s: %q in the other workspace has %q", when, message.Text, reactions(message))
			}
		}
		if len(theirs.Messages) != 2 {
			t.Errorf("%s: the other workspace has %d messages", when, len(theirs.Messages))
		}
	}
	check("reading", "one: 👍 bo; two: 👍 bo")
	s.takeBack(t, s.bo, 1, "👍")
	check("taking back", "one: ; two: 👍 bo")
	s.remove(t, 2)
	check("deleting", "one: ")
}

func TestTooManyDifferentEmoji(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	different := strings.Fields("😀 😃 😄 😁 😆 😅 🤣 😂 🙂 🙃 🫠 😉 😊 😇 🥰 😍 🤩 😘 😗 😚 😙 🥲")
	for _, emoji := range different[:19] {
		s.react(t, s.ana, 1, emoji)
	}
	// There is room for one more, and two people want it at the same moment.
	results := make(chan error, 2)
	for i, person := range []string{s.ana, s.bo} {
		go func() {
			results <- s.React(t.Context(), s.acme, s.general, id(1), person, different[19+i], true)
		}()
	}
	refused := 0
	for range 2 {
		if err := <-results; errors.Is(err, messages.ErrTooManyEmoji) {
			refused++
		} else if err != nil {
			t.Error(err)
		}
	}
	if got := len(s.list(t, 0).Messages[0].Reactions); got != 20 || refused != 1 {
		t.Errorf("%d different emoji, and %d people were refused", got, refused)
	}
	s.react(t, s.bo, 1, different[0]) // more people can choose one that is there
	s.takeBack(t, s.ana, 1, different[1])
	s.react(t, s.bo, 1, different[21])
}

// The message is being deleted while someone reacts. That must wait, and then be refused.
func TestReactingWaitsForDeleting(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	s.reply(t, s.ana, 1, 2, "a reply") // so the message stays
	deleting := s.begin(t, "UPDATE messages SET text = '', deleted_at = now() WHERE text = 'one'")
	s.mustWait(t, func() error {
		if err := s.React(t.Context(), s.acme, s.general, id(1), s.bo, "👍", true); !errors.Is(err, messages.ErrNotFound) {
			return fmt.Errorf("err=%v, want ErrNotFound", err)
		}
		return nil
	}, func() error { return deleting.Commit(t.Context()) })
}

// Everything happens to one message at once. Nobody waits forever, and nothing gets lost.
func TestABusyMessage(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "one")
	const rounds = 40
	jobs := []func(n int) error{
		func(n int) error { return s.React(t.Context(), s.acme, s.general, id(1), s.ana, "👍", n%2 == 0) },
		func(n int) error { return s.React(t.Context(), s.acme, s.general, id(1), s.bo, "👍", n%2 == 1) },
		func(n int) error { return s.React(t.Context(), s.acme, s.general, id(1), s.bo, "🎉", true) },
		func(n int) error {
			_, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.ana, fmt.Sprint(n))
			return err
		},
		func(n int) error {
			_, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(1), id(100+n), "x", false)
			return err
		},
		func(n int) error { return s.Follow(t.Context(), s.acme, s.general, id(1), s.bo, n%2 == 0) },
	}
	results := make(chan error, len(jobs))
	for _, job := range jobs {
		go func() {
			var err error
			for n := 0; n < rounds && err == nil; n++ {
				err = job(n)
			}
			results <- err
		}()
	}
	for range jobs {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	got := s.list(t, 0).Messages[0]
	all := strings.Split(reactions(got), ", ")
	if len(all) != 2 || !reflect.DeepEqual(map[string]bool{all[0]: true, all[1]: true}, map[string]bool{"👍 bo": true, "🎉 bo": true}) || got.ReplyCount != rounds {
		t.Errorf("%q with %d replies", all, got.ReplyCount)
	}
}

func (s setup) react(t *testing.T, person string, n int, emoji string) {
	t.Helper()
	if err := s.React(t.Context(), s.acme, s.general, id(n), person, emoji, true); err != nil {
		t.Fatalf("%s: %v", emoji, err)
	}
}

func (s setup) takeBack(t *testing.T, person string, n int, emoji string) {
	t.Helper()
	if err := s.React(t.Context(), s.acme, s.general, id(n), person, emoji, false); err != nil {
		t.Fatalf("%s: %v", emoji, err)
	}
}

// reactions turns the reactions of a message into a short text, such as "👍 bo ana, 🎉 ana".
func reactions(message messages.Message) string {
	var all []string
	for _, reaction := range message.Reactions {
		words := []string{reaction.Emoji}
		for _, person := range reaction.People {
			words = append(words, person.Name)
		}
		all = append(all, strings.Join(words, " "))
	}
	return strings.Join(all, ", ")
}
