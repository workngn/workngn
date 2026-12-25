package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"workbench/internal/api"
)

// catchUp is the request for what is new in a channel after a message.
func (b *browser) catchUp(channel string, after int64) string {
	b.t.Helper()
	return fmt.Sprintf(`{"after":%d,"agreed":%s}`, after, b.agreed(channel))
}

// newInApp is #app with three messages of Ana's and one reply. Bo can see it. It also returns the
// number of the first message, which is the last one that Bo has read.
func newInApp(t *testing.T) (ana, bo *browser, acme, app string, read int64) {
	t.Helper()
	ana, bo, acme, _ = threadInAcme(t, "anthropic")
	app = acme + "/channels/" + ana.newChannel(acme, `{"name":"app"}`).Id
	bo.expect("PUT", app+"/membership", "", 200, "")
	ana.expect("POST", app+"/messages", newMessage(11, "read already"), 201, "")
	ana.expect("POST", app+"/messages", newMessage(12, "The app closes"), 201, "")
	ana.expect("POST", app+"/messages", newMessage(13, "Who can look?"), 201, "")
	ana.expect("POST", app+"/messages/"+messageID(12)+"/replies", newMessage(14, "only in the thread"), 201, "")
	var page api.MessagePage
	reply := strings.TrimPrefix(bo.read("GET", app+"/messages", ""), "200 ")
	if err := json.Unmarshal([]byte(reply), &page); err != nil {
		t.Fatal(reply)
	}
	for _, message := range page.Messages {
		if message.Id == messageID(11) {
			read = message.Number
		}
	}
	return ana, bo, acme, app, read
}

func TestCatchUpJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, app, read := newInApp(t)
	bo.expect("POST", app+"/messages", newMessage(15, "deleted"), 201, "")
	bo.expect("DELETE", app+"/messages/"+messageID(15), "", 204, "")
	bo.expect("POST", app+"/messages", messageWith(18, "", bo.upload(acme, "crash.log", "segfault at 0x7f").Id), 201, "")
	bo.expect("POST", app+"/messages/"+messageID(12)+"/replies", `{"id":"`+messageID(16)+`","text":"I do","alsoInChannel":true}`, 201, "")

	reply := bo.read("POST", app+"/summary", bo.catchUp(app, read))
	var got api.AISummary
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &got); err != nil {
		t.Fatal(reply)
	}
	if ids := strings.Join(got.MessageIds, " "); ids != messageID(12)+" "+messageID(13)+" "+messageID(18)+" "+messageID(16) || got.Replies != 4 || got.SentReplies != 4 || got.Outdated {
		t.Errorf("%+v", got)
	}
	if got.About[0].Sources[0].MessageId != messageID(12) || got.Decided[0].Sources[0].MessageId != messageID(13) {
		t.Errorf("%+v", got)
	}
	asked := ana.asked()[0]
	for _, private := range []string{"read already", "only in the thread", "deleted", "joined", "Bo joined", "segfault"} {
		if strings.Contains(asked, private) {
			t.Errorf("%q was sent: %s", private, asked)
		}
	}
	if !strings.Contains(asked, "the new messages in one channel") || !strings.Contains(asked, "I do") || !strings.Contains(asked, "crash.log") {
		t.Error(asked)
	}
	if use := bo.use(acme, ""); use.Total.Requests != 1 {
		t.Errorf("%+v", use.Total)
	}
	if everything := ana.everything(); strings.Contains(everything, "Bo fixes it") {
		t.Error("the summary was stored")
	}
}

// Only the newest messages fit, and the page says so.
func TestCatchUpWithTooMuch(t *testing.T) {
	t.Parallel()
	ana, bo, _, app, read := newInApp(t)
	for n := range 15 {
		ana.expect("POST", app+"/messages", newMessage(100+n, strings.Repeat("x", 9900)), 201, "")
	}
	reply := bo.read("POST", app+"/summary", bo.catchUp(app, read))
	var got api.AISummary
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &got); err != nil {
		t.Fatal(reply)
	}
	if got.Replies != 17 || got.SentReplies != len(got.MessageIds) || got.SentReplies < 9 || got.MessageIds[got.SentReplies-1] != messageID(114) {
		t.Errorf("%d of %d: %v", got.SentReplies, got.Replies, got.MessageIds)
	}
}

