package httpapi

import (
	"fmt"
	"strings"
	"testing"
)

const (
	oneProgram = "7f3c1a52-0f6e-4c57-9d55-3f0f3f1f7a01"
	twoProgram = "7f3c1a52-0f6e-4c57-9d55-3f0f3f1f7a02"
)

func programList(names ...string) string {
	var all []string
	for i, name := range names {
		all = append(all, fmt.Sprintf(`{"id":%q,"name":%q}`, []string{oneProgram, twoProgram}[i], name))
	}
	return `{"programs":[` + strings.Join(all, ",") + `]}`
}

const runnerPrograms = "/api/v1/runner/programs"

// notes is a call of Bo's program with the level that the laptop chose for it.
func (c *callers) notes(number int, level, want string) {
	c.ana.t.Helper()
	c.laptop.expect("POST", c.path("/calls"), fmt.Sprintf(`{"number":%d,"toolId":%q,"action":"write_note","fields":"{\"id\":\"E-1\"}","program":%q}`, number, oneProgram, level), 200, want)
}

func (c *callers) ended(number int, rest string, status int) {
	c.ana.t.Helper()
	c.laptop.expect("POST", c.path("/ended-call"), fmt.Sprintf(`{"number":%d,%s}`, number, rest), status, "")
}

// Only the computer knows the program. The page has its name, and the server the rights and the list of calls.
func TestAnAgentUsesAProgram(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	ana, bo := c.ana, c.bo
	tools := c.acme + "/agents/" + c.claude + "/tools"
	c.tool = oneProgram
	bo.expect("PUT", c.mine(), `{"on":true}`, 404, "") // nobody has added it
	c.laptop.expect("PUT", runnerPrograms, programList("Notes", "Other"), 204, "")
	for _, bad := range []string{`{"programs":[{"id":"x","name":"Notes"}]}`, `{"programs":[{"id":"` + oneProgram + `","name":""}]}`, `{"programs":[{"id":"` + oneProgram + `","name":"a\u202eb"}]}`} {
		c.laptop.expect("PUT", runnerPrograms, bad, 400, "")
	}
	bo.expect("GET", tools, "", 200, `{"actions":[],"address":"","id":"`+oneProgram+`","name":"Notes","on":false,"program":true}`)
	ana.expect("PUT", c.mine(), `{"on":true}`, 403, "")
	ana.expect("GET", c.acme+"/connected-tools", "", 200, `"name":"Sentry"`)
	if list := ana.read("GET", c.acme+"/connected-tools", ""); strings.Contains(list, "Notes") {
		t.Error(list)
	}
	bo.expect("PUT", c.mine(), `{"on":true}`, 200, `"on":true`)
	bo.expect("PUT", c.mine()+"/limit", `{"action":"write_note","level":"blocked"}`, 404, "") // the computer decides that

	// The same agent on another computer of Bo's doesn't have it, even with the same ID there.
	anas := ana.connected(c.acme)
	anas.expect("PUT", runnerPrograms, programList("Mine"), 204, "")
	other := ana.newAgent(c.acme, "Helper", anas.id).Id
	ana.expect("GET", c.acme+"/agents/"+other+"/tools", "", 200, `"name":"Mine","on":false`)

	// Someone else may start the agent, but then it has no program.
	bo.expect("PUT", c.acme+"/agents/"+c.claude+"/users/"+ana.members(c.acme)["Ana"].Id, "", 200, "")
	c.starts(ana)
	if sent := ana.read("GET", c.acme+"/runs/"+c.run+"/sent", ""); strings.Contains(sent, "Notes") {
		t.Error(sent)
	}
	c.laptop.expect("POST", c.path("/tools/"+oneProgram), "", 404, "")
	c.laptop.expect("POST", c.path("/calls"), fmt.Sprintf(`{"number":1,"toolId":%q,"action":"write_note","fields":"{}","program":"allowed"}`, oneProgram), 400, "")

	c.starts(bo)
	bo.expect("GET", c.acme+"/runs/"+c.run+"/sent", "", 200, `"tools":[{"name":"Notes","program":true,"takenAway":false,"toolId":"`+oneProgram+`"}]`)
	c.opens(`{"actions":[],"program":true,"state":"ready"}`)
	c.laptop.expect("POST", c.path("/calls"), c.call(1, "write_note"), 400, "") // the server can't call it
	c.laptop.expect("POST", c.path("/calls"), strings.Replace(c.call(1, "write note"), "{", `{"program":"allowed",`, 1), 400, "")
	c.notes(1, "allowed", `{"state":"sending","text":""}`)
	c.notes(1, "allowed", `{"state":"sending","text":""}`) // the first answer got lost
	c.laptop.expect("POST", c.path("/calls"), c.call(1, "write_note"), 400, "")
	anas.expect("POST", c.path("/ended-call"), `{"number":1,"state":"done"}`, 404, "")
	c.ended(1, `"state":"asked"`, 400)
	c.ended(1, `"state":"refused"`, 400)
	c.ended(1, `"state":"done"`, 204)
	c.ended(1, `"state":"done"`, 204)
	c.ended(1, `"state":"failed"`, 400)
	c.ended(9, `"state":"done"`, 404)
	c.notes(2, "blocked", `"reason":"blocked"`)
	c.notes(3, "off", `"reason":"off"`)
	c.notes(4, "approval", `{"state":"asked","text":""}`)
	c.ended(4, `"state":"done"`, 400) // nobody has allowed it
	bo.expect("GET", c.acme+"/runs/"+c.run+"/calls", "", 200, `"state":"asked"`)

	// After the yes, the computer gets back what was stored, and makes the call itself.
	c.pauses(1, 4)
	question := bo.runs(c.ticket)[0].Question
	if question == nil || question.Call == nil || !question.Call.Program || question.Call.Tool != "Notes" || question.Call.Fields != closeIt {
		t.Fatalf("%+v", question)
	}
	c.decides(ana, 1, "once", 403)
	c.decides(bo, 1, "once", 204)
	c.goesOn()
	given := `{"call":{"action":"write_note","fields":"{\"id\":\"E-1\"}","number":4,"toolId":"` + oneProgram + `"},"state":"sending","text":""}`
	c.laptop.expect("POST", c.path("/allowed-call"), "", 200, given)
	c.laptop.expect("POST", c.path("/allowed-call"), "", 200, given)
	c.ended(4, `"state":"refused","reason":"changed"`, 204) // it looks once more itself
	bo.expect("GET", c.acme+"/runs/"+c.run+"/calls", "", 200, `"reason":"changed","state":"refused"`)

	// Removed on the computer, it's gone everywhere at once.
	c.laptop.expect("PUT", runnerPrograms, `{"programs":[]}`, 204, "")
	c.notes(5, "allowed", `"reason":"removed"`)
	if list := bo.read("GET", tools, ""); strings.Contains(list, "Notes") {
		t.Error(list)
	}
}

func TestAProgramWithoutAYes(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	c.tool = oneProgram
	c.laptop.expect("PUT", runnerPrograms, programList("Notes"), 204, "")
	c.starts(c.bo) // a new one belongs to no agent
	c.laptop.expect("POST", c.path("/tools/"+oneProgram), "", 404, "")
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo)
	c.opens(`"program":true`)
	c.notes(1, "approval", `{"state":"asked","text":""}`)
	c.pauses(1, 1)
	c.decides(c.bo, 1, "refuse", 204)
	c.goesOn()
	c.laptop.expect("POST", c.path("/allowed-call"), "", 200, `{"reason":"person","state":"refused","text":""}`)
	c.ana.exec("UPDATE channels SET private = true WHERE name = 'app'")
	c.notes(1001, "allowed", `"reason":"private"`)
}
