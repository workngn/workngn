package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

// talkTo starts a conversation, and returns its address.
func (b *browser) talkTo(workspace string, people ...string) string {
	b.t.Helper()
	body, _ := json.Marshal(api.NewConversation{People: people})
	var started api.Conversation
	got := b.read("POST", workspace+"/direct-messages", string(body))
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got, "200 ")), &started); err != nil {
		b.t.Fatal(got, err)
	}
	return workspace + "/channels/" + started.Id
}

func threeInAcme(t *testing.T) (ana, bo, cy *browser, acme, general string) {
	t.Helper()
	ana, bo, acme, general = twoInAcme(t)
	cy = ana.another()
	cy.expect("POST", "/api/v1/accounts", `{"name":"Cy","email":"cy@example.com","password":"a few random words","invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
	return ana, bo, cy, acme, general
}

// What each request with a channel in its address answers to somebody in a conversation. A new
// request isn't in the list, so somebody has to think about it. If it's only for channels, find the
// channel with channels.Find, which refuses a conversation.
var inAConversation = map[string]string{
	"GET /members":                                   "200",
	"GET /messages":                                  "200",
	"POST /messages":                                 "201",
	"PATCH /messages/{messageId}":                    "200",
	"DELETE /messages/{messageId}":                   "204",
	"GET /messages/{messageId}/replies":              "200",
	"POST /messages/{messageId}/replies":             "201",
	"PUT /messages/{messageId}/following":            "204",
	"DELETE /messages/{messageId}/following":         "204",
	"PUT /messages/{messageId}/reactions/{emoji}":    "204",
	"DELETE /messages/{messageId}/reactions/{emoji}": "204",
	"PUT /messages/{messageId}/read":                 "204",
	"PUT /read":                                      "204",
	"GET /agents":                                    "200", // always empty here
	"GET /messages/{messageId}/ticket":               "200", // it never has one, because creating one is refused

	"POST /summary":                      "409 direct_message",
	"POST /messages/{messageId}/summary": "409 direct_message",
	"POST /messages/{messageId}/draft":   "409 direct_message",
	"GET /ai-help":                       "409 direct_message",
	"PUT /ai-help":                       "409 direct_message",
	"DELETE /ai-help":                    "409 direct_message",

	"PATCH ":                     "409 direct_message",
	"PUT /membership":            "409 direct_message",
	"DELETE /membership":         "409 direct_message",
	"PUT /notify":                "409 direct_message",
	"PUT /archive":               "409 direct_message",
	"DELETE /archive":            "409 direct_message",
	"PUT /private":               "409 direct_message",
	"PUT /members/{personId}":    "409 direct_message",
	"DELETE /members/{personId}": "409 direct_message",
}

// It tries every request there is, first as Cy, who is an owner but not in the conversation, and then as Ana.
func TestEveryRequestInAConversation(t *testing.T) {
	t.Parallel()
	ana, _, cy, acme, general := threeInAcme(t)
	people := ana.members(acme)
	projectID := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/")) // Cy sees this one
	ticket := ana.createTicket(acme+"/projects/"+projectID, `{"id":"`+newID()+`","title":"x","status":"backlog"}`)
	claude := cy.newAgent(acme, "Claude", cy.connected(acme).id).Id
	cy.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"agentId":"`+claude+`"}`, 200, "")
	run := cy.waitingRun(ticket.Id, claude)
	cy.changedFile(run, "open.go")
	ana.expect("PATCH", acme+"/members/"+people["Cy"].Id, `{"role":"owner"}`, 200, "")
	file := ana.upload(acme, "open.txt", "for all")
	ana.expect("POST", general+"/messages", messageWith(1, "", file.Id), 201, "")
	anas := ana.connected(acme)
	anas.expect("PUT", runnerFolders, folderList(approvalOne, projectID, "web-app"), 200, "")
	talk := ana.talkTo(acme, people["Bo"].Id)
	message, tried := 0, 0
	for _, request := range everyRequest() {
		method, address, _ := strings.Cut(request, " ")
		if !strings.HasPrefix(address, "/api/v1/workspaces/{workspaceId}") || strings.HasSuffix(address, "/live") {
			continue
		}
		message += 2
		ana.expect("POST", talk+"/messages", newMessage(message, "a hidden text for <@person:"+people["Cy"].Id+">"), 201, "")
		fill := strings.NewReplacer("{messageId}", messageID(message), "{emoji}", thumbsUp, "{personId}", people["Cy"].Id)
		body := strings.ReplaceAll(changes[request].body, messageID(3), messageID(message+1))
		inside, inChannel := strings.CutPrefix(address, "/api/v1/workspaces/{workspaceId}/channels/{channelId}")
		if !inChannel {
			if method != "GET" && onlyReads[request] == "" || notAboutAChannel[request] {
				continue
			}
			got := cy.read(method, strings.NewReplacer("/api/v1/workspaces/{workspaceId}", acme, "{projectId}", projectID, "{ticketId}", ticket.Id, "{computerId}", anas.id, "{runId}", run, "{number}", "1", "{fileId}", file.Id).Replace(address), onlyReads[request])
			if !strings.HasPrefix(got, "200 ") || strings.Contains(strings.ReplaceAll(got, `"hidden":0`, ""), "hidden") || strings.Contains(got, strings.TrimPrefix(talk, acme+"/channels/")) {
				t.Errorf("Cy, %s: %s", request, got)
			}
			continue
		}
		tried++
		got, missing := cy.read(method, talk+fill.Replace(inside), body), cy.read(method, acme+"/channels/"+unknownID+fill.Replace(inside), body)
		if !strings.HasPrefix(got, "404 ") || got != missing {
			t.Errorf("Cy, %s: %s, but for one that doesn't exist: %s", request, got, missing)
		}
		status, code, _ := strings.Cut(inAConversation[method+" "+inside], " ")
		if got := ana.read(method, talk+fill.Replace(inside), body); status == "" || !strings.HasPrefix(got, status+" ") || !strings.Contains(got, code) {
			t.Errorf("Ana, %q: %s, want %q. A new request needs a line in the list above", method+" "+inside, got, inAConversation[method+" "+inside])
		}
	}
	if tried != len(inAConversation) {
		t.Errorf("tried %d requests, but the list has %d", tried, len(inAConversation))
	}
	cy.expect("GET", acme+"/direct-messages", "", 200, `{"conversations":[]}`)
}