func TestWhenNothingNewIsSent(t *testing.T) {
	t.Parallel()
	ana, bo, acme, app, read := newInApp(t)
	agreed := bo.catchUp(app, read)
	bo.expect("POST", app+"/summary", bo.catchUp(app, 1_000_000), 400, "nothing to summarize")
	bo.expect("POST", app+"/summary", strings.Replace(agreed, "Anthropic", "OpenAI", 1), 409, `"ai_service_changed"`)
	bo.expect("POST", app+"/summary", `{}`, 409, `"ai_service_changed"`)
	bo.expect("POST", acme+"/channels/"+unknownID+"/summary", agreed, 404, `"not_found"`)
	secret := ana.privateChannel(acme, "secret-plans")
	ana.expect("POST", secret+"/messages", newMessage(21, "hidden"), 201, "")
	ana.expect("POST", secret+"/summary", agreed, 409, `"ai_private_channel"`)
	bo.expect("POST", secret+"/summary", agreed, 404, "This channel doesn't exist.")
	ana.expect("PUT", acme+"/ai/limit", `{"monthly":0}`, 204, "")
	bo.expect("POST", app+"/summary", agreed, 409, `"ai_limit_reached"`)
	ana.expect("DELETE", acme+"/ai/summaries", "", 204, "")
	bo.expect("POST", app+"/summary", agreed, 409, `"ai_summaries_off"`)
	if use := ana.use(acme, ""); len(ana.asked()) != 0 || use.Total.Requests != 0 {
		t.Error(ana.asked(), use.Total)
	}
}

// Right before the text goes out, and while the AI reads it.
func TestChangesDuringACatchUp(t *testing.T) {
	t.Parallel()
	remove := func(ana *browser, app string) { ana.read("DELETE", app+"/messages/"+messageID(13), "") }
	private := func(ana *browser, app string) { ana.read("PUT", app+"/private", "") }
	removeBo := func(ana *browser, app string) {
		acme, _, _ := strings.Cut(app, "/channels/")
		ana.read("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "")
	}
	for name, tt := range map[string]struct {
		early, late func(ana *browser, app string)
		want        string
	}{
		"deleted before":              {early: remove, want: `409 {"code":"ai_thread_changed"`},
		"private before":              {early: private, want: `409 {"code":"ai_private_channel"`},
		"Bo is removed before":        {early: removeBo, want: `404 {"code":"not_found"`},
		"Bo is removed while reading": {late: removeBo, want: `404 {"code":"not_found"`},
		"deleted while reading":       {late: remove, want: `409 {"code":"ai_message_deleted"`},
		"a new message": {late: func(ana *browser, app string) {
			ana.read("POST", app+"/messages", newMessage(17, "new"))
		}, want: `"outdated":true`},
		"a reply that only the thread shows": {late: func(ana *browser, app string) {
			ana.read("POST", app+"/messages/"+messageID(12)+"/replies", newMessage(17, "new"))
		}, want: `"outdated":false`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tt.late != nil {
				ana, bo, _, app, read := newInApp(t)
				body := bo.catchUp(app, read)
				ana.during(func() { tt.late(ana, app) })
				if got := bo.read("POST", app+"/summary", body); !strings.Contains(got, tt.want) {
					t.Error(got)
				}
				return
			}
			threeTries(t, func() (problem string) {
				ana, bo, _, app, read := newInApp(t)
				body, done := bo.catchUp(app, read), make(chan struct{})
				var once atomic.Bool
				ana.fake.Before = func() {
					if once.CompareAndSwap(false, true) {
						go func() { defer close(done); tt.early(ana, app) }()
						ana.somethingWaits(done)
					}
				}
				got := bo.read("POST", app+"/summary", body)
				<-done
				if asked := ana.asked(); !strings.Contains(got, tt.want) || len(asked) != 0 {
					return fmt.Sprintf("%s, sent %s", got, asked)
				}
				return ""
			})
		})
	}
}
