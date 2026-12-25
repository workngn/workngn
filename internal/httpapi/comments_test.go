package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

// Ana reads what Bo's agent did, comments on a line and sends it back. Then his computer gets both.
func TestSendingAResultBack(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	laptop := bo.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails"}`).Id
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	bo.expect("PATCH", ticket, `{"status":"backlog"}`, 200, "")
	bo.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	bo.expect("PATCH", ticket, `{"status":"todo"`+bo.yes(ticket)+`}`, 200, "")
	count := 0
	claim := func() api.RunForRunner {
		t.Helper()
		count++
		var taken api.ClaimedRun
		body := fmt.Sprintf(`{"question":{"start":1,"count":%d},"claim":"%s","projects":["%s"],"places":1,"goesOn":true}`, count, messageID(count), project)
		text := strings.TrimPrefix(laptop.read("POST", "/api/v1/runner/claims", body), "200 ")
		if err := json.Unmarshal([]byte(text), &taken); err != nil || taken.Run == nil {
			t.Fatalf("%s %v", text, err)
		}
		return *taken.Run
	}
	first := claim()
	if first.Continues != nil {
		t.Errorf("%+v", first.Continues)
	}
	work := `"work":{"folder":"APP-1-1","branch":"agent/APP-1-1","commit":"abc","saved":true,"files":1,"hidden":0,"leftOut":[],"hooks":[],"unclear":[]}`
	runner := "/api/v1/runner/runs/" + first.Id
	laptop.expect("POST", runner+"/end", `{"state":"finished","reason":"","detail":"","version":"1","model":"x","cost":1,"costKnown":true,`+work+`,"summary":{"said":"Changed: it","cut":false,"ran":0,"commands":[],"changedAfter":false}}`, 204, "")
	laptop.expect("POST", runner+"/changes", `{`+work+`,"shown":true,"last":true,"files":[{"file":{"number":1,"name":"a.go","kind":"added","added":1,"removed":0,"hidden":0,"executable":false},
		"parts":[{"oldStart":0,"newStart":1,"lines":["+x"],"hidden":[]}]}]}`, 204, "")
	ana.expect("GET", ticket, "", 200, `"status":"in_review"`)

	comments := acme + "/runs/" + first.Id + "/comments"
	ana.expect("GET", comments, "", 200, `{"comments":[]}`)
	ana.expect("GET", ticket+"/run-preview?continues="+first.Id, "", 403, "") // she may not use the agent yet
	bo.expect("PUT", acme+"/agents/"+claude.Id+"/users/"+people["Ana"].Id, "", 200, "")
	ana.expect("GET", ticket+"/run-preview?continues="+first.Id, "", 409, `{"code":"cannot_continue","message":"Write a comment first`)
	line, all := messageID(21), messageID(22)
	ana.expect("POST", comments, `{"id":"`+line+`","text":"Not x","file":1,"side":"new","line":1}`, 200, `"file":"a.go"`)
	bo.expect("POST", comments, `{"id":"`+all+`","text":"Add a test"}`, 200, `"text":"Add a test"`)
	ana.expect("POST", comments, `{"id":"`+newID()+`","text":"x","file":1}`, 400, "")
	ana.expect("POST", comments, `{"id":"`+newID()+`","text":"x","file":1,"side":"new","line":7}`, 409, `"comment_not_possible"`)
	ana.expect("POST", comments, `{"id":"`+newID()+`","text":" "}`, 400, "")
	ana.expect("PATCH", comments+"/"+all, `{"text":"Mine"}`, 403, `"not_yours"`)
	ana.expect("DELETE", comments+"/"+all, "", 403, `"not_yours"`)
	ana.expect("DELETE", comments+"/"+newID(), "", 404, "")
	ana.expect("PATCH", comments+"/"+line, `{"text":"Not x, but y"}`, 200, `"changed":true`)

	var preview api.RunPreview
	text := strings.TrimPrefix(ana.read("GET", ticket+"/run-preview?continues="+first.Id+"&leaveOut="+all, ""), "200 ")
	if err := json.Unmarshal([]byte(text), &preview); err != nil || preview.Start.Comments == nil || len(*preview.Start.Comments) != 1 {
		t.Fatalf("%s %v", text, err)
	}
	start, _ := json.Marshal(preview.Start)
	ana.expect("PATCH", ticket, `{"status":"todo","start":`+string(start)+`}`, 200, `"status":"todo"`)
	bo.expect("PATCH", ticket, `{"status":"todo","start":`+string(start)+`}`, 409, `{"code":"cannot_continue","message":"Ana has already sent this back."`)
	bo.expect("POST", acme+"/runs/"+first.Id+"/accept", `{"commit":"abc"}`, 409, `Ana has already sent this back.`)
	ana.expect("PATCH", comments+"/"+line, `{"text":"Later"}`, 409, `"comment_sent"`)
	ana.expect("GET", comments, "", 200, `"sentWith":2`)

	next := claim()
	last := next.Text.Parts[len(next.Text.Parts)-1]
	if next.Number != 2 || next.Continues == nil || next.Continues.Folder != "APP-1-1" || next.Continues.Summary != "Changed: it" ||
		last.Kind != api.AgentTextPartKindComment || last.Text != "Not x, but y" || last.File == nil || *last.File != "a.go" || *last.Quote != "x" || *last.Author != "Ana" {
		t.Errorf("%+v %+v", next, last)
	}
	if run := ana.runs(ticket)[0]; run.Continues == nil || *run.Continues != 1 {
		t.Errorf("%+v", run)
	}
}
