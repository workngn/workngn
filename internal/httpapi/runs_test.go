package httpapi

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
)

// The whole way of a run, as the page and a computer see it.
func TestARunFromBeginningToEnd(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	laptop, other := bo.connected(acme), ana.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails"}`).Id
	give := `{"agentId":"` + claude.Id + `"}`

	// Only those who may use the agent can give it work, and nobody else can start it later.
	ana.expect("PATCH", ticket, give, 403, `"agent_not_allowed"`)
	ana.expect("PATCH", ticket, `{"status":"backlog"}`, 200, "")
	bo.expect("PATCH", ticket, give, 200, `"kind":"agent"`)
	bo.expect("GET", ticket+"/runs", "", 200, `{"runs":[]}`)
	ana.expect("PATCH", ticket, `{"status":"todo"}`, 403, `"agent_not_allowed"`)
	bo.expect("PUT", acme+"/agents/"+claude.Id+"/users/"+people["Ana"].Id, "", 200, "")
	ana.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`","assigneeId":"`+people["Bo"].Id+`"}`, 400, "")

	ana.expect("GET", ticket+"/run-preview", "", 200, `"needsFolder":true`)
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	ana.expect("GET", ticket+"/run-preview", "", 200, `"needsFolder":false`)
	conn := laptop.online(hello)
	// The public page promises this: without a yes to exactly what would happen, nothing starts and nothing changes.
	ana.expect("GET", ticket+"/run-preview", "", 200, `"agentName":"Claude"`)
	bo.expect("GET", ticket+"/run-preview?agentId="+unknownID, "", 403, `"agent_not_allowed"`)
	yes := ana.yes(ticket)
	for _, no := range []string{
		"", strings.Replace(yes, laptop.id, other.id, 1), strings.Replace(yes, laptop.id, "", 1), strings.Replace(yes, claude.Id, unknownID, 1),
		strings.Replace(yes, `"cost":10`, `"cost":1000`, 1), strings.Replace(yes, `"minutes":60`, `"minutes":6`, 1), strings.Replace(yes, `"text":"`, `"text":"0`, 1),
	} {
		if no == yes {
			t.Fatal("this no is a yes")
		}
		ana.expect("PATCH", ticket, `{"status":"todo","priority":"high"`+no+`}`, 409, `"start_needs_yes"`)
	}
	ana.expect("GET", ticket, "", 200, `"status":"backlog"`)
	ana.expect("GET", ticket+"/runs", "", 200, `{"runs":[]}`)
	chosen := strings.Replace(yes, `"level":"","minutes":60,"model":""`, `"level":"high","minutes":60,"model":"opus"`, 1)
	if chosen == yes {
		t.Fatalf("no model in %s", yes)
	}
	ana.expect("PATCH", ticket, `{"status":"todo"`+chosen+`}`, 200, "")
	got := conn.next()
	for got.Kind == api.Beat {
		got = conn.next()
	}
	if got.Kind != api.Work {
		t.Errorf("the computer heard %+v", got)
	}
	if run := ana.runs(ticket)[0]; run.State != "waiting" || run.Agent.Name != "Claude" || run.Starter.Name != "Ana" || run.ComputerName != nil {
		t.Errorf("%+v", run)
	}

	// The computer takes it. Asking again gives the same one.
	claim := func(count int, projects string) string {
		return fmt.Sprintf(`{"question":{"start":1,"count":%d},"claim":"%s","projects":[%s],"places":1}`, count, messageID(7), projects)
	}
	laptop.expect("POST", "/api/v1/runner/claims", claim(1, ""), 200, `{}`) // it hasn't approved the project
	other.expect("POST", "/api/v1/runner/claims", strings.Replace(claim(1, `"`+project+`"`), messageID(7), messageID(8), 1), 200, `{}`)
	var taken api.ClaimedRun
	for count := 2; count < 4; count++ {
		text := strings.TrimPrefix(laptop.read("POST", "/api/v1/runner/claims", claim(count, `"`+project+`"`)), "200 ")
		if err := json.Unmarshal([]byte(text), &taken); err != nil || taken.Run == nil || taken.Run.Ticket != "APP-1" || !taken.Run.Open || taken.Run.Minutes != 60 || taken.Run.Cost != 10 || taken.Run.Model != "opus" || taken.Run.Level != "high" {
			t.Fatalf("%s %v", text, err)
		}
	}
	run := "/api/v1/runner/runs/" + taken.Run.Id
	result := `{"state":"finished","reason":"","detail":"","version":"2.1.400","model":"pretend-1","cost":0.25,"costKnown":true,"summary":{"said":"Changed: it","cut":false,"ran":1,"commands":[{"text":"go test","failed":true}],"changedAfter":true}}`
	other.expect("POST", run+"/confirm", "", 404, "")
	other.expect("POST", run+"/end", result, 404, "")
	other.expect("POST", "/api/v1/runner/claims", claim(2, `"`+project+`"`), 404, "")
	laptop.expect("POST", run+"/confirm", "", 204, "")
	if run := ana.runs(ticket)[0]; run.State != "working" || run.ComputerName == nil || run.TakenAt == nil || run.Cost != nil {
		t.Errorf("%+v", run)
	}
	ana.expect("PATCH", ticket, `{"status":"in_progress"}`, 200, "") // it works on
	ana.expect("PATCH", ticket, `{"status":"todo"}`, 409, `"agent_busy"`)
	report := `{"question":{"start":1,"count":5},"runs":["` + taken.Run.Id + `"],"claims":[]}`
	laptop.expect("POST", "/api/v1/runner/work", report, 200, `{"stop":[],"waiting":false}`)
	limits := func(minutes int) string {
		return strings.Replace(report, `"claims":[]`, fmt.Sprintf(`"claims":[],"limits":{"minutes":%d,"cost":25}`, minutes), 1)
	}
	laptop.expect("POST", "/api/v1/runner/work", limits(-1), 400, `"invalid_request"`)
	laptop.expect("POST", "/api/v1/runner/work", limits(120), 200, `{"stop":[],"waiting":false}`)
	ana.expect("GET", ticket+"/run-preview", "", 200, `"minutes":120`)
	laptop.expect("POST", "/api/v1/runner/work", report, 200, `{"stop":[],"waiting":false}`) // the usual ones again
	// The server says that it keeps tokens, and refuses those that can't be.
	if taken.Run.Tokens == nil || !*taken.Run.Tokens {
		t.Error("the runner doesn't hear that it may send tokens")
	}
	with := func(tokens string) string { return strings.TrimSuffix(result, "}") + `,"tokens":` + tokens + `}` }
	for _, wrong := range []string{`{"input":-1,"cached":0,"output":0}`, `{"input":5,"cached":6,"output":0}`, `{"input":10000000001,"cached":0,"output":0}`} {
		laptop.expect("POST", run+"/end", with(wrong), 400, `"invalid_request"`)
	}
	laptop.expect("POST", run+"/end", with(`{"input":900,"cached":600,"output":40}`), 204, "")
	laptop.expect("POST", run+"/end", with(`{"input":1,"cached":1,"output":1}`), 204, "") // the first one counts
	if use := ana.agentUse(acme, "").Total; use.Runs != 1 || use.UnknownTokens != 0 || use.Input != 900 || use.Cached != 600 || use.Output != 40 {
		t.Errorf("the use: %+v", use)
	}
	laptop.expect("POST", run+"/end", strings.Replace(result, "finished", "failed", 1), 204, "") // the first one counts
	if run := ana.runs(ticket)[0]; run.State != "finished" || run.EndedAt == nil || run.Cost == nil || *run.Cost != 0.25 || run.Model != "opus" || run.Level != "high" || run.UsedModel == nil || *run.UsedModel != "pretend-1" {
		t.Errorf("%+v", run)
	}
	laptop.expect("POST", run+"/confirm", "", 409, `"run_over"`)

	// Then the computer sends what it changed.
	runID := acme + "/runs/" + taken.Run.Id
	piece := `{"work":{"folder":"APP-1-1","branch":"agent/APP-1-1","commit":"abc","saved":true,"files":1,"hidden":0,"leftOut":[],"hooks":[],"unclear":[]},"shown":true,"last":true,"files":[
		{"file":{"number":1,"name":"a.go","kind":"added","added":1,"removed":0,"hidden":0,"executable":true},"parts":[{"oldStart":0,"newStart":1,"lines":["+x"],"hidden":[]}]}]}`
	other.expect("POST", run+"/changes", piece, 404, "")
	ana.expect("GET", runID+"/changes", "", 200, `{"files":[],"mayDelete":true,"state":"nothing"}`)
	// A runner can resend the files. Only a reported change during preparation gets a mark.
	for _, mark := range []struct{ sent, shown string }{
		{"", ""}, // an older runner
		{`"prepared":true,`, `"prepared":true,`},
		{`"prepared":false,`, ""},
	} {
		sent := strings.Replace(piece, `"removed":0`, mark.sent+`"removed":0`, 1)
		laptop.expect("POST", run+"/changes", sent, 204, "")
		file := `{"added":1,"executable":true,"hidden":0,"kind":"added","name":"a.go","number":1,` + mark.shown + `"removed":0}`
		ana.expect("GET", runID+"/changes", "", 200, `{"files":[`+file+`],"mayDelete":true,"state":"here"}`)
		ana.expect("GET", runID+"/changes/1", "", 200, `{"file":`+file+`,"parts":[{"hidden":[],"lines":["+x"],"newStart":1,"oldStart":0}]}`)
	}
	for _, no := range []string{"0", "2", "x", "99999999999999999999"} {
		ana.expect("GET", runID+"/changes/"+no, "", 404, "")
	}
	// Ana accepts it. Bo, whose computer it is, finds that in his inbox.
	other.expect("POST", runID+"/accept", `{"commit":"abc"}`, 401, "")
	ana.expect("POST", runID+"/accept", `{"commit":"x"}`, 409, `{"code":"not_acceptable","message":"This isn't the result`)
	ana.expect("POST", runID+"/accept", `{"commit":"abc"}`, 204, "")
	if run := ana.runs(ticket)[0]; run.Accepted == nil || run.Accepted.Person.Name != "Ana" || run.Accepted.Commit != "abc" || run.ComputerOwner == nil || run.ComputerOwner.Name != "Bo" {
		t.Errorf("%+v", run)
	}
	bo.expect("GET", acme+"/inbox", "", 200, "Ana accepted APP-1: ")
	bo.expect("DELETE", runID+"/changes", "", 204, "")
	ana.expect("GET", runID+"/changes", "", 200, `"state":"deleted"`)
	ana.expect("GET", runID+"/changes/1", "", 404, "")
	ana.expect("GET", ticket+"/runs", "", 200, `"summary":{"changedAfter":true,"commands":[{"failed":true,"text":"go test"}],"cut":false,"ran":1,"said":"Changed: it"}`)

	// The next one stops when somebody takes the agent off. Everyone who sees the ticket can do that.
	ana.expect("PATCH", ticket, `{"status":"todo"`+ana.yes(ticket)+`}`, 200, "")
	ana.expect("PATCH", ticket, `{"status":"in_progress"}`, 200, "") // nobody works on it, so it ends
	if all := ana.runs(ticket); len(all) != 2 || all[0].State != "stopped" {
		t.Errorf("%+v", all)
	}
	ana.expect("PATCH", ticket, `{"status":"todo"`+ana.yes(ticket)+`}`, 200, "")
	seen := strings.Replace(ana.yes(ticket), `"ticketAgentId":"`+claude.Id+`"`, `"ticketAgentId":""`, 1) // in Todo, without the agent
	ana.expect("PATCH", ticket, `{"agentId":""}`, 200, "")
	if all := ana.runs(ticket); len(all) != 3 || all[0].Number != 3 || all[0].State != "stopped" {
		t.Errorf("%+v", all)
	}
	ana.expect("GET", ticket+"/changes", "", 200, `"from":"Claude"`)
	bo.expect("PATCH", ticket, give, 409, `"start_needs_yes"`) // it is still in Todo, so this starts it too
	bo.expect("PATCH", ticket, strings.TrimSuffix(give, "}")+seen+"}", 200, "")
	bo.expect("PATCH", ticket, `{"assigneeId":"`+people["Ana"].Id+`"}`, 200, `"kind":"person"`)
	if all := ana.runs(ticket); len(all) != 4 || all[0].State != "stopped" {
		t.Errorf("%+v", all)
	}
}

