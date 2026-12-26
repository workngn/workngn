package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/inbox"
)

// Ana and Bo take turns causing and receiving the news. Cy can see the
// private channel and Dee can't, even when Dee owns the workspace.
type audience struct {
	ana, bo, cy, dee   *browser
	workspace, channel string
	people             map[string]api.Person
}

func fourReaders(ana, bo *browser, workspace string) audience {
	join := func(name string) *browser {
		b := ana.another()
		details := strings.NewReplacer("Bo", name, "bo@example.com", strings.ToLower(name)+"@example.com").Replace(boDetails)
		b.expect("POST", "/api/v1/accounts", `{`+details+`,"invitation":"`+ana.invite(workspace).Code+`"}`, 201, "")
		return b
	}
	cy, dee := join("Cy"), join("Dee")
	people := ana.members(workspace)
	channel := ana.privateChannel(workspace, "inside")
	for _, name := range []string{"Bo", "Cy"} {
		ana.expect("PUT", channel+"/members/"+people[name].Id, "", 204, "")
	}
	return audience{ana, bo, cy, dee, workspace, channel, people}
}

// Check the list and the separate number sent to the sidebar.
func (a audience) check(kind string, recipients ...*browser) api.InboxItem {
	var first api.InboxItem
	t := a.ana.t
	t.Helper()
	for name, b := range map[string]*browser{"Ana": a.ana, "Bo": a.bo, "Cy": a.cy, "Dee": a.dee} {
		want := 0
		if slices.Contains(recipients, b) {
			want = 1
		}
		open, _, err := inbox.Summary(t.Context(), b.pool, strings.TrimPrefix(a.workspace, "/api/v1/workspaces/"), a.people[name].Id)
		if err != nil || open != want {
			t.Errorf("%s: count %d, want %d (%v)", name, open, want, err)
		}
		if kind == "member_left" && b == a.bo {
			b.expect("GET", a.workspace+"/inbox", "", 404, "")
			continue
		}
		page := b.inbox(a.workspace)
		if page.Earlier || len(page.Items) != want || want == 1 && (page.Items[0].Kind != kind || page.Items[0].Group != nil) {
			t.Errorf("%s: got %+v, want %d of %s", name, page, want, kind)
		} else if want == 1 && b == recipients[0] {
			first = page.Items[0]
		}
	}
	return first
}

func (a audience) project() string {
	return a.ana.createProject(a.workspace, "APP", strings.TrimPrefix(a.channel, a.workspace+"/channels/"))
}

func (a audience) ticket() string {
	return a.workspace + "/tickets/" + a.ana.createTicket(a.workspace+"/projects/"+a.project(), `{"id":"`+newID()+`","title":"Login fails"}`).Id
}

func (a audience) agent() *callers {
	laptop := a.bo.connected(a.workspace)
	id := a.bo.newAgent(a.workspace, "Claude", laptop.id).Id
	return &callers{ana: a.ana, bo: a.bo, acme: a.workspace, laptop: laptop, claude: id, project: a.project()}
}

func (a audience) share(c *callers, name string, b *browser) {
	a.bo.expect("PUT", a.workspace+"/agents/"+c.claude+"/users/"+a.people[name].Id, "", 200, "")
	items := b.inbox(a.workspace).Items
	if len(items) != 1 || items[0].Kind != "agent_sharing" {
		b.t.Fatal("expected a sharing item before the event")
	}
	b.expect("PUT", a.workspace+"/inbox/"+items[0].Id+"/done", "", 204, "")
}

