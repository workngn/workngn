package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

// inboxNow waits until the page hears a state with this many items, and returns the mark.
func (p *livePage) inboxNow(want int) string {
	p.t.Helper()
	for range 50 {
		update := p.next()
		if update.Kind != api.OwnState {
			continue
		}
		data, _ := json.Marshal(update.State)
		var state api.PersonState
		if err := json.Unmarshal(data, &state); err != nil || state.Inbox.Mark == "" {
			p.t.Fatalf("%s %v", data, err)
		}
		if state.Inbox.Open == want {
			return state.Inbox.Mark
		}
	}
	p.t.Fatalf("no state with %d items came", want)
	return ""
}

func (b *browser) inbox(workspace string) (page api.InboxPage) {
	b.t.Helper()
	got := b.read("GET", workspace+"/inbox", "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got, "200 ")), &page); err != nil {
		b.t.Fatal(got, err)
	}
	return page
}

func TestTheInboxIsLiveOnEveryDevice(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	LoadOwnState(ana.log, ana.pool)
	id := ana.members(acme)["Bo"].Id
	bo.expect("GET", acme+"/inbox", "", 200, `{"earlier":false,"items":[]}`)
	laptop, phone, anas := bo.watch(acme, ""), bo.watch(acme, ""), ana.watch(acme, "")
	both := func(want int) string {
		t.Helper()
		mark := laptop.inboxNow(want)
		if other := phone.inboxNow(want); other != mark {
			t.Errorf("the devices show %s and %s", mark, other)
		}
		return mark
	}
	both(0)
	anas.inboxNow(0)

	ana.expect("POST", general+"/messages", newMessage(1, "Hi <@person:"+id+">"), 201, `"mentions":[{"id":"`+id+`","name":"Bo"}]`)
	mark := both(1)
	item := bo.inbox(acme).Items[0]
	if item.Kind != "mention" || item.Message == nil || item.Message.Id != messageID(1) || !strings.HasSuffix(general, *item.ChannelId) ||
		item.Message.Mentions == nil || item.Text != nil || item.About != nil {
		t.Errorf("%+v", item)
	}
	bo.expect("PUT", acme+"/inbox/"+item.Id+"/done", "", 204, "")
	both(0)
	bo.expect("DELETE", acme+"/inbox/"+item.Id+"/done", "", 204, "")
	if both(1) != mark {
		t.Error("the same list has another mark")
	}
	cleared := strings.TrimPrefix(bo.read("PUT", acme+"/inbox/done", `{"upTo":"`+item.Id+`"}`), "200 ")
	bo.expect("PUT", acme+"/inbox/undone", cleared, 204, "")
	bo.expect("GET", acme+"/inbox", "", 200, item.Id) // the moment is exact, also after its way through the page
	bo.expect("PUT", acme+"/inbox/done", `{"upTo":"`+item.Id+`"}`, 200, "doneAt")
	both(0)

	for _, tt := range []struct{ method, path, body, want string }{
		{"PUT", "/inbox/" + item.Id + "/done", "", "404 "}, // it's Bo's
		{"PUT", "/inbox/x/done", "", "404 "},
		{"PUT", "/inbox/done", `{"upTo":"x"}`, "400 "},
		{"PUT", "/inbox/undone", `{"doneAt":"x"}`, "400 "},
		{"GET", "/inbox?before=x", "", "400 "},
	} {
		if got := ana.read(tt.method, acme+tt.path, tt.body); !strings.HasPrefix(got, tt.want) {
			t.Errorf("%s %s: %s", tt.method, tt.path, got)
		}
	}
}

// A reply that comes after a mention stands for both, so the row says which message mentions Bo.
func TestTheInboxNamesTheMentionBelowAReply(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	mention := "<@person:" + ana.members(acme)["Bo"].Id + "> look"
	ana.expect("POST", general+"/messages", newMessage(1, mention), 201, "")
	alone := bo.inbox(acme).Items[0]
	replies := general + "/messages/" + messageID(1) + "/replies"
	ana.expect("POST", replies, newMessage(2, "It's red"), 201, "")
	row := bo.inbox(acme).Items[0]
	if row.Kind != "reply" || row.Group == nil || row.Group.Mention == nil || row.Group.Mention.Id != alone.Id || row.Group.Mention.Message.Id != messageID(1) {
		t.Errorf("%+v", row)
	}
	ana.expect("POST", replies, newMessage(3, mention+" again"), 201, "")
	if row = bo.inbox(acme).Items[0]; row.Kind != "mention" || row.Group == nil || row.Group.Mention != nil {
		t.Errorf("the row is the mention itself: %+v", row)
	}
}