// Who may press Stop, and what happens to the run and to its ticket.
func TestStoppingARun(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	laptop := bo.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	bo.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	start := `{"status":"todo"` + bo.yes(ticket) + `}`
	stop := func() string { return acme + "/runs/" + ana.runs(ticket)[0].Id + "/stop" }

	bo.expect("PATCH", ticket, start, 200, "")
	ana.expect("POST", stop(), "", 403, `"agent_not_allowed"`)
	ana.expect("POST", acme+"/runs/"+unknownID+"/stop", "", 404, "")
	if run := ana.runs(ticket)[0]; run.State != "waiting" {
		t.Errorf("%+v", run)
	}

	// Two press it at the same time. It ends once, and its ticket goes to Backlog.
	bo.expect("PUT", acme+"/agents/"+claude.Id+"/users/"+people["Ana"].Id, "", 200, "")
	first := stop()
	answers := make(chan string, 2)
	for _, person := range []*browser{ana, bo} {
		go func() { answers <- person.read("POST", first, "") }()
	}
	for range 2 {
		if got := <-answers; !strings.HasPrefix(got, "204") {
			t.Error(got)
		}
	}
	ana.expect("GET", ticket, "", 200, `"status":"backlog"`)
	if run := ana.runs(ticket)[0]; run.State != "stopped" || run.Reason != "person" {
		t.Errorf("%+v", run)
	}

	// A working one ends when the computer says so. An old page that stops the first one changes nothing.
	ana.expect("PATCH", ticket, start, 409, `"changed_meanwhile"`) // that yes was before the first run
	ana.expect("PATCH", ticket, `{"status":"todo"`+ana.yes(ticket)+`}`, 200, "")
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	claim := `{"question":{"start":1,"count":1},"claim":"` + messageID(7) + `","projects":["` + project + `"],"places":1}`
	laptop.expect("POST", "/api/v1/runner/claims", claim, 200, `"open":true`)
	ana.expect("POST", first, "", 204, "")
	if run := ana.runs(ticket)[0]; run.State != "working" || run.Stopping {
		t.Errorf("%+v", run)
	}
	ana.expect("POST", stop(), "", 204, "")
	ana.expect("GET", ticket, "", 200, `"status":"in_progress"`)
	run := ana.runs(ticket)[0]
	if run.State != "working" || !run.Stopping {
		t.Errorf("%+v", run)
	}
	laptop.expect("POST", "/api/v1/runner/runs/"+run.Id+"/confirm", "", 409, `"run_over"`)
	report := `{"question":{"start":1,"count":2},"runs":["` + run.Id + `"],"claims":[]}`
	laptop.expect("POST", "/api/v1/runner/work", report, 200, `{"stop":["`+run.Id+`"]`)
}

