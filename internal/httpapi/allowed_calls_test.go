package httpapi

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"workbench/internal/connectedtest"
)

const closeIt = `{"id":"E-1"}`

func (c *callers) path(end string) string { return "/api/v1/runner/runs/" + c.run + end }

// pauses ends the agent's stretch with the question about a call.
func (c *callers) pauses(stretch, call int) {
	c.ana.t.Helper()
	c.laptop.expect("POST", c.path("/pause"), fmt.Sprintf(`{"question":{"kind":"action","text":"Sentry: something harmless","reason":"It is fixed.","call":%d,"choices":[]},
		"result":{"stretch":%d,"state":"finished","reason":"","detail":"","version":"","model":"","cost":0.1,"costKnown":true}}`, call, stretch), 204, "")
}

func (c *callers) decides(who *browser, question int, decision string, status int) {
	c.ana.t.Helper()
	who.expect("POST", c.acme+"/runs/"+c.run+"/decision", fmt.Sprintf(`{"question":%d,"decision":%q}`, question, decision), status, "")
}

// goesOn lets the laptop take the run again. It opens the tool before it asks for the allowed call.
func (c *callers) goesOn() {
	c.ana.t.Helper()
	c.next++
	c.laptop.expect("POST", "/api/v1/runner/claims", `{"question":{"start":1,"count":`+fmt.Sprint(c.next)+`},"claim":"`+messageID(c.next)+`","projects":["`+c.project+`"],"places":5,"goesOn":true}`, 200, `"id":"`+c.run+`"`)
	c.opens(`"state":"ready"`)
}

// asks is a run whose agent wants to close an error, and waits for Bo.
func asks(t *testing.T) *callers {
	t.Helper()
	c := newCallers(t)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.bo.expect("PUT", c.acme+"/agents/"+c.claude+"/users/"+c.ana.members(c.acme)["Ana"].Id, "", 200, "")
	c.starts(c.ana)
	c.opens(`"state":"ready"`)
	c.calls(1, "close_error", `{"state":"asked","text":""}`)
	c.pauses(1, 1)
	return c
}

func TestAPersonAllowsACall(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	ana, bo := c.ana, c.bo
	bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	bo.expect("PUT", c.acme+"/agents/"+c.claude+"/users/"+ana.members(c.acme)["Ana"].Id, "", 200, "")
	c.starts(ana)
	c.opens(`"state":"ready"`)
	long := strings.Replace(c.call(1, "close_error"), "E-1", strings.Repeat("x", 2000), 1)
	c.laptop.expect("POST", c.path("/calls"), long, 200, `"reason":"too-long"`)
	c.calls(2, "close_error", `{"state":"asked","text":""}`)
	c.calls(2, "close_error", `{"state":"asked","text":""}`) // the first answer got lost
	c.calls(3, "close_error", `"reason":"second"`)
	c.laptop.expect("POST", c.path("/allowed-call"), "", 404, "") // nobody was asked yet
	c.pauses(1, 2)

	// What people see is what we stored, whatever the computer says now.
	question := ana.runs(c.ticket)[0].Question
	if question == nil || question.Kind != "action" || question.Text != "Sentry: close_error" || question.Call == nil || question.Call.Fields != closeIt || question.Call.Tool != "Sentry" || question.Call.Action != "close_error" ||
		question.Until == nil || question.ForRunAllowed != nil || *question.Reason != "It is fixed." {
		t.Fatalf("%+v", question)
	}
	calls := c.acme + "/runs/" + c.run + "/calls"
	ana.expect("GET", calls, "", 200, `"state":"asked"`)
	bo.expect("GET", c.acme+"/my-runs", "", 200, "close_error")
	if text := ana.read("GET", c.acme+"/my-runs", ""); strings.Contains(text, "close_error") {
		t.Errorf("it waits for Ana: %s", text)
	}
	c.laptop.expect("POST", c.path("/allowed-call"), "", 409, `"run_over"`) // it's paused
	c.decides(ana, 1, "once", 403)                                          // she started it, but the computer is Bo's
	c.decides(bo, 1, "run", 400)
	bo.expect("POST", c.acme+"/runs/"+c.run+"/answer", `{"question":1,"text":"yes"}`, 409, "")
	c.decides(bo, 1, "once", 204)
	c.decides(bo, 1, "refuse", 409)
	if len(ana.tool.Calls()) != 0 {
		t.Fatal("something was sent before the agent goes on")
	}

	// Many at once send it once. Exactly the stored fields arrive.
	c.goesOn()
	ana.tool.Does = func(action string, fields map[string]any) any {
		return connectedtest.Text(fmt.Sprint(action, fields, toolSecret))
	}
	var wait sync.WaitGroup
	answers := make([]string, 8)
	for i := range answers {
		wait.Go(func() { answers[i] = c.laptop.read("POST", c.path("/allowed-call"), "") })
	}
	wait.Wait()
	if sent := ana.tool.Calls(); len(sent) != 1 || !strings.Contains(sent[0], `"arguments":`+closeIt) || !strings.Contains(sent[0], `"name":"close_error"`) {
		t.Errorf("%q", sent)
	}
	if all := strings.Join(answers, "\n"); strings.Count(all, "close_errormap[id:E-1][hidden]") != 1 {
		t.Error(all)
	}
	c.laptop.expect("POST", c.path("/allowed-call"), "", 200, `{"state":"done","text":""}`)
	ana.expect("GET", calls, "", 200, `"decidedBy":"Bo"`)

	// A yes was for this one call. The same again needs a new one, and our crash never repeats it.
	c.calls(1001, "close_error", `{"state":"asked","text":""}`)
	c.pauses(2, 1001)
	c.decides(bo, 2, "once", 204)
	c.goesOn()
	ana.exec("UPDATE run_calls SET state = 'sending', sent_at = now() - interval '5 minutes' WHERE number = 1001")
	c.laptop.expect("POST", c.path("/allowed-call"), "", 200, `{"state":"unknown","text":""}`)
	ana.expect("GET", calls, "", 200, `"state":"unknown"`)
	if len(ana.tool.Calls()) != 1 {
		t.Error("it was sent again")
	}
	ana.exec("INSERT INTO run_questions (workspace_id, run_id, number, kind, text, asked_at) SELECT workspace_id, id, n, 'question', 'x', now() FROM runs, generate_series(3, 10) AS n WHERE id = '" + c.run + "'")
	c.calls(1002, "close_error", `"reason":"approval"`)
}

