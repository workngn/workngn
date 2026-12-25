package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/api"
)

// turnOnHere turns AI help on in a private channel, as someone who agrees to what the workspace uses now.
func (b *browser) turnOnHere(channel string) {
	b.t.Helper()
	b.expect("PUT", channel+"/ai-help", b.seenHere(channel), 204, "")
}

// seenHere is that request.
func (b *browser) seenHere(channel string) string {
	b.t.Helper()
	var here api.AIChannelHelp
	reply := b.read("GET", channel+"/ai-help", "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &here); err != nil || len(here.Kinds) == 0 {
		b.t.Fatal(reply)
	}
	seen := api.NewAIChannelHelp{}
	for _, one := range here.Kinds {
		seen.Kinds = append(seen.Kinds, api.AIKindSeen{Kind: one.Kind, ServiceId: one.ServiceId, Service: one.Service})
	}
	body, err := json.Marshal(seen)
	if err != nil {
		b.t.Fatal(err)
	}
	return string(body)
}

// secretInAcme is a private channel with a thread, a project and AI help. Ana and Bo are in it. Cy is an
// owner too, and isn't.
func secretInAcme(t *testing.T) (ana, bo, cy *browser, acme, secret, thread, project string) {
	t.Helper()
	ana, bo, cy, acme, _ = threeInAcme(t)
	people := ana.members(acme)
	ana.expect("PATCH", acme+"/members/"+people["Cy"].Id, `{"role":"owner"}`, 200, "")
	service := ana.connectAI(acme, "anthropic").Id
	ana.turnOnSummaries(acme, service)
	ana.turnOnDrafts(acme, service)
	ana.fake.Text = goodSummary
	secret = ana.privateChannel(acme, "secret-plans")
	ana.expect("PUT", secret+"/members/"+people["Bo"].Id, "", 204, "")
	ana.expect("POST", secret+"/messages", newMessage(11, "hidden"), 201, "")
	thread = secret + "/messages/" + messageID(11)
	ana.expect("POST", thread+"/replies", newMessage(12, "hidden too"), 201, "")
	project = ana.createProject(acme, "SEC", strings.TrimPrefix(secret, acme+"/channels/"))
	ana.expect("PUT", acme+"/ai/private-channels", "", 204, "")
	ana.turnOnHere(secret)
	return ana, bo, cy, acme, secret, thread, project
}