// An agent asks, a person answers, and the same computer goes on with the run.
func TestAnAgentAsks(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	laptop := bo.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	bo.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	bo.expect("PATCH", ticket, `{"status":"todo"`+bo.yes(ticket)+`}`, 200, "")
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	claim := func(count, id int) api.RunForRunner {
		t.Helper()
		var taken api.ClaimedRun
		ask := fmt.Sprintf(`{"question":{"start":1,"count":%d},"claim":"%s","projects":["%s"],"places":1,"goesOn":true}`, count, messageID(id), project)
		text := laptop.read("POST", "/api/v1/runner/claims", ask)
		if err := json.Unmarshal([]byte(strings.TrimPrefix(text, "200 ")), &taken); err != nil || taken.Run == nil || !taken.Run.Open || taken.Run.Stretch == nil {
			t.Fatalf("%s %v", text, err)
		}
		return *taken.Run
	}
	first := claim(1, 7)
	if s := first.Stretch; s.Number != 1 || s.Lines != 0 || !s.MayAsk || s.Question != nil || s.Seconds != nil || s.UsedSeconds != nil || first.Continues != nil {
		t.Errorf("%+v", first)
	}
	run, answer := "/api/v1/runner/runs/"+first.Id, acme+"/runs/"+first.Id+"/answer"
	ana.expect("POST", answer, `{"question":1,"text":"x"}`, 403, `"agent_not_allowed"`)
	bo.expect("POST", answer, `{"question":1,"text":"x"}`, 409, `{"code":"run_over","message":"This action isn't available for this run. Check the ticket to see what happened."}`)
	laptop.expect("POST", run+"/log", `{"lines":[{"number":3,"happenedAt":"2026-12-25T10:00:00Z","kind":"said","text":"Hm","file":"","added":0,"removed":0,"failed":false,"cut":false}]}`, 204, "")

	// The project's own file, as long as the runner sends it, with signs that JSON writes in a longer way.
	long := strings.Repeat("\\u003c", 40_000)
	bo.connected(acme).expect("POST", run+"/project", `{"name":"CLAUDE.md","text":"x"}`, 404, "")
	laptop.expect("POST", run+"/project", `{"name":"CLAUDE.md","text":""}`, 400, `"invalid_request"`)
	laptop.expect("POST", run+"/project", `{"name":"CLAUDE.md","text":"`+long+`"}`, 204, "")
	ana.expect("GET", acme+"/runs/"+first.Id+"/sent", "", 200, `"file":"CLAUDE.md"`)

	// Someone sends a message while it works.
	send, said := acme+"/runs/"+first.Id+"/messages", messageID(8)
	ana.inThread(ticket[strings.LastIndex(ticket, "/")+1:], said, "Use blue")
	ana.expect("POST", send, `{"messageId":"`+said+`","text":"Use blue"}`, 403, `"agent_not_allowed"`)
	bo.expect("POST", send, `{"messageId":"`+said+`","text":"Use red"}`, 409, `"reply_changed"`)
	bo.expect("POST", send, `{"messageId":"`+said+`","text":""}`, 400, `"invalid_request"`)
	bo.expect("POST", acme+"/runs/"+unknownID+"/messages", `{"messageId":"`+said+`","text":"Use blue"}`, 404, "")
	bo.expect("POST", send, `{"messageId":"`+said+`","text":"Use blue"}`, 204, "")
	report := `{"question":{"start":1,"count":%d},"runs":["` + first.Id + `"],"claims":[]}`
	var work api.RunnerWork
	text := laptop.read("POST", "/api/v1/runner/work", fmt.Sprintf(report, 2))
	if err := json.Unmarshal([]byte(strings.TrimPrefix(text, "200 ")), &work); err != nil || work.Messages == nil || len(*work.Messages) != 1 || (*work.Messages)[0].Text != "Use blue" || (*work.Messages)[0].RunId != first.Id {
		t.Fatalf("%s %v", text, err)
	}
	bo.connected(acme).expect("POST", run+"/heard", `{"messages":[1]}`, 404, "")
	laptop.expect("POST", run+"/heard", fmt.Sprintf(`{"messages":[%d]}`, (*work.Messages)[0].Number), 204, "")
	if now := ana.runs(ticket)[0]; now.Messages == nil || (*now.Messages)[0].State != "heard" || (*now.Messages)[0].MessageId != said {
		t.Errorf("%+v", now)
	}
	if text := laptop.read("POST", "/api/v1/runner/work", fmt.Sprintf(report, 3)); strings.Contains(text, "Use blue") {
		t.Errorf("it comes again: %s", text)
	}

	laptop.expect("POST", run+"/pause", `{"question":{"text":"Which one?","choices":["Old","New"]},"result":{"stretch":1,"state":"finished","reason":"","detail":"","version":"2.1.400","model":"m","cost":2,"costKnown":true,
		"summary":{"said":"Changed: it","cut":false,"ran":0,"commands":[],"changedAfter":false},"work":{"folder":"APP-1-1","branch":"agent/APP-1-1","commit":"abc","saved":true,"files":1,"hidden":0,"leftOut":[],"secret":["config.txt"],"hooks":[],"unclear":[]}}}`, 204, "")
	if now := ana.runs(ticket)[0]; now.State != "paused" || now.Question == nil || now.Question.Text != "Which one?" || len(now.Question.Choices) != 2 || now.Question.Answer != nil || now.EndedAt != nil || now.Cost == nil || *now.Cost != 2 || now.WorkedSeconds == nil || now.WorkingSince != nil {
		t.Errorf("%+v", now)
	}

	if work := ana.runs(ticket)[0].Work; work == nil || work.Secret == nil || !slices.Equal(*work.Secret, []string{"config.txt"}) {
		t.Errorf("the work is %+v", work)
	}
	ana.expect("POST", answer, `{"question":1,"text":"Old"}`, 403, `"agent_not_allowed"`)
	bo.expect("POST", answer, `{"question":1,"text":" "}`, 400, `"invalid_request"`)
	bo.expect("POST", answer, `{"question":1,"text":"Old","messageId":"`+unknownID+`"}`, 409, `"reply_changed"`)
	bo.expect("POST", acme+"/runs/"+unknownID+"/answer", `{"question":1,"text":"Old"}`, 404, "")
	bo.expect("POST", answer, `{"question":1,"text":"Old"}`, 204, "")
	bo.expect("POST", answer, `{"question":1,"text":"Old"}`, 204, "") // the same again
	bo.expect("POST", answer, `{"question":1,"text":"New"}`, 409, `Bo has already answered this.`)
	bo.expect("POST", answer, `{"question":2,"text":"New"}`, 409, `"question_answered"`)

	second := claim(4, 8)
	if s := second.Stretch; second.Id != first.Id || second.Cost != 8 || s.Number != 2 || s.Seconds == nil || s.UsedSeconds == nil || *s.Seconds+*s.UsedSeconds != 3600 || s.Lines != 3 || s.Question == nil || s.Question.Answer == nil || s.Question.Answer.Text != "Old" ||
		second.Continues == nil || second.Continues.Folder != "APP-1-1" || second.Continues.Summary != "Changed: it" {
		t.Errorf("%+v", second)
	}
	laptop.expect("POST", run+"/pause", `{"result":{"stretch":2,"state":"failed","reason":"copy-changed","detail":"","version":"","model":"","cost":0,"costKnown":true}}`, 204, "")
	if now := ana.runs(ticket)[0]; now.State != "paused" || now.HoldReason == nil || *now.HoldReason != "copy-changed" || now.Question.Answer.Author != "Bo" {
		t.Errorf("%+v", now)
	}
	ana.expect("GET", acme+"/runs/"+first.Id+"/sent", "", 200, `"kind":"answer"`)

	// Then it asks for a command. Only Bo decides, because the computer is theirs.
	if _, err := bo.pool.Exec(t.Context(), "UPDATE runs SET held_until = now()"); err != nil {
		t.Fatal(err)
	}
	claim(5, 9)
	decision := acme + "/runs/" + first.Id + "/decision"
	laptop.expect("POST", run+"/pause", `{"question":{"kind":"command","text":"pnpm add zod","reason":"The form needs it.","choices":[]},"result":{"stretch":3,"state":"finished","reason":"","detail":"","version":"","model":"","cost":1,"costKnown":true}}`, 204, "")
	if asked := ana.runs(ticket)[0].Question; asked == nil || asked.Number != 2 || asked.Kind != "command" || asked.Text != "pnpm add zod" || asked.Reason == nil || asked.Until == nil || asked.FilesChanged == nil || *asked.FilesChanged != 1 || asked.ForRunAllowed == nil || asked.Answer != nil {
		t.Errorf("%+v", asked)
	}
	ana.expect("POST", decision, `{"question":2,"decision":"once"}`, 403, `Only the owner of the computer can decide this.`)
	bo.expect("POST", answer, `{"question":2,"text":"yes"}`, 409, `"question_answered"`)
	bo.expect("POST", decision, `{"question":2,"decision":"refused"}`, 400, `"invalid_request"`)
	bo.expect("POST", decision, `{"question":1,"decision":"once"}`, 409, `"question_answered"`)
	bo.expect("POST", decision, `{"question":2,"decision":"once"}`, 204, "")
	bo.expect("POST", decision, `{"question":2,"decision":"refuse"}`, 409, `Bo has already answered this.`)
	if q := claim(6, 10).Stretch.Question; q == nil || q.Kind != "command" || q.Text != "pnpm add zod" || q.Answer == nil || q.Answer.Decision == nil || *q.Answer.Decision != "once" || q.Answer.Author != "Bo" {
		t.Errorf("%+v", q)
	}
	laptop.expect("POST", run+"/pause", `{"goesOn":true,"result":{"stretch":4,"state":"finished","reason":"","detail":"","version":"","model":"","cost":1,"costKnown":true}}`, 204, "")
	if again := claim(7, 11); again.Id != first.Id || again.Stretch.Number != 5 || again.Cost != 6 {
		t.Errorf("%+v", again)
	}
	bo.expect("POST", acme+"/runs/"+first.Id+"/stop", "", 204, "")
	if now := ana.runs(ticket)[0]; !now.Stopping {
		t.Errorf("%+v", now)
	}
}