// Whatever happens between the question and the call can only take the yes away.
func TestAYesThatDoesntCount(t *testing.T) {
	for name, one := range map[string]struct {
		before, after func(c *callers) // the decision
		reason        string
	}{
		"refused":  {func(c *callers) { c.decides(c.bo, 1, "refuse", 204) }, nil, "person"},
		"too late": {func(c *callers) { c.ana.exec("UPDATE run_questions SET until = asked_at") }, nil, "late"},
		"an old yes": {nil, func(c *callers) {
			c.ana.exec("UPDATE run_questions SET decided_at = now() - interval '2 days'")
		}, "late"},
		"another action now": {nil, func(c *callers) {
			c.ana.tool.Offer(connectedtest.Action("close_error", "Closes all errors."))
		}, "changed"},
		"the action is gone": {nil, func(c *callers) { c.ana.tool.Offer(connectedtest.Action("list_errors", "")) }, "changed"},
		"blocked for the agent": {nil, func(c *callers) {
			c.bo.expect("PUT", c.mine()+"/limit", `{"action":"close_error","level":"blocked"}`, 200, "")
		}, "blocked"},
		"the starter lost the agent": {nil, func(c *callers) {
			c.bo.expect("DELETE", c.acme+"/agents/"+c.claude+"/users/"+c.ana.members(c.acme)["Ana"].Id, "", 200, "")
		}, "no-right"},
		"a private channel":   {nil, func(c *callers) { c.ana.exec("UPDATE channels SET private = true WHERE name = 'app'") }, "private"},
		"the key was deleted": {nil, func(c *callers) { c.ana.expect("DELETE", c.one()+"?now=true", "", 204, "") }, "removed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := asks(t)
			if one.before != nil {
				one.before(c)
			} else {
				c.decides(c.bo, 1, "once", 204)
			}
			c.next++
			c.laptop.expect("POST", "/api/v1/runner/claims", `{"question":{"start":1,"count":`+fmt.Sprint(c.next)+`},"claim":"`+messageID(c.next)+`","projects":["`+c.project+`"],"places":5,"goesOn":true}`, 200, `"id":"`+c.run+`"`)
			if one.after != nil {
				one.after(c)
			}
			c.opens("")
			for range 2 {
				c.laptop.expect("POST", c.path("/allowed-call"), "", 200, `"reason":"`+one.reason+`"`)
			}
			if len(c.ana.tool.Calls()) != 0 {
				t.Error("it was sent")
			}
			c.bo.exec("UPDATE channels SET private = false")
			c.bo.expect("GET", c.acme+"/runs/"+c.run+"/calls", "", 200, `"reason":"`+one.reason+`"`)
		})
	}
}

// Bo stops the run while it waits. Nothing is sent, and the list says why.
func TestAStopWhileACallWaits(t *testing.T) {
	t.Parallel()
	c := asks(t)
	c.bo.expect("POST", c.acme+"/runs/"+c.run+"/stop", "", 204, "")
	c.decides(c.bo, 1, "once", 409)
	c.laptop.expect("POST", c.path("/allowed-call"), "", 409, `"run_over"`)
	c.bo.expect("GET", c.acme+"/runs/"+c.run+"/calls", "", 200, `"reason":"over"`)
	if len(c.ana.tool.Calls()) != 0 {
		t.Error("it was sent")
	}
}
