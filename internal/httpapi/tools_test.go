package httpapi

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

const runnerTools = "/api/v1/runner/tools"

// claudeOf is what a computer said about Claude Code.
func claudeOf(found *api.ComputerTools) api.ToolOnComputer {
	for _, one := range found.Tools {
		if one.Tool == api.ToolClaude {
			return one
		}
	}
	return api.ToolOnComputer{}
}

func coding(tools string) string { return `{"git":"ready","tools":[` + tools + `]}` }

// toolsText is what an older runner says, which only knows Claude Code.
func toolsText(git, claude, version string) string {
	return `{"git":"` + git + `","claude":"` + claude + `","claudeVersion":"` + version + `"}`
}

func withKey(state string) string {
	return `{"git":"ready","claude":"ready","claudeVersion":"2.1.400","key":"` + state + `"}`
}

// Bo's computer says what it found. Everyone who sees the computer sees that too, but only Bo can make
// it look again.
func TestWhatAComputerFound(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.connected(acme)
	check := acme + "/computers/" + bos.id + "/check"
	if one := ana.computers(acme)[0]; one.Tools != nil {
		t.Errorf("before the first look: %+v", one.Tools)
	}
	bo.expect("POST", check, "", 409, `"computer_offline"`)
	open := bos.online(hello)
	page := ana.watch(acme, "")
	page.next()

	bos.expect("PUT", runnerTools, toolsText("missing", "tooOld", "2.1.99"), 204, "")
	if news := page.next(); news.Kind != api.ComputersChanged {
		t.Errorf("%+v", news)
	}
	first := ana.computers(acme)[0].Tools
	if first == nil || first.Git != api.GitMissing || claudeOf(first).State != api.ToolTooOld || claudeOf(first).Version != "2.1.99" || time.Since(first.CheckedAt).Abs() > time.Minute {
		t.Fatalf("%+v", first)
	}

	ana.expect("POST", check, "", 403, `"not_yours"`) // although she owns the workspace
	bo.expect("POST", acme+"/computers/"+unknownID+"/check", "", 404, `"not_found"`)
	bo.expect("POST", acme+"/computers/nonsense/check", "", 404, `"not_found"`)
	bo.expect("POST", check, "", 204, "")
	if message := open.next(); message.Kind != api.Check {
		t.Errorf("the computer hears %+v", message)
	}
	if key := claudeOf(first).Key; key != api.KeyUnsupported {
		t.Errorf("an older runner said nothing about a key, but the page hears %q", key)
	}
	bos.expect("PUT", runnerTools, withKey("missing"), 204, "")
	if now := ana.computers(acme)[0].Tools; claudeOf(now).Key != api.KeyMissing || claudeOf(now).State != api.ToolReady || !now.CheckedAt.After(first.CheckedAt) {
		t.Errorf("%+v", now)
	}

	bo.expect("DELETE", acme+"/computers/"+bos.id, "", 204, "")
	bo.expect("POST", check, "", 409, `"computer_offline"`)
	bos.expect("PUT", runnerTools, toolsText("ready", "ready", "2.1.400"), 403, `"computer_disconnected"`)
	if one := ana.computers(acme)[0]; one.Tools != nil {
		t.Errorf("a disconnected computer still shows %+v", one.Tools)
	}
}

// A newer runner says which old Git it found. The next answer takes the version away again.
func TestAnOldGit(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.connected(acme)
	const rest = `"tools":[{"tool":"claude","state":"ready","version":"2.1.400","key":"there"}]}`
	bos.expect("PUT", runnerTools, `{"git":"tooOld","gitVersion":"2.30.0",`+rest, 204, "")
	if found := ana.computers(acme)[0].Tools; found == nil || found.Git != api.GitTooOld || found.GitVersion != "2.30.0" {
		t.Errorf("%+v", found)
	}
	for _, strange := range []string{`{"git":"tooOld",`, `{"git":"tooOld","gitVersion":"/Users/bo",`, `{"git":"ready","gitVersion":"2.30.0",`} {
		bos.expect("PUT", runnerTools, strange+rest, 400, `"invalid_request"`)
	}
	bos.expect("PUT", runnerTools, `{"git":"ready",`+rest, 204, "")
	if found := ana.computers(acme)[0].Tools; found.Git != api.GitReady || found.GitVersion != "" {
		t.Errorf("%+v", found)
	}
}

