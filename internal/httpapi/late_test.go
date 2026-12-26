package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/aitest"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/connectedtest"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/secrets"
	"workbench/internal/skills"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

// thumbsUp is 👍 in an address.
const thumbsUp = "%F0%9F%91%8D"

// inboxItem is something in Bo's inbox, whenever TestEveryChangeChecksAgain tries a request.
const inboxItem = "00000000-0000-7000-8000-000000000001"

// Requests that have a body but change nothing, so they need no second check. They count as reading.
// The body finds the hidden messages in the tests that try every request, if anything can.
var onlyReads = map[string]string{
	"POST /api/v1/workspaces/{workspaceId}/search/messages": `{"words":"hidden"}`,
	"POST /api/v1/workspaces/{workspaceId}/search/tickets":  `{"words":"hidden"}`,
	"POST /api/v1/workspaces/{workspaceId}/tickets/named":   `{"names":["SEC-1"]}`,
	"POST /api/v1/workspaces/{workspaceId}/linked":          `{"messages":["{messageId}"],"tickets":["{ticketId}"]}`,
	"POST /api/v1/workspaces/{workspaceId}/skill-imports":   `{"address":"https://example.com"}`, // refused before anything is fetched
}

// Every request that changes something in a workspace, with a body that works.
// {channelId} is #app, {projectId} is a project there, {ticketId} and {otherId} are tickets there, {runId} is a waiting run, {personId} is Ana, and {invitationId} is a link that works. {code} is a computer's code,
// {computerId} is Ana's computer, {serviceId} is Anthropic, {toolId} is a connected tool, {agentId} is Bo's agent, {skillId} is a skill with two versions, {number} is the first, and {myComputerId} is Bo's computer.
var changes = map[string]struct {
	body       string
	ownersOnly bool
}{
	"POST /api/v1/workspaces/{workspaceId}/deletion":                                                      {deleteAcme, true},
	"PATCH /api/v1/workspaces/{workspaceId}":                                                              {`{"name":"New"}`, true},
	"PUT /api/v1/workspaces/{workspaceId}/example":                                                        {`{"decision":"accepted"}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/example":                                                     {"", false},
	"POST /api/v1/workspaces/{workspaceId}/invitations":                                                   {"", true},
	"DELETE /api/v1/workspaces/{workspaceId}/invitations/{invitationId}":                                  {"", true},
	"PATCH /api/v1/workspaces/{workspaceId}/members/{personId}":                                           {`{"role":"member"}`, true},
	"DELETE /api/v1/workspaces/{workspaceId}/members/{personId}":                                          {"", true},
	"POST /api/v1/workspaces/{workspaceId}/channels":                                                      {`{"name":"new"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/direct-messages":                                               {`{"people":["{ana}"]}`, false},
	"PATCH /api/v1/workspaces/{workspaceId}/channels/{channelId}":                                         {`{"name":"new"}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/membership":                                {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/channels/{channelId}/membership":                             {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/notify":                                    {`{"notify":"all"}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/archive":                                   {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/channels/{channelId}/archive":                                {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/private":                                   {"", true},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/members/{personId}":                        {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/channels/{channelId}/members/{personId}":                     {"", false},
	"POST /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages":                                 {newMessage(3, "late"), false},
	"PATCH /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}":                    {`{"text":"late"}`, false}, // Bo's own
	"DELETE /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}":                   {"", true},                 // Ana's
	"POST /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/replies":             {newMessage(3, "late"), false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/following":            {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/following":         {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/files/{fileId}":                                              {"", false},
	"POST /api/v1/workspaces/{workspaceId}/files":                                                         {"late", false},
	"POST /api/v1/workspaces/{workspaceId}/pairings/look-up":                                              {`{"code":"{code}"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/pairings/claim":                                                {`{"code":"{code}"}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/computers/{computerId}":                                      {"", true},
	"DELETE /api/v1/workspaces/{workspaceId}/computers/{computerId}/folders/{projectId}":                  {"", false},
	"POST /api/v1/workspaces/{workspaceId}/computers/{computerId}/check":                                  {"", false},
	"POST /api/v1/workspaces/{workspaceId}/agents":                                                        {`{"id":"` + unknownID + `","name":"New","instructions":"","computerId":"{myComputerId}"}`, false},
	"PATCH /api/v1/workspaces/{workspaceId}/agents/{agentId}":                                             {`{"instructions":{"from":"","to":"late"}}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/earlier-instructions":                       {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/archive":                                       {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/archive":                                    {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/default":                                       {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/default":                                    {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/users/{personId}":                              {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/users/{personId}":                           {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/reactions/{emoji}":    {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/reactions/{emoji}": {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/read":                                      {`{"upTo":1}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/read":                 {`{"upTo":1}`, false},
	"POST /api/v1/workspaces/{workspaceId}/projects":                                                      {`{"id":"` + newID() + `","name":"New","prefix":"NEW","homeChannelId":"{channelId}"}`, false},
	"PATCH /api/v1/workspaces/{workspaceId}/projects/{projectId}":                                         {`{"name":"New","prefix":"NEW"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/projects/{projectId}/labels":                                   {`{"id":"` + newID() + `","name":"New","color":"teal"}`, false},
	"PATCH /api/v1/workspaces/{workspaceId}/projects/{projectId}/labels/{labelId}":                        {`{"name":"New"}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/projects/{projectId}/labels/{labelId}":                       {"", false},
	"POST /api/v1/workspaces/{workspaceId}/projects/{projectId}/tickets":                                  {`{"id":"` + newID() + `","title":"New"}`, false},
	"PATCH /api/v1/workspaces/{workspaceId}/tickets/{ticketId}":                                           {`{"status":"done","title":"New"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/runs/{runId}/answer":                                           {`{"question":1,"text":"x"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/runs/{runId}/decision":                                         {`{"question":1,"decision":"once"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/runs/{runId}/messages":                                         {`{"messageId":"` + messageID(8) + `","text":"x"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/runs/{runId}/stop":                                             {"", false},
	"POST /api/v1/workspaces/{workspaceId}/runs/{runId}/accept":                                           {`{"commit":"abc"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/runs/{runId}/comments":                                         {`{"id":"` + newID() + `","text":"x"}`, false},
	"PATCH /api/v1/workspaces/{workspaceId}/runs/{runId}/comments/{commentId}":                            {`{"text":"New"}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/runs/{runId}/comments/{commentId}":                           {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/runs/{runId}/changes":                                        {"", false},
	"POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/links":                                      {`{"kind":"blocks","ticketId":"{otherId}"}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/links/{kind}/{otherId}":                   {"", false},
	"POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/suggestions/{suggestionId}/decision":        {`{"decision":"accept"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/connected-tools":                                               {`{"name":"Other","address":"https://tool.example.com/mcp"}`, true},
	"DELETE /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}":                                    {"", true},
	"PUT /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/key":                                   {`{"key":"` + toolSecret + `"}`, true},
	"POST /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/check":                                {"", true},
	"POST /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/sign-in":                              {`{"page":"{home}"}`, true},
	"POST /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/sign-in/finish":                       {`{"word":"{word}"}`, true},
	"PUT /api/v1/workspaces/{workspaceId}/connected-tools/{toolId}/level":                                 {`{"action":"list_errors","print":"x","level":"blocked"}`, true},
	"POST /api/v1/workspaces/{workspaceId}/ai/services":                                                   {newAIService("openai"), true},
	"PUT /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}":                                        {`{"key":"` + goodAIKey + `"}`, true},
	"DELETE /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}":                                     {"", true},
	"POST /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}/models":                                {"", true},
	"POST /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}/test":                                  {`{"model":"small"}`, true},
	"PUT /api/v1/workspaces/{workspaceId}/ai/services/{serviceId}/price":                                  {`{"model":"small","price":{"input":1,"output":2}}`, true},
	"PUT /api/v1/workspaces/{workspaceId}/ai/limit":                                                       {`{"monthly":5}`, true},
	"PUT /api/v1/workspaces/{workspaceId}/ai/summaries":                                                   {`{"serviceId":"{serviceId}","model":"small"}`, true},
	"PUT /api/v1/workspaces/{workspaceId}/ai/drafts":                                                      {`{"serviceId":"{serviceId}","model":"small"}`, true},
	"DELETE /api/v1/workspaces/{workspaceId}/ai/summaries":                                                {"", true},
	"DELETE /api/v1/workspaces/{workspaceId}/ai/drafts":                                                   {"", true},
	"PUT /api/v1/workspaces/{workspaceId}/ai/private-channels":                                            {"", true},
	"DELETE /api/v1/workspaces/{workspaceId}/ai/private-channels":                                         {"", true},
	"PUT /api/v1/workspaces/{workspaceId}/channels/{channelId}/ai-help":                                   {`{"kinds":[{"kind":"summaries","serviceId":"{serviceId}","service":"Anthropic"}]}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/channels/{channelId}/ai-help":                                {"", false},
	"POST /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/summary":             {`{"serviceId":"{serviceId}","service":"Anthropic"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/channels/{channelId}/summary":                                  {`{"after":0,"agreed":{"serviceId":"{serviceId}","service":"Anthropic"}}`, false},
	"POST /api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/draft":               {`{"projectId":"{projectId}","agreed":{"serviceId":"{serviceId}","service":"Anthropic"}}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/ai/notice":                                                   {"", true},
	"POST /api/v1/workspaces/{workspaceId}/skills":                                                        {`{"id":"` + newID() + `","name":"new","content":{"description":"One","instructions":"New","files":[{"path":"a.md","text":"a"}]}}`, false},
	"POST /api/v1/workspaces/{workspaceId}/skills/{skillId}/versions":                                     {`{"from":2,"content":{"description":"One","instructions":"New","files":[{"path":"a.md","text":"a"}]}}`, false},
	"POST /api/v1/workspaces/{workspaceId}/skills/{skillId}/versions/{number}/restore":                    {`{"from":2}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/skills/{skillId}":                              {`{"version":2}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/skills/{skillId}":                           {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/tools/{toolId}":                                {`{"on":true}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/tools/{toolId}/limit":                          {`{"action":"list_errors","level":"blocked"}`, false},
	"POST /api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets":                                      {`{"name":"NEW_TOKEN","website":"example.com","value":"a-made-up-value"}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets/{secretName}":                          {`{"value":"a-made-up-value"}`, false},
	"DELETE /api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets/{secretName}":                       {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/skills/{skillId}/archive":                                       {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/skills/{skillId}/archive":                                    {"", false},
	"PUT /api/v1/workspaces/{workspaceId}/notifications":                                                  {`{"off":true,"hideText":false}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/inbox/done":                                                     {`{"upTo":"` + inboxItem + `"}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/inbox/undone":                                                   {`{"doneAt":"2027-01-02T09:12:00Z"}`, false},
	"PUT /api/v1/workspaces/{workspaceId}/inbox/{itemId}/done":                                            {"", false},
	"DELETE /api/v1/workspaces/{workspaceId}/inbox/{itemId}/done":                                         {"", false},
}

// Bo's access check has passed, and then he loses his role or his access. The rest of the
// request must notice. A new request that forgets to check again fails here.
func TestEveryChangeChecksAgain(t *testing.T) {
	t.Parallel()
	// All need the same things. So they are made once, and each request gets a copy of the database.
	address, key := dbtest.Ready(t, database.Migrate), secrets.NewKey()
	first := newBrowserOn(t, address, (&aitest.Server{Key: goodAIKey}).Start(t), key, false, time.Second)
	firstBo, acme, _ := first.andBoInAcme()
	people := first.members(acme)
	me, my := acme+"/members/"+people["Bo"].Id, people["Bo"].Id
	first.expect("PATCH", me, `{"role":"owner"}`, 200, "")
	app := first.newChannel(acme, `{"name":"app"}`)
	inApp := acme + "/channels/" + app.Id
	firstBo.expect("PUT", inApp+"/membership", "", 200, "")
	firstBo.expect("POST", inApp+"/messages", newMessage(1, "Bo's"), 201, "")
	first.expect("POST", inApp+"/messages", newMessage(2, "Ana's"), 201, "")
	service := first.connectAI(acme, "anthropic").Id
	workspaceID := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	// In a project of its own, because a project with tickets can't change its prefix.
	ticket := first.createTicket(acme+"/projects/"+first.createProject(acme, "OLD", app.Id), `{"id":"`+newID()+`","title":"Old"}`)
	other := first.createTicket(acme+"/projects/"+ticket.ProjectId, `{"id":"`+newID()+`","title":"Other"}`)
	bosComputer := firstBo.connected(acme).id
	agent := firstBo.newAgent(acme, "Claude", bosComputer).Id
	projectID := first.createProject(acme, "APP", app.Id)
	filled := []string{"{workspaceId}", workspaceID, "{labelId}", first.createLabel(acme+"/projects/"+projectID, "Bug"), "{channelId}", app.Id, "{emoji}", thumbsUp,
		"{projectId}", projectID, "{ticketId}", ticket.Id, "{otherId}", other.Id, "{kind}", "blocks", "{commentId}", messageID(9), "{personId}", people["Ana"].Id, "{invitationId}", first.invite(acme).Invitation.Id, "{itemId}", inboxItem,
		"{computerId}", first.connected(acme).id, "{agentId}", agent, "{skillId}", first.newSkill(acme, "tests").Id, "{number}", "1", "{runId}", firstBo.waitingRun(ticket.Id, agent), "{myComputerId}", bosComputer, "{secretName}", "NPM_TOKEN",
		"{serviceId}", service, "{code}", first.newComputer().start().Code, "{ana}", people["Ana"].Id}
	first.log.Stop() // nobody may be connected to a database that is copied
	first.pool.Close()

	tried := 0
	for _, request := range everyRequest() {
		if !strings.Contains(request, "/workspaces/{workspaceId}") || strings.HasPrefix(request, "GET ") || onlyReads[request] != "" {
			continue
		}
		tried++
		t.Run(request, func(t *testing.T) {
			t.Parallel()
			change, known := changes[request]
			if !known {
				t.Fatal("Add this request to the list above, with a body that works")
			}
			ana := newBrowserOn(t, dbtest.Copy(t, address), (&aitest.Server{Key: goodAIKey}).Start(t), key, false, time.Second)
			bo := ana.another()
			ana.client, bo.client = first.client, firstBo.client // they are still signed in
			message := messageID(1)
			if strings.HasSuffix(request, "/summary") {
				bo.expect("POST", inApp+"/messages/"+message+"/replies", newMessage(4, "a reply"), 201, "")
				ana.turnOnSummaries(acme, service)
				ana.fake.Text = `{"about":[{"text":"A test","messages":[1]}]}`
			}
			if strings.HasSuffix(request, "/ai-help") {
				ana.turnOnSummaries(acme, service)
				ana.expect("PUT", acme+"/ai/private-channels", "", 204, "")
				ana.expect("PUT", inApp+"/private", "", 200, "")
				if strings.HasPrefix(request, "DELETE ") {
					ana.turnOnHere(inApp)
				}
			}
			if strings.HasSuffix(request, "/draft") {
				ana.turnOnDrafts(acme, service)
				ana.fake.Text = goodDraft
			}
			if strings.HasPrefix(request, "DELETE ") {
				message = messageID(2)
			}
			method, path, _ := strings.Cut(request, " ")
			if strings.HasSuffix(request, "/{otherId}") {
				ana.expect("POST", acme+"/tickets/"+ticket.Id+"/links", `{"kind":"blocks","ticketId":"`+other.Id+`"}`, 200, "")
			}
			path = strings.Replace(path, "{computerId}/folders", bosComputer+"/folders", 1) // only he can remove those
			path = strings.Replace(path, "{computerId}/check", bosComputer+"/check", 1)
			tool, word := "", ""
			if strings.Contains(request, "{toolId}") {
				tool = ana.askTool("POST", acme+"/connected-tools", newTool(ana, "Sentry"), "201").Id
				if strings.Contains(request, "/sign-in") {
					ana.tool.SignIn = &connectedtest.SignIn{Back: ana.address + "/api/v1/tool-sign-in/callback"}
				}
				if strings.HasSuffix(request, "/finish") {
					word = ana.wordFrom(ana.leavesWith(acme+"/connected-tools/"+tool, `{"page":"`+ana.address+`","app":"workngn"}`))
				}
				if _, err := ana.pool.Exec(t.Context(), "INSERT INTO connected_tool_actions (tool_id, name, description, fields, print) VALUES ($1, 'list_errors', '', '{}', 'x')", tool); err != nil {
					t.Fatal(err)
				}
			}
			fill := strings.NewReplacer(append([]string{"{toolId}", tool, "{word}", word, "{home}", ana.address, "{messageId}", message, "{fileId}", bo.upload(acme, "a", "a").Id}, filled...)...)
			path, body := fill.Replace(path), fill.Replace(change.body)
			if strings.HasSuffix(request, "/runs/{runId}/messages") {
				bo.inThread(ticket.Id, messageID(8), "x")
			}
			if strings.HasSuffix(request, "/answer") || strings.HasSuffix(request, "/decision") || strings.HasSuffix(request, "/runs/{runId}/messages") {
				if _, err := bo.pool.Exec(t.Context(), "INSERT INTO run_questions (workspace_id, run_id, number, text, choices, asked_at) SELECT workspace_id, id, 1, 'x', '{}', now() FROM runs"); err != nil {
					t.Fatal(err)
				}
				if strings.HasSuffix(request, "/decision") {
					if _, err := bo.pool.Exec(t.Context(), "UPDATE run_questions SET kind = 'command', until = now() + interval '1 hour'"); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := bo.pool.Exec(t.Context(), "UPDATE runs SET state = 'paused', computer_id = (SELECT computer_id FROM agents WHERE id = agent_id), taken_at = now(), heard_at = now(), claim = gen_random_uuid(), asked_start = 1, asked_count = 1"); err != nil {
					t.Fatal(err)
				}
			}
			if strings.Contains(request, "/comments") || strings.HasSuffix(request, "/earlier-instructions") {
				if _, err := bo.pool.Exec(t.Context(), "UPDATE runs SET state = 'finished', told = 'finished', ended_at = now()"); err != nil {
					t.Fatal(err)
				}
			}
			if strings.Contains(request, "/{suggestionId}/") {
				if _, err := bo.pool.Exec(t.Context(), "INSERT INTO ticket_suggestions (id, workspace_id, ticket_id, run_id, title, old_title) SELECT $1, t.workspace_id, t.id, r.id, 'New', t.title FROM tickets AS t, runs AS r WHERE t.id = $2", messageID(7), other.Id); err != nil {
					t.Fatal(err)
				}
				path = strings.NewReplacer(ticket.Id, other.Id, "{suggestionId}", messageID(7)).Replace(path) // the other ticket has no run
			}
			if strings.HasSuffix(request, "/{commentId}") {
				if _, err := bo.pool.Exec(t.Context(), "INSERT INTO run_comments (id, workspace_id, run_id, author_id, text) SELECT $1, workspace_id, id, $2, 'x' FROM runs", messageID(9), my); err != nil {
					t.Fatal(err)
				}
			}
			if strings.HasSuffix(request, "/accept") {
				for _, sql := range []string{
					`UPDATE runs SET state = 'finished', told = 'finished', ended_at = now(), commit_id = 'abc', work = '{"Saved":true}'`,
					"UPDATE tickets SET status = 'in_review'",
				} {
					if _, err := bo.pool.Exec(t.Context(), sql); err != nil {
						t.Fatal(err)
					}
				}
			}
			if strings.HasSuffix(request, "/example") {
				if _, err := bo.pool.Exec(t.Context(), "UPDATE examples SET user_id = $1", my); err != nil { // as if he had made the workspace
					t.Fatal(err)
				}
			}
			late := func() string {
				return bo.pastTheCheck(accounts.Account{ID: my, Name: "Bo"},
					workspaces.Workspace{ID: workspaceID, Name: "Acme", Role: workspaces.Owner}, method, path, body)
			}

			if change.ownersOnly {
				ana.expect("PATCH", me, `{"role":"member"}`, 200, "")
				before := bo.everything()
				if got := late(); !strings.HasPrefix(got, "403 ") {
					t.Errorf("as a member: %s", got)
				}
				if bo.everything() != before {
					t.Error("as a member, it changed something")
				}
			}
			ana.expect("DELETE", me, "", 204, "")
			item := "INSERT INTO inbox_items (id, workspace_id, user_id, kind, text) VALUES ('" + inboxItem + "', '" + workspaceID + "', '" + my + "', 'x', 'x') ON CONFLICT DO NOTHING"
			if _, err := bo.pool.Exec(t.Context(), item); err != nil {
				t.Fatal(err)
			}
			before := bo.everything()
			if got, outsider := late(), bo.read("GET", "/api/v1/workspaces/"+unknownID+"/members", ""); got != outsider {
				t.Errorf("after removal: %s, want %s", got, outsider)
			}
			if bo.everything() != before {
				t.Error("after removal, it changed something")
			}

			// The same request works for an owner. So the refusals above weren't about anything else.
			for _, sql := range []string{
				"UPDATE members SET role = 'owner', removed_at = NULL",
				"UPDATE computers SET disconnected_at = NULL",
				"UPDATE agents SET archived_at = NULL",
				"INSERT INTO agent_secrets (workspace_id, agent_id, computer_id, name, website, sealed) SELECT workspace_id, id, computer_id, 'NPM_TOKEN', 'example.com', 'x' FROM agents",
				"INSERT INTO channel_members (workspace_id, channel_id, user_id) SELECT workspace_id, '" + app.Id + "', user_id FROM members ON CONFLICT DO NOTHING",
			} {
				if _, err := bo.pool.Exec(t.Context(), sql); err != nil {
					t.Fatal(err)
				}
			}
			works := "2"
			if strings.HasSuffix(request, "{computerId}/check") {
				works = `409 {"code":"computer_offline"` // it's his, but this second server has no connections
			}
			if strings.HasSuffix(request, "/sign-in/finish") {
				works = `409 {"code":"tool_sign_in_failed"` // it's sent without the cookie of the app that began
			}
			if got := late(); !strings.HasPrefix(got, works) {
				t.Errorf("as an owner: %s", got)
			}
		})
	}
	if tried != len(changes) {
		t.Errorf("%d requests change something, but the list has %d", tried, len(changes))
	}
}

// Bo sends from many places without a pause. That must not keep the removal waiting.
func TestABusyPersonCanBeRemoved(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	id := ana.members(acme)["Bo"].Id
	var busy sync.WaitGroup
	defer busy.Wait()
	var started atomic.Int32
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	for sender := range 20 {
		busy.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				if reply, err := bo.try("POST", general+"/messages", newMessage(sender*100_000+n, "x")); err != nil || !strings.HasPrefix(reply, "201 ") {
					if n == 0 {
						t.Errorf("sender %d couldn't start: %s %v", sender, reply, err)
					}
					return
				}
				if n == 0 {
					started.Add(1)
				}
			}
		})
	}
	waitForRequests(t, 20, func() int { return int(started.Load()) })
	start := time.Now()
	ana.expect("DELETE", acme+"/members/"+id, "", 204, "")
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the removal took %v", took)
	}
}

// Everything that locks a member, a link, a channel or the counter, all at once. Two changes
// that lock in a different order would wait for each other until the database refuses one.
func TestNothingWaitsForever(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	id := ana.members(acme)["Bo"].Id
	var app api.Channel
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("POST", acme+"/channels", `{"name":"app"}`), "201 ")), &app); err != nil {
		t.Fatal(err)
	}
	if _, err := ana.pool.Exec(t.Context(), `INSERT INTO sign_in_attempts (key, attempts) VALUES ('new-code-address:127.0.0.1', -1000)`); err != nil {
		t.Fatal(err) // many computers from one address
	}
	links := make([]api.NewInvitation, 15) // each job runs this often
	for i := range links {
		links[i] = ana.invite(acme)
	}
	inApp, person := acme+"/channels/"+app.Id, acme+"/members/"+id
	secret := ana.privateChannel(acme, "secret")
	later := make([]string, len(links)) // channels that become private
	for i := range later {
		later[i] = ana.newChannel(acme, fmt.Sprintf(`{"name":"later-%d"}`, i)).Id
	}
	ana.expect("POST", general+"/messages", newMessage(5000, "first"), 201, "")
	first := general + "/messages/" + messageID(5000)
	one, two := ana.createProject(acme, "ONE", app.Id), ana.createProject(acme, "TWO", general[strings.LastIndex(general, "/")+1:])
	inOne := ana.createTicket(acme+"/projects/"+one, `{"id":"`+newID()+`","title":"x"}`).Id
	inTwo := ana.createTicket(acme+"/projects/"+two, `{"id":"`+newID()+`","title":"x"}`).Id
	bosID, anasID := id, ana.members(acme)["Ana"].Id
	accept := func(n int) string {
		reply, err := bo.try("POST", "/api/v1/invitations/accept", `{"code":"`+links[n].Code+`"}`)
		return fmt.Sprint(reply, err)
	}
	ask := func(who *browser, method, path, body string) string {
		reply, err := who.try(method, path, body)
		return fmt.Sprint(reply, err)
	}
	serviceID, other := ana.connectAI(acme, "anthropic").Id, ana.connectAI(acme, "openai").Id
	service := acme + "/ai/services/" + serviceID
	ana.turnOnSummaries(acme, serviceID)
	ana.fake.Text = `{"about":[{"text":"A test","messages":[1]}]}`
	cy := ana.another()
	cy.expect("POST", "/api/v1/accounts", `{"name":"Cy","email":"cy@example.com","password":"a few random words","invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
	others := ana.members(acme)
	var added atomic.Int32                             // so that this can't pass without doing anything
	addTo := func(who *browser, other string) string { // creates a private channel and adds someone to it
		reply := ask(who, "POST", acme+"/channels", `{"name":"mine","private":true}`)
		var mine api.Channel
		if json.NewDecoder(strings.NewReader(strings.TrimPrefix(reply, "201 "))).Decode(&mine) != nil {
			return reply // they were removed
		}
		put := ask(who, "PUT", acme+"/channels/"+mine.Id+"/members/"+other, "")
		if strings.HasPrefix(put, "204 ") {
			added.Add(1)
		}
		return reply + put
	}
	// Whoever is removed comes back at once. The link may end first, because every removal ends all links, also
	// the other person's. Without another try, someone could be away for the whole test.
	comesBack := func(who *browser) (all string) {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
			reply := ask(ana, "POST", acme+"/invitations", "")
			var link api.NewInvitation
			if err := json.NewDecoder(strings.NewReader(strings.TrimPrefix(reply, "201 "))).Decode(&link); err != nil {
				return "server_error: no link: " + reply
			}
			back := ask(who, "POST", "/api/v1/invitations/accept", `{"code":"`+link.Code+`"}`)
			all += reply + back
			if strings.HasPrefix(back, "200 ") {
				return all
			}
		}
		return "server_error: never came back: " + all
	}
	// Someone who is away is refused at once, and would use up all their turns in a moment.
	untilBack := func(try func() (reply string, away bool)) string {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
			if reply, away := try(); !away || strings.Contains(reply, "server_error") {
				return reply
			}
			time.Sleep(5 * time.Millisecond)
		}
		return "server_error: away for too long"
	}
	var written, cleared atomic.Int32                 // so that this can't pass without doing anything
	talk := func(who *browser, first, n int) string { // starts a conversation, and does everything in it. It may be closed at any moment
		reply := untilBack(func() (string, bool) {
			reply := ask(who, "POST", acme+"/direct-messages", []string{
				`{"people":["` + id + `","` + others["Ana"].Id + `"]}`, `{"people":["` + id + `","` + others["Ana"].Id + `","` + others["Cy"].Id + `"]}`,
			}[n%2])
			return reply, !strings.HasPrefix(reply, "200 ")
		})
		var started api.Conversation
		if err := json.NewDecoder(strings.NewReader(strings.TrimPrefix(reply, "200 "))).Decode(&started); err != nil {
			return "server_error: no conversation: " + reply
		}
		place := acme + "/channels/" + started.Id
		message := place + "/messages/" + messageID(first+n)
		sent := ask(who, "POST", place+"/messages", newMessage(first+n, "<@channel>"))
		if strings.HasPrefix(sent, "201 ") {
			written.Add(1)
		}
		return reply + sent +
			ask(who, "POST", message+"/replies", newMessage(first+500+n, "x")) +
			ask(who, "PATCH", message, `{"text":"<@person:`+id+`>"}`) +
			ask(who, "PUT", place+"/read", fmt.Sprintf(`{"upTo":%d}`, n+1)) +
			ask(who, "DELETE", message, "") + ask(who, "GET", acme+"/direct-messages", "")
	}
	// One person's changes take turns, so a circle needs several people. These do nothing else.
	newcomer := func(name string) (who *browser, id string) {
		who = ana.another()
		who.expect("POST", "/api/v1/accounts", `{"name":"`+name+`","email":"`+name+`@example.com","password":"a few random words","invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
		return who, ana.members(acme)[name].Id
	}
	sam, _ := newcomer("Sam")
	kim, kims := newcomer("Kim")
	lee, lees := newcomer("Lee")
	inboxes := func(n int) string { // Kim looks at threads and clears the inbox, while the others change what is in there
		mine := sam.newChannel(acme, `{"name":"mine","private":true}`).Id
		place, call := acme+"/channels/"+mine, "<@person:"+kims+">"
		message := func(i int) string { return place + "/messages/" + messageID(20_000+20*n+i) }
		send := func(who *browser, i int, text string) string {
			return ask(who, "POST", place+"/messages", newMessage(20_000+20*n+i, text))
		}
		reply := func(who *browser, first, i int, text string) string {
			return ask(who, "POST", message(first)+"/replies", newMessage(20_000+20*n+i, text))
		}
		atOnce := func(do ...func() string) string {
			answers := make([]string, len(do))
			var all sync.WaitGroup
			for i := range do {
				all.Go(func() { answers[i] = do[i]() })
			}
			all.Wait()
			return strings.Join(answers, "")
		}
		// Starts them one after another while something they need is taken, so that they all meet.
		whileTaken := func(what string, do ...func() string) string {
			taken, err := ana.pool.Begin(ana.t.Context())
			if err != nil {
				return "server_error: starting inbox transaction: " + err.Error()
			}
			defer taken.Rollback(context.Background())
			if _, err := taken.Exec(ana.t.Context(), what+" FOR NO KEY UPDATE"); err != nil {
				return "server_error: it isn't taken: " + err.Error()
			}
			answers := make([]string, len(do))
			var all sync.WaitGroup
			var finished atomic.Int32
			for i := range do {
				all.Go(func() {
					answers[i] = do[i]()
					finished.Add(1)
				})
				// Clearing an inbox can finish without needing the counter.
				for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
					var blocked int
					// Use the holder's connection even when all the others are busy.
					_, err := taken.Exec(ana.t.Context(), "SELECT pg_stat_clear_snapshot()")
					if err == nil {
						err = taken.QueryRow(ana.t.Context(), `SELECT count(*) FROM pg_stat_activity
							WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&blocked)
					}
					if err != nil || time.Now().After(end) {
						taken.Rollback(context.Background())
						all.Wait()
						return fmt.Sprintf("server_error: waiting for inbox request %d to finish or block on %s: %v", i+1, what, err)
					}
					if blocked+int(finished.Load()) >= i+1 {
						break
					}
				}
			}
			err = taken.Commit(context.Background())
			all.Wait()
			if err != nil {
				return "server_error: releasing inbox requests: " + err.Error()
			}
			return strings.Join(answers, "")
		}
		clearAll := func() string {
			return ask(kim, "PUT", acme+"/inbox/done", `{"upTo":"ffffffff-ffff-ffff-ffff-ffffffffffff"}`)
		}
		four := func(from int, do func(i int) string) func() string {
			return func() (all string) {
				for i := range 4 {
					all += do(from + i)
				}
				return all
			}
		}
		said := ask(sam, "PUT", place+"/members/"+kims, "") + ask(sam, "PUT", place+"/members/"+lees, "")

		// The first look at a thread, during its first reply. Both store Kim's mark there.
		said += send(kim, 0, "x") + atOnce(
			func() string { return reply(lee, 0, 1, "x") },
			func() string { return ask(kim, "PUT", message(0)+"/read", `{"upTo":100000}`) },
		)
		// Older items become mentions, newer ones end, and Kim clears them all. The newer ones are in
		// another channel, because changes in one channel take turns.
		said += send(sam, 2, call) +
			four(3, func(i int) string { return reply(sam, 2, i, "x") })() +
			four(7, func(i int) string { return ask(lee, "POST", general+"/messages", newMessage(20_000+20*n+i, call)) })() +
			whileTaken("SELECT 1 FROM workspaces",
				four(3, func(i int) string { return ask(sam, "PATCH", message(i), `{"text":"`+call+`"}`) }),
				four(7, func(i int) string { return ask(lee, "DELETE", general+"/messages/"+messageID(20_000+20*n+i), "") }),
				clearAll,
			)
		// Kim loses the channel, and clears what is in there. Both need the same items. The one in the
		// middle is taken, so if they came from two sides, each would hold what the other needs next.
		said += send(sam, 11, call) + send(sam, 12, call) + send(sam, 13, call) +
			whileTaken("SELECT 1 FROM inbox_items WHERE message_id = '"+messageID(20_000+20*n+12)+"'",
				func() string { return ask(sam, "DELETE", place+"/members/"+kims, "") }, clearAll)
		if strings.Contains(said, `"code":`) { // all of this is allowed, so nothing may be refused
			return "server_error: something was refused: " + said[strings.Index(said, `"code":`):]
		}
		return said
	}
	jobs := []func(n int) string{
		func(n int) string { return ask(ana, "PUT", service, `{"key":"`+goodAIKey+`"}`) },
		func(n int) string { return ask(bo, "POST", service+"/test", `{"model":"small"}`) },
		func(n int) string { return addTo(ana, id) },
		func(n int) string { return addTo(bo, others["Ana"].Id) },
		func(n int) string { return addTo(cy, id) },
		func(n int) string { return addTo(bo, others["Cy"].Id) },
		func(n int) string { // Cy comes and goes, so that a removal of Bo may not know about Cy
			return ask(ana, "DELETE", acme+"/members/"+others["Cy"].Id, "") + comesBack(cy)
		},
		func(n int) string { // at no moment does someone who was removed have a place in a channel, only in conversations
			for range 20 {
				var left int
				err := ana.pool.QueryRow(ana.t.Context(), `SELECT count(*) FROM channel_members JOIN members USING (workspace_id, user_id)
					JOIN channels AS c ON c.id = channel_id WHERE removed_at IS NOT NULL AND c.direct_key IS NULL`).Scan(&left)
				if err != nil || left > 0 {
					return fmt.Sprint("server_error: places of removed people: ", left, err)
				}
			}
			return ""
		},
		func(n int) string {
			return ask(bo, "POST", first+"/summary", `{"serviceId":"`+serviceID+`","service":"Anthropic"}`)
		},
		func(n int) string {
			return ask(ana, "POST", first+"/summary", `{"serviceId":"`+other+`","service":"OpenAI"}`)
		},
		func(n int) string {
			return ask(ana, "PUT", acme+"/ai/summaries", `{"serviceId":"`+[]string{serviceID, other}[n%2]+`","model":"small"}`)
		},
		func(n int) string {
			return ask(bo, "POST", general+"/summary", `{"after":0,"agreed":{"serviceId":"`+serviceID+`","service":"Anthropic"}}`)
		},
		func(n int) string { // it needs both channels, and which one has the lower ID is chance
			return ask(cy, "POST", first+"/draft", `{"projectId":"`+[]string{one, two}[n%2]+`","agreed":{"serviceId":"`+serviceID+`","service":"Anthropic"}}`)
		},
		func(n int) string {
			return ask(ana, "PUT", acme+"/ai/drafts", `{"serviceId":"`+[]string{serviceID, other}[n%2]+`","model":"small"}`)
		},
		func(n int) string { return ask(ana, "PUT", acme+"/ai/limit", `{"monthly":50000000000}`) },
		func(n int) string { return talk(ana, 8000, n) },
		func(n int) string { return talk(bo, 9000, n) },
		func(n int) string { return talk(cy, 10_000, n) },
		func(n int) string { return ask(bo, "POST", general+"/messages", newMessage(n, "x")) },
		func(n int) string { return ask(ana, "POST", general+"/messages", newMessage(1000+n, "x")) },
		func(n int) string { return ask(bo, "POST", first+"/replies", newMessage(2000+n, "x")) },
		func(n int) string { // mentions, also of someone who comes and goes, in every way they can change
			ask(ana, "POST", first+"/replies", newMessage(6000+n, "<@channel><@person:"+id+">"))
			text := []string{"x", "<@person:" + id + ">", "<@channel>"}[n%3]
			return ask(ana, "PATCH", general+"/messages/"+messageID(6000+n), `{"text":"`+text+`"}`) +
				ask(ana, "POST", secret+"/messages", newMessage(7000+n, "<@person:"+id+">"))
		},
		func(n int) string { // and he clears them
			var inbox api.InboxPage
			ask(ana, "POST", general+"/messages", newMessage(11_000+n, "<@person:"+id+">")) // so that there is something
			reply := untilBack(func() (string, bool) {
				reply := ask(bo, "GET", acme+"/inbox", "")
				return reply, !strings.HasPrefix(reply, "200 ")
			})
			if err := json.NewDecoder(strings.NewReader(strings.TrimPrefix(reply, "200 "))).Decode(&inbox); err != nil {
				return "server_error: no inbox: " + reply
			}
			if len(inbox.Items) == 0 {
				return reply
			}
			newest := inbox.Items[0].Id
			one, all := ask(bo, []string{"PUT", "DELETE"}[n%2], acme+"/inbox/"+newest+"/done", ""), ask(bo, "PUT", acme+"/inbox/done", `{"upTo":"`+newest+`"}`)
			if strings.HasPrefix(all, "200 ") {
				cleared.Add(1)
			}
			return one + all
		},
		func(n int) string { return ask(ana, "POST", first+"/replies", newMessage(3000+n, "x")) },
		func(n int) string { return ask(ana, "DELETE", general+"/messages/"+messageID(2000+n), "") },
		func(n int) string { return ask(ana, "PATCH", first, fmt.Sprintf(`{"text":"%d"}`, n)) },
		func(n int) string { return ask(bo, []string{"PUT", "DELETE"}[n%2], first+"/following", "") },
		func(n int) string { return ask(bo, []string{"PUT", "DELETE"}[n%2], first+"/reactions/"+thumbsUp, "") },
		func(n int) string { return ask(ana, []string{"PUT", "DELETE"}[n%2], first+"/reactions/"+thumbsUp, "") },
		func(n int) string { return ask(bo, "PUT", general+"/read", fmt.Sprintf(`{"upTo":%d}`, n+1)) },
		func(n int) string { return ask(bo, "PUT", first+"/read", fmt.Sprintf(`{"upTo":%d}`, 40-n)) },
		func(n int) string { return ask(bo, []string{"PUT", "DELETE"}[n%2], inApp+"/membership", "") },
		func(n int) string { return ask(bo, []string{"PUT", "DELETE"}[n%2], inApp+"/archive", "") },
		// Projects in both channels swap their prefixes, while others want the same ones.
		func(n int) string {
			return ask(ana, "PATCH", acme+"/projects/"+one, `{"prefix":"`+[]string{"TWO", "ONE", "SIX"}[n%3]+`"}`)
		},
		func(n int) string {
			return ask(bo, "PATCH", acme+"/projects/"+two, `{"prefix":"`+[]string{"ONE", "SIX", "TWO"}[n%3]+`"}`)
		},
		func(n int) string {
			prefix := []string{"ONE", "TWO", "NEW" + string(rune('A'+n%26))}[n%3]
			return ask(ana, "POST", acme+"/projects", `{"id":"`+newID()+`","name":"x","prefix":"`+prefix+`","homeChannelId":"`+app.Id+`"}`)
		},
		// Both create tickets in both projects, and Bo sends some of them twice.
		func(n int) string {
			return ask(ana, "POST", acme+"/projects/"+[]string{one, two}[n%2]+"/tickets", `{"id":"`+newID()+`","title":"x"}`)
		},
		func(n int) string {
			project, body := acme+"/projects/"+[]string{two, one}[n%2], `{"id":"`+newID()+`","title":"x"}`
			return ask(bo, "POST", project+"/tickets", body) + ask(bo, "POST", project+"/tickets", body)
		},
		// Both turn the same new messages into tickets, in projects of the other channel.
		func(n int) string {
			body := `{"id":"` + newID() + `","title":"x","thread":{"channelId":"` + app.Id + `","messageId":"` + messageID(6000+n) + `"}}`
			return ask(ana, "POST", inApp+"/messages", newMessage(6000+n, "x")) + ask(ana, "POST", acme+"/projects/"+two+"/tickets", body)
		},
		func(n int) string {
			from := `{"id":"` + newID() + `","title":"x","thread":{"channelId":"` + general[strings.LastIndex(general, "/")+1:] + `","messageId":"` + messageID(1000+n) + `"}}`
			return ask(bo, "POST", acme+"/projects/"+one+"/tickets", from) + ask(ana, "POST", acme+"/projects/"+two+"/tickets", from)
		},
		// Both change the same two tickets, and give them to each other.
		func(n int) string {
			return ask(ana, "PATCH", acme+"/tickets/"+[]string{inOne, inTwo}[n%2], `{"status":"`+[]string{"done", "todo"}[n/2%2]+`","assigneeId":"`+bosID+`","place":{}}`)
		},
		func(n int) string {
			return ask(bo, "PATCH", acme+"/tickets/"+[]string{inTwo, inOne}[n%2], `{"title":"`+fmt.Sprint(n)+`","assigneeId":"`+[]string{anasID, ""}[n%2]+`"}`)
		},
		// Both link the same two tickets, from both sides and in both directions.
		func(n int) string {
			links := acme + "/tickets/" + []string{inOne, inTwo}[n%2] + "/links"
			other := []string{inTwo, inOne}[n%2]
			return ask(ana, "POST", links, `{"kind":"blocks","ticketId":"`+other+`"}`) + ask(ana, "DELETE", links+"/blocks/"+other, "")
		},
		func(n int) string {
			links := acme + "/tickets/" + []string{inTwo, inOne}[n/2%2] + "/links"
			other := []string{inOne, inTwo}[n/2%2]
			return ask(bo, "POST", links, `{"kind":"blocks","ticketId":"`+other+`"}`) + ask(bo, "DELETE", links+"/blocks/"+other, "")
		},
		func(n int) string { return ask(bo, "PUT", general+"/archive", "") }, // refused, but locks #general
		func(n int) string { return ask(ana, []string{"PUT", "DELETE"}[n%2], secret+"/members/"+id, "") },
		func(n int) string { return ask(bo, "POST", secret+"/messages", newMessage(4000+n, "x")) },
		func(n int) string { return ask(bo, "DELETE", secret+"/membership", "") },
		func(n int) string { return ask(ana, "PUT", inApp+"/members/"+id, "") },
		func(n int) string { return ask(ana, "PUT", acme+"/channels/"+later[n]+"/private", "") },
		func(n int) string {
			return ask(bo, []string{"PUT", "DELETE"}[n%2], acme+"/channels/"+later[n]+"/membership", "")
		},
		func(n int) string { return ask(ana, "PATCH", person, `{"role":"owner"}`) },
		func(n int) string { return ask(bo, "PATCH", person, `{"role":"member"}`) },
		accept,
		func(n int) string { // connects a computer as Bo, says yes and comes online. He may be removed in the middle
			computer := ana.newComputer()
			reply, err := computer.try("POST", "/api/v1/runner/pairing", laptop)
			var code api.NewCode
			if err == nil {
				err = json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &code)
			}
			if err != nil {
				return fmt.Sprint("server_error: no code: ", reply, err)
			}
			claimed := ask(bo, "POST", acme+"/pairings/claim", `{"code":"`+code.Code+`"}`)
			said := ask(computer.browser, "POST", "/api/v1/runner/pairing/answer", `{"connect":true}`)
			if conn, _, err := computer.dialRunner(); err == nil { // online for a moment
				conn.Write(ana.t.Context(), websocket.MessageText, []byte(hello))
				conn.Read(ana.t.Context())
				conn.CloseNow()
			}
			return claimed + said
		},
		func(n int) string { // disconnects every computer there is
			var list api.ComputerList
			reply := ask(ana, "GET", acme+"/computers", "")
			json.NewDecoder(strings.NewReader(strings.TrimPrefix(reply, "200 "))).Decode(&list)
			for _, computer := range list.Computers {
				reply += ask(ana, "DELETE", acme+"/computers/"+computer.Id, "")
			}
			return reply
		},
		func(n int) string { return ask(bo, "DELETE", acme+"/invitations/"+links[n].Invitation.Id, "") },
		func(n int) string {
			if n%4 != 0 {
				return ""
			}
			return ask(ana, "DELETE", person, "") + comesBack(bo)
		},
	}
	var all sync.WaitGroup
	for i, job := range jobs {
		all.Go(func() {
			for n := range links {
				if got := job(n); strings.Contains(got, "server_error") {
					t.Errorf("job %d: %s", i, got)
					return
				}
			}
		})
	}
	all.Wait()
	// Alone, because all of the above together leaves no free connection to the database. Then these
	// wouldn't meet.
	for n := range 10 {
		if got := inboxes(n); strings.Contains(got, "server_error") {
			t.Fatalf("inboxes: %s", got)
		}
	}
	if written.Load() == 0 || cleared.Load() == 0 {
		t.Errorf("%d direct messages were sent and the inbox was cleared %d times, so this proves nothing", written.Load(), cleared.Load())
	}
	if added.Load() == 0 {
		t.Error("nobody was added")
	}
}

// pastTheCheck sends a request as if the access check had just let this person in.
func (b *browser) pastTheCheck(account accounts.Account, workspace workspaces.Workspace, method, path, body string) string {
	machines := computers.New(b.pool, b.log, accounts.New(b.pool, false))
	queue := runs.New(b.pool, b.log, tickets.Rights{})
	s := server{
		db: b.pool, accounts: accounts.New(b.pool, false), workspaces: workspaces.New(b.pool, b.log),
		channels: channels.New(b.pool, b.log), messages: messages.New(b.pool, b.log), files: b.files, projects: projects.New(b.pool, b.log),
		tickets: tickets.New(b.pool, b.log, queue), runs: queue, ai: b.ai, connected: b.tools, events: b.log,
		computers: machines, agents: withSecrets(agents.New(b.pool, b.log, machines)), skills: skills.New(b.pool, b.log),
	}
	routes := s.chooseSession(api.HandlerFromMux(s, http.NewServeMux()))
	ctx := context.WithValue(b.t.Context(), workspaceKey{}, workspace)
	ctx = context.WithValue(ctx, accountKey{}, account)
	reply, request := httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	if address, err := url.Parse(b.address); err == nil {
		for _, cookie := range b.client.Jar.Cookies(address) { // they are still signed in
			request.AddCookie(cookie)
		}
	}
	routes.ServeHTTP(reply, request)
	return fmt.Sprint(reply.Code, " ", reply.Body)
}

// everything returns all that the database holds about workspaces, to see whether it changed.
func (b *browser) everything() (all string) {
	b.t.Helper()
	for _, table := range []string{"workspaces", "examples", "members", "invitations", "channels", "channel_members", "messages", "files", "thread_followers", "reactions", "read_marks", "inbox_items", "projects", "tickets", "ticket_changes", "ticket_suggestions", "ticket_links", "labels", "ticket_labels", "connected_tools", "connected_tool_actions", "ai_services", "ai_limits", "ai_prices", "ai_requests", "ai_notices", "ai_uses", "ai_channels", "events", "pairings", "computers", "agents", "agent_users", "agent_secrets", "agent_tools", "agent_tool_limits", "computer_programs", "agent_programs", "run_tools", "run_tool_actions", "run_calls", "skills", "skill_versions", "skill_files", "agent_skills", "runs", "run_parts", "run_log", "tool_sign_ins"} {
		var lines string
		if err := b.pool.QueryRow(b.t.Context(), "SELECT coalesce(string_agg(t::text, E'\\n' ORDER BY t::text), '') FROM "+table+" AS t").Scan(&lines); err != nil {
			b.t.Fatal(err)
		}
		all += table + "\n" + lines + "\n"
	}
	return all
}
