package httpapi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/api"
	"workbench/internal/messages"
)

func TestMessageJourney(t *testing.T) {
	t.Parallel()
	ana := newBrowserWith(t, false)
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	acme := "/api/v1/workspaces/" + ana.createWorkspace("Acme")
	bo := ana.another()
	bo.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
	var list api.ChannelList
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", acme+"/channels", ""), "200 ")), &list); err != nil {
		t.Fatal(err)
	}
	general := acme + "/channels/" + list.Channels[0].Id + "/messages"

	bo.expect("GET", general, "", 200, `"notice":true,"number":3,`)
	bo.expect("GET", general, "", 200, `"text":"Bo joined"}]}`)
	const first = `{"id":"6b0f6f0e-0000-4000-8000-000000000001","text":"Morning <b>all</b>"}`
	bo.expect("POST", general, first, 201, `"name":"Bo"`)
	bo.expect("POST", general, first, 201, `"number":4,`) // again. The invite link took one number, and joining two
	ana.expect("GET", general, "", 200, `"earlier":false`)
	ana.expect("GET", general+"?before=3", "", 200, `{"earlier":false,"messages":[]}`)
	for _, bad := range []string{"x", "0", "-1", "99999999999999999999"} {
		ana.expect("GET", general+"?before="+bad, "", 400, `"invalid_request"`)
	}
	ana.expect("POST", general, first, 409, `"id_taken"`)
	ana.expect("POST", general, `{"id":"nope","text":"x"}`, 400, `"invalid_request"`)
	ana.expect("POST", general, `{"id":"6b0f6f0e-0000-4000-8000-000000000002","text":" "}`, 400, `"invalid_request"`)

	message := general + "/6b0f6f0e-0000-4000-8000-000000000001"
	ana.expect("PATCH", message, `{"text":"x"}`, 403, `"not_yours"`)
	bo.expect("PATCH", message, `{"text":"Morning"}`, 200, `"editedAt":`)
	bo.expect("PATCH", message, `{"text":"Evening","textFrom":"Morning <b>all</b>"}`, 409, `"changed_meanwhile"`)
	bo.expect("PATCH", message, `{"text":"Good morning","textFrom":"Morning"}`, 200, `"text":"Good morning"`)
	ana.expect("DELETE", message, "", 204, "") // an owner may
	bo.expect("DELETE", message, "", 404, `"not_found"`)

	// The longest message fits, even when every character takes the most room.
	bo.expect("POST", general, `{"id":"6b0f6f0e-0000-4000-8000-000000000003","text":"`+strings.Repeat("😀", 10_000)+`"}`, 201, "")
	bo.expect("PATCH", general+"/6b0f6f0e-0000-4000-8000-000000000003", `{"text":"`+strings.Repeat("🎉", 10_000)+`","textFrom":"`+strings.Repeat("😀", 10_000)+`"}`, 200, "")

	bo.expect("POST", acme+"/channels", `{"name":"app"}`, 201, "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", acme+"/channels", ""), "200 ")), &list); err != nil {
		t.Fatal(err)
	}
	app := acme + "/channels/" + list.Channels[0].Id + "/messages"
	ana.expect("POST", app, `{"id":"6b0f6f0e-0000-4000-8000-000000000004","text":"x"}`, 409, `"not_joined"`)
}

func TestThreadJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	page := bo.watch(acme, "")
	page.next()
	// Bo's page hears about each reply, and then about the first message, whose count changed.
	// Read this right after each change, because updates bring messages as they are by then.
	told := func(updates ...string) {
		t.Helper()
		for _, want := range updates {
			if got := describeThread(page.next()); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		}
	}
	first := general + "/messages/" + messageID(1)
	thread := first + "/replies"
	ana.expect("POST", general+"/messages", newMessage(1, "Login fails"), 201, "")
	told("message_sent 1 replies=0")
	ana.expect("GET", thread, "", 200, `"following":false,"replies":[]`)
	bo.expect("POST", thread, newMessage(2, "Which browser?"), 201, `"threadId":"`+messageID(1)+`"`)
	bo.expect("POST", thread, newMessage(2, "Which browser?"), 201, `"threadId":"`+messageID(1)+`"`) // again
	told("message_sent 2 of 1", "message_changed 1 replies=1")
	ana.expect("POST", thread, `{"id":"`+messageID(3)+`","text":"Firefox","alsoInChannel":true}`, 201, `"alsoInChannel":true`)
	told("message_sent 3 of 1 also in channel", "message_changed 1 replies=2")
	ana.expect("GET", thread, "", 200, `"following":true`)
	ana.expect("GET", thread, "", 200, `"replyCount":2`)

	var channel api.MessagePage
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", general+"/messages", ""), "200 ")), &channel); err != nil {
		t.Fatal(err)
	}
	channel.Messages = channel.Messages[1:] // the first one says that Bo joined
	if len(channel.Messages) != 2 || channel.Messages[1].Text != "Firefox" || *channel.Messages[0].ReplyCount != 2 || !channel.Messages[0].LastReplyAt.Equal(channel.Messages[1].SentAt) {
		t.Errorf("%+v", channel)
	}
	var second api.Thread
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", thread+"?before="+fmt.Sprint(channel.Messages[1].Number), ""), "200 ")), &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Replies) != 1 || second.Replies[0].Text != "Which browser?" || second.First.Id != messageID(1) {
		t.Errorf("%+v", second)
	}

	ana.expect("DELETE", first+"/following", "", 204, "")
	ana.expect("GET", thread, "", 200, `"following":false`)
	ana.expect("PUT", first+"/following", "", 204, "")
	ana.expect("GET", thread, "", 200, `"following":true`)

	ana.expect("GET", thread+"?before=x", "", 400, `"invalid_request"`)
	ana.expect("POST", general+"/messages/"+messageID(2)+"/replies", newMessage(4, "x"), 400, "You can't reply to a reply.")
	ana.expect("GET", general+"/messages/"+messageID(99)+"/replies", "", 404, `"not_found"`)

	ana.expect("DELETE", first, "", 204, "")
	told("message_deleted 1 replies=2 deleted") // it still has replies, so the page keeps its place
	ana.expect("GET", general+"/messages", "", 200, `"deleted":true`)
	ana.expect("DELETE", general+"/messages/"+messageID(3), "", 204, "")
	told("message_deleted 3", "message_changed 1 replies=1 deleted")
	ana.expect("DELETE", general+"/messages/"+messageID(2), "", 204, "")
	told("message_deleted 2", "message_deleted 1") // without replies, nothing is left to show
	ana.expect("GET", general+"/messages", "", 200, `"text":"Bo joined"}]}`)
}

// Bo was away while the first message of a thread was deleted. He gets it without its text.
func TestComingBackToADeletedFirstMessage(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	seen := bo.watch(acme, "").next().Number
	first := general + "/messages/" + messageID(1)
	ana.expect("POST", general+"/messages", newMessage(1, "secret"), 201, "")
	ana.expect("POST", first+"/replies", newMessage(2, "x"), 201, "")
	ana.expect("DELETE", first, "", 204, "")
	page := bo.watch(acme, fmt.Sprint(seen))
	page.next()
	for _, want := range []string{"message_sent 1 replies=1 deleted", "message_sent 2 of 1", "message_changed 1 replies=1 deleted", "message_deleted 1 replies=1 deleted"} {
		got := page.next()
		if describeThread(got) != want || (got.Message != nil && got.Message.Text == "secret") {
			t.Fatalf("got %q %+v, want %q", describeThread(got), got.Message, want)
		}
	}
}

