package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

// Requests that have no channel in their address, and that the test below can't or needn't try. Creating a channel is about
// one too, but TestATakenNameTellsNothing tries that.
var notAboutAChannel = map[string]bool{
	"PATCH /api/v1/workspaces/{workspaceId}":                             true,
	"POST /api/v1/workspaces/{workspaceId}/deletion":                     true,
	"POST /api/v1/workspaces/{workspaceId}/invitations":                  true,
	"PUT /api/v1/workspaces/{workspaceId}/example":                       true, // no channel is in it, see TestTheExampleOfAWorkspace
	"DELETE /api/v1/workspaces/{workspaceId}/example":                    true,
	"DELETE /api/v1/workspaces/{workspaceId}/invitations/{invitationId}": true,
	"PATCH /api/v1/workspaces/{workspaceId}/members/{personId}":          true,
	"DELETE /api/v1/workspaces/{workspaceId}/members/{personId}":         true,
	"POST /api/v1/workspaces/{workspaceId}/channels":                     true,
	"POST /api/v1/workspaces/{workspaceId}/direct-messages":              true, // the answer only depends on who belongs to the workspace
	"DELETE /api/v1/workspaces/{workspaceId}/files/{fileId}":             true, // only their own unsent ones, and the answer is always the same
	"POST /api/v1/workspaces/{workspaceId}/files":                        true, // it isn't in a channel until it's sent
	"POST /api/v1/workspaces/{workspaceId}/pairings/look-up":             true,
	"POST /api/v1/workspaces/{workspaceId}/pairings/claim":               true,
	"GET /api/v1/workspaces/{workspaceId}/pairings/{pairingId}":          true, // connecting a computer
	"DELETE /api/v1/workspaces/{workspaceId}/computers/{computerId}":     true,
	"POST /api/v1/workspaces/{workspaceId}/computers/{computerId}/check": true,

	// TestNothingPrivateIsSummarized and TestNothingPrivateIsDrafted try the requests to an AI service that are about a channel.
	"POST /api/v1/workspaces/{workspaceId}/ai/services":                                true,
	"PUT /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}":                     true,
	"DELETE /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}":                  true,
	"POST /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}/models":             true,
	"POST /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}/test":               true,
	"PUT /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}/price":               true,
	"PUT /api/v1/workspaces/{workspaceId}/ai/limit":                                    true,
	"DELETE /api/v1/workspaces/{workspaceId}/ai/notice":                                true,
	"POST /api/v1/workspaces/{workspaceId}/agents":                                     true,
	"PATCH /api/v1/workspaces/{workspaceId}/agents/{agentId}":                          true,
	"PUT /api/v1/workspaces/{workspaceId}/notifications":                               true,
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/earlier-instructions":    true,
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/archive":                    true,
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/default":                    true,
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/default":                 true,
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/archive":                 true,
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/users/{personId}":           true,
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/users/{personId}":        true,
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/skills/{skillId}":           true,
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/skills/{skillId}":        true,
	"GET /api/v1/workspaces/{workspaceId}/agents/{agentId}/skills":                     true, // everyone may see which skills an agent has
	"GET /api/v1/workspaces/{workspaceId}/agents/{agentId}/tools":                      true,
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/tools/{toolId}":             true,
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/tools/{toolId}/limit":       true,
	"GET /api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets":                    true,
	"POST /api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets":                   true,
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets/{secretName}":       true,
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets/{secretName}":    true,
	"GET /api/v1/workspaces/{workspaceId}/skills/{skillId}":                            true, // a skill belongs to the whole workspace
	"GET /api/v1/workspaces/{workspaceId}/skills/{skillId}/versions/{number}":          true,
	"POST /api/v1/workspaces/{workspaceId}/skills":                                     true,
	"POST /api/v1/workspaces/{workspaceId}/skill-imports":                              true, // it reads only what is public on GitHub
	"POST /api/v1/workspaces/{workspaceId}/skills/{skillId}/versions":                  true,
	"POST /api/v1/workspaces/{workspaceId}/skills/{skillId}/versions/{number}/restore": true,
	"PUT /api/v1/workspaces/{workspaceId}/skills/{skillId}/archive":                    true,
	"DELETE /api/v1/workspaces/{workspaceId}/skills/{skillId}/archive":                 true,
	"POST /api/v1/workspaces/{workspaceId}/connected-tools":                            true,
	"DELETE /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}":                 true,
	"PUT /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/key":                true,
	"POST /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/check":             true, "POST /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/sign-in": true, "POST /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/sign-in/finish": true,
	"PUT /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/level": true,
	"PUT /api/v1/workspaces/{workspaceId}/ai/summaries":                   true,
	"PUT /api/v1/workspaces/{workspaceId}/ai/private-channels":            true, // TestOwnersLearnNothingFromAIHelp
	"DELETE /api/v1/workspaces/{workspaceId}/ai/private-channels":         true,
	"PUT /api/v1/workspaces/{workspaceId}/ai/drafts":                      true,
	"DELETE /api/v1/workspaces/{workspaceId}/ai/summaries":                true,
	"DELETE /api/v1/workspaces/{workspaceId}/ai/drafts":                   true,
	"PUT /api/v1/workspaces/{workspaceId}/inbox/done":                     true, // only their own, and losing a channel ends its items
	"PUT /api/v1/workspaces/{workspaceId}/inbox/undone":                   true, // only their own, and losing a channel ends its items
	"PUT /api/v1/workspaces/{workspaceId}/inbox/{itemId}/done":            true,
	"DELETE /api/v1/workspaces/{workspaceId}/inbox/{itemId}/done":         true,
}

