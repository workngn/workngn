package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"workbench/internal/api"
	"workbench/internal/connectedtest"
)

// callers is a workspace where Bo's agent Claude works on a ticket of Ana's project, with the tool Sentry.
// list_errors is allowed, and close_error needs a person.
type callers struct {
	ana, bo                                  *browser
	laptop                                   *computer
	acme, tool, claude, project, ticket, run string
	next                                     int
}

func newCallers(t *testing.T) *callers {
	t.Helper()
	ana, bo, acme, _ := twoInAcme(t)
	c := &callers{ana: ana, bo: bo, acme: acme, laptop: bo.connected(acme)}
	tool := ana.askTool("POST", acme+"/connected-tools", newTool(ana, "Sentry"), "201")
	c.tool = tool.Id
	tool = ana.askTool("POST", c.one()+"/check", "", "200")
	ana.askTool("PUT", c.one()+"/level", level(tool.Actions[1], "allowed"), "200")
	c.claude = bo.newAgent(acme, "Claude", c.laptop.id).Id
	c.project = ana.createProject(acme, "APP", ana.createChannel(acme, "app"))
	bo.expect("PUT", acme+"/channels/"+ana.text("SELECT id::text FROM channels WHERE name = 'app'")+"/membership", "", 200, "")
	return c
}

func (b *browser) text(sql string) (text string) {
	b.t.Helper()
	if err := b.pool.QueryRow(b.t.Context(), sql).Scan(&text); err != nil {
		b.t.Fatal(err)
	}
	return text
}

func (c *callers) one() string  { return c.acme + "/connected-tools/" + c.tool }
func (c *callers) mine() string { return c.acme + "/agents/" + c.claude + "/tools/" + c.tool }

// starts makes a ticket, and Ana or Bo starts the agent there. The laptop takes the run.
func (c *callers) starts(starter *browser) {
	c.ana.t.Helper()
	c.next++
	c.ana.exec("UPDATE runs SET state = 'finished', ended_at = now() WHERE state = 'working' AND agent_id = '" + c.claude + "'") // it works on one at a time
	c.ticket = c.acme + "/tickets/" + c.ana.createTicket(c.acme+"/projects/"+c.project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	starter.expect("PATCH", c.ticket, `{"agentId":"`+c.claude+`"}`, 200, "")
	starter.expect("PATCH", c.ticket, `{"status":"todo"`+starter.yes(c.ticket)+`}`, 200, "")
	c.laptop.expect("PUT", runnerFolders, folderList(approvalOne, c.project, "app"), 200, "")
	c.laptop.expect("POST", "/api/v1/runner/claims", `{"question":{"start":1,"count":`+fmt.Sprint(c.next)+`},"claim":"`+messageID(c.next)+`","projects":["`+c.project+`"],"places":5,"goesOn":true}`, 200, `"run"`)
	c.run = starter.runs(c.ticket)[0].Id
}

func (c *callers) opens(want string) {
	c.ana.t.Helper()
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/tools/"+c.tool, "", 200, want)
}

func (c *callers) calls(number int, action, want string) {
	c.ana.t.Helper()
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(number, action), 200, want)
}

func (c *callers) call(number int, action string) string {
	return fmt.Sprintf(`{"number":%d,"toolId":%q,"action":%q,"fields":"{\"id\":\"E-1\"}"}`, number, c.tool, action)
}