// Bo reacts, and Ana's open page shows it at once. So does her page that was away.
func TestReactionJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	bosID := ana.members(acme)["Bo"].Id
	ana.expect("POST", general+"/messages", newMessage(1, "Lunch?"), 201, "")
	ana.expect("POST", general+"/messages/"+messageID(1)+"/replies", newMessage(2, "At 12"), 201, "")
	page := ana.watch(acme, "")
	seen := page.next().Number
	both := func(number int64) string {
		t.Helper()
		got := page.next()
		if got.Kind != api.MessageChanged || got.Number != number {
			t.Errorf("%+v, want a change with number %d", got, number)
		}
		return reactionsOf(got.Message)
	}

	for i, n := range []int{1, 2} {
		thumb := general + "/messages/" + messageID(n) + "/reactions/" + thumbsUp
		bo.expect("PUT", thumb, "", 204, "")
		if got := both(seen + int64(i) + 1); got != "👍 Bo" {
			t.Errorf("message %d: got %q", n, got)
		}
		bo.expect("PUT", thumb, "", 204, "") // again, and no page hears of it
	}
	want := `"reactions":[{"emoji":"👍","people":[{"id":"` + bosID + `","name":"Bo"}]}]`
	ana.expect("GET", general+"/messages", "", 200, want)
	ana.expect("GET", general+"/messages/"+messageID(1)+"/replies", "", 200, want)
	away := ana.watch(acme, fmt.Sprint(seen))
	away.next()
	if got := away.next(); reactionsOf(got.Message) != "👍 Bo" {
		t.Errorf("after an absence: %+v", got)
	}

	// The key # and joined emoji must survive the address.
	first := general + "/messages/" + messageID(1) + "/reactions/"
	bo.expect("DELETE", first+thumbsUp, "", 204, "")
	if got := both(seen + 3); got != "" {
		t.Errorf("after taking it back: %q", got)
	}
	for i, emoji := range []string{"#️⃣", "👩🏽‍💻"} {
		bo.expect("PUT", first+url.PathEscape(emoji), "", 204, "")
		if got := both(seen + 4 + int64(i)); !strings.HasSuffix(got, emoji+" Bo") {
			t.Errorf("%s: got %q", emoji, got)
		}
	}
	bo.expect("PUT", first+"ok", "", 400, "one standard emoji")
	if list := ana.read("GET", general+"/messages", ""); strings.Contains(list, "null") {
		t.Errorf("something is null: %s", list)
	}
	bo.expect("PUT", general+"/messages/"+messageID(9)+"/reactions/"+thumbsUp, "", 404, `"not_found"`)

	for _, emoji := range strings.Fields("😀 😃 😄 😁 😆 😅 🤣 😂 🙂 🙃 🫠 😉 😊 😇 🥰 😍 🤩 😘") {
		ana.expect("PUT", first+url.PathEscape(emoji), "", 204, "")
	}
	bo.expect("PUT", first+url.PathEscape("😗"), "", 409, `"too_many_reactions"`)
}

func reactionsOf(message *api.Message) string {
	if message == nil || message.Reactions == nil {
		return ""
	}
	var all []string
	for _, reaction := range *message.Reactions {
		for _, person := range reaction.People {
			all = append(all, reaction.Emoji+" "+person.Name)
		}
	}
	return strings.Join(all, ", ")
}

func TestNoticesAreMarked(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	page := bo.watch(acme, "")
	page.next()
	workspaceID, channelID, _ := strings.Cut(strings.TrimPrefix(general, "/api/v1/workspaces/"), "/channels/")
	anasID := ana.members(acme)["Ana"].Id
	var notice string
	err := ana.log.Save(t.Context(), workspaceID, func(tx pgx.Tx) error {
		place, err := messages.LockPlace(t.Context(), tx, workspaceID, channelID, anasID, "")
		if err != nil {
			return err
		}
		notice, err = place.PostNotice(t.Context(), "Ana created APP-12")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := page.next(); got.Kind != api.MessageSent || got.Message.Notice == nil || got.Message.Text != "Ana created APP-12" {
		t.Errorf("%+v", got)
	}
	bo.expect("GET", general+"/messages", "", 200, `"notice":true`)
	bo.expect("POST", general+"/messages/"+notice+"/replies", newMessage(1, "Good"), 201, "")
	ana.expect("PATCH", general+"/messages/"+notice, `{"text":"x"}`, 403, "Nobody can edit or delete this line.")
	ana.expect("DELETE", general+"/messages/"+notice, "", 403, `"not_yours"`)
	if other := bo.read("GET", general+"/messages/"+notice+"/replies", ""); strings.Count(other, `"notice"`) != 1 {
		t.Errorf("only the first message is a notice: %s", other)
	}
}

// describeThread turns an update into a short text, with everything about threads in it.
func describeThread(update api.LiveUpdate) string {
	last := func(id string) string { return id[len(id)-1:] }
	text := string(update.Kind) + " " + last(*update.MessageId)
	message := update.Message
	switch {
	case message == nil:
		return text
	case message.ThreadId != nil:
		text += " of " + last(*message.ThreadId)
	case message.ReplyCount == nil:
		text += " replies=0"
	default:
		text += fmt.Sprint(" replies=", *message.ReplyCount)
	}
	if message.AlsoInChannel != nil {
		text += " also in channel"
	}
	if message.Deleted != nil {
		text += " deleted"
	}
	return text
}