// A newer runner names every tool. A new answer replaces all of the old one.
func TestSeveralCodingTools(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.connected(acme)
	const claude = `{"tool":"claude","state":"ready","version":"2.1.400","key":"there"}`
	bos.expect("PUT", runnerTools, coding(`{"tool":"opencode","state":"missing","version":"","key":"unsupported"},{"tool":"kimi","state":"found","version":"","key":"unsupported"},{"tool":"codex","state":"found","version":"","key":"unsupported"},`+claude), 204, "")
	want := []api.ToolOnComputer{
		{Tool: api.ToolClaude, State: api.ToolReady, Version: "2.1.400", Key: api.KeyThere}, {Tool: api.ToolCodex, State: api.ToolFound, Key: api.KeyUnsupported},
		{Tool: api.ToolKimi, State: api.ToolFound, Key: api.KeyUnsupported},
		{Tool: api.ToolOpenCode, State: api.ToolMissing, Key: api.KeyUnsupported},
	}
	if found := ana.computers(acme)[0].Tools; found == nil || !slices.Equal(found.Tools, want) {
		t.Errorf("%+v", found)
	}
	bos.expect("PUT", runnerTools, coding(claude), 204, "")
	if found := ana.computers(acme)[0].Tools; !slices.Equal(found.Tools, want[:1]) {
		t.Errorf("%+v", found)
	}
	for _, strange := range []string{"", claude + "," + claude, `{"tool":"codex","state":"found","version":"","key":"unsupported"}`,
		claude + `,{"tool":"cursor","state":"found","version":"","key":"unsupported"}`, claude + `,{"tool":"codex","state":"found","version":"/Users/bo","key":"unsupported"}`,
		claude + `,{"tool":"codex","state":"found","version":"","key":"sk-made-up"}`} {
		bos.expect("PUT", runnerTools, coding(strange), 400, `"invalid_request"`)
	}
}

// Without a computer that can work with it, no other tool than Claude Code is possible, however someone asks.
func TestTheToolOfAnAgent(t *testing.T) {
	t.Parallel()
	_, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.connected(acme)
	agent := func(id, name, tool string) string {
		return `{"id":"` + id + `","name":"` + name + `","instructions":"","computerId":"` + bos.id + `"` + tool + `}`
	}
	const one, two = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	bo.expect("POST", acme+"/agents", agent(one, "Rex", ""), 201, `"tool":"claude"`) // an older page doesn't say it
	bo.expect("POST", acme+"/agents", agent(two, "Max", `,"tool":"claude"`), 201, `"tool":"claude"`)
	const only = "this coding tool on this computer"
	for _, tool := range []string{"codex", "opencode", "kimi", "cursor"} {
		bo.expect("POST", acme+"/agents", agent(unknownID, "Zoe", `,"tool":"`+tool+`"`), 400, only)
		bo.expect("PATCH", acme+"/agents/"+one, `{"tool":{"from":"claude","to":"`+tool+`"}}`, 400, only)
	}
	bo.expect("PATCH", acme+"/agents/"+one, `{"tool":{"from":"claude","to":"claude"}}`, 200, `"tool":"claude"`)
}

func TestTheModelOfAnAgent(t *testing.T) {
	t.Parallel()
	_, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.connected(acme)
	const rex, max = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	agent := func(id, name, more string) string {
		return `{"id":"` + id + `","name":"` + name + `","instructions":"","computerId":"` + bos.id + `"` + more + `}`
	}
	bo.expect("POST", acme+"/agents", agent(rex, "Rex", ""), 201, `"level":"",`)
	bo.expect("POST", acme+"/agents", agent(max, "Max", `,"model":" claude-opus-5-6 ","level":"high"`), 201, `"model":"claude-opus-5-6"`)
	bo.expect("POST", acme+"/agents", agent(unknownID, "Zoe", `,"model":"gpt-6.2-sol"`), 400, "begins with claude-")
	bo.expect("POST", acme+"/agents", agent(unknownID, "Zoe", `,"level":"huge"`), 400, "thinking level")
	bo.expect("PATCH", acme+"/agents/"+rex, `{"model":{"from":"","to":"--settings"}}`, 400, "begins with claude-")
	bo.expect("PATCH", acme+"/agents/"+rex, `{"level":{"from":"","to":"huge"}}`, 400, "thinking level")
	bo.expect("PATCH", acme+"/agents/"+rex, `{"model":{"from":"","to":"opus"},"level":{"from":"","to":"low"}}`, 200, `"level":"low","model":"opus"`)
	bo.expect("PATCH", acme+"/agents/"+rex, `{"model":{"from":"","to":"haiku"}}`, 409, `"changed_meanwhile"`)
	bo.expect("PATCH", acme+"/agents/"+rex, `{"model":{"from":"opus","to":""}}`, 200, `"level":"low","model":""`)
}