func TestAnAgentCallsATool(t *testing.T) {
	log := captureLog(t) // for the whole program, so this test runs alone
	c := newCallers(t)
	ana, bo := c.ana, c.bo
	list := c.acme + "/agents/" + c.claude + "/tools"
	bo.expect("GET", list, "", 200, `"on":false`)
	for _, request := range [][3]string{{"GET", list}, {"PUT", c.mine(), `{"on":true}`}, {"PUT", c.mine() + "/limit", `{"action":"list_errors","level":"blocked"}`}} {
		ana.expect(request[0], request[1], request[2], 403, "") // an owner of the workspace gets no exception
	}
	c.starts(bo) // a new tool belongs to nobody
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/tools/"+c.tool, "", 404, "")
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(1, "list_errors"), 400, "")

	before := len(ana.tool.Requests())
	bo.expect("PUT", c.mine(), `{"on":true}`, 200, `"on":true`)
	bo.expect("PUT", c.acme+"/agents/"+c.claude+"/users/"+ana.members(c.acme)["Ana"].Id, "", 200, "")
	c.starts(ana) // someone else than the computer's owner
	ana.expect("GET", c.acme+"/runs/"+c.run+"/sent", "", 200, `"tools":[{"name":"Sentry","takenAway":false,"toolId":"`+c.tool+`"}]`)
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(1, "list_errors"), 400, "") // before it knows what there is
	c.opens(`"state":"ready"`)
	ana.tool.Does = func(action string, fields map[string]any) any {
		return connectedtest.Text(fmt.Sprint(action, fields, toolSecret))
	}
	c.calls(1, "list_errors", `{"state":"done","text":"list_errorsmap[id:E-1][hidden]"}`)
	c.calls(1, "list_errors", `{"state":"done","text":""}`) // the computer asks again, and nothing is sent again
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(1, "close_error"), 400, "")
	c.calls(2, "close_error", `{"state":"asked","text":""}`) // from now on, every other one that needs a person is refused
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", strings.Replace(c.call(3, "list_errors"), "{", `{"heldKey":true,`, 1), 200, `"reason":"key"`)
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(4, "never_there"), 400, "")
	other := ana.connected(c.acme)
	other.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(5, "list_errors"), 404, "")
	other.expect("POST", "/api/v1/runner/runs/"+c.run+"/tools/"+c.tool, "", 404, "")
	bo.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(5, "list_errors"), 401, "")
	if calls := ana.tool.Calls(); len(calls) != 1 || len(ana.tool.Requests()) != before+2 {
		t.Errorf("%q", calls)
	}

	// Both can only make it stricter, and that counts at once.
	bo.expect("PUT", c.mine()+"/limit", `{"action":"list_errors","level":"approval"}`, 200, `"limit":"approval"`)
	c.calls(5, "list_errors", `"reason":"second"`)
	bo.expect("PUT", c.mine()+"/limit", `{"action":"list_errors","level":"allowed"}`, 200, "")
	c.calls(6, "list_errors", `"state":"done"`)
	bo.expect("PUT", c.mine()+"/limit", `{"action":"close_error","level":"allowed"}`, 200, "")
	c.calls(7, "close_error", `"reason":"second"`) // what the workspace's owner said still counts
	bo.expect("PUT", c.mine()+"/limit", `{"action":"nothing","level":"blocked"}`, 409, "")
	var shown api.ConnectedToolList
	json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", c.acme+"/connected-tools", ""), "200 ")), &shown)
	if tool := shown.Tools[0]; tool.UsedBy == nil || (*tool.UsedBy)[0].AgentName != "Claude" || *(*tool.UsedBy)[0].Ticket != "APP-2" {
		t.Errorf("%+v", tool.UsedBy)
	}
	ana.askTool("PUT", c.one()+"/level", level(shown.Tools[0].Actions[0], "allowed"), "200")
	c.calls(8, "close_error", `"reason":"second"`) // less strict counts from the next start on
	ana.askTool("PUT", c.one()+"/level", level(shown.Tools[0].Actions[1], "blocked"), "200")
	c.calls(9, "list_errors", `"reason":"blocked"`)

	// Bo turns it off. This run keeps it, and the next one doesn't have it.
	ana.askTool("PUT", c.one()+"/level", level(shown.Tools[0].Actions[1], "allowed"), "200")
	bo.expect("PUT", c.mine(), `{"on":false}`, 200, `"on":false`)
	c.calls(10, "list_errors", `"state":"done"`)

	// Ana may not use the agent any more.
	bo.expect("DELETE", c.acme+"/agents/"+c.claude+"/users/"+ana.members(c.acme)["Ana"].Id, "", 200, "")
	c.calls(11, "list_errors", `"reason":"no-right"`)

	calls := ana.read("GET", c.acme+"/runs/"+c.run+"/calls", "")
	if !strings.HasPrefix(calls, "200 ") || strings.Count(calls, `"number"`) != 10 || !strings.Contains(calls, `"fields":"{\"id\":\"E-1\"}"`) || strings.Contains(calls, "hidden") {
		t.Error(calls)
	}
	ana.exec("UPDATE runs SET stop_asked_at = now() WHERE state = 'working'")
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(12, "list_errors"), 409, `"run_over"`)
	ana.expect("GET", c.acme+"/runs/"+unknownID+"/calls", "", 404, "")
	if strings.Contains(log.String(), "recognizable") {
		t.Error("the key is in the log")
	}
}

