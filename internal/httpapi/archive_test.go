package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"workbench/internal/agents"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/runs"
	"workbench/internal/skills"
)

func TestArchiveRefusals(t *testing.T) {
	for _, tc := range []struct {
		name        string
		write       func(http.ResponseWriter, error)
		err         error
		code, words string
	}{
		{"channel", writeProblem, channels.ErrArchived, "channel_archived", "This channel is archived. Anyone who can see it can restore it."},
		{"project", writeProjectProblem, channels.ErrArchived, "channel_archived", "The project's home channel is archived. Anyone who can see it can restore it."},
		{"ticket", writeTicketProblem, channels.ErrArchived, "channel_archived", "The project's home channel is archived. Anyone who can see it can restore it."},
		{"comment", writeCommentProblem, channels.ErrArchived, "channel_archived", "The project's home channel is archived. Anyone who can see it can restore it."},
		{"agent", writeProblem, agents.ErrArchived, "agent_archived", "This agent is archived. Its owner can restore it."},
		{"assignment", writeTicketProblem, runs.ErrAgentArchived, "agent_archived", "This agent is archived. Its owner can restore it."},
		{"skill", writeProblem, skills.ErrArchived, "skill_archived", "This skill is archived. Any workspace member can restore it."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			tc.write(w, tc.err)
			if w.Code != 409 || !strings.Contains(w.Body.String(), tc.code) || !strings.Contains(w.Body.String(), tc.words) {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
}

// A project follows its home channel (features 6). There is no separate project archive.
// Each check runs twice, first archived, then restored. Unspecified means features.md
// makes no archive promise. Where there is existing behaviour we still check it.
func TestArchiveMatrix(t *testing.T) {
	for _, name := range []string{"channel", "project", "agent", "skill"} {
		t.Run(name, func(t *testing.T) { checkArchive(t, name) })
	}
}

func checkArchive(t *testing.T, name string) {
	type check = func(archived bool)
	// A marker for observations where features.md gives no archive rule.
	type unspecified check

	var queue *runs.Service
	ana, bo, w, _ := twoInAcmeWith(t, time.Minute, func(s *server) { queue = s.runs })
	home := ana.createChannel(w, "shop")
	channel := w + "/channels/" + home
	bo.expect("PUT", channel+"/membership", "", 200, "")
	bo.expect("PUT", channel+"/notify", `{"notify":"muted"}`, 200, `"notify":"muted"`)
	boID := ana.members(w)["Bo"].Id
	ana.expect("POST", channel+"/messages", newMessage(1, "Bluebird <@person:"+boID+">"), 201, "")
	projectID := ana.createProject(w, "APP", home)
	project := w + "/projects/" + projectID
	laptop := bo.connected(w)
	agentID := bo.newAgent(w, "Claude", laptop.id).Id
	agent := w + "/agents/" + agentID
	bo.expect("PUT", agent+"/default", "", 204, "")
	skillID := ana.newSkill(w, "tests").Id
	skill := w + "/skills/" + skillID
	given := agent + "/skills/" + skillID
	bo.expect("PUT", given, `{"version":1}`, 200, `"accepted":1`)
	laptop.expect("PUT", runnerFolders, strings.Replace(folderList(approvalOne, projectID, "shop"), `"name"`, `"answers":true,"name"`, 1), 200, "")
	ticket := func(title string) string {
		return w + "/tickets/" + ana.createTicket(project, `{"id":"`+newID()+`","title":"`+title+`","status":"backlog"}`).Id
	}
	mine, assigned := ticket("Checkout"), ticket("Receipt")
	ana.expect("PATCH", mine, `{"assigneeId":"`+boID+`"}`, 200, "")
	bo.expect("PATCH", assigned, `{"agentId":"`+agentID+`"}`, 200, "")
	ana.expect("POST", mine+"/links", `{"kind":"blocks","ticketId":"`+strings.TrimPrefix(assigned, w+"/tickets/")+`"}`, 200, "")

	start := func(title string) string {
		path := ticket(title)
		bo.expect("PATCH", path, `{"agentId":"`+agentID+`"}`, 200, "")
		bo.expect("PATCH", path, `{"status":"todo"`+bo.yes(path)+`}`, 200, "")
		return path
	}
	working := start("First run")
	laptop.expect("POST", "/api/v1/runner/claims", `{"question":{"start":1,"count":1},"claim":"`+newID()+`","projects":["`+projectID+`"],"places":1}`, 200, bo.runs(working)[0].Id)
	waiting := start("Next run")
	get := func(path string) string {
		t.Helper()
		got := bo.read("GET", path, "")
		if !strings.HasPrefix(got, "200 ") {
			t.Fatal(path, got)
		}
		return got
	}
	snapshot := func() []string {
		var out []string
		for _, path := range []string{"/channels", "/projects", "/agents", "/skills", "/my-tickets"} {
			out = append(out, get(w+path))
		}
		for _, path := range []string{mine, assigned, mine + "/links", skill, skill + "/versions/2", agent + "/skills", channel + "/agents"} {
			out = append(out, get(path))
		}
		return out
	}
	before := snapshot()
	// The list data drives the menu and the pickers. projects.spec.ts checks the rendered menu.
	channelMenu := func(archived bool) {
		for _, ch := range decode[api.ChannelList](t, get(w+"/channels")).Channels {
			if ch.Id == home && ch.Joined && ch.Archived == archived {
				return
			}
		}
		t.Errorf("missing joined channel, archived=%t", archived)
	}
	projectMenu := func(archived bool) {
		channelMenu(archived)
		bo.expect("GET", w+"/projects", "", 200, `"homeChannelId":"`+home+`"`)
	}
	agentMenu := func(archived bool) {
		list := bo.agents(w)
		if len(list) != 1 || list[0].Id != agentID || list[0].Archived != archived {
			t.Errorf("agents: %+v", list)
		}
	}
	skillMenu := func(archived bool) {
		list := decode[api.SkillList](t, get(w+"/skills")).Skills
		if len(list) != 1 || list[0].Id != skillID || list[0].Archived != archived {
			t.Errorf("skills: %+v", list)
		}
	}
	offers := func(archived bool) {
		if strings.Contains(get(channel+"/agents"), agentID) == archived {
			t.Errorf("wrong agents offered, archived=%t", archived)
		}
	}
	searchMessages := func(bool) { bo.expect("POST", w+"/search/messages", `{"words":"Bluebird"}`, 200, messageID(1)) }
	searchTickets := func(bool) { bo.expect("POST", w+"/search/tickets", `{"words":"Checkout"}`, 200, "Checkout") }
	mention := func(bool) { bo.expect("GET", channel+"/messages", "", 200, `"mentions":[{"id":"`+boID+`"`) }
	links := func(bool) { bo.expect("GET", mine+"/links", "", 200, strings.TrimPrefix(assigned, w+"/tickets/")) }
	inbox := func(bool) { bo.expect("GET", w+"/inbox", "", 200, messageID(1)) }
	myWork := func(archived bool) {
		if strings.Contains(get(w+"/my-tickets"), "Checkout") == archived {
			t.Errorf("wrong My work, archived=%t", archived)
		}
	}
	readOnly := func(archived bool) {
		bo.expect("GET", mine, "", 200, "Checkout")
		if archived {
			bo.expect("POST", channel+"/messages", newMessage(9, "Blocked"), 409, "channel_archived")
			bo.expect("PATCH", mine, `{"title":"Other"}`, 409, "channel_archived")
			bo.expect("PATCH", project, `{"name":"Other"}`, 409, "channel_archived")
		} else {
			bo.expect("PATCH", mine, `{"title":"Checkout"}`, 200, "Checkout")
		}
	}
	keepsTicket := func(archived bool) {
		got := decode[api.Ticket](t, get(assigned))
		if got.Assignee == nil || got.Assignee.Id != agentID || (got.Assignee.Left != nil && *got.Assignee.Left) != archived {
			t.Errorf("wrong assignee %+v", got.Assignee)
		}
	}
	keepsSkill := func(bool) { bo.expect("GET", agent+"/skills", "", 200, `"accepted":1`) }
	giveSkill := func(archived bool) {
		if archived {
			bo.expect("PUT", given, `{"version":2}`, 409, "skill_archived")
		} else {
			bo.expect("PUT", given, `{"version":1}`, 200, `"accepted":1`)
		}
	}
	notify := func(archived bool) {
		if archived {
			bo.expect("PUT", channel+"/notify", `{"notify":"all"}`, 409, "channel_archived")
		} else {
			bo.expect("PUT", channel+"/notify", `{"notify":"muted"}`, 200, `"notify":"muted"`)
		}
	}
	export := func(bool) {
		files := ana.export(w)
		if !strings.Contains(files["channels/shop.json"], "Bluebird @Bo") ||
			!strings.Contains(files["tickets/APP.json"], "Checkout") || !strings.Contains(files["tickets/APP.json"], agentID) {
			t.Error("missing public data in export")
		}
	}
	var page *livePage
	news := func(kind api.LiveUpdateKind) check { return func(bool) { page.wantKind(kind) } }
	suggestion := func(archived bool) {
		want := agentID
		if archived {
			want = ""
		}
		if got := bo.defaultAgent(w); got != want {
			t.Errorf("default agent %q, want %q", got, want)
		}
	}
	runsAfter := func(reason string) check {
		return func(bool) {
			if err := queue.Check(t.Context()); err != nil {
				t.Fatal(err)
			}
			work, wait := bo.runs(working)[0], bo.runs(waiting)[0]
			want := api.AgentRunState("stopped")
			if reason == "" {
				want = "waiting"
			}
			if wait.State != want || work.State != "working" || work.Stopping != (reason != "") || work.Reason != reason || wait.Reason != reason {
				t.Errorf("waiting %s %q, working %s %q stopping=%t", wait.State, wait.Reason, work.State, work.Reason, work.Stopping)
			}
		}
	}
	// For subjects with no archive rule, check the related data that should survive.
	stillAssigned := func(bool) { keepsTicket(false) }
	stillMine := func(bool) { myWork(false) }
	stillSuggested := func(bool) { suggestion(false) }
	preferences := func(bool) {
		for _, ch := range decode[api.ChannelList](t, get(w+"/channels")).Channels {
			if ch.Id == home && ch.Notify == "muted" {
				return
			}
		}
		t.Error("shop lost its notification setting")
	}
	leftOpen := func(archived bool) {
		got := ana.read("GET", w+"/my-tickets?left="+boID, "")
		if !strings.HasPrefix(got, "200 ") || strings.Contains(got, "Receipt") != archived {
			t.Errorf("owner's list: %s", got)
		}
		stillMine(archived)
	}
	rows := map[string]struct {
		path string

		menu, choices, search, linksAndMentions       check
		inbox, myWork, openTickets, waitingAndWorking check
		suggestions, notifications, export, live      check
	}{
		"channel": {channel,
			unspecified(channelMenu), unspecified(offers), searchMessages, mention,
			unspecified(inbox), myWork, readOnly, runsAfter(runs.ProjectArchived),
			unspecified(stillSuggested), notify, export, unspecified(news(api.ChannelsChanged)),
		},
		"project": {channel,
			unspecified(projectMenu), unspecified(offers), searchTickets, links,
			unspecified(inbox), myWork, readOnly, runsAfter(runs.ProjectArchived),
			unspecified(stillSuggested), unspecified(preferences), export, unspecified(news(api.ChannelsChanged)),
		},
		"agent": {agent,
			unspecified(agentMenu), offers, unspecified(searchTickets), unspecified(keepsSkill),
			unspecified(inbox), unspecified(leftOpen), keepsTicket, unspecified(runsAfter(runs.AgentArchived)),
			unspecified(suggestion), unspecified(preferences), unspecified(export), unspecified(news(api.AgentsChanged)),
		},
		"skill": {skill,
			unspecified(skillMenu), unspecified(giveSkill), unspecified(searchTickets), unspecified(keepsSkill),
			unspecified(inbox), unspecified(stillMine), unspecified(stillAssigned), unspecified(runsAfter("")),
			unspecified(stillSuggested), unspecified(preferences), unspecified(export), unspecified(news(api.SkillsChanged)),
		},
	}
	row := rows[name]
	path := row.path + "/archive"
	bo.expect("DELETE", path, "", 200, `"archived":false`)
	for _, archived := range []bool{true, false} {
		t.Logf("%s archived=%t", name, archived)
		page = ana.watch(w, "")
		page.wantKind(api.Ready)
		if archived {
			bo.expect("PUT", path, "", 200, `"archived":true`)
		} else {
			bo.expect("DELETE", path, "", 200, `"archived":false`)
		}
		row.live(archived)
		page.conn.CloseNow()
		if archived {
			bo.expect("PUT", path, "", 200, `"archived":true`)
		}
		for _, c := range []check{row.menu, row.choices, row.search, row.linksAndMentions, row.inbox, row.myWork, row.openTickets, row.suggestions, row.notifications, row.export, row.waitingAndWorking} {
			c(archived)
		}
	}
	for i, after := range snapshot() {
		if before[i] != after {
			t.Errorf("%s did not restore %s, got %s", name, before[i], after)
		}
	}
}

func TestArchiveWithAnotherWriter(t *testing.T) {
	ana, bo, w, _ := twoInAcme(t)
	channel := w + "/channels/" + ana.createChannel(w, "shop")
	bo.expect("PUT", channel+"/membership", "", 200, "")
	archive := channel + "/archive"
	// Both members can put the same channel away. Both must see the same result.
	race := func(method, path, body string) string {
		t.Helper()
		type result struct {
			answer string
			err    error
		}
		done := make(chan result, 1)
		go func() {
			answer, err := bo.try(method, path, body)
			done <- result{answer, err}
		}()
		answer, err := ana.try("PUT", archive, "")
		other := <-done
		if err != nil || other.err != nil || !strings.HasPrefix(answer, "200 ") || !strings.Contains(answer, `"archived":true`) {
			t.Fatalf("archive: %s %v, concurrent request: %v", answer, err, other.err)
		}
		return other.answer
	}
	if got := race("PUT", archive, ""); !strings.HasPrefix(got, "200 ") || !strings.Contains(got, `"archived":true`) {
		t.Fatal(got)
	}
	bo.expect("DELETE", archive, "", 200, `"archived":false`)
	// The post either came first and survives, or was refused and never appears.
	got := race("POST", channel+"/messages", newMessage(1, "Last delivery"))
	sent := strings.HasPrefix(got, "201 ")
	if !sent && !(strings.HasPrefix(got, "409 ") && strings.Contains(got, "channel_archived")) {
		t.Fatal(got)
	}
	for _, restore := range []bool{false, true} {
		if restore {
			ana.expect("DELETE", archive, "", 200, `"archived":false`)
		}
		list := ana.read("GET", channel+"/messages", "")
		if !strings.HasPrefix(list, "200 ") || strings.Contains(list, messageID(1)) != sent {
			t.Errorf("post %s, list %s", got, list)
		}
	}
	bo.expect("POST", channel+"/messages", newMessage(2, "Next delivery"), 201, "Next delivery")
}