// It takes an owner and someone in the channel. Neither is enough alone.
func TestAIInAPrivateChannel(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	service := ana.connectAI(acme, "anthropic").Id
	ana.turnOnSummaries(acme, service)
	ana.fake.Text = goodSummary
	secret := bo.privateChannel(acme, "secret-plans") // Ana is the owner, and isn't in it
	bo.expect("POST", secret+"/messages", newMessage(11, "hidden"), 201, "")
	thread := secret + "/messages/" + messageID(11)
	bo.expect("POST", thread+"/replies", newMessage(12, "hidden too"), 201, "")

	bo.expect("GET", acme+"/ai/private-channels", "", 200, `{"allowed":false}`)
	bo.expect("GET", secret+"/ai-help", "", 200, `{"allowed":false,"kinds":[{"kind":"summaries","on":false,"service":"Anthropic"`)
	bo.expect("PUT", secret+"/ai-help", bo.seenHere(secret), 409, `"ai_private_channel"`)
	bo.expect("PUT", acme+"/ai/private-channels", "", 403, "")
	bo.expect("POST", thread+"/summary", bo.agreed(thread), 409, `"ai_private_channel"`)

	ana.expect("PUT", acme+"/ai/private-channels", "", 204, "")
	ana.expect("PUT", acme+"/ai/private-channels", "", 204, "") // again, without a second notice
	bo.expect("GET", acme+"/ai/private-channels", "", 200, `{"allowed":true}`)
	if got := bo.read("GET", general+"/messages", ""); strings.Count(got, "Ana allowed AI help in private channels.") != 1 {
		t.Error(got)
	}
	bo.expect("POST", thread+"/summary", bo.agreed(thread), 409, `"ai_private_channel"`) // allowed isn't on
	ana.expect("PUT", secret+"/ai-help", `{"kinds":[{"kind":"summaries","serviceId":"`+service+`","service":"Anthropic"}]}`, 404, "This channel doesn't exist.")

	for name, body := range map[string]string{
		"nothing":        `{"kinds":[]}`,
		"another name":   `{"kinds":[{"kind":"summaries","serviceId":"` + service + `","service":"OpenAI"}]}`,
		"another kind":   `{"kinds":[{"kind":"drafts","serviceId":"` + service + `","service":"Anthropic"}]}`,
		"one kind extra": `{"kinds":[{"kind":"summaries","serviceId":"` + service + `","service":"Anthropic"},{"kind":"drafts","serviceId":"` + service + `","service":"Anthropic"}]}`,
	} {
		if got := bo.read("PUT", secret+"/ai-help", body); !strings.HasPrefix(got, "409 ") || !strings.Contains(got, `"ai_service_changed"`) {
			t.Errorf("%s: %s", name, got)
		}
	}
	if asked := ana.asked(); len(asked) != 0 {
		t.Fatal(asked)
	}

	bo.turnOnHere(secret)
	bo.turnOnHere(secret)
	if got := bo.read("GET", secret+"/messages", ""); strings.Count(got, "Bo turned on AI help in this private channel.") != 1 || !strings.Contains(got, "go to Anthropic.") {
		t.Error(got)
	}
	bo.expect("GET", secret+"/ai-help", "", 200, `"on":true`)
	bo.summary(thread, "Anthropic")
	bo.expect("POST", secret+"/summary", `{"after":0,"agreed":`+bo.agreed(secret)+`}`, 200, "")

	bo.expect("DELETE", secret+"/ai-help", "", 204, "")
	bo.expect("DELETE", secret+"/ai-help", "", 204, "")
	if got := bo.read("GET", secret+"/messages", ""); strings.Count(got, "Bo turned off AI help in this private channel.") != 1 {
		t.Error(got)
	}
	bo.expect("POST", thread+"/summary", bo.agreed(thread), 409, `"ai_private_channel"`)
	bo.expect("POST", secret+"/summary", `{"after":0,"agreed":`+bo.agreed(secret)+`}`, 409, `"ai_private_channel"`)
	if asked := ana.asked(); len(asked) != 2 {
		t.Error(asked)
	}

	// A public channel has no switch of its own.
	bo.expect("GET", general+"/ai-help", "", 200, `"on":true`)
	bo.expect("PUT", general+"/ai-help", bo.seenHere(general), 400, "")
	bo.expect("DELETE", general+"/ai-help", "", 400, "")
}

// Whatever ends what the people in the channel agreed to also ends it there, for good.
func TestAnAgreementInAChannelEnds(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(ana *browser, acme, service string)
		drafts bool // whether drafts stay on
		says   string
	}{
		"private channels are left out, then allowed": {func(ana *browser, acme, _ string) {
			ana.expect("DELETE", acme+"/ai/private-channels", "", 204, "")
			ana.expect("PUT", acme+"/ai/private-channels", "", 204, "")
		}, false, "Ana left private channels out of AI help, so it's off here."},
		"summaries go off and on": {func(ana *browser, acme, service string) {
			ana.expect("DELETE", acme+"/ai/summaries", "", 204, "")
			ana.turnOnSummaries(acme, service)
		}, true, "Ana turned off AI summaries in the whole workspace, so also in this private channel."},
		"another company and back": {func(ana *browser, acme, service string) {
			ana.turnOnSummaries(acme, ana.connectAI(acme, "openai").Id)
			ana.turnOnSummaries(acme, service)
		}, true, "Ana chose another AI service for summaries. So they are off in this private channel until someone here turns them on again."},
		"the service is removed": {func(ana *browser, acme, service string) {
			ana.expect("DELETE", acme+"/ai/services/"+service, "", 204, "")
			service = ana.connectAI(acme, "anthropic").Id
			ana.turnOnSummaries(acme, service)
			ana.turnOnDrafts(acme, service)
		}, false, "Ana removed the AI service Anthropic. So summaries and ticket drafts are off in this private channel."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ana, bo, _, acme, secret, thread, project := secretInAcme(t)
			var now api.AIChosen
			if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", acme+"/ai/summaries", ""), "200 ")), &now); err != nil {
				t.Fatal(err)
			}
			tt.change(ana, acme, *now.ServiceId)
			if got := bo.read("GET", secret+"/messages", ""); strings.Count(got, tt.says) != 1 {
				t.Errorf("the channel doesn't say it once: %s", got)
			}
			bo.expect("POST", thread+"/summary", bo.agreed(thread), 409, `"ai_private_channel"`)
			ana.fake.Text = goodDraft
			want := `409 {"code":"ai_private_channel"`
			if tt.drafts {
				want = "200 "
			}
			if got := bo.read("POST", thread+"/draft", bo.wantsDraft(thread, project)); !strings.HasPrefix(got, want) {
				t.Errorf("the draft: %s", got)
			}
			bo.turnOnHere(secret)
			ana.fake.Text = goodSummary
			bo.summary(thread, "Anthropic")
		})
	}
}