func TestTheWriterLearnsWhoWasNotTold(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	id := ana.members(acme)["Bo"].Id
	secret := ana.privateChannel(acme, "secret")
	unreached := `"unreached":[{"id":"` + id + `","name":"Bo"}]`
	ana.expect("POST", secret+"/messages", newMessage(1, "<@person:"+id+">"), 201, unreached)
	ana.expect("PATCH", secret+"/messages/"+messageID(1), `{"text":"again <@person:`+id+`>"}`, 200, unreached)
	if got := ana.read("GET", secret+"/messages", ""); strings.Contains(got, "unreached") {
		t.Errorf("later it can be wrong, so it isn't in the list: %s", got)
	}
	if len(bo.inbox(acme).Items) != 0 {
		t.Error("Bo was told")
	}
}

// Bo's choice counts on all his devices, and nobody else hears of it.
func TestPausingNotifications(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	LoadOwnState(ana.log, ana.pool)
	choose := acme + "/notifications"
	phone := bo.watch(acme, "")
	state := func(from *browser) api.NotificationState {
		t.Helper()
		page := from.watch(acme, "")
		for range 5 {
			if update := page.next(); update.Kind == api.OwnState {
				data, _ := json.Marshal(update.State)
				var state api.PersonState
				if err := json.Unmarshal(data, &state); err != nil {
					t.Fatal(err)
				}
				return state.Notifications
			}
		}
		t.Fatal("no state came")
		return api.NotificationState{}
	}
	if now := state(bo); now.Off || now.PausedUntil != nil || now.HideText {
		t.Errorf("at the start: %+v", now)
	}
	phone.inboxNow(0)
	bo.expect("PUT", choose, `{"off":false,"hideText":true,"pausedUntil":"2030-01-02T08:00:00+01:00"}`, 204, "")
	phone.inboxNow(0) // the other device gets a new state
	morning := time.Date(2030, 1, 2, 7, 0, 0, 0, time.UTC)
	if now := state(bo); now.PausedUntil == nil || !now.PausedUntil.Equal(morning) || !now.HideText || now.Off {
		t.Errorf("paused: %+v", now)
	}
	if anas := state(ana); anas.PausedUntil != nil || anas.HideText {
		t.Errorf("Ana's changed too: %+v", anas)
	}
	bo.expect("PUT", choose, `{"off":true,"hideText":false}`, 204, "")
	if now := state(bo); !now.Off || now.PausedUntil != nil || now.HideText {
		t.Errorf("off: %+v", now)
	}
	bo.expect("PUT", choose, `{"off":false,"hideText":false,"pausedUntil":"tomorrow"}`, 400, `"invalid_request"`)
}

func TestTicketCompletionIsLive(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	LoadOwnState(ana.log, ana.pool)
	project := acme + "/projects/" + ana.createProject(acme, "PAY", ana.createChannel(acme, "pay"))
	created := ana.createTicket(project, `{"id":"`+newID()+`","title":"Refunds fail"}`)
	ticket := acme + "/tickets/" + created.Id
	page := ana.watch(acme, "")
	page.inboxNow(0)
	bo.expect("PATCH", ticket, `{"status":"done","place":{}}`, 200, "")
	page.inboxNow(1)
	item := ana.inbox(acme).Items[0]
	if item.Kind != "ticket_finished" || item.Text == nil || *item.Text != "Bo finished PAY-1: Refunds fail" {
		t.Fatalf("%+v", item)
	}
	cleared := strings.TrimPrefix(ana.read("PUT", acme+"/inbox/done", `{"upTo":"`+item.Id+`"}`), "200 ")
	page.inboxNow(0)
	ana.expect("GET", acme+"/inbox?done=true", "", 200, item.Id)
	ana.expect("PUT", acme+"/inbox/undone", cleared, 204, "")
	mark := page.inboxNow(1)
	bo.expect("PATCH", ticket, `{"status":"cancelled"}`, 200, "")
	if page.inboxNow(1) == mark {
		t.Error("the replacement didn't change the inbox mark")
	}
	ana.expect("GET", acme+"/inbox", "", 200, "Bo cancelled PAY-1: Refunds fail")
	bo.expect("PATCH", ticket, `{"status":"todo"}`, 200, "")
	page.inboxNow(0)
	ana.expect("GET", acme+"/inbox", "", 200, `"items":[]`)
}