// A computer can't save anything but the known words and a version. So a path or an email address never
// gets into the database, whatever a program printed.
func TestStrangeAnswersAboutPrograms(t *testing.T) {
	t.Parallel()
	_, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.connected(acme)
	for _, body := range []string{
		toolsText("ready", "ready", ""), toolsText("ready", "ready", "2.1.400 (ana@example.com)"), toolsText("ready", "ready", "/home/ana"),
		toolsText("ready", "ready", "2.1."+strings.Repeat("4", 50)), toolsText("ready", "missing", "2.1.400"), toolsText("ready", "unknown", "ana@example.com"),
		toolsText("yes", "ready", "2.1.400"), toolsText("tooOld", "ready", "2.1.400"), toolsText("ready", "signedIn", ""), toolsText("", "", ""), withKey("sk-ant-api03-made-up-0123456789"), `{}`, `[]`,
	} {
		bos.expect("PUT", runnerTools, body, 400, `"invalid_request"`)
	}
	if one := bo.computers(acme)[0]; one.Tools != nil {
		t.Errorf("%+v", one.Tools)
	}
}

// Codex is possible only on a computer that says it works there. A run keeps the tool of its yes, and goes only to a
// runner that can start it.
func TestAnAgentWithCodex(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcmeWith(t, time.Minute)
	laptop := ana.connected(acme)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	const claude, codex = `{"tool":"claude","state":"ready","version":"2.1.400","key":"there"}`, `,{"tool":"codex","state":"ready","version":"0.180.0","key":"unsupported"}`
	laptop.expect("PUT", runnerTools, coding(claude+`,{"tool":"codex","state":"found","version":"","key":"unsupported"}`), 204, "")
	const id = "11111111-1111-4111-8111-111111111111"
	agent := func(more string) string {
		return `{"id":"` + id + `","name":"Rex","instructions":"","computerId":"` + laptop.id + `","tool":"codex"` + more + `}`
	}
	ana.expect("POST", acme+"/agents", agent(""), 400, "this coding tool on this computer")
	laptop.expect("PUT", runnerTools, coding(claude+codex), 204, "")
	ana.expect("POST", acme+"/agents", agent(`,"model":"opus"`), 400, "no model with this name")
	ana.expect("POST", acme+"/agents", agent(`,"level":"max"`), 400, "thinking level")
	ana.expect("POST", acme+"/agents", agent(`,"model":"gpt-6.2-sol"`), 201, `"tool":"codex"`)
	ana.expect("PATCH", acme+"/agents/"+id, `{"tool":{"from":"codex","to":"claude"}}`, 400, "no model with this name") // it's one of OpenAI

	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	ana.expect("PATCH", ticket, `{"agentId":"`+id+`"}`, 200, "")
	yes := ana.yes(ticket)
	without := strings.Replace(yes, `,"tool":"codex"`, "", 1)
	if without == yes {
		t.Fatalf("no tool in %s", yes)
	}
	ana.expect("PATCH", ticket, `{"status":"todo"`+without+`}`, 409, `"start_needs_yes"`) // to Claude Code
	ana.expect("PATCH", ticket, `{"status":"todo"`+yes+`}`, 200, "")
	ana.expect("PATCH", acme+"/agents/"+id, `{"tool":{"from":"codex","to":"claude"},"model":{"from":"gpt-6.2-sol","to":""}}`, 200, `"tool":"claude"`)
	claim := func(count int, tools string) string {
		return fmt.Sprintf(`{"question":{"start":1,"count":%d},"claim":"%s","projects":["%s"],"places":1%s}`, count, messageID(7), project, tools)
	}
	laptop.expect("POST", "/api/v1/runner/claims", claim(1, ""), 200, `{}`) // from before there was Codex
	laptop.expect("POST", "/api/v1/runner/claims", claim(2, `,"tools":["claude"]`), 200, `{}`)
	laptop.expect("POST", "/api/v1/runner/claims", claim(3, `,"tools":["claude","codex"]`), 200, `"tool":"codex"`)
	ana.expect("GET", ticket+"/runs", "", 200, `"tool":"codex"`)
}

