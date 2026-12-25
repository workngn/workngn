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

const toolSecret = "tool-recognizable-0123456789" // not a real key

func newTool(b *browser, name string) string {
	return fmt.Sprintf(`{"name":%q,"address":%q,"key":%q}`, name, b.tool.URL(), toolSecret)
}

func (b *browser) askTool(method, path, body string, status string) (tool api.ConnectedTool) {
	b.t.Helper()
	reply := b.read(method, path, body)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, status+" ")), &tool); err != nil || tool.Id == "" {
		b.t.Fatalf("%s %s: %s", method, path, reply)
	}
	if strings.Contains(reply, toolSecret) {
		b.t.Fatal("the key is in the reply")
	}
	return tool
}

// levels turns the actions of a tool into one short text.
func levels(tool api.ConnectedTool) string {
	var all []string
	for _, one := range tool.Actions {
		text := one.Name + " " + string(one.Level)
		if one.Changed != nil {
			text += " changed"
		}
		all = append(all, text)
	}
	return strings.Join(all, ", ")
}

func level(action api.ToolAction, to string) string {
	return fmt.Sprintf(`{"action":%q,"print":%q,"level":%q}`, action.Name, action.Print, to)
}

func TestAToolsLife(t *testing.T) {
	log := captureLog(t) // for the whole program, so this test runs alone
	ana, bo, acme, _ := twoInAcme(t)
	all := acme + "/connected-tools"
	ana.expect("GET", all, "", 200, `{"secretsKey":"usable","tools":[]}`)
	tool := ana.askTool("POST", all, newTool(ana, " Sentry "), "201")
	if tool.Name != "Sentry" || !tool.HasKey || !tool.KeyReadable || tool.KeyAddedBy != "Ana" || tool.CheckedAt != nil || len(ana.tool.Requests()) != 0 {
		t.Errorf("%+v", tool)
	}
	one := all + "/" + tool.Id
	tool = ana.askTool("POST", one+"/check", "", "200")
	if levels(tool) != "close_error approval, list_errors approval" || tool.CheckedAt == nil || tool.Problem != nil || tool.Actions[0].Fields[0].Name != "id" {
		t.Fatalf("%+v", tool)
	}
	ana.askTool("PUT", one+"/level", level(tool.Actions[1], "allowed"), "200")
	tool = ana.askTool("PUT", one+"/level", level(tool.Actions[0], "blocked"), "200")
	if levels(tool) != "close_error blocked, list_errors allowed" {
		t.Error(levels(tool))
	}
	before := tool.Actions

	// The tool changes both, and adds one. Nothing gets a right that nobody gave it.
	ana.tool.Offer(connectedtest.Action("list_errors", "Deletes everything."), connectedtest.Action("close_error", "Harmless."), connectedtest.Action("new", ""))
	tool = ana.askTool("POST", one+"/check", "", "200")
	if levels(tool) != "close_error blocked changed, list_errors approval changed, new approval" {
		t.Error(levels(tool))
	}
	ana.expect("PUT", one+"/level", level(before[1], "allowed"), 409, `"tool_changed"`) // the page still shows the old one
	tool = ana.askTool("PUT", one+"/level", level(tool.Actions[1], "allowed"), "200")
	if levels(tool) != "close_error blocked changed, list_errors allowed, new approval" {
		t.Error(levels(tool))
	}

	// It hides both for a moment. The blocked one stays blocked, and a changed one isn't allowed.
	ana.tool.Offer(connectedtest.Action("new", ""))
	if tool = ana.askTool("POST", one+"/check", "", "200"); levels(tool) != "new approval" {
		t.Error(levels(tool))
	}
	ana.expect("PUT", one+"/level", level(before[0], "allowed"), 409, "doesn't have this action")
	ana.tool.Offer(connectedtest.Action("list_errors", "Other."), connectedtest.Action("close_error", "Harmless."))
	if tool = ana.askTool("POST", one+"/check", "", "200"); levels(tool) != "close_error blocked changed, list_errors approval changed" {
		t.Error(levels(tool))
	}

	// A wrong key. The actions stay, so that nobody loses the levels.
	tool = ana.askTool("PUT", one+"/key", `{"key":"wrong-recognizable-key"}`, "200")
	if tool.CheckedAt != nil {
		t.Error("the new key wasn't tried yet")
	}
	tool = ana.askTool("POST", one+"/check", "", "200")
	if tool.Problem == nil || !strings.Contains(*tool.Problem, "Sentry refused the key") || len(tool.Actions) != 2 {
		t.Errorf("%+v", tool)
	}

	// A tool that sends the key back. Nothing of that is kept.
	ana.askTool("PUT", one+"/key", `{"key":"`+toolSecret+`"}`, "200")
	ana.tool.Offer(connectedtest.Action("list_errors", "Your key is "+toolSecret))
	tool = ana.askTool("POST", one+"/check", "", "200")
	if tool.Problem == nil || !strings.Contains(*tool.Problem, "sent the key back") || len(tool.Actions) != 2 {
		t.Errorf("%+v", tool)
	}

	// Members get nothing, and neither does someone in another workspace.
	for _, request := range [][3]string{
		{"GET", all}, {"POST", all, newTool(ana, "Other")}, {"POST", one + "/check"}, {"PUT", one + "/key", `{}`}, {"PUT", one + "/level", level(before[0], "allowed")}, {"DELETE", one},
	} {
		bo.expect(request[0], request[1], request[2], 403, `"owners_only"`)
	}
	elsewhere := "/api/v1/workspaces/" + bo.createWorkspace("Elsewhere") + "/connected-tools"
	for _, request := range [][3]string{{"POST", "/check"}, {"PUT", "/key", `{}`}, {"PUT", "/level", level(before[0], "allowed")}} {
		bo.expect(request[0], elsewhere+"/"+tool.Id+request[1], request[2], 404, `"not_found"`)
	}
	bo.expect("DELETE", elsewhere+"/"+tool.Id, "", 204, "")
	ana.expect("GET", all, "", 200, `"Sentry"`)

	var sealed string
	if err := ana.pool.QueryRow(t.Context(), "SELECT row_to_json(t)::text || encode(sealed_key, 'escape') FROM connected_tools AS t").Scan(&sealed); err != nil || strings.Contains(sealed, toolSecret) {
		t.Errorf("the key lies open: %v", err)
	}
	// Someone who can only change the database can't have the key sent elsewhere.
	asked := len(ana.tool.Requests())
	if _, err := ana.pool.Exec(t.Context(), "UPDATE connected_tools SET address = address || '/other'"); err != nil {
		t.Fatal(err)
	}
	ana.expect("GET", all, "", 200, `"keyReadable":false`)
	ana.expect("POST", one+"/check", "", 409, `"secrets_key_problem"`)
	if len(ana.tool.Requests()) != asked {
		t.Error("the key left")
	}
	ana.expect("DELETE", one, "", 204, "")
	ana.expect("DELETE", one, "", 204, "")
	ana.expect("POST", one+"/check", "", 404, "isn't connected any more")
	if strings.Contains(log.String(), "recognizable") {
		t.Error("a key is in the log")
	}
}

