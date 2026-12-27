package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/api"
	"workbench/internal/computers"
	"workbench/internal/workspaces"
)

// The public page promises this: everybody in the workspace can read an agent's instructions.
func TestAgentJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bo.expect("GET", acme+"/agents", "", 200, `{"agents":[]}`)
	laptop, desktop := bo.connected(acme), bo.connected(acme)
	anas := ana.connected(acme)
	page := ana.watch(acme, "")
	page.next()

	made := bo.newAgent(acme, "Claude", laptop.id)
	if made.Name != "Claude" || made.OwnerName != "Bo" || made.Status != api.AgentStatusOffline || made.ComputerId != laptop.id ||
		made.ComputerName == "" || made.LastSeenAt.IsZero() || made.Archived {
		t.Errorf("%+v", made)
	}
	if got := page.next(); got.Kind != api.AgentsChanged {
		t.Errorf("Ana's page hears %q", got.Kind)
	}
	one := acme + "/agents/" + made.Id
	bo.expect("PATCH", one, `{"instructions":{"from":"","to":"Run the tests."}}`, 200, `"instructions":"Run the tests."`)
	ana.expect("GET", acme+"/agents", "", 200, `"instructions":"Run the tests."`) // everyone can read them
	bo.expect("PATCH", one, `{"computerId":{"from":"`+laptop.id+`","to":"`+desktop.id+`"}}`, 200, desktop.id)
	bo.expect("PATCH", one, `{"instructions":{"from":"","to":"Old"}}`, 409, `"changed_meanwhile"`)
	bo.expect("PATCH", one, `{"instructions":{"to":"No from"}}`, 409, `"changed_meanwhile"`) // so nobody can forget it
	full := strings.Repeat("😀", 10_000)
	bo.expect("PATCH", one, `{"instructions":{"from":"Run the tests.","to":"`+full+`"}}`, 200, full)
	bo.expect("PATCH", one, `{"instructions":{"from":"`+full+`","to":"`+strings.Repeat("🙂", 10_000)+`"}}`, 200, "🙂")
	bo.expect("PUT", one+"/archive", "", 200, `"archived":true`)
	bo.expect("PATCH", one, `{"name":{"from":"Claude","to":"New"}}`, 409, `"agent_archived"`)
	bo.expect("DELETE", one+"/archive", "", 200, `"archived":false`)

	// What goes wrong has its own words.
	create := func(name, instructions, computer string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"instructions":%q,"computerId":%q}`, newID(), name, instructions, computer)
	}
	bo.expect("POST", acme+"/agents", create("claude", "", laptop.id), 409, `"name_taken"`)
	bo.expect("POST", acme+"/agents", create(" ", "", laptop.id), 400, "The name must have")
	bo.expect("POST", acme+"/agents", create("New", strings.Repeat("a", 10_001), laptop.id), 400, "10,000")
	bo.expect("POST", acme+"/agents", create("New", "", anas.id), 403, "your own computers")
	bo.expect("POST", acme+"/agents", create("New", "", unknownID), 404, "This computer doesn't exist")
	bo.expect("POST", acme+"/agents", `{"id":"x","name":"New","instructions":"","computerId":"`+laptop.id+`"}`, 400, `"invalid_request"`)
	ana.expect("POST", acme+"/agents", fmt.Sprintf(`{"id":%q,"name":"New","instructions":"","computerId":%q}`, made.Id, anas.id), 409, `"id_taken"`)
	bo.expect("POST", acme+"/agents", "{", 400, `"invalid_request"`)
	bo.expect("PATCH", acme+"/agents/"+unknownID, "{}", 404, "This agent doesn't exist")
	for _, refused := range [][3]string{{"PATCH", one, `{"name":{"from":"Claude","to":"Ana's"}}`}, {"PUT", one + "/archive", ""}, {"DELETE", one + "/archive", ""}} {
		ana.expect(refused[0], refused[1], refused[2], 403, "someone else's agent") // although Ana owns the workspace
	}
}

// The public page promises this: everybody in the workspace sees who may use an agent.
func TestSharingJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.newAgent(acme, "Claude", bo.connected(acme).id)
	if bos.Users == nil || len(bos.Users) != 0 {
		t.Errorf("%+v", bos.Users)
	}
	people := ana.members(acme)
	users := acme + "/agents/" + bos.Id + "/users/"
	page := ana.watch(acme, "")
	page.next()
	hears := func(step string, want api.LiveUpdateKind) {
		t.Helper()
		if got := page.next(); got.Kind != want {
			t.Errorf("%s: Ana's page hears %q", step, got.Kind)
		}
	}
	shared := `"users":[{"id":"` + people["Ana"].Id + `","name":"Ana"}]`
	ana.expect("PUT", users+people["Ana"].Id, "", 403, "someone else's agent") // she can't let herself in
	bo.expect("PUT", users+people["Ana"].Id, "", 200, shared)
	hears("shared", api.AgentsChanged)
	ana.expect("GET", acme+"/agents", "", 200, shared)
	ana.expect("DELETE", users+people["Ana"].Id, "", 403, "someone else's agent")
	bo.expect("PUT", users+unknownID, "", 404, "This person doesn't belong to the workspace")
	bo.expect("PUT", acme+"/agents/"+unknownID+"/users/"+people["Ana"].Id, "", 404, "This agent doesn't exist")
	bo.expect("DELETE", users+people["Ana"].Id, "", 200, `"users":[]`)
	hears("taken back", api.AgentsChanged)
	bo.expect("PUT", acme+"/agents/"+bos.Id+"/archive", "", 200, "")
	bo.expect("PUT", users+people["Ana"].Id, "", 409, `"agent_archived"`)
}

// Each person sees only their own default, in the list of agents.
func TestTheDefaultAgentIsYourOwn(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.newAgent(acme, "Claude", bo.connected(acme).id)
	first := acme + "/agents/" + bos.Id + "/default"
	ana.expect("PUT", first, "", 403, "You can't use this agent")
	bo.expect("PUT", first, "", 204, "")
	if got := bo.defaultAgent(acme); got != bos.Id {
		t.Errorf("Bo sees %q", got)
	}
	if got := ana.defaultAgent(acme); got != "" {
		t.Errorf("Ana sees %s", got)
	}
	bo.expect("PUT", acme+"/agents/"+unknownID+"/default", "", 404, "This agent doesn't exist")
	bo.expect("DELETE", first, "", 204, "")
	bo.expect("DELETE", first, "", 204, "") // once more changes nothing
	if got := bo.defaultAgent(acme); got != "" {
		t.Errorf("Bo still sees %s", got)
	}
}

// Nobody asks for the state of an agent: open pages hear that its computer came or went, and that
// its owner was removed. The list then says what is true now.
func TestAnAgentsStateIsLive(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	first, second := bo.connected(acme), bo.connected(acme)
	made := bo.newAgent(acme, "Claude", first.id)
	page := ana.watch(acme, "")
	page.next()
	expect := func(step string, news api.LiveUpdateKind, want api.AgentStatus, archived bool) {
		t.Helper()
		if got := page.next(); got.Kind != news {
			t.Errorf("%s: Ana's page hears %q", step, got.Kind)
		}
		list := ana.agents(acme)
		if len(list) != 1 || list[0].Status != want || list[0].Archived != archived {
			t.Errorf("%s: %+v", step, list)
		}
	}
	open := first.online(hello)
	expect("online", api.ComputersChanged, api.AgentStatusOnline, false)
	open.CloseNow()
	expect("offline", api.ComputersChanged, api.AgentStatusOffline, false)
	ana.expect("DELETE", acme+"/computers/"+first.id, "", 204, "")
	expect("disconnected", api.ComputersChanged, api.AgentStatusNeedsComputer, false)
	second.online(hello)
	page.next()
	bo.expect("PATCH", acme+"/agents/"+made.Id, `{"computerId":{"from":"`+first.id+`","to":"`+second.id+`"}}`, 200, `"status":"online"`)
	expect("moved", api.AgentsChanged, api.AgentStatusOnline, false)
	ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
	expect("removed", api.MembersChanged, api.AgentStatusNeedsComputer, true)
}

// A computer that was just disconnected may still have its connection for a moment.
func TestAnAgentIsNeverOnlineWithoutAComputer(t *testing.T) {
	t.Parallel()
	var machines *computers.Service
	ana, _, acme, _ := twoInAcmeWith(t, time.Minute, func(s *server) { machines = s.computers })
	computer := ana.connected(acme)
	ana.newAgent(acme, "Claude", computer.id)
	// Hold the connection ourselves. A runner can hear about the disconnect and close
	// before the page asks for the agents.
	known, err := machines.Find(t.Context(), computers.HashKey(computer.key))
	if err != nil {
		t.Fatal(err)
	}
	open, err := machines.GoOnline(t.Context(), known, computers.Details{Name: "Laptop", System: "Linux", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	expect := func(want api.AgentStatus) {
		t.Helper()
		if got := ana.agents(acme)[0].Status; got != want {
			t.Errorf("agent is %s, want %s", got, want)
		}
	}
	expect(api.AgentStatusOnline)
	ana.exec("UPDATE computers SET disconnected_at = now()")
	expect(api.AgentStatusNeedsComputer)
	if err := open.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	expect(api.AgentStatusNeedsComputer)
}

// An agent isn't a person. This tries every request there is with an agent's ID wherever a person's
// could be. It goes through the generated list, so it also tries a request that is added later.
func TestAnAgentIsNobody(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	computer := ana.connected(acme)
	agent, anaID := ana.newAgent(acme, "Claude", computer.id), ana.members(acme)["Ana"].Id
	ticket := ana.createTicket(acme+"/projects/"+ana.createProject(acme, "APP", general[strings.LastIndex(general, "/")+1:]), `{"id":"`+newID()+`","title":"Old"}`)
	workspaceID := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	if _, err := workspaces.New(ana.pool, ana.log).Access(t.Context(), workspaceID, agent.Id); err != workspaces.ErrNotFound {
		t.Errorf("the access check says %v", err)
	}
	if _, listed := ana.members(acme)["Claude"]; listed {
		t.Error("it is in the list of members")
	}

	itself, itsPage := ana.newComputer(), ana.another()
	itself.header.Set("Cookie", sessionCookie+"="+agent.Id)
	itself.header.Set("Authorization", "Bearer "+agent.Id)
	itsPage.client = ana.client // Ana's cookie, but the page says that it belongs to the agent
	itsPage.header.Set(accountHeader, agent.Id)
	outsider := ana.read("GET", "/api/v1/workspaces/"+unknownID+"/members", "")
	before := ana.everything()
	for _, request := range everyRequest() {
		change, known := changes[request]
		method, path, _ := strings.Cut(request, " ")
		fill := func(text, personID string) string {
			return strings.NewReplacer("{workspaceId}", workspaceID, "{personId}", personID, "{agentId}", agent.Id, "{computerId}", computer.id,
				"{myComputerId}", computer.id, "{channelId}", unknownID, "{messageId}", unknownID, "{invitationId}", unknownID,
				"{ticketId}", ticket.Id, "{runId}", unknownID, "{suggestionId}", unknownID, "{skillId}", unknownID, "{number}", "1", "{kind}", "blocks", "{otherId}", unknownID, "{emoji}", thumbsUp, "{code}", "ABCD-EFGH", "{ana}", anaID).Replace(text)
		}

		// 1. It signs in with its ID, as a person or as a computer.
		if !public[request] && request != "POST /api/v1/runner/pairing" { // those work for everyone
			if got := itself.read(method, fill(path, agent.Id), fill(change.body, agent.Id)); !strings.HasPrefix(got, "401 ") {
				t.Errorf("%s, signed in as an agent: %s", request, got)
			}
			if got := itsPage.read(method, fill(path, agent.Id), fill(change.body, agent.Id)); !fromComputers[request] && !strings.HasPrefix(got, "401 ") {
				t.Errorf("%s, from an agent's page: %s", request, got)
			}
		}
		// 2. Ana names it where a person belongs. That must be like naming nobody.
		if body := strings.ReplaceAll(change.body, "{ana}", "{personId}"); strings.Contains(path+body, "{personId}") {
			got := ana.read(method, fill(path, agent.Id), fill(body, agent.Id))
			if nobody := ana.read(method, fill(path, unknownID), fill(body, unknownID)); got != nobody {
				t.Errorf("%s about an agent: %s, but about nobody: %s", request, got, nobody)
			}
		}
		// 3. It has somehow passed the access check. Then the change itself must refuse it.
		if strings.Contains(path, "/workspaces/{workspaceId}") && method != "GET" && onlyReads[request] == "" {
			if !known {
				t.Errorf("%s: add this request to the list in late_test.go, with a body that works", request)
				continue
			}
			got := ana.pastTheCheck(accounts.Account{ID: agent.Id, Name: agent.Name},
				workspaces.Workspace{ID: workspaceID, Name: "Acme", Role: workspaces.Owner}, method, fill(path, unknownID), fill(change.body, unknownID))
			if got != outsider && !strings.HasPrefix(got, "401 ") { // some look at the sign-in again, and it has none
				t.Errorf("%s past the access check: %s", request, got)
			}
		}
	}
	if after := ana.everything(); after != before {
		t.Errorf("something changed:\n%s\n%s", before, after)
	}
}

func (b *browser) newAgent(workspace, name, computerID string) (made api.Agent) {
	b.t.Helper()
	reply := b.read("POST", workspace+"/agents", fmt.Sprintf(`{"id":%q,"name":%q,"instructions":"","computerId":%q}`, newID(), name, computerID))
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &made); err != nil || made.Id == "" {
		b.t.Fatalf("create agent: %s", reply)
	}
	return made
}

func (b *browser) agents(workspace string) []api.Agent { return b.agentList(workspace).Agents }

func (b *browser) defaultAgent(workspace string) string { return b.agentList(workspace).DefaultAgentId }

func (b *browser) agentList(workspace string) (list api.AgentList) {
	b.t.Helper()
	if err := json.Unmarshal([]byte(strings.TrimPrefix(b.read("GET", workspace+"/agents", ""), "200 ")), &list); err != nil {
		b.t.Fatal(err)
	}
	return list
}