func TestDirectMessageJourney(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, general := threeInAcme(t)
	LoadOwnState(ana.log, ana.pool)
	people := ana.members(acme)
	boID, anaID := people["Bo"].Id, people["Ana"].Id
	bosPage, cysPage := bo.watch(acme, ""), cy.watch(acme, "")
	bosPage.inboxNow(0)
	cysPage.inboxNow(0)

	// Ana opens it, and Bo hears nothing until she writes.
	talk := ana.talkTo(acme, boID)
	bo.expect("GET", acme+"/direct-messages", "", 200, `{"conversations":[]}`)
	ana.expect("POST", talk+"/messages", newMessage(1, "just for you"), 201, "")
	if got := bosPage.next(); describe(got) != "message_sent 1 just for you" || !strings.HasSuffix(talk, *got.ChannelId) {
		t.Errorf("%+v", got)
	}
	bosPage.inboxNow(1)
	channelID := strings.TrimPrefix(talk, acme+"/channels/")
	bo.expect("GET", acme+"/direct-messages", "", 200, `{"conversations":[{"closed":false,"id":"`+channelID+`","lastAt":"`)
	bo.expect("GET", acme+"/direct-messages", "", 200, `"people":[{"id":"`+anaID+`","name":"Ana"}]`)
	bo.expect("GET", acme+"/inbox", "", 200, `"kind":"direct"`)
	if bo.talkTo(acme, anaID) != talk {
		t.Error("Bo gets another conversation")
	}
	bo.expect("PUT", talk+"/read", `{"upTo":1000}`, 204, "")
	bosPage.inboxNow(0)

	// Cy's page gets nothing of this. The next thing it gets is for everyone.
	ana.expect("POST", general+"/messages", newMessage(2, "for all"), 201, "")
	for {
		got := cysPage.next()
		if got.Kind == api.OwnState {
			continue // the message in #general is unread
		}
		if describe(got) != "message_sent 2 for all" {
			t.Errorf("%+v", got)
		}
		break
	}

	ana.expect("DELETE", acme+"/members/"+boID, "", 204, "")
	ana.expect("GET", acme+"/direct-messages", "", 200, `"closed":true`)
	ana.expect("POST", talk+"/messages", newMessage(3, "x"), 409, `"conversation_closed"`)
	ana.expect("GET", talk+"/messages", "", 200, "just for you")
	bo.expect("GET", talk+"/messages", "", 404, "")
	bo.expect("GET", acme+"/direct-messages", "", 404, "")
	bo.expect("POST", "/api/v1/invitations/accept", `{"code":"`+ana.invite(acme).Code+`"}`, 200, "")
	bo.expect("GET", talk+"/messages", "", 200, "just for you")
	ana.expect("POST", talk+"/messages", newMessage(3, "x"), 201, "")

	for body, want := range map[string]string{
		`{"people":[]}`:                     "400 ",
		`{"people":["` + anaID + `"]}`:      "400 ",
		`{"people":["` + unknownID + `"]}`:  "404 ",
		fmt.Sprintf(`{"people":[%q]}`, "x"): "404 ",
		`{}`:                                "400 ",
	} {
		if got := ana.read("POST", acme+"/direct-messages", body); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %s", body, got)
		}
	}
}