// Something changes after the server read the private thread and before it's sent. Nothing goes out, and
// nothing is paid. As in TestALateChangeKeepsTheTextHere, the last look can come first on a busy computer.
func TestALateChangeKeepsAPrivateTextHere(t *testing.T) {
	t.Parallel()
	off := `409 {"code":"ai_private_channel"`
	gone := `404 {"code":"not_found"` // the channel, or its project
	for name, tt := range map[string]struct {
		change func(ana *browser, acme, secret, bo string)
		want   string
	}{
		"off in the channel": {func(ana *browser, _, secret, _ string) { ana.read("DELETE", secret+"/ai-help", "") }, off},
		"an owner ends it":   {func(ana *browser, acme, _, _ string) { ana.read("DELETE", acme+"/ai/private-channels", "") }, off},
		"Bo loses it":        {func(ana *browser, _, secret, bo string) { ana.read("DELETE", secret+"/members/"+bo, "") }, gone},
	} {
		for _, kind := range []string{"summary", "draft"} {
			t.Run(name+", "+kind, func(t *testing.T) {
				t.Parallel()
				try := func() (problem string) {
					ana, bo, _, acme, secret, thread, project := secretInAcme(t)
					bosID, body := ana.members(acme)["Bo"].Id, bo.agreed(thread)
					if kind == "draft" {
						body = bo.wantsDraft(thread, project)
					}
					var once atomic.Bool
					done := make(chan struct{})
					ana.fake.Before = func() {
						if !once.CompareAndSwap(false, true) {
							return
						}
						go func() { defer close(done); tt.change(ana, acme, secret, bosID) }()
						ana.somethingWaits(done)
					}
					got := bo.read("POST", thread+"/"+kind, body)
					<-done
					if !strings.HasPrefix(got, tt.want) {
						return got
					}
					if use := ana.use(acme, ""); len(ana.asked()) != 0 || use.Total.Cost != 0 || use.Total.Unsettled != 0 {
						return fmt.Sprintf("sent %s, and it costs %+v", ana.asked(), use.Total)
					}
					return ""
				}
				var problem string
				for range 3 {
					if problem = try(); problem == "" {
						return
					}
					t.Log(problem)
				}
				t.Error(problem)
			})
		}
	}
}

// Bo loses the channel while the AI reads. The answer is about it, so he doesn't get it.
func TestAPrivateAnswerStaysInside(t *testing.T) {
	t.Parallel()
	ana, bo, _, acme, secret, thread, _ := secretInAcme(t)
	bosID := ana.members(acme)["Bo"].Id
	ana.during(func() { ana.read("DELETE", secret+"/members/"+bosID, "") })
	bo.expect("POST", thread+"/summary", bo.agreed(thread), 404, "This channel doesn't exist.")
}