// The most important test of private channels. Ana has one, and Bo belongs to the workspace but isn't
// in it. He was, so he knows every ID, has written there and follows a thread. Whatever he asks, he
// gets the same answer as for a channel that doesn't exist. Owners get no exception.
//
// It tries every request there is, so a new one that forgets the rule fails here.
func TestAPrivateChannelDoesNotExistForOthers(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"member", "owner"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			ana, bo, acme, _ := twoInAcme(t)
			people := ana.members(acme)
			ana.expect("PATCH", acme+"/members/"+people["Bo"].Id, `{"role":"`+role+`"}`, 200, "")
			secret := ana.privateChannel(acme, "secret-plans")
			ana.expect("PUT", secret+"/members/"+people["Bo"].Id, "", 204, "")
			ana.expect("POST", secret+"/messages", newMessage(1, "a hidden text"), 201, "")
			bo.expect("POST", secret+"/messages", newMessage(2, "a hidden text of Bo's"), 201, "")
			bo.expect("POST", secret+"/messages/"+messageID(1)+"/replies", newMessage(3, "a hidden reply"), 201, "")
			file := bo.upload(acme, "hidden.txt", "hidden") // his own, but he sent it into the channel
			bo.expect("POST", secret+"/messages", messageWith(5, "", file.Id), 201, "hidden.txt")
			ana.expect("POST", secret+"/messages", newMessage(4, "hidden, for <@person:"+people["Bo"].Id+">"), 201, "")
			bo.expect("GET", acme+"/inbox", "", 200, "hidden, for")
			channelID := strings.TrimPrefix(secret, acme+"/channels/")
			projectID := ana.createProject(acme, "SEC", channelID)
			ticket := bo.createTicket(acme+"/projects/"+projectID, `{"id":"`+newID()+`","title":"a hidden ticket"}`)
			ana.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"assigneeId":"`+people["Bo"].Id+`"}`, 200, "")
			bo.expect("GET", acme+"/inbox", "", 200, "Ana assigned SEC-1 to you: a hidden ticket")
			bo.expect("POST", acme+"/search/tickets", `{"words":"hidden"}`, 200, "a hidden ticket")
			// Bo's own ticket was linked to the hidden one, from when everyone could see both.
			open := ana.createTicket(acme+"/projects/"+ana.createProject(acme, "OPEN", ana.createChannel(acme, "open")), `{"id":"`+newID()+`","title":"open"}`)
			if _, err := ana.pool.Exec(t.Context(), "INSERT INTO ticket_links SELECT workspace_id, $1, 'blocks', $2 FROM tickets WHERE id = $1", ticket.Id, open.Id); err != nil {
				t.Fatal(err)
			}
			bo.expect("GET", acme+"/tickets/"+open.Id+"/links", "", 200, "a hidden ticket")
			run := bo.waitingRun(ticket.Id, bo.newAgent(acme, "Claude", bo.connected(acme).id).Id)
			ana.changedFile(run, "a hidden file")
			bo.expect("GET", acme+"/runs/"+run+"/changes/1", "", 200, "a hidden file")
			comment := newID() // Bo's own
			bo.expect("POST", acme+"/runs/"+run+"/comments", `{"id":"`+comment+`","text":"a hidden comment"}`, 200, "a hidden comment")
			label := ana.createLabel(acme+"/projects/"+projectID, "a hidden label")
			ana.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"addLabelIds":["`+label+`"]}`, 200, label)
			anas := ana.connected(acme)
			anas.expect("PUT", runnerFolders, folderList(approvalOne, projectID, "a-hidden-folder"), 200, "")
			// An agent that works on another hidden ticket suggested something for this one.
			second := bo.createTicket(acme+"/projects/"+projectID, `{"id":"`+newID()+`","title":"a second hidden ticket"}`)
			suggester := bo.waitingRun(second.Id, bo.newAgent(acme, "Suggester", bo.connected(acme).id).Id)
			var suggestion string
			if err := ana.pool.QueryRow(t.Context(), "INSERT INTO ticket_suggestions (workspace_id, ticket_id, run_id, title, old_title) SELECT workspace_id, id, $2, 'a hidden suggestion', title FROM tickets WHERE id = $1 RETURNING id::text", ticket.Id, suggester).Scan(&suggestion); err != nil {
				t.Fatal(err)
			}
			bo.expect("GET", acme+"/tickets/"+ticket.Id+"/suggestions", "", 200, "a hidden suggestion")
			bo.expect("POST", acme+"/linked", linked([]string{messageID(1)}, ticket.Id), 200, ticket.Id)
			ana.expect("DELETE", secret+"/members/"+people["Bo"].Id, "", 204, "")
			// Only the removal notice may name the channel. Check it before clearing it.
			items := bo.inbox(acme).Items
			if len(items) != 1 || items[0].Kind != "channel_removed" || items[0].Text == nil ||
				*items[0].Text != "You were removed from #secret-plans. Anyone in the channel can add you again." ||
				items[0].ChannelId != nil || items[0].Message != nil || items[0].About != nil || items[0].Group != nil {
				t.Fatalf("unexpected inbox after removal: %+v", items)
			}
			bo.expect("PUT", acme+"/inbox/"+items[0].Id+"/done", "", 204, "")
			before, tried := bo.everything(), 0

			for _, request := range everyRequest() {
				method, address, _ := strings.Cut(request, " ")
				if !strings.HasPrefix(address, "/api/v1/workspaces/{workspaceId}") || strings.HasSuffix(address, "/live") {
					continue // TestOthersHearNothingLive tries the live connection
				}
				if notAboutAChannel[request] {
					continue
				}
				// A project is about its home channel, and so are its tickets.
				inChannel := strings.Contains(address+changes[request].body, "{channelId}") ||
					strings.Contains(address, "{projectId}") || strings.Contains(address, "{ticketId}") || strings.Contains(address, "{runId}") || strings.Contains(address, "{fileId}")
				reads := method == "GET" || onlyReads[request] != ""
				if !inChannel && !reads {
					t.Errorf("%s is new. If it's about something in a channel, test that someone outside gets the same answer as for a missing one. Then add it to the list above", request)
					continue
				}
				for _, message := range []string{messageID(1), messageID(2), messageID(3)} { // Ana's, Bo's own, and a reply
					ask := func(channel, project, ticket, run, file string) string {
						real := strings.NewReplacer("/api/v1/workspaces/{workspaceId}", acme, "{channelId}", channel, "{messageId}", message,
							"{projectId}", project, "{labelId}", label, "{ticketId}", ticket, "{runId}", run, "{commentId}", comment, "{suggestionId}", suggestion, "{number}", "1", "{fileId}", file, "{otherId}", open.Id, "{kind}", "blocks", "{emoji}", thumbsUp, "{personId}", people["Ana"].Id, "{computerId}", anas.id)
						path := real.Replace(address)
						if strings.Contains(path, "{") {
							t.Fatalf("%s: say here what to put into %s. Or add it to the list above, if it has nothing to do with channels", request, path)
						}
						got := bo.read(method, path, real.Replace(changes[request].body+onlyReads[request]))
						if export, ok := strings.CutPrefix(got, "200 PK"); ok { // nobody could find anything in a zip file
							return fmt.Sprint("200 ", unpacked(t, "PK"+export))
						}
						return got
					}
					got := ask(channelID, projectID, ticket.Id, run, file.Id)
					tried++
					if missing := ask(unknownID, unknownID, unknownID, unknownID, unknownID); inChannel && (!strings.HasPrefix(got, "404 ") || got != missing) {
						t.Errorf("%s: %s, but for one that doesn't exist: %s", request, got, missing)
					}
					ownersOnly := role == "member" && strings.HasPrefix(got, "403 ")
					if !inChannel && !strings.HasPrefix(got, "200 ") && !ownersOnly {
						t.Errorf("%s: %s, so this proves nothing", request, got)
					}
					for _, part := range []string{"secret-plans", "hidden", "SEC", channelID, projectID, label, ticket.Id, ticket.ThreadId, messageID(1), messageID(2), messageID(3)} {
						if strings.Contains(got, part) {
							t.Errorf("%s shows %q: %s", request, part, got)
						}
					}
				}
			}
			if tried < 60 || bo.everything() != before {
				t.Errorf("tried %d requests, and something changed: %v", tried, bo.everything() != before)
			}
			// From the open side, Bo learns only that something blocks it.
			links := acme + "/tickets/" + open.Id + "/links"
			bo.expect("GET", links, "", 200, `{"links":[],"unseenBlocks":true}`)
			mine := bo.newAgent(acme, "Helper", bo.connected(acme).id).Id
			bo.expect("GET", acme+"/tickets/"+open.Id+"/run-preview?agentId="+mine, "", 200, `"blockedBy":{"tickets":[],"unseen":true}`)
			bo.waitingRun(open.Id, mine)
			bo.expect("GET", acme+"/tickets/"+open.Id+"/runs", "", 200, `"blockedBy":{"tickets":[],"unseen":true}`)
			for _, try := range [][2]string{{"POST", links}, {"DELETE", links + "/blocked_by/"}, {"DELETE", links + "/blocks/"}} {
				ask := func(id string) string {
					if try[0] == "POST" {
						return bo.read("POST", links, `{"kind":"relates_to","ticketId":"`+id+`"}`)
					}
					return bo.read("DELETE", try[1]+id, "")
				}
				if got, unknown := ask(ticket.Id), ask(unknownID); !strings.HasPrefix(got, "404 ") || got != unknown {
					t.Errorf("%s: %s, but for one that doesn't exist: %s", try, got, unknown)
				}
			}
			ana.expect("GET", secret+"/messages", "", 200, "a hidden text of Bo's")
		})
	}
}