// inThread puts a message of the ticket's creator into the ticket's thread.
func (b *browser) inThread(ticketID, id, text string) {
	b.t.Helper()
	_, err := b.pool.Exec(b.t.Context(), `
		INSERT INTO messages (id, workspace_id, channel_id, author_id, number, text, thread_id)
		SELECT $2, m.workspace_id, m.channel_id, t.creator_id, (SELECT max(number) + 1 FROM messages WHERE channel_id = m.channel_id), $3, m.id
		FROM tickets AS t JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id WHERE t.id = $1`, ticketID, id, text)
	if err != nil {
		b.t.Fatal(err)
	}
}

// waitingRun puts a run into the database, as if the ticket's creator had started it.
func (b *browser) waitingRun(ticketID, agentID string) (id string) {
	b.t.Helper()
	err := b.pool.QueryRow(b.t.Context(), `
		INSERT INTO runs (workspace_id, ticket_id, project_id, agent_id, starter_id, number, most_minutes, most_cost)
		SELECT workspace_id, id, project_id, $2, creator_id, 1, 60, 10 FROM tickets WHERE id = $1 RETURNING id::text`, ticketID, agentID).Scan(&id)
	if err != nil {
		b.t.Fatal(err)
	}
	return id
}

// changedFile ends a run that has changed one file.
func (b *browser) changedFile(runID, name string) {
	b.t.Helper()
	for _, sql := range []string{
		"UPDATE runs SET state = 'finished', ended_at = now(), changes = 'here' WHERE id = $1 AND $2 <> ''",
		"INSERT INTO run_changes SELECT workspace_id, id, 1, $2, '', 'added', 1, 0, 0, false, '', '[]' FROM runs WHERE id = $1",
	} {
		if _, err := b.pool.Exec(b.t.Context(), sql, runID, name); err != nil {
			b.t.Fatal(err)
		}
	}
}