// Each case has the number of its line in the table of docs/features.md, section 5. The page decides about
// notifications, see web/src/whoIsTold.test.ts. So one line is enough to show that pausing them keeps the inbox.
func TestWhoIsTold(t *testing.T) {
	t.Parallel()
	row := func(name string, event func(a audience)) {
		t.Run(name, func(t *testing.T) {
			ana, bo, w, _ := twoInAcme(t)
			event(fourReaders(ana, bo, w))
		})
	}
	for _, choice := range []string{"mentions", "all", "muted"} {
		channel := func(name string, event func(a audience)) {
			row(name+"/"+choice, func(a audience) {
				a.bo.expect("PUT", a.channel+"/notify", `{"notify":"`+choice+`"}`, 200, "")
				event(a)
			})
		}
		channel("01 named mention", func(a audience) {
			text := ""
			for _, name := range []string{"Ana", "Bo", "Dee"} {
				text += "<@person:" + a.people[name].Id + "> "
			}
			a.ana.expect("POST", a.channel+"/messages", newMessage(1, text), 201, "")
			a.check("mention", a.bo)
		})
		channel("01 @channel", func(a audience) {
			a.ana.expect("POST", a.channel+"/messages", newMessage(1, "<@channel>"), 201, "")
			if choice == "muted" {
				a.check("mention", a.cy)
			} else {
				a.check("mention", a.bo, a.cy)
			}
		})
		channel("04 channel reply", func(a audience) {
			a.bo.expect("POST", a.channel+"/messages", newMessage(1, "Start"), 201, "")
			thread := a.channel + "/messages/" + messageID(1)
			a.ana.expect("POST", thread+"/replies", newMessage(2, "Reply"), 201, "")
			a.check("reply", a.bo)
			a.bo.expect("PUT", thread+"/read", `{"upTo":1000}`, 204, "")
			a.bo.expect("DELETE", thread+"/following", "", 204, "")
			a.ana.expect("POST", thread+"/replies", newMessage(3, "Again"), 201, "")
			a.check("reply")
		})
		row("04 agent answer/"+choice, func(a audience) {
			a.ana.expect("PUT", a.channel+"/notify", `{"notify":"`+choice+`"}`, 200, "")
			c := a.agent()
			a.share(c, "Ana", a.ana)
			folders := strings.Replace(folderList(approvalOne, c.project, "app"), `"name"`, `"answers":true,"name"`, 1)
			c.laptop.expect("PUT", runnerFolders, folders, 200, "")
			ask := fmt.Sprintf(`{"id":%q,"text":"<@agent:%s> where?","ask":{"agentId":%q,"projectId":%q,"computerId":%q}}`, messageID(1), c.claude, c.claude, c.project, c.laptop.id)
			a.ana.expect("POST", a.channel+"/messages", ask, 201, "")
			a.cy.expect("PUT", a.channel+"/notify", `{"notify":"`+choice+`"}`, 200, "")
			a.cy.expect("PUT", a.channel+"/messages/"+messageID(1)+"/following", "", 204, "")
			var taken api.TakenQuestion
			got := c.laptop.read("POST", "/api/v1/runner/answers/take", `{"projects":["`+c.project+`"]}`)
			if err := json.Unmarshal([]byte(strings.TrimPrefix(got, "200 ")), &taken); err != nil || taken.Answer == nil {
				a.ana.t.Fatal("no question", err)
			}
			c.laptop.expect("POST", "/api/v1/runner/answers/"+taken.Answer.Id+"/end", `{"state":"answered","reason":"","text":"Here","cut":false,"branch":"main","commit":"3f2a91c","cost":0,"costKnown":true,"seconds":1}`, 204, "")
			a.check("reply", a.ana)
		})
		channel("16 other channel message", func(a audience) {
			a.ana.expect("POST", a.channel+"/messages", newMessage(1, "News"), 201, "")
			if choice == "all" {
				a.check("message", a.bo)
			} else {
				a.check("message")
			}
		})
	}
	row("02 direct message", func(a audience) {
		talk := a.ana.talkTo(a.workspace, a.people["Bo"].Id, a.people["Cy"].Id)
		a.ana.expect("POST", talk+"/messages", newMessage(1, "Hello"), 201, "")
		a.check("direct", a.bo, a.cy)
	})
	row("03 conversation reply", func(a audience) {
		talk := a.ana.talkTo(a.workspace, a.people["Bo"].Id, a.people["Cy"].Id)
		a.ana.expect("POST", talk+"/messages", newMessage(1, "Start"), 201, "")
		for _, b := range []*browser{a.bo, a.cy} {
			b.expect("PUT", talk+"/read", `{"upTo":1000}`, 204, "")
		}
		thread := talk + "/messages/" + messageID(1)
		a.ana.expect("POST", thread+"/replies", newMessage(2, "Reply"), 201, "")
		a.check("reply", a.bo, a.cy)
		a.bo.expect("PUT", thread+"/read", `{"upTo":1000}`, 204, "")
		a.cy.expect("PUT", thread+"/read", `{"upTo":1000}`, 204, "")
		a.bo.expect("DELETE", thread+"/following", "", 204, "")
		a.ana.expect("POST", thread+"/replies", newMessage(3, "Again"), 201, "")
		a.check("reply", a.cy)
	})
	row("05 assignment", func(a audience) {
		ticket := a.ticket()
		a.ana.expect("PATCH", ticket, `{"assigneeId":"`+a.people["Bo"].Id+`"}`, 200, "")
		a.check("ticket_assigned", a.bo)
		a.ana.expect("PATCH", ticket, `{"assigneeId":"`+a.people["Ana"].Id+`"}`, 200, "")
		a.check("ticket_assigned")
	})
	for _, status := range []string{"done", "cancelled"} {
		row("06 ticket "+status, func(a audience) {
			a.bo.expect("PATCH", a.ticket(), `{"status":"`+status+`"}`, 200, "")
			a.check("ticket_finished", a.ana)
		})
	}
	run := func(name string, event func(a audience, c *callers)) {
		row(name, func(a audience) {
			c := a.agent()
			a.share(c, "Ana", a.ana)
			c.starts(a.ana)
			c.laptop.expect("POST", c.path("/confirm"), "", 204, "")
			event(a, c)
		})
	}
	const result = `{"state":"finished","reason":"","detail":"","version":"","model":"","cost":0,"costKnown":true}`
	run("07 agent question, notifications paused", func(a audience, c *callers) {
		a.ana.expect("PUT", a.workspace+"/notifications", `{"off":false,"hideText":false,"pausedUntil":"2099-01-01T00:00:00Z"}`, 204, "")
		c.laptop.expect("POST", c.path("/pause"), `{"question":{"text":"Which?","choices":["Old","New"]},"result":`+result+`}`, 204, "")
		a.check("run_asks", a.ana)
	})
	run("08 command approval", func(a audience, c *callers) {
		c.laptop.expect("POST", c.path("/pause"), `{"question":{"kind":"command","text":"pwd","reason":"Check folder","choices":[]},"result":`+result+`}`, 204, "")
		a.check("run_asks", a.bo)
	})
	for _, state := range []string{"finished", "failed", "interrupted"} {
		run("09 run "+state, func(a audience, c *callers) {
			c.laptop.expect("POST", c.path("/end"), strings.Replace(result, "finished", state, 1), 204, "")
			a.check("run_ended", a.ana)
		})
	}
	for _, why := range []string{"time-limit", "person", "self"} {
		run("10 stop "+why, func(a audience, c *callers) {
			reason := why
			if why != "time-limit" {
				by := a.bo
				if why == "self" {
					by = a.ana
				}
				by.expect("POST", a.workspace+"/runs/"+c.run+"/stop", "", 204, "")
				reason = "person"
			}
			end := strings.Replace(result, `"finished","reason":""`, `"stopped","reason":"`+reason+`"`, 1)
			c.laptop.expect("POST", c.path("/end"), end, 204, "")
			if why == "self" {
				a.check("run_ended")
			} else {
				a.check("run_ended", a.ana)
			}
		})
	}
	run("11 accepted files", func(a audience, c *callers) {
		work := `,"work":{"folder":"APP-1-1","branch":"agent/APP-1-1","commit":"abc","saved":true,"files":1,"hidden":0,"leftOut":[],"hooks":[],"unclear":[]}}`
		c.laptop.expect("POST", c.path("/end"), strings.TrimSuffix(result, "}")+work, 204, "")
		a.ana.expect("POST", a.workspace+"/runs/"+c.run+"/accept", `{"commit":"abc"}`, 204, "")
		a.check("run_accepted", a.bo)
	})
	row("12 private channel removal", func(a audience) {
		a.ana.expect("DELETE", a.channel+"/members/"+a.people["Bo"].Id, "", 204, "")
		a.check("channel_removed", a.bo)
	})
	row("13 sharing and taking back", func(a audience) {
		c := a.agent()
		a.share(c, "Cy", a.cy)
		path := a.workspace + "/agents/" + c.claude + "/users/" + a.people["Ana"].Id
		a.bo.expect("PUT", path, "", 200, "")
		first := a.check("agent_sharing", a.ana)
		a.bo.expect("DELETE", path, "", 200, "")
		last := a.check("agent_sharing", a.ana)
		if last.Id == first.Id {
			a.ana.t.Error("the old sharing item stayed")
		}
	})
	row("14 departure with open ticket", func(a audience) {
		a.ana.expect("PATCH", a.workspace+"/members/"+a.people["Dee"].Id, `{"role":"owner"}`, 200, "")
		a.ana.expect("PATCH", a.ticket(), `{"assigneeId":"`+a.people["Bo"].Id+`"}`, 200, "")
		a.bo.expect("DELETE", a.workspace+"/members/"+a.people["Bo"].Id, "", 204, "")
		item := a.check("member_left", a.ana)
		if item.About == nil || *item.About != a.people["Bo"].Id {
			a.ana.t.Error("the item should identify the member who left")
		}
	})
	t.Run("15 AI service", func(t *testing.T) {
		ana, bo, w, first := threadInAcme(t, "anthropic")
		a := fourReaders(ana, bo, w)
		ana.expect("PATCH", w+"/members/"+a.people["Cy"].Id, `{"role":"owner"}`, 200, "")
		ana.expect("PUT", first+"/read", `{"upTo":1000}`, 204, "")
		ana.fake.Reply = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }
		bo.expect("POST", first+"/summary", bo.agreed(first), 409, "ai_no_summary")
		a.check("ai_needs_owner", ana, a.cy)
	})
	t.Run("15 connected tool", func(t *testing.T) {
		c := newCallers(t)
		a := fourReaders(c.ana, c.bo, c.acme)
		a.ana.expect("PATCH", a.workspace+"/members/"+a.people["Cy"].Id, `{"role":"owner"}`, 200, "")
		c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
		c.starts(c.bo)
		c.opens(`"state":"ready"`)
		c.ana.tool.Key = "revoked"
		c.calls(1, "list_errors", "until an owner of the workspace puts it right")
		a.check("tool_needs_owner", c.ana, a.cy)
	})
}