// The same for OpenCode. Its model is always the one that was chosen on the computer.
func TestAnAgentWithOpenCode(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcmeWith(t, time.Minute)
	laptop := ana.connected(acme)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	const claude, id = `{"tool":"claude","state":"ready","version":"2.1.400","key":"there"}`, "11111111-1111-4111-8111-111111111111"
	agent := func(more string) string {
		return `{"id":"` + id + `","name":"Rex","instructions":"","computerId":"` + laptop.id + `","tool":"opencode"` + more + `}`
	}
	laptop.expect("PUT", runnerTools, coding(claude+`,{"tool":"opencode","state":"found","version":"","key":"unsupported"}`), 204, "")
	ana.expect("POST", acme+"/agents", agent(""), 400, "this coding tool on this computer")
	laptop.expect("PUT", runnerTools, coding(claude+`,{"tool":"opencode","state":"ready","version":"2.6.7","key":"unsupported"}`), 204, "")
	ana.expect("POST", acme+"/agents", agent(`,"model":"opus"`), 400, "no model with this name")
	ana.expect("POST", acme+"/agents", agent(`,"level":"low"`), 400, "thinking level")
	ana.expect("POST", acme+"/agents", agent(""), 201, `"tool":"opencode"`)

	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	ana.expect("PATCH", ticket, `{"agentId":"`+id+`"}`, 200, "")
	ana.expect("PATCH", ticket, `{"status":"todo"`+ana.yes(ticket)+`}`, 200, "")
	claim := func(count int, tools string) string {
		return fmt.Sprintf(`{"question":{"start":1,"count":%d},"claim":"%s","projects":["%s"],"places":1,"tools":[%s]}`, count, messageID(7), project, tools)
	}
	laptop.expect("POST", "/api/v1/runner/claims", claim(1, `"claude","codex"`), 200, `{}`)
	laptop.expect("POST", "/api/v1/runner/claims", claim(2, `"claude","opencode"`), 200, `"tool":"opencode"`)
}

// What isn't connected can't be chosen, although it's ready. Only Claude Code can, so that people can prepare an agent
// before they say yes on the computer. An older runner doesn't say it, and nothing changes there.
func TestOnlyConnectedToolsCanBeChosen(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	bos := bo.connected(acme)
	tool := func(name, connected string) string {
		return `{"tool":"` + name + `","state":"ready","version":"2.1.400","key":"there"` + connected + `}`
	}
	agent := func(name, tool string) string {
		return `{"id":"` + unknownID + `","name":"` + name + `","instructions":"","computerId":"` + bos.id + `","tool":"` + tool + `"}`
	}
	const yes, no, refused = `,"connected":true`, `,"connected":false`, "isn't connected on this computer"
	bos.expect("PUT", runnerTools, coding(tool("claude", no)+","+tool("codex", no)), 204, "")
	bo.expect("POST", acme+"/agents", agent("Rex", "codex"), 400, refused)
	bo.expect("POST", acme+"/agents", agent("Rex", "claude"), 201, `"tool":"claude"`)
	bo.expect("PATCH", acme+"/agents/"+unknownID, `{"tool":{"from":"claude","to":"codex"}}`, 400, refused)
	ana.expect("GET", acme+"/computers", "", 200, `"connected":false`)

	bos.expect("PUT", runnerTools, coding(tool("claude", no)+","+tool("codex", yes)), 204, "")
	bo.expect("PATCH", acme+"/agents/"+unknownID, `{"tool":{"from":"claude","to":"codex"}}`, 200, `"tool":"codex"`)
	bos.expect("PUT", runnerTools, coding(tool("claude", yes)+","+tool("codex", no)), 204, "")
	bo.expect("PATCH", acme+"/agents/"+unknownID, `{"name":{"from":"Rex","to":"Max"}}`, 200, `"tool":"codex"`) // it keeps what it has
	bos.expect("PUT", runnerTools, coding(tool("claude", "")+","+tool("codex", "")), 204, "")
	bo.expect("PATCH", acme+"/agents/"+unknownID, `{"tool":{"from":"codex","to":"claude"}}`, 200, `"tool":"claude"`)
	bo.expect("PATCH", acme+"/agents/"+unknownID, `{"tool":{"from":"claude","to":"codex"}}`, 200, `"tool":"codex"`)
}