// Cy is an owner and not in the channel. Nothing that Cy can open changes when its people use AI help,
// apart from the use: that someone asked, when, and what it cost.
func TestOwnersLearnNothingFromAIHelp(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, secret, thread, project := secretInAcme(t)
	general := acme + "/channels/" + ana.newChannel(acme, `{"name":"open"}`).Id
	open := ana.createProject(acme, "OPEN", strings.TrimPrefix(general, acme+"/channels/"))
	page := cy.watch(acme, "")
	page.next()
	bosPage := bo.watch(acme, "")
	bosPage.next()

	places := []string{"/channels", "/ai/services", "/ai/summaries", "/ai/drafts", "/ai/private-channels", "/inbox", "/members", "/projects"}
	before := map[string]string{}
	for _, place := range places {
		before[place] = cy.read("GET", acme+place, "")
	}
	ana.expect("DELETE", secret+"/ai-help", "", 204, "")
	if got := bosPage.next(); got.Kind != api.MessageSent || !strings.Contains(describe(got), "Ana turned off AI help") {
		t.Errorf("Bo's page didn't show the notice: %+v", got)
	}
	heard := bosPage.next()
	for heard.Kind != api.ChannelsChanged && heard.MessageId == nil && heard.State != nil { // it counts as unread
		heard = bosPage.next()
	}
	if heard.Kind != api.ChannelsChanged || heard.ChannelId == nil {
		t.Errorf("Bo's page didn't hear it: %+v", heard)
	}
	bo.turnOnHere(secret)
	ana.expect("POST", general+"/messages", newMessage(30, "for all"), 201, "")
	if got := page.next(); describe(got) != "message_sent 30 for all" {
		t.Errorf("Cy's page heard of the switch: %+v", got)
	}
	bo.summary(thread, "Anthropic")
	ana.fake.Text = goodDraft
	bo.expect("POST", thread+"/draft", bo.wantsDraft(thread, project), 200, "Fix the crash")
	// A ticket from the private thread can't go where others see it, so a draft for one can't either.
	bo.expect("POST", thread+"/draft", bo.wantsDraft(thread, open), 409, "")

	for _, place := range places {
		if got := cy.read("GET", acme+place, ""); got != before[place] {
			t.Errorf("%s changed: %s, before: %s", place, got, before[place])
		}
	}
	missing := acme + "/channels/" + unknownID
	seen := bo.seenHere(secret)
	for _, try := range [][3]string{
		{"GET", "/ai-help", ""}, {"PUT", "/ai-help", seen}, {"DELETE", "/ai-help", ""},
		{"POST", "/summary", `{"after":0,"agreed":` + cy.agreed(secret) + `}`},
		{"POST", "/messages/" + messageID(11) + "/summary", cy.agreed(secret)},
		{"POST", "/messages/" + messageID(11) + "/draft", cy.wantsDraft(secret, project)},
	} {
		got, unknown := cy.read(try[0], secret+try[1], try[2]), cy.read(try[0], missing+try[1], try[2])
		if !strings.HasPrefix(got, "404 ") || got != unknown {
			t.Errorf("%s %s: %s, but for one that doesn't exist: %s", try[0], try[1], got, unknown)
		}
	}
	for _, words := range []string{"hidden", "Anthropic", "turned on", "Fix"} {
		cy.expect("POST", acme+"/search/messages", `{"words":"`+words+`"}`, 200, `"results":[]`)
		cy.expect("POST", acme+"/search/tickets", `{"words":"`+words+`"}`, 200, `"tickets":[]`)
	}
	use := cy.read("GET", acme+"/ai/use", "")
	for _, part := range []string{"secret", "hidden", "SEC", "Fix the crash", strings.TrimPrefix(secret, acme+"/channels/"), project, messageID(11)} {
		if strings.Contains(use, part) {
			t.Errorf("the use shows %q: %s", part, use)
		}
	}
	// Live, Cy's page hears that the use changed, as for every request, and nothing else.
	ana.expect("POST", general+"/messages", newMessage(31, "for all"), 201, "")
	got := page.next()
	for ; got.Kind == api.AiChanged; got = page.next() {
		if got.ChannelId != nil || got.MessageId != nil {
			t.Errorf("%+v", got)
		}
	}
	if describe(got) != "message_sent 31 for all" {
		t.Errorf("%+v", got)
	}
}