func (b *browser) runs(ticket string) []api.AgentRun {
	b.t.Helper()
	var list api.AgentRunList
	if err := json.Unmarshal([]byte(strings.TrimPrefix(b.read("GET", ticket+"/runs", ""), "200 ")), &list); err != nil || len(list.Runs) == 0 {
		b.t.Fatalf("%+v %v", list, err)
	}
	return list.Runs
}

// yes returns the part of a change that agrees to what the page would show now.
func (b *browser) yes(ticket string) string {
	b.t.Helper()
	var preview api.RunPreview
	if err := json.Unmarshal([]byte(strings.TrimPrefix(b.read("GET", ticket+"/run-preview", ""), "200 ")), &preview); err != nil || preview.Start.AgentId == "" {
		b.t.Fatalf("%+v %v", preview, err)
	}
	start, _ := json.Marshal(preview.Start)
	return `,"start":` + string(start)
}

func TestAnAgentLooksThingsUp(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	laptop, other := bo.connected(acme), ana.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	bo.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	before := bo.yes(ticket)
	ana.expect("PATCH", acme+"/agents/"+claude.Id, `{"workspaceTools":true}`, 403, "")
	bo.expect("PATCH", acme+"/agents/"+claude.Id, `{"workspaceTools":true}`, 200, `"workspaceTools":true`)
	bo.expect("PATCH", ticket, `{"status":"todo"`+before+`}`, 409, `"start_needs_yes"`)
	bo.expect("GET", ticket+"/run-preview", "", 200, `"workspace":true`)
	bo.expect("PATCH", ticket, `{"status":"todo"`+strings.Replace(before, `"text":`, `"workspace":true,"text":`, 1)+`}`, 200, "")
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	laptop.expect("POST", "/api/v1/runner/claims", `{"question":{"start":1,"count":1},"claim":"`+messageID(1)+`","projects":["`+project+`"],"places":1,"goesOn":true}`, 200, `"workspace":true`)

	run := bo.runs(ticket)[0].Id
	ask := "/api/v1/runner/runs/" + run + "/workspace-requests"
	body := `{"number":1,"kind":"read-ticket","about":"APP-1"}`
	laptop.expect("POST", ask, body, 200, `"title":"Login fails"`)
	laptop.expect("POST", ask, `{"number":2,"kind":"read-ticket","about":"APP-9"}`, 200, `{"messages":[],"more":false,"state":"not-available","tickets":[]}`)
	laptop.expect("POST", ask, `{"number":3,"kind":"delete","about":"APP-1"}`, 400, `"invalid_request"`)
	other.expect("POST", ask, body, 404, "")
	bo.expect("POST", ask, body, 401, "")
	list := acme + "/runs/" + run + "/workspace-requests"
	ana.expect("GET", list, "", 200, `"name":"APP-1"`)
	write := `{"number":4,"kind":"create-ticket","about":"Two","text":"Look"}`
	other.expect("POST", ask, write, 404, "")
	laptop.expect("POST", ask, `{"number":5,"kind":"comment","about":""}`, 400, `"invalid_request"`)
	laptop.expect("POST", ask, `{"number":5,"kind":"comment","about":"","text":"Hello"}`, 200, `"state":"done"`)
	laptop.expect("POST", ask, write, 200, `"name":"APP-2"`)
	ana.expect("GET", acme+"/projects/"+project+"/tickets", "", 200, `"madeBy":{"agent":{"id":"`+claude.Id+`","name":"Claude"},"run":{"number":1,"ticketId":"`+strings.TrimPrefix(ticket, acme+"/tickets/")+`","ticketName":"APP-1"}}`)
	ana.expect("GET", acme+"/runs/"+unknownID+"/workspace-requests", "", 404, "")

	list = acme + "/projects/" + project + "/tickets"
	third := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Three","status":"backlog"}`).Id
	ana.createLabel(acme+"/projects/"+project, "Bug")
	laptop.expect("POST", ask, `{"number":6,"kind":"read-ticket","about":"APP-3"}`, 200, `"projectLabels":["Bug"]`)
	ana.expect("GET", third+"/suggestions", "", 200, `{"suggestions":[]}`)
	suggest := `{"number":7,"kind":"suggest-change","about":"APP-3","change":{"title":"Third","addLabel":"Bug"}}`
	other.expect("POST", ask, suggest, 404, "")
	laptop.expect("POST", ask, `{"number":7,"kind":"suggest-change","about":"APP-3","change":{"assigneeId":"`+claude.Id+`"}}`, 400, `"invalid_request"`)
	laptop.expect("POST", ask, suggest, 200, `"state":"done"`)
	ana.expect("GET", list, "", 200, `"title":"Three"`)
	ana.expect("GET", third+"/suggestions", "", 200, `"changes":[{"field":"title","from":"Three","outdated":false,"to":"Third"},{"field":"labels","from":"","outdated":false,"to":"Bug"}]`)
	var waits api.TicketSuggestions
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", third+"/suggestions", ""), "200 ")), &waits); err != nil || len(waits.Suggestions) != 1 {
		t.Fatal(waits, err)
	}
	decision := third + "/suggestions/" + waits.Suggestions[0].Id + "/decision"
	laptop.expect("POST", decision, `{"decision":"accept"}`, 401, "") // a computer's key is no person
	ana.expect("POST", decision, `{"decision":"perhaps"}`, 400, "")
	ana.expect("POST", ticket+"/suggestions/"+waits.Suggestions[0].Id+"/decision", `{"decision":"accept"}`, 404, "")
	ana.expect("POST", decision, `{"decision":"accept"}`, 200, `"title":"Third"`)
	bo.expect("POST", decision, `{"decision":"decline"}`, 409, `"changed_meanwhile"`)
	ana.expect("GET", third+"/changes", "", 200, `"suggestedBy":{"id":"`+claude.Id+`","name":"Claude"},"to":"Third"`)
}