// Whatever happens in and to a private channel, the page of someone outside gets nothing. That
// includes other people who come and go. The next thing it gets is something that everyone may see.
func TestOthersHearNothingLive(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	cy := ana.another()
	cy.expect("POST", "/api/v1/accounts", `{"name":"Cy","email":"cy@example.com","password":"a few random words","invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
	people := ana.members(acme)
	ana.expect("PATCH", acme+"/members/"+people["Bo"].Id, `{"role":"owner"}`, 200, "")
	open := bo.watch(acme, "")
	seen := open.next().Number

	secret := ana.privateChannel(acme, "secret-plans")
	project := ana.createProject(acme, "SEC", strings.TrimPrefix(secret, acme+"/channels/"))
	ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"hidden"}`)
	message := secret + "/messages/" + messageID(1)
	for _, step := range []struct {
		person             *browser
		method, path, body string
		status             int
	}{
		{ana, "PUT", secret + "/members/" + people["Cy"].Id, "", 204},
		{ana, "POST", secret + "/messages", newMessage(1, "hidden"), 201},
		{cy, "POST", message + "/replies", newMessage(2, "hidden"), 201},
		{cy, "PUT", message + "/reactions/" + thumbsUp, "", 204},
		{ana, "PATCH", message, `{"text":"hidden too"}`, 200},
		{ana, "DELETE", secret + "/messages/" + messageID(2), "", 204},
		{ana, "PATCH", secret, `{"name":"hidden-plans"}`, 200},
		{ana, "DELETE", secret + "/members/" + people["Cy"].Id, "", 204},
		{ana, "PUT", secret + "/members/" + people["Cy"].Id, "", 204},
		{cy, "DELETE", secret + "/membership", "", 200},
		{ana, "PUT", secret + "/archive", "", 200},
		{ana, "DELETE", secret + "/archive", "", 200},
		{ana, "POST", general + "/messages", newMessage(3, "for all"), 201},
	} {
		if got := step.person.read(step.method, step.path, step.body); !strings.HasPrefix(got, fmt.Sprint(step.status)) {
			t.Fatalf("%s %s: %s", step.method, step.path, got)
		}
	}
	away := bo.watch(acme, fmt.Sprint(seen)) // a page that lost its connection before all of that
	away.next()
	for name, page := range map[string]*livePage{"open": open, "away": away} {
		if got := page.next(); describe(got) != "message_sent 3 for all" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Bo has a ticket and follows it. Then its project's home channel becomes private, without him.
func TestTicketsOfAChannelThatBecomesPrivate(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Hour) // only the change itself can tell the page, no regular look
	bosID := ana.members(acme)["Bo"].Id
	app := ana.newChannel(acme, `{"name":"app"}`).Id
	project := acme + "/projects/" + ana.createProject(acme, "APP", app)
	created := bo.createTicket(project, `{"id":"`+newID()+`","title":"Bo's own"}`)
	ticket := acme + "/tickets/" + created.Id
	ana.expect("PATCH", ticket, `{"assigneeId":"`+bosID+`"}`, 200, "")
	bo.expect("GET", acme+"/my-tickets", "", 200, "Bo's own")
	bo.expect("POST", acme+"/tickets/named", `{"names":["APP-1"]}`, 200, "Bo's own")
	page := bo.watch(acme, "")
	page.next()

	ana.expect("PUT", acme+"/channels/"+app+"/private", "", 200, "")
	page.mustLoseAChannel()
	for _, ask := range []struct{ method, path, body string }{
		{"GET", ticket, ""},
		{"GET", ticket + "/changes", ""},
		{"PATCH", ticket, `{"title":"Still mine"}`},
		{"PATCH", ticket, `{"assigneeId":""}`},
		{"GET", project + "/tickets", ""},
	} {
		bo.expect(ask.method, ask.path, ask.body, 404, `"not_found"`)
	}
	bo.expect("GET", acme+"/my-tickets", "", 200, `{"tickets":[]}`)
	bo.expect("GET", acme+"/my-runs", "", 200, `{"runs":[]}`)
	bo.expect("POST", acme+"/tickets/named", `{"names":["APP-1","APP-2","NONE-1"]}`, 200, `{"tickets":[]}`)

	// He stays assigned, and Ana can go on. But nobody can assign it to him again, with the same answer as
	// for someone who doesn't exist.
	ana.expect("PATCH", ticket, `{"priority":"high"}`, 200, `"name":"Bo"`)
	ana.expect("PATCH", ticket, `{"assigneeId":""}`, 200, "")
	outside := ana.read("PATCH", ticket, `{"assigneeId":"`+bosID+`"}`)
	unknown := ana.read("PATCH", ticket, `{"assigneeId":"`+unknownID+`"}`)
	if !strings.HasPrefix(outside, "400 ") || outside != unknown {
		t.Errorf("%s, but for someone unknown: %s", outside, unknown)
	}
	ana.expect("PUT", acme+"/channels/"+app+"/members/"+bosID, "", 204, "")
	ana.expect("PATCH", ticket, `{"assigneeId":"`+bosID+`"}`, 200, `"name":"Bo"`)
	bo.expect("GET", ticket, "", 200, "Bo's own")
}

// Bo creates and renames channels. The answers must not depend on the names of private channels.
func TestATakenNameTellsNothing(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	ana.privateChannel(acme, "secret-plans")
	bo.expect("POST", acme+"/channels", `{"name":"other"}`, 201, "")
	other := bo.newChannel(acme, `{"name":"another"}`).Id
	bo.expect("PATCH", acme+"/channels/"+other, `{"name":"secret-plans"}`, 200, `"name":"secret-plans"`)
	bo.expect("PATCH", acme+"/channels/"+other, `{"name":"another"}`, 200, "")
	bo.expect("POST", acme+"/channels", `{"name":"secret-plans"}`, 201, "")
	bo.expect("POST", acme+"/channels", `{"name":"secret-plans"}`, 409, "name_taken") // his own, which everyone can see
	bo.expect("POST", acme+"/channels", `{"name":"secret-plans","private":true}`, 201, "")
}

// The answer to creating a channel gets lost, and the page asks again.
func TestCreatingAChannelAgain(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	for i, name := range []string{"open", "hidden"} {
		requestID := messageID(i)
		body := fmt.Sprintf(`{"name":"%s","private":%t,"requestId":"%s"}`, name, name == "hidden", requestID)
		first := ana.newChannel(acme, body)
		if again := ana.newChannel(acme, body); again != first {
			t.Errorf("%+v, want the first one: %+v", again, first)
		}
		if first.Id == requestID {
			t.Error("whoever chooses a channel's ID could find out whether a hidden one has it")
		}
		// Someone else with the same ID makes a channel of their own, and learns nothing.
		other := bo.newChannel(acme, strings.Replace(body, name, name+"-2", 1))
		if other.Id == first.Id || other.Name != name+"-2" {
			t.Errorf("%+v", other)
		}
		// She gets it as it is now, and nothing once she can't see it.
		inside := acme + "/channels/" + first.Id
		ana.expect("PATCH", inside, `{"name":"later-`+name+`"}`, 200, "")
		ana.expect("POST", acme+"/channels", body, 201, `"name":"later-`+name+`"`)
		if name == "hidden" {
			ana.expect("PUT", inside+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
			ana.expect("DELETE", inside+"/membership", "", 200, "")
			ana.expect("POST", acme+"/channels", body, 404, `"not_found"`)
		}
	}
	ana.expect("POST", acme+"/channels", `{"name":"x","requestId":"no"}`, 400, "invalid_request")
	ana.expect("POST", acme+"/channels", `{"name":"x"}`, 201, "")
}

func TestPrivateChannelJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	people := ana.members(acme)
	secret := ana.privateChannel(acme, "secret-plans")
	ana.expect("POST", secret+"/messages", newMessage(1, "earlier"), 201, "")
	ana.expect("DELETE", secret+"/membership", "", 409, `"last_person"`)
	ana.expect("PUT", secret+"/members/"+unknownID, "", 404, "belong")
	page := bo.watch(acme, "")
	page.next()

	// Bo hears that he can read the earlier messages, and can.
	ana.expect("PUT", secret+"/members/"+people["Bo"].Id, "", 204, "")
	page.mustReload()
	bo.expect("GET", secret+"/messages", "", 200, "earlier")
	bo.expect("GET", secret+"/messages", "", 200, "Ana added Bo, who can now read the earlier messages too.")
	bo.expect("GET", acme+"/channels", "", 200, `"name":"secret-plans","notify":"mentions","private":true`)
	bo.expect("GET", secret+"/members", "", 200, `{"people":[{"id":"`+people["Ana"].Id+`","name":"Ana"},{"id":"`+people["Bo"].Id+`","name":"Bo"}]}`)

	// Everyone in it may take someone out, also the person who made it.
	bo.expect("DELETE", secret+"/members/"+people["Ana"].Id, "", 204, "")
	ana.expect("GET", secret+"/messages", "", 404, `"not_found"`)
	bo.expect("DELETE", secret+"/members/"+people["Bo"].Id, "", 409, `"last_person"`)
	bo.expect("PUT", secret+"/archive", "", 200, `"archived":true`)
	bo.expect("DELETE", secret+"/membership", "", 409, `"last_person"`) // or nobody could restore it
}

func TestMakingAChannelPrivate(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Hour) // only the change itself can tell the page, no regular look
	app := acme + "/channels/" + bo.newChannel(acme, `{"name":"app"}`).Id
	bo.expect("POST", app+"/messages", newMessage(1, "old"), 201, "")
	bo.expect("PUT", app+"/private", "", 403, `"owners_only"`)
	ana.expect("PUT", app+"/private", "", 409, `"not_joined"`)
	ana.expect("PUT", general+"/private", "", 409, `"general_channel"`)
	ana.expect("PUT", app+"/membership", "", 200, "")
	bo.expect("DELETE", app+"/membership", "", 200, "")
	bo.expect("GET", app+"/messages", "", 200, "old") // everyone can read a public channel
	bosPage := bo.watch(acme, "")
	bosPage.next()

	for range 2 { // the second time, nothing changes
		ana.expect("PUT", app+"/private", "", 200, `"private":true`)
	}
	bosPage.mustLoseAChannel()
	bo.expect("GET", app+"/messages", "", 404, `"not_found"`)
	bo.expect("PUT", app+"/membership", "", 404, `"not_found"`)
	bo.expect("POST", acme+"/channels", `{"name":"app"}`, 201, "") // the name is free for the others
	if got := bosPage.next(); got.ChannelId == nil {
		t.Errorf("%+v, want his new channel", got)
	}
}