// Cy ends AI help in a channel that Cy can't see. The people there read who did it, and Cy learns nothing.
func TestAnOwnerOutsideEndsAIHelp(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, secret, _, _ := secretInAcme(t)
	page := cy.watch(acme, "")
	page.next()
	places := []string{"/channels", "/inbox", "/ai/use", "/projects"}
	before := map[string]string{}
	for _, place := range places {
		before[place] = cy.read("GET", acme+place, "")
	}
	cy.expect("DELETE", acme+"/ai/private-channels", "", 204, "")
	if got := bo.read("GET", secret+"/messages", ""); strings.Count(got, "Cy left private channels out of AI help") != 1 {
		t.Error(got)
	}
	general := acme + "/channels/" + ana.newChannel(acme, `{"name":"open"}`).Id
	ana.expect("POST", general+"/messages", newMessage(30, "for all"), 201, "")
	got := page.next()
	for ; got.Kind == api.AiChanged || got.Kind == api.ChannelsChanged; got = page.next() {
		if got.MessageId != nil || got.ChannelId != nil && strings.HasSuffix(secret, *got.ChannelId) {
			t.Errorf("Cy's page heard of the channel: %+v", got)
		}
	}
	if describe(got) != "message_sent 30 for all" {
		t.Errorf("Cy's page heard of the notice: %+v", got)
	}
	for _, place := range places[1:] {
		if got := cy.read("GET", acme+place, ""); got != before[place] {
			t.Errorf("%s changed: %s, before: %s", place, got, before[place])
		}
	}
	cy.expect("GET", secret+"/messages", "", 404, "")
	cy.expect("POST", acme+"/search/messages", `{"words":"left private"}`, 200, `"results":[]`)
}

// Nothing from a conversation goes out, whatever is allowed.
func TestDirectMessagesStayOut(t *testing.T) {
	t.Parallel()
	ana, _, _, acme, secret, _, project := secretInAcme(t)
	talk := ana.talkTo(acme, ana.members(acme)["Bo"].Id)
	ana.expect("POST", talk+"/messages", newMessage(41, "between us"), 201, "")
	thread := talk + "/messages/" + messageID(41)
	ana.expect("POST", thread+"/replies", newMessage(42, "between us"), 201, "")
	ana.expect("PUT", talk+"/ai-help", ana.seenHere(secret), 409, `"direct_message"`)
	ana.expect("POST", thread+"/summary", ana.agreed(thread), 409, `"direct_message"`)
	ana.expect("POST", talk+"/summary", `{"after":0,"agreed":`+ana.agreed(talk)+`}`, 409, `"direct_message"`)
	ana.expect("POST", thread+"/draft", ana.wantsDraft(thread, project), 409, `"direct_message"`)
	if asked := ana.asked(); len(asked) != 0 {
		t.Error(asked)
	}
}

// Everything that touches the agreement of a channel, at once. Nobody may wait forever, and whatever wins,
// no line is left that the workspace's switch or service doesn't cover.
func TestPrivateSwitchesAtOnce(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, secret, thread, _ := secretInAcme(t)
	var chosen api.AIChosen
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", acme+"/ai/summaries", ""), "200 ")), &chosen); err != nil {
		t.Fatal(err)
	}
	other := ana.connectAI(acme, "openai").Id
	seen, agreed := ana.seenHere(secret), bo.agreed(thread)
	var all sync.WaitGroup
	for name, do := range map[string]func(n int) string{
		"allow": func(n int) string { return cy.read([]string{"PUT", "DELETE"}[n%2], acme+"/ai/private-channels", "") },
		"on":    func(int) string { return ana.read("PUT", secret+"/ai-help", seen) },
		"off":   func(int) string { return bo.read("DELETE", secret+"/ai-help", "") },
		"service": func(n int) string {
			return cy.read("PUT", acme+"/ai/summaries", `{"serviceId":"`+[]string{other, *chosen.ServiceId}[n%2]+`","model":"small"}`)
		},
		"ask":   func(int) string { return bo.read("POST", thread+"/summary", agreed) },
		"write": func(n int) string { return ana.read("POST", secret+"/messages", newMessage(1000+n, "x")) },
	} {
		all.Go(func() {
			for start, n := time.Now(), 0; time.Since(start) < 5*time.Second; n++ {
				if got := do(n); strings.Contains(got, "server_error") {
					t.Errorf("%s: %s", name, got)
					return
				}
			}
		})
	}
	all.Wait()
	var wrong int
	if err := ana.pool.QueryRow(t.Context(), `SELECT count(*) FROM ai_channels AS c WHERE NOT EXISTS (SELECT 1 FROM ai_limits AS l WHERE l.workspace_id = c.workspace_id AND private_channels)
		OR NOT EXISTS (SELECT 1 FROM ai_uses AS u WHERE u.workspace_id = c.workspace_id AND u.kind = c.kind AND u.service_id = c.service_id)`).Scan(&wrong); err != nil || wrong != 0 {
		t.Errorf("%d lines are left over, %v", wrong, err)
	}
}