// Two people start two agents on the same ticket. The second one's page is a moment old. Its yes must not end
// the work that the first one has just started.
func TestALateYesStopsNobodysRun(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	laptop := ana.connected(acme)
	claude, betty := ana.newAgent(acme, "Claude", laptop.id), ana.newAgent(acme, "Betty", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails"}`).Id
	yesTo := func(agent string) string {
		t.Helper()
		var preview struct{ Start json.RawMessage }
		if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", ticket+"/run-preview?agentId="+agent, ""), "200 ")), &preview); err != nil || preview.Start == nil {
			t.Fatal(err)
		}
		return `{"agentId":"` + agent + `","start":` + string(preview.Start) + `}`
	}
	first, late := yesTo(claude.Id), yesTo(betty.Id)
	ana.expect("PATCH", ticket, first, 200, "")
	laptop.expect("POST", "/api/v1/runner/claims", fmt.Sprintf(`{"question":{"start":1,"count":1},"claim":"%s","projects":["%s"],"places":1}`, messageID(7), project), 200, `"id"`)
	ana.expect("GET", ticket, "", 200, `"status":"in_progress"`)
	ana.expect("PATCH", ticket, late, 409, `"changed_meanwhile"`)
	ana.expect("PATCH", ticket, first, 200, "") // the same again, because the answer can get lost
	if run := ana.runs(ticket)[0]; run.State != "working" || run.Stopping || run.Agent.Name != "Claude" {
		t.Errorf("%+v", run)
	}
}