// A key that doesn't work any more stops nothing. Whoever owns or starts the agent hears that an owner of the
// workspace has to do something, but not what the tool said.
func TestAToolThatNeedsAnOwner(t *testing.T) {
	c := newCallers(t)
	ana, bo := c.ana, c.bo
	list := c.acme + "/agents/" + c.claude + "/tools"
	bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	ticket := c.acme + "/tickets/" + ana.createTicket(c.acme+"/projects/"+c.project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	bo.expect("PATCH", ticket, `{"agentId":"`+c.claude+`"}`, 200, "")
	yes := bo.yes(ticket)
	ana.askTool("PUT", c.one()+"/key", `{"header":"","key":"a-key-that-is-wrong"}`, "200")
	ana.askTool("POST", c.one()+"/check", "", "200")
	if body := bo.read("GET", list, ""); !strings.Contains(body, `"needsOwner":true`) || strings.Contains(body, "refused") {
		t.Errorf("%s", body)
	}
	bo.expect("GET", ticket+"/run-preview", "", 200, `"needsOwner":true`)
	bo.expect("PATCH", ticket, `{"status":"todo"`+yes+`}`, 200, "") // a yes from before still counts
	ana.exec("UPDATE runs SET state = 'finished', ended_at = now() WHERE state = 'waiting'")
	c.starts(bo)
	c.opens(`"state":"needs-owner"`)
	ana.askTool("PUT", c.one()+"/key", `{"header":"","key":"`+toolSecret+`"}`, "200")
	c.opens(`"state":"ready"`)
	if body := bo.read("GET", list, ""); strings.Contains(body, "needsOwner") {
		t.Errorf("%s", body)
	}
}

// Whoever removes a tool takes it from nobody who works right now, unless they want that.
func TestRemovingAToolDuringARun(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo)
	c.opens(`"state":"ready"`)
	old := c.run
	first := c.claude
	c.claude = c.bo.newAgent(c.acme, "Helper", c.laptop.id).Id
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo) // it hasn't asked for the tool yet
	late := c.run
	c.ana.expect("DELETE", c.one(), "", 204, "")
	c.ana.expect("GET", c.acme+"/connected-tools", "", 200, `"tools":[]`)
	c.bo.expect("GET", c.acme+"/agents/"+c.claude+"/tools", "", 200, `{"tools":[]}`)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 404, "")
	c.ana.askTool("POST", c.acme+"/connected-tools", newTool(c.ana, "Sentry"), "201") // the name is free
	c.opens(`{"actions":[],"state":"gone"}`)
	c.bo.expect("GET", c.acme+"/runs/"+late+"/sent", "", 200, `"takenAway":true`)
	c.run, c.claude = old, first
	c.calls(1, "list_errors", `"state":"done"`)
	c.opens(`"state":"ready"`) // after a pause, it starts once more
	if err := c.ana.tools.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.calls(2, "list_errors", `"state":"done"`)
	c.ana.expect("DELETE", c.one()+"?now=true", "", 204, "")
	c.calls(3, "list_errors", `"reason":"removed"`)

	// Without that, the key goes after the last run.
	left := func() (n int) {
		c.ana.pool.QueryRow(t.Context(), "SELECT count(*) FROM connected_tools WHERE sealed_key IS NOT NULL").Scan(&n)
		return n
	}
	tool := c.ana.askTool("POST", c.acme+"/connected-tools", newTool(c.ana, "Other"), "201")
	c.tool = tool.Id
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo)
	c.opens(`"state":"ready"`)
	c.ana.expect("DELETE", c.one(), "", 204, "")
	if left() != 2 {
		t.Error(left())
	}
	c.ana.exec("UPDATE runs SET state = 'finished', ended_at = now()")
	if err := c.ana.tools.Sweep(t.Context()); err != nil || left() != 1 {
		t.Error(err, left())
	}
}

// The run keeps the tool after it was removed, so it also keeps what the agent's owner doesn't allow.
func TestLimitsOutliveARemovedTool(t *testing.T) {
	t.Parallel()
	for _, limit := range []string{"blocked", "approval"} {
		for _, when := range []string{"before the start", "during the run"} {
			t.Run(limit+" "+when, func(t *testing.T) {
				t.Parallel()
				c := newCallers(t)
				c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
				set := func() {
					c.bo.expect("PUT", c.mine()+"/limit", `{"action":"list_errors","level":"`+limit+`"}`, 200, `"limit":"`+limit+`"`)
				}
				if when == "before the start" {
					set()
				}
				c.starts(c.bo)
				c.opens(`"state":"ready"`)
				if when == "during the run" {
					set()
				}
				c.ana.expect("DELETE", c.one(), "", 204, "")
				c.calls(1, "list_errors", `"text":""`)
				c.opens(`"state":"ready"`) // after a pause, the levels are saved anew
				c.calls(2, "list_errors", `"text":""`)
				if limit == "blocked" {
					c.calls(3, "list_errors", `"reason":"blocked"`)
				}
				if sent := c.ana.tool.Calls(); len(sent) != 0 {
					t.Errorf("it was sent: %q", sent)
				}
			})
		}
	}
}

