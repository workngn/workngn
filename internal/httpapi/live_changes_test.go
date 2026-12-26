package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"workbench/internal/api"
	"workbench/internal/connectedtest"
)

func TestEveryWorkspaceChange(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	quiet := map[string]string{
		"setAgentTool":        "Only the agent owner sees tool choices.",
		"limitAgentTool":      "Only the agent owner sees tool limits.",
		"deleteWorkspace":     "All connections close when membership ends.",
		"restoreWorkspace":    "No open connection survives deletion.",
		"decideExample":       "Only the creator sees the example.",
		"removeExample":       "Only the creator sees the example.",
		"chooseChannelNotify": "Personal notification preference.",
		"followThread":        "Personal subscription.",
		"unfollowThread":      "Personal subscription.",
		"uploadFile":          "Private until attached to a message.",
		"deleteFile":          "Only unattached files can be discarded.",
		"searchMessages":      "Read-only search.",
		"searchTickets":       "Read-only search.",
		"clearInbox":          "Personal inbox.",
		"unclearInbox":        "Personal inbox.",
		"markItemDone":        "Personal inbox.",
		"markItemOpen":        "Personal inbox.",
		"chooseNotifications": "Personal notification preference.",
		"startConversation":   "An empty conversation stays hidden until the first message.",
		"markChannelRead":     "Personal read mark.",
		"markThreadRead":      "Personal read mark.",
		"listNamedTickets":    "Read-only lookup.",
		"listLinked":          "Read-only lookup.",
		"lookUpPairing":       "Read-only lookup.",
		"claimPairing":        "Only asks the computer. It has yet to accept.",
		"checkComputer":       "Only asks the computer to check its tools.",
		"readSkillFromGitHub": "Preview before saving.",
		"addAgentSecret":      "Private to the agent owner.",
		"replaceAgentSecret":  "Private to the agent owner.",
		"deleteAgentSecret":   "Private to the agent owner.",
		"closeAINotice":       "Personal dismissal.",
	}
	// Match the actual method and URL to the template, so calling the
	// wrong request cannot count as coverage for the intended one.
	mux := http.NewServeMux()
	missing := map[string]string{}
	for path, item := range doc.Paths.Map() {
		if !strings.Contains(path, "{workspaceId}") {
			continue
		}
		for method, op := range item.Operations() {
			if method == "GET" {
				continue
			}
			if quiet[op.OperationID] != "" {
				delete(quiet, op.OperationID)
				continue
			}
			pattern := method + " " + path
			mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
			missing[pattern] = op.OperationID
		}
	}
	for name := range quiet {
		t.Errorf("unused live update exception for %s", name)
	}

	ana, bo, _, w, general := threeInAcme(t)
	people := ana.members(w)
	// Open a fresh page before each request. Earlier changes, including any
	// extra updates about replies or membership, cannot satisfy the check.
	change := func(method, path, body string, want api.LiveUpdateKind) string {
		t.Helper()
		_, pattern := mux.Handler(httptest.NewRequest(method, path, nil))
		if pattern == "" {
			t.Fatalf("no shared operation for %s %s", method, path)
		}
		delete(missing, pattern)
		page := bo.watch(w, "")
		defer page.conn.CloseNow()
		before := page.wantKind(api.Ready).Number
		reply := ana.read(method, path, body)
		if !strings.HasPrefix(reply, "20") {
			t.Fatalf("%s returned HTTP %.3s", pattern, reply)
		}
		last, err := ana.log.Last(t.Context(), strings.TrimPrefix(w, "/api/v1/workspaces/"))
		if err != nil {
			t.Fatal(err)
		}
		for n := before; n < last; {
			news := page.next()
			if news.Kind == want && news.Number > before && news.Number <= last {
				if want == api.TicketsChanged && (news.ChannelId == nil || w+"/channels/"+*news.ChannelId != general) {
					t.Errorf("%s: missing or wrong ticket home", pattern)
				}
				return reply
			}
			n = news.Number
		}
		t.Errorf("%s: missing %s", pattern, want)
		return reply
	}

	change("PATCH", w, `{"name":"New Acme"}`, api.WorkspaceChanged)
	change("PATCH", w+"/members/"+people["Bo"].Id, `{"role":"owner"}`, api.MembersChanged)
	invite := decode[api.NewInvitation](t, change("POST", w+"/invitations", `{}`, api.MembersChanged))
	change("DELETE", w+"/invitations/"+invite.Invitation.Id, "", api.MembersChanged)
	cy := people["Cy"].Id
	channel := w + "/channels/" + decode[api.Channel](t, change("POST", w+"/channels", `{"name":"shop"}`, api.ChannelsChanged)).Id
	change("PATCH", channel, `{"name":"books"}`, api.ChannelsChanged)
	change("DELETE", channel+"/membership", "", api.ChannelsChanged)
	change("PUT", channel+"/membership", "", api.ChannelsChanged)
	change("PUT", channel+"/archive", "", api.ChannelsChanged)
	change("DELETE", channel+"/archive", "", api.ChannelsChanged)
	bo.expect("PUT", channel+"/membership", "", 200, "")
	change("PUT", channel+"/private", "", api.ChannelsChanged)
	change("PUT", channel+"/members/"+cy, "", api.ChannelsChanged)
	change("DELETE", channel+"/members/"+cy, "", api.ChannelsChanged)
	change("DELETE", w+"/members/"+cy, "", api.MembersChanged)

	msg := general + "/messages/" + messageID(1)
	change("POST", general+"/messages", newMessage(1, "Hello"), api.MessageSent)
	change("PATCH", msg, `{"text":"Hello Bo"}`, api.MessageChanged)
	change("PUT", msg+"/reactions/"+thumbsUp, "", api.MessageChanged)
	change("DELETE", msg+"/reactions/"+thumbsUp, "", api.MessageChanged)
	change("POST", msg+"/replies", newMessage(2, "More"), api.MessageSent)
	change("DELETE", msg, "", api.MessageDeleted)

	home := strings.TrimPrefix(general, w+"/channels/")
	projectID := newID()
	project := w + "/projects/" + projectID
	change("POST", w+"/projects", `{"id":"`+projectID+`","name":"App","prefix":"APP","homeChannelId":"`+home+`"}`, api.ProjectsChanged)
	change("PATCH", project, `{"name":"Store"}`, api.ProjectsChanged)
	label := newID()
	change("POST", project+"/labels", `{"id":"`+label+`","name":"Bug","color":"teal"}`, api.ProjectsChanged)
	change("PATCH", project+"/labels/"+label, `{"name":"Defect","color":"pink"}`, api.ProjectsChanged)
	ticketID := newID()
	ticket := w + "/tickets/" + ticketID
	change("POST", project+"/tickets", `{"id":"`+ticketID+`","title":"Login","status":"backlog"}`, api.TicketsChanged)
	change("PATCH", ticket, `{"priority":"high"}`, api.TicketsChanged)
	other := ana.createTicket(project, `{"id":"`+newID()+`","title":"Search"}`)
	change("POST", ticket+"/links", `{"kind":"blocks","ticketId":"`+other.Id+`"}`, api.TicketsChanged)
	change("DELETE", ticket+"/links/blocks/"+other.Id, "", api.TicketsChanged)

	ai := w + "/ai"
	service := decode[api.AIService](t, change("POST", ai+"/services", newAIService("anthropic"), api.AiChanged))
	one := ai + "/services/" + service.Id
	change("PUT", one, `{"key":"`+wrongAIKey+`","paid":true}`, api.AiChanged)
	// A refused key changes the service's last test even when just listing models.
	change("POST", one+"/models", "", api.AiChanged)
	change("PUT", one, `{"key":"`+goodAIKey+`","paid":true}`, api.AiChanged)
	change("PUT", ai+"/limit", `{"monthly":1000000000}`, api.AiChanged)
	change("PUT", one+"/price", `{"model":"small","price":{"input":2000,"output":7000}}`, api.AiChanged)
	change("POST", one+"/test", `{"model":"small"}`, api.AiChanged)
	model := `{"serviceId":"` + service.Id + `","model":"small"}`
	change("PUT", ai+"/summaries", model, api.AiChanged)
	change("PUT", ai+"/drafts", model, api.AiChanged)
	change("PUT", ai+"/private-channels", "", api.AiChanged)
	change("PUT", channel+"/ai-help", ana.seenHere(channel), api.ChannelsChanged)
	change("DELETE", channel+"/ai-help", "", api.ChannelsChanged)
	change("DELETE", ai+"/private-channels", "", api.AiChanged)
	read := decode[api.Message](t, ana.read("POST", general+"/messages", newMessage(10, "Before")))
	ana.expect("POST", general+"/messages", newMessage(11, "The app closes"), 201, "")
	thread := general + "/messages/" + messageID(11)
	ana.expect("POST", thread+"/replies", newMessage(12, "I'll fix it"), 201, "")
	ana.expect("POST", general+"/messages", newMessage(13, "Who can help?"), 201, "")
	ana.fake.Text = goodSummary
	change("POST", thread+"/summary", ana.agreed(thread), api.AiChanged)
	change("POST", general+"/summary", ana.catchUp(general, read.Number), api.AiChanged)
	ana.fake.Text = goodDraft
	change("POST", thread+"/draft", ana.wantsDraft(thread, projectID), api.AiChanged)
	change("DELETE", ai+"/drafts", "", api.AiChanged)
	change("DELETE", ai+"/summaries", "", api.AiChanged)
	change("DELETE", one, "", api.AiChanged)
	change("DELETE", project+"/labels/"+label, "", api.ProjectsChanged)

	laptop := ana.connected(w)
	computer := w + "/computers/" + laptop.id
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, projectID, "app"), 200, "")
	agentID := newID()
	agent := w + "/agents/" + agentID
	change("POST", w+"/agents", `{"id":"`+agentID+`","name":"Rex","instructions":"","computerId":"`+laptop.id+`"}`, api.AgentsChanged)
	change("PATCH", agent, `{"instructions":{"from":"","to":"Test it"}}`, api.AgentsChanged)
	change("PUT", agent+"/archive", "", api.AgentsChanged)
	change("DELETE", agent+"/archive", "", api.AgentsChanged)
	user := agent + "/users/" + people["Bo"].Id
	change("PUT", user, "", api.AgentsChanged)
	change("DELETE", user, "", api.AgentsChanged)
	change("PUT", agent+"/default", "", api.AgentsChanged)
	change("DELETE", agent+"/default", "", api.AgentsChanged)
	skillID := newID()
	skill := w + "/skills/" + skillID
	change("POST", w+"/skills", `{"id":"`+skillID+`","name":"check","content":{"description":"One","instructions":"First","files":[]}}`, api.SkillsChanged)
	change("POST", skill+"/versions", `{"from":1,"content":{"description":"One","instructions":"Second","files":[]}}`, api.SkillsChanged)
	change("POST", skill+"/versions/1/restore", `{"from":2}`, api.SkillsChanged)
	change("PUT", agent+"/skills/"+skillID, `{"version":3}`, api.SkillsChanged)
	change("DELETE", agent+"/skills/"+skillID, "", api.SkillsChanged)
	change("PUT", skill+"/archive", "", api.SkillsChanged)
	change("DELETE", skill+"/archive", "", api.SkillsChanged)

	tools := w + "/connected-tools"
	tool := decode[api.ConnectedTool](t, change("POST", tools, newTool(ana, "Errors"), api.ConnectedToolsChanged))
	path := tools + "/" + tool.Id
	checked := decode[api.ConnectedTool](t, change("POST", path+"/check", "", api.ConnectedToolsChanged))
	if len(checked.Actions) < 2 {
		t.Fatal("expected two actions from the test tool")
	}
	change("PUT", path+"/level", level(checked.Actions[1], "allowed"), api.ConnectedToolsChanged)
	change("PUT", path+"/key", `{}`, api.ConnectedToolsChanged)
	back := ana.address + "/api/v1/tool-sign-in/callback"
	ana.tool.SignIn = &connectedtest.SignIn{Secret: true, Back: back, Only: &connectedtest.Registered{ID: "workngn-at-acme", Secret: toolSecret, ReturnTo: back}}
	program := `{"app":"workngn","page":"` + ana.address + `","program":{"service":"http://` + ana.tool.Address.String() + `","id":"workngn-at-acme","secret":"` + toolSecret + `"}}`
	begun := decode[api.ToolSignIn](t, change("POST", path+"/sign-in", program, api.ConnectedToolsChanged))
	if begun.Address == nil {
		t.Fatal("missing test sign-in address")
	}
	_, callback, _ := ana.goes(*begun.Address)
	change("POST", path+"/sign-in/finish", wordOf(ana.wordFrom(callback)), api.ConnectedToolsChanged)
	change("DELETE", path, "", api.ConnectedToolsChanged)

	ana.expect("PATCH", agent, `{"workspaceTools":true}`, 200, "")
	ana.expect("PATCH", ticket, `{"agentId":"`+agentID+`"}`, 200, "")
	ana.expect("PATCH", ticket, `{"status":"todo"`+ana.yes(ticket)+`}`, 200, "")
	claim := func(n int) string {
		t.Helper()
		body := fmt.Sprintf(`{"question":{"start":1,"count":%d},"claim":%q,"projects":[%q],"places":1,"goesOn":true}`, n, newID(), projectID)
		got := decode[api.ClaimedRun](t, laptop.read("POST", "/api/v1/runner/claims", body))
		if got.Run == nil {
			t.Fatalf("no run at claim %d", n)
		}
		return got.Run.Id
	}
	id := claim(1)
	run := w + "/runs/" + id
	runner := "/api/v1/runner/runs/" + id
	laptop.expect("POST", runner+"/workspace-requests", `{"number":1,"kind":"suggest-change","about":"APP-2","change":{"title":"Find books"}}`, 200, `"state":"done"`)
	suggestions := w + "/tickets/" + other.Id + "/suggestions"
	list := decode[api.TicketSuggestions](t, ana.read("GET", suggestions, ""))
	if len(list.Suggestions) != 1 {
		t.Fatal("expected one suggestion")
	}
	change("POST", suggestions+"/"+list.Suggestions[0].Id+"/decision", `{"decision":"accept"}`, api.TicketsChanged)
	said := newID()
	ana.inThread(ticketID, said, "Use blue")
	change("POST", run+"/messages", `{"messageId":"`+said+`","text":"Use blue"}`, api.TicketsChanged)
	pause := func(n int, question string) {
		t.Helper()
		body := fmt.Sprintf(`{"question":%s,"result":{"stretch":%d,"state":"finished","reason":"","detail":"","version":"1","model":"x","cost":1,"costKnown":true}}`, question, n)
		laptop.expect("POST", runner+"/pause", body, 204, "")
	}
	pause(1, `{"text":"Which one?","choices":["Old","New"]}`)
	change("POST", run+"/answer", `{"question":1,"text":"Old"}`, api.TicketsChanged)
	claim(2)
	pause(2, `{"kind":"command","text":"make","reason":"Build","choices":[]}`)
	change("POST", run+"/decision", `{"question":2,"decision":"once"}`, api.TicketsChanged)
	change("POST", run+"/stop", "", api.TicketsChanged)

	// Finish a separate run with a file to review.
	second := ana.createTicket(project, `{"id":"`+newID()+`","title":"Fix search","status":"backlog"}`)
	next := w + "/tickets/" + second.Id
	ana.expect("PATCH", next, `{"agentId":"`+agentID+`"}`, 200, "")
	ana.expect("PATCH", next, `{"status":"todo"`+ana.yes(next)+`}`, 200, "")
	id = claim(3)
	run = w + "/runs/" + id
	runner = "/api/v1/runner/runs/" + id
	work := `"work":{"folder":"APP-3-1","branch":"agent/APP-3-1","commit":"abc","saved":true,"files":1,"hidden":0,"leftOut":[],"hooks":[],"unclear":[]}`
	laptop.expect("POST", runner+"/end", `{"state":"finished","reason":"","detail":"","version":"1","model":"x","cost":1,"costKnown":true,`+work+`,"summary":{"said":"Changed","cut":false,"ran":0,"commands":[],"changedAfter":false}}`, 204, "")
	laptop.expect("POST", runner+"/changes", `{`+work+`,"shown":true,"last":true,"files":[{"file":{"number":1,"name":"a.go","kind":"added","added":1,"removed":0,"hidden":0,"executable":false},"parts":[{"oldStart":0,"newStart":1,"lines":["+x"],"hidden":[]}]}]}`, 204, "")
	comment := newID()
	change("POST", run+"/comments", `{"id":"`+comment+`","text":"Add a test"}`, api.TicketsChanged)
	change("PATCH", run+"/comments/"+comment, `{"text":"Test this"}`, api.TicketsChanged)
	change("DELETE", run+"/comments/"+comment, "", api.TicketsChanged)
	change("POST", run+"/accept", `{"commit":"abc"}`, api.TicketsChanged)
	change("DELETE", run+"/changes", "", api.TicketsChanged)
	change("DELETE", agent+"/earlier-instructions", "", api.AgentsChanged)
	change("DELETE", computer+"/folders/"+projectID, "", api.ComputersChanged)
	change("DELETE", computer, "", api.ComputersChanged)

	for pattern, name := range missing {
		t.Errorf("no live check for %s (%s)", pattern, name)
	}
}