// Two people have the question open for the same ticket in Backlog, and the first one has said yes. What the
// second one agreed to isn't true any more, so nothing stops, and nobody pays for the same work twice.
func TestAYesIsForTheTicketThatWasSeen(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"waiting", "working", "paused", "finished", "back in backlog"} {
		for _, other := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, other agent %v", state, other), func(t *testing.T) {
				t.Parallel()
				ana, _, acme, general := twoInAcme(t)
				laptop := ana.connected(acme)
				claude, betty := ana.newAgent(acme, "Claude", laptop.id), ana.newAgent(acme, "Betty", laptop.id)
				project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
				laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
				ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
				yesTo := func(agent string) string {
					t.Helper()
					var preview struct{ Start json.RawMessage }
					if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", ticket+"/run-preview?agentId="+agent, ""), "200 ")), &preview); err != nil || preview.Start == nil {
						t.Fatal(err)
					}
					return `{"status":"todo","agentId":"` + agent + `","start":` + string(preview.Start) + `}`
				}
				chosen := claude.Id
				if other {
					chosen = betty.Id
				}
				first, late := yesTo(claude.Id), yesTo(chosen)
				ana.expect("PATCH", ticket, first, 200, `"status":"todo"`)
				run := ana.runs(ticket)[0]
				if state != "waiting" {
					laptop.expect("POST", "/api/v1/runner/claims", fmt.Sprintf(`{"question":{"start":1,"count":1},"claim":"%s","projects":["%s"],"places":1,"goesOn":true}`, messageID(7), project), 200, run.Id)
				}
				switch state {
				case "paused":
					laptop.expect("POST", "/api/v1/runner/runs/"+run.Id+"/pause", `{"question":{"text":"Which one?","choices":[]},"result":{"stretch":1,"state":"finished","reason":"","detail":"","version":"2.1.400","model":"m","cost":2,"costKnown":true,
						"summary":{"said":"Changed: it","cut":false,"ran":0,"commands":[],"changedAfter":false},"work":{"folder":"APP-1-1","branch":"agent/APP-1-1","commit":"abc","saved":true,"files":1,"hidden":0,"leftOut":[],"secret":[],"hooks":[],"unclear":[]}}}`, 204, "")
				case "finished":
					ana.changedFile(run.Id, "a.go")
					ana.expect("PATCH", ticket, `{"status":"in_review"}`, 200, "")
				case "back in backlog": // now the ticket looks exactly as it did before the run
					ana.changedFile(run.Id, "a.go")
					ana.expect("PATCH", ticket, `{"status":"backlog"}`, 200, "")
				}
				ended := state == "finished" || state == "back in backlog"
				before := ana.read("GET", ticket, "")
				if state == "waiting" && !other {
					ana.expect("PATCH", ticket, late, 200, "") // it's what they wanted
				} else {
					ana.expect("PATCH", ticket, late, 409, `"changed_meanwhile"`)
				}
				if after := ana.read("GET", ticket, ""); after != before {
					t.Errorf("the ticket was %s and is %s", before, after)
				}
				if now := ana.runs(ticket); len(now) != 1 || (now[0].State == "finished") != ended || !ended && now[0].State != api.AgentRunState(state) || now[0].Stopping || now[0].Agent.Name != "Claude" {
					t.Errorf("%+v", now)
				}
				if ended { // whoever sees what happened may still want another try
					ana.expect("PATCH", ticket, yesTo(chosen), 200, `"status":"todo"`)
				}
			})
		}
	}
}