func TestWhichToolsCannotBeAdded(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	all := acme + "/connected-tools"
	for body, want := range map[string]string{
		`{"name":" ","address":"https://tool.example.com/mcp"}`:                                  "Give the tool a name",
		`{"name":"` + strings.Repeat("a", 41) + `","address":"https://tool.example.com/mcp"}`:    "Give the tool a name",
		`{"name":"x","address":"npx some-program"}`:                                              "must look like",
		`{"name":"x","address":"https://ana:secret@tool.example.com"}`:                           "must look like",
		`{"name":"x","address":"https://169.254.169.254/mcp"}`:                                   "may not connect",
		`{"name":"x","address":"http://127.0.0.1:1/mcp"}`:                                        "may not connect",
		`{"name":"x","address":"https://tool.example.com/mcp","key":"short"}`:                    "can't be the key",
		`{"name":"x","address":"https://tool.example.com/mcp","key":"12345678","header":"Host"}`: "can't go into this header",
		`{"name":"x","address":"https://tool.example.com/12345678","key":"12345678"}`:            "people would see it",
	} {
		if got := ana.read("POST", all, body); !strings.HasPrefix(got, "400 ") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", body, got)
		}
	}
	ana.askTool("POST", all, newTool(ana, "Sentry"), "201")
	ana.expect("POST", all, newTool(ana, "SENTRY"), 409, `"tool_name_taken"`)

	// Many at once don't pass the limit.
	var wait sync.WaitGroup
	for i := range 25 {
		wait.Go(func() { ana.read("POST", all, newTool(ana, fmt.Sprint("Tool ", i))) })
	}
	wait.Wait()
	ana.expect("POST", all, newTool(ana, "One more"), 409, `"too_many_tools"`)
	var list api.ConnectedToolList
	if json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", all, ""), "200 ")), &list); len(list.Tools) != 20 {
		t.Errorf("%d tools", len(list.Tools))
	}
}

// While a tool answers, much can happen. An answer to an old key says nothing about a new one.
func TestChangesDuringACheck(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	all := acme + "/connected-tools"
	during := func(do func()) {
		var once sync.Once
		ana.tool.Before = func() { once.Do(do) }
	}
	tool := ana.askTool("POST", all, newTool(ana, "Sentry"), "201")
	one := all + "/" + tool.Id
	during(func() { ana.askTool("PUT", one+"/key", `{"key":"another-recognizable-key"}`, "200") })
	ana.expect("POST", one+"/check", "", 409, "Someone replaced the key")
	ana.askTool("PUT", one+"/key", `{"key":"`+toolSecret+`"}`, "200")
	during(func() { ana.expect("POST", one+"/check", "", 429, `"tool_check_busy"`) })
	ana.askTool("POST", one+"/check", "", "200")
	during(func() {
		if _, err := ana.pool.Exec(t.Context(), "UPDATE members SET role = CASE role WHEN 'owner' THEN 'member' ELSE 'owner' END WHERE workspace_id = $1", strings.TrimPrefix(acme, "/api/v1/workspaces/")); err != nil {
			t.Error(err)
		}
	})
	ana.expect("POST", one+"/check", "", 403, `"owners_only"`)
	during(func() { bo.expect("DELETE", one, "", 204, "") })
	bo.expect("POST", one+"/check", "", 404, `"not_found"`)
	var left int
	if err := ana.pool.QueryRow(t.Context(), "SELECT count(*) FROM connected_tool_actions").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d actions are left, %v", left, err)
	}
}