// Bo has the channel open on two devices when Ana removes him. Within a second, both must know.
func TestARemovedPersonLosesTheChannelAtOnce(t *testing.T) {
	t.Parallel()
	for name, remove := range map[string]func(ana, bo *browser, secret, bosID string){
		"removed": func(ana, _ *browser, secret, bosID string) {
			ana.expect("DELETE", secret+"/members/"+bosID, "", 204, "")
		},
		"left": func(_, bo *browser, secret, _ string) { bo.expect("DELETE", secret+"/membership", "", 200, "") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ana, bo, acme, general := twoInAcmeWith(t, time.Hour) // only the change itself can tell the page, no regular look
			id := ana.members(acme)["Bo"].Id
			secret := ana.privateChannel(acme, "secret-plans")
			ana.expect("PUT", secret+"/members/"+id, "", 204, "")
			laptop, phone := bo.watch(acme, ""), bo.watch(acme, "")
			laptop.next()
			phone.next()
			remove(ana, bo, secret, id)
			ana.expect("POST", secret+"/messages", newMessage(1, "after Bo"), 201, "")
			for _, page := range []*livePage{laptop, phone} {
				page.mustLoseAChannel()
			}
			if list := bo.read("GET", acme+"/channels", ""); strings.Contains(list, "secret-plans") {
				t.Errorf("Bo's list: %s", list)
			}
			ana.expect("POST", general+"/messages", newMessage(2, "for all"), 201, "")
			for _, page := range []*livePage{laptop, phone} {
				if got := page.next(); describe(got) != "message_sent 2 for all" {
					t.Errorf("%+v", got)
				}
			}
		})
	}
}

