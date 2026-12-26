package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

// The whole way of a question to an agent, as the page and a computer see it.
func TestAQuestionToAnAgent(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	laptop, other := bo.connected(acme), ana.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ask := func(n int, text string) string {
		return fmt.Sprintf(`{"id":%q,"text":%q,"ask":{"agentId":%q,"projectId":%q,"computerId":%q}}`, messageID(n), text, claude.Id, project, laptop.id)
	}
	named := "<@agent:" + claude.Id + "> where?"

	// An older runner says nothing about answers, so they are off, and the page shows nothing about them.
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	bo.expect("GET", general+"/agents", "", 200, `"agents":[]`)
	bo.expect("POST", general+"/messages", ask(1, named), 409, `"agent_cannot_answer"`)
	laptop.expect("PUT", runnerFolders, strings.Replace(folderList(approvalOne, project, "app"), `"name"`, `"answers":true,"name"`, 1), 200, "")
	ana.expect("GET", general+"/agents", "", 200, `"problem":"not-allowed"`)
	ana.expect("POST", general+"/messages", ask(1, named), 409, `"agent_cannot_answer"`)
	bo.expect("PUT", acme+"/agents/"+claude.Id+"/users/"+people["Ana"].Id, "", 200, "")
	ana.expect("GET", general+"/agents", "", 200, `"computerName":"Anas-MacBook"`)
	ana.expect("POST", general+"/messages", ask(1, "without its name"), 400, "")
	if list := ana.read("GET", general+"/messages", ""); strings.Contains(list, messageID(1)) {
		t.Errorf("a refused question is in the channel: %s", list)
	}

	conn := laptop.online(hello)
	ana.expect("POST", general+"/messages", ask(1, named), 201, `"state":"waiting"`)
	got := conn.next()
	for got.Kind == api.Beat {
		got = conn.next()
	}
	if got.Kind != api.Work {
		t.Errorf("the computer heard %+v", got)
	}
	projects := fmt.Sprintf(`{"projects":[%q]}`, project)
	other.expect("POST", "/api/v1/runner/answers/take", projects, 200, `{}`)
	var taken api.TakenQuestion
	text := strings.TrimPrefix(laptop.read("POST", "/api/v1/runner/answers/take", projects), "200 ")
	if err := json.Unmarshal([]byte(text), &taken); err != nil || taken.Answer == nil ||
		len(taken.Answer.Thread) != 1 || taken.Answer.Thread[0].Text != "@Claude where?" {
		t.Fatalf("%s %v", text, err)
	}
	end := "/api/v1/runner/answers/" + taken.Answer.Id + "/end"
	result := `{"state":"answered","reason":"","text":"In login.go","cut":false,"branch":"main","commit":"3f2a91c","cost":0.05,"costKnown":true,"seconds":9}`
	other.expect("POST", end, result, 404, "")
	laptop.expect("POST", end, strings.Replace(result, "3f2a91c", "no commit", 1), 400, "")
	laptop.expect("POST", end, result, 204, "")
	laptop.expect("POST", end, result, 204, "")

	thread := ana.read("GET", general+"/messages/"+messageID(1)+"/replies", "")
	for _, want := range []string{`"text":"In login.go"`, `"state":"answered"`, `"project":"APP"`, `"commit":"3f2a91c"`, `"cost":0.05`} {
		if strings.Count(thread, want) != 1 {
			t.Errorf("%s isn't there once: %s", want, thread)
		}
	}
	ana.expect("GET", acme+"/inbox", "", 200, `"In login.go"`)
	ana.expect("POST", acme+"/search/messages", `{"words":"login.go"}`, 200, `"answer":{"agent":{"id":"`+claude.Id+`","name":"Claude"}`)
	ana.expect("POST", acme+"/search/messages", `{"words":"login.go","person":"`+people["Ana"].Id+`"}`, 200, `{"earlier":false,"results":[]}`)
	// Both the name in the question and the author of the answer are the agent's.
	export := ana.export(acme)["channels/general.json"]
	for _, want := range []string{`"text":"@Claude where?"`, `"author":{"id":"` + claude.Id + `","name":"Claude"},"agent":true,`} {
		if strings.Count(export, want) != 1 {
			t.Errorf("%s isn't there once: %s", want, export)
		}
	}
	laptop.expect("POST", "/api/v1/runner/answers/take", projects, 200, `{}`)

	// When a question is deleted, its agent stops.
	ana.expect("POST", general+"/messages", ask(2, named), 201, `"state":"waiting"`)
	text = strings.TrimPrefix(laptop.read("POST", "/api/v1/runner/answers/take", projects), "200 ")
	if err := json.Unmarshal([]byte(text), &taken); err != nil || taken.Answer == nil {
		t.Fatalf("%s %v", text, err)
	}
	report := `{"question":{"start":1,"count":%d},"runs":[],"claims":[],"answers":["` + taken.Answer.Id + `"]}`
	laptop.expect("POST", "/api/v1/runner/work", fmt.Sprintf(report, 1), 200, `"stop":[]`)
	ana.expect("DELETE", general+"/messages/"+messageID(2), "", 204, "")
	laptop.expect("POST", "/api/v1/runner/work", fmt.Sprintf(report, 2), 200, `"stop":["`+taken.Answer.Id+`"]`)
}