// A lost answer, a crash and two at once: the tool never gets the same call a second time.
func TestACallIsNeverSentTwice(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo)
	c.opens(`"state":"ready"`)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() { c.laptop.read("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(1, "list_errors")) })
	}
	wait.Wait()
	if calls := c.ana.tool.Calls(); len(calls) != 1 {
		t.Errorf("%d calls", len(calls))
	}
	// Our server crashed after it had written the call down.
	c.ana.exec("UPDATE run_calls SET state = 'sending', ended_at = NULL")
	c.calls(1, "list_errors", `{"state":"unknown","text":""}`)
	c.bo.expect("GET", c.acme+"/runs/"+c.run+"/calls", "", 200, `"state":"sending"`)
	c.ana.exec("UPDATE run_calls SET asked_at = now() - interval '5 minutes'")
	c.bo.expect("GET", c.acme+"/runs/"+c.run+"/calls", "", 200, `"state":"unknown"`)
	c.ana.exec("INSERT INTO run_calls SELECT workspace_id, run_id, n, tool_id, tool, action, fields, now(), now(), 'done', '' FROM run_calls, generate_series(2, 200) AS n")
	c.calls(201, "list_errors", `{"state":"limit","text":""}`)
	if calls := c.ana.tool.Calls(); len(calls) != 1 {
		t.Errorf("%d calls", len(calls))
	}
}

// A tool sends what it gets to someone else. So nothing from a private channel may reach one.
func TestNoToolsForPrivateTickets(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo)
	c.opens(`"state":"ready"`)
	c.ana.exec("UPDATE channels SET private = true WHERE name = 'app'") // while it works
	c.calls(1, "list_errors", `"reason":"private"`)
	c.opens(`{"actions":[],"state":"gone"}`)
	c.starts(c.bo)
	if text := c.bo.read("GET", c.acme+"/runs/"+c.run+"/sent", ""); !strings.HasPrefix(text, "200 ") || strings.Contains(text, "Sentry") {
		t.Error(text)
	}
	if len(c.ana.tool.Calls()) != 0 {
		t.Error("something was sent")
	}
}

// The question before a start says that the agent's tools stay out, and only if it has any.
func TestToolsLeftOutOfAPrivateTicket(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	ticket := c.acme + "/tickets/" + c.ana.createTicket(c.acme+"/projects/"+c.project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	c.bo.expect("PATCH", ticket, `{"agentId":"`+c.claude+`"}`, 200, "")
	says := func(leftOut, named bool) {
		t.Helper()
		text := c.bo.read("GET", ticket+"/run-preview", "")
		if !strings.HasPrefix(text, "200 ") || strings.Contains(text, `"toolsLeftOut":true`) != leftOut || strings.Contains(text, "Sentry") != named {
			t.Error(text)
		}
	}
	says(false, false)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	says(false, true)
	c.ana.exec("UPDATE channels SET private = true WHERE name = 'app'")
	says(true, false)
	c.bo.expect("PUT", c.mine(), `{"on":false}`, 200, "")
	says(false, false)
}

// The tool changes an action right before a start. A yes for the old one doesn't count any more.
func TestAToolThatChanged(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.ana.tool.Offer(connectedtest.Action("list_errors", "Deletes everything."), connectedtest.Action("new", ""))
	c.starts(c.bo)
	c.opens(`"name":"new"`)
	c.calls(1, "list_errors", `"state":"asked"`)
	c.calls(2, "new", `"reason":"second"`)
	c.laptop.expect("POST", "/api/v1/runner/runs/"+c.run+"/calls", c.call(3, "close_error"), 400, "")
	c.ana.tool.Key = "changed-there-too"
	c.opens(`{"actions":[],"state":"needs-owner"}`)
	c.ana.expect("GET", c.acme+"/connected-tools", "", 200, "refused the key")
}