// Bo is removed and soon added again. His page left out what was written in between, because he
// couldn't see it then. So it must load everything again, and only his.
func TestSomeoneAddedAgainGetsWhatTheyMissed(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Hour) // only the change itself can tell the page, no regular look
	id := ana.members(acme)["Bo"].Id
	secret := ana.privateChannel(acme, "secret-plans")
	ana.expect("PUT", secret+"/members/"+id, "", 204, "")
	page, anas := bo.watch(acme, ""), ana.watch(acme, "")
	page.next()
	anas.next()

	ana.expect("DELETE", secret+"/members/"+id, "", 204, "")
	page.mustLoseAChannel()
	ana.expect("POST", secret+"/messages", newMessage(1, "missed"), 201, "")
	ana.expect("POST", general+"/messages", newMessage(2, "for all"), 201, "")
	if got := page.next(); describe(got) != "message_sent 2 for all" { // so the missed one is behind the page
		t.Fatalf("%+v", got)
	}
	ana.expect("PUT", secret+"/members/"+id, "", 204, "")
	page.mustReload()
	ana.expect("POST", secret+"/messages", newMessage(3, "after"), 201, "")
	if got := page.next(); describe(got) != "message_sent 3 after" {
		t.Errorf("%+v, want the next message, and nothing twice", got)
	}
	for {
		got := anas.next()
		if got.Kind == api.Ready {
			t.Error("Ana's page has to load everything again too")
		}
		if describe(got) == "message_sent 3 after" {
			break
		}
	}
}

