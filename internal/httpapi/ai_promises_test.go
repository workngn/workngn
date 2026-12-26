package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestRunningAgentReadsTheAcceptedSkillText(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	skill := c.ana.newSkill(c.acme, "notes")
	give := c.acme + "/agents/" + c.claude + "/skills/" + skill.Id
	c.bo.expect("PUT", give, `{"version":1}`, 200, "")
	c.starts(c.bo)
	c.bo.expect("PUT", give, `{"version":2}`, 200, "")
	c.laptop.expect("POST", c.path("/skills/"+skill.Id), "", 200, `"instructions":"First"`)
	c.starts(c.bo)
	c.laptop.expect("POST", c.path("/skills/"+skill.Id), "", 200, `"instructions":"Second"`)
}

func TestNewRunLosesARemovedTool(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo)
	c.opens(`"state":"ready"`)
	c.ana.expect("DELETE", c.one(), "", 204, "")
	c.starts(c.bo)
	c.laptop.expect("POST", c.path("/tools/"+c.tool), "", 404, "")
	if sent := c.bo.read("GET", c.acme+"/runs/"+c.run+"/sent", ""); !strings.HasPrefix(sent, "200 ") || strings.Contains(sent, c.tool) {
		t.Errorf("new run: %s", sent)
	}
}

func TestPausedRunAlreadyNamesItsModel(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	c.starts(c.bo)
	c.laptop.expect("POST", c.path("/pause"), `{"question":{"text":"Which one?","choices":["Old","New"]},
		"result":{"stretch":1,"state":"finished","reason":"","detail":"","version":"2.1.400","model":"pretend-1","cost":0,"costKnown":true}}`, 204, "")
	run := c.bo.runs(c.ticket)[0]
	if run.State != "paused" || run.UsedModel == nil || *run.UsedModel != "pretend-1" {
		t.Error("the model should be visible before anyone answers")
	}
}

func TestFailedDraftStaysWithItsCompany(t *testing.T) {
	t.Parallel()
	ana, bo, acme, first, project := draftsInAcme(t)
	ana.turnOnSummaries(acme, ana.connectAI(acme, "openai").Id)
	ana.fake.Reply = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(529) }
	body := bo.wantsDraft(first, project)
	bo.expect("POST", first+"/draft", body, 409, "Anthropic is overloaded")
	ana.fake.Reply = nil
	bo.expect("POST", first+"/draft", body, 200, `"service":"Anthropic"`)
	var paths []string
	for _, request := range ana.fake.Requests() {
		if request.Method == "POST" {
			paths = append(paths, request.Path)
		}
	}
	if strings.Join(paths, " ") != "/v1/messages /v1/messages" {
		t.Errorf("failure and manual retry went to %v", paths)
	}
}

func TestDraftAndSummaryAskDifferentModelsAtOneCompany(t *testing.T) {
	t.Parallel()
	ana, bo, acme, first, project := draftsInAcme(t)
	ana.fake.Models = []string{"small", "other"}
	var chosen struct{ ServiceID string }
	if err := json.Unmarshal([]byte(strings.TrimPrefix(bo.read("GET", acme+"/ai/drafts", ""), "200 ")), &chosen); err != nil {
		t.Fatal(err)
	}
	ana.expect("PUT", acme+"/ai/services/"+chosen.ServiceID+"/price", `{"model":"other","price":{"input":1000,"output":5000}}`, 200, "")
	ana.expect("PUT", acme+"/ai/summaries", `{"serviceId":"`+chosen.ServiceID+`","model":"other"}`, 204, "")
	bo.expect("POST", first+"/draft", bo.wantsDraft(first, project), 200, `"model":"small"`)
	ana.fake.Text = goodSummary
	bo.summary(first, "Anthropic")
	asked := ana.asked()
	if len(asked) != 2 || !strings.Contains(asked[0], `"model":"small"`) || !strings.Contains(asked[1], `"model":"other"`) {
		t.Error("expected a draft by small and a summary by other")
	}
}

func TestDraftUsesOnlyTheChosenProjectsLabels(t *testing.T) {
	t.Parallel()
	ana, bo, acme, first, _ := draftsInAcme(t)
	project := ana.createProject(acme, "WEB", ana.createChannel(acme, "web"))
	id := ana.createLabel(acme+"/projects/"+project, "Layout")
	bo.expect("POST", first+"/draft", bo.wantsDraft(first, project), 200, `"labelIds":["`+id+`"]`)
	body := ana.asked()[0]
	if !strings.Contains(body, "Layout") || strings.Contains(body, "Bug") || strings.Contains(body, "Later") {
		t.Error("the service should get only the Web project's label")
	}
}

func TestChannelSummaryPairsEachWriterWithTheirMessage(t *testing.T) {
	t.Parallel()
	ana, bo, _, app, read := newInApp(t)
	for i := 15; i <= 17; i++ {
		bo.expect("POST", app+"/messages", newMessage(i, "I can look"), 201, "")
	}
	bo.expect("POST", app+"/summary", bo.catchUp(app, read), 200, "")
	var body struct{ Messages []struct{ Content string } }
	if err := json.Unmarshal([]byte(ana.asked()[0]), &body); err != nil || len(body.Messages) != 1 {
		t.Fatal("missing channel text")
	}
	text := body.Messages[0].Content
	if !strings.Contains(text, `"from":"Ana","text":"Who can look?"`) || strings.Count(text, `"from":"Bo","text":"I can look"`) != 3 {
		t.Error("each new message should name its own writer")
	}
}