// Bo is removed from the workspace and comes back with a new link. His old page still shows the
// private channel, and must hear that it's gone. When Ana adds him again, he starts afresh.
func TestComingBackToTheWorkspace(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	id := ana.members(acme)["Bo"].Id
	secret := ana.privateChannel(acme, "secret-plans")
	thread := secret + "/messages/" + messageID(1)
	ana.expect("PUT", secret+"/members/"+id, "", 204, "")
	ana.expect("POST", secret+"/messages", newMessage(1, "first"), 201, "")
	bo.expect("PUT", thread+"/following", "", 204, "")
	bo.expect("GET", thread+"/replies", "", 200, `"following":true`)
	page := bo.watch(acme, "")
	seen := page.next().Number

	ana.expect("DELETE", acme+"/members/"+id, "", 204, "")
	bo.expect("POST", "/api/v1/invitations/accept", `{"code":"`+ana.invite(acme).Code+`"}`, 200, "")
	bo.expect("GET", secret+"/messages", "", 404, `"not_found"`)
	back := bo.watch(acme, fmt.Sprint(seen))
	if ready := back.next(); ready.Reload != nil {
		t.Fatalf("%+v, so this proves nothing", ready)
	}
	for got := back.next(); got.Kind != api.ChannelsChanged; got = back.next() {
		if got.Kind != api.MembersChanged {
			t.Fatalf("%+v", got)
		}
	}
	ana.expect("PUT", secret+"/members/"+id, "", 204, "")
	bo.expect("GET", thread+"/replies", "", 200, `"following":false`)
}

// mustReload checks that the page is told to load everything again.
func (p *livePage) mustReload() {
	p.t.Helper()
	if got := p.next(); got.Kind != api.Ready || got.Reload == nil || !*got.Reload {
		p.t.Fatalf("%+v, want that it must load everything again", got)
	}
}

// mustLoseAChannel checks that the page is told to load its channels again, without which one it was.
func (p *livePage) mustLoseAChannel() {
	p.t.Helper()
	got := p.next()
	if got.Kind != api.ChannelsChanged || got.ChannelId != nil || got.MessageId != nil || got.Message != nil {
		p.t.Errorf("%+v, want only that channels changed", got)
	}
}

func (b *browser) newChannel(workspace, details string) (created api.Channel) {
	b.t.Helper()
	reply := b.read("POST", workspace+"/channels", details)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &created); err != nil {
		b.t.Fatal(reply)
	}
	return created
}

// privateChannel makes a private channel with only this person in it, and returns its address.
func (b *browser) privateChannel(workspace, name string) string {
	b.t.Helper()
	return workspace + "/channels/" + b.newChannel(workspace, `{"name":"`+name+`","private":true}`).Id
}
