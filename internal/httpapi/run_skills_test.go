package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

// The question names the skills, and only the computer that took the run gets their texts.
func TestARunsSkills(t *testing.T) {
	t.Parallel()
	_, bo, acme, general := twoInAcme(t)
	laptop, other := bo.connected(acme), bo.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := bo.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	tests, words := newID(), newID()
	for name, id := range map[string]string{"tests": tests, "words": words} {
		bo.expect("POST", acme+"/skills", `{"id":"`+id+`","name":"`+name+`","content":{"description":"For `+name+`","instructions":"Run <them>","files":[{"path":"scripts/a.sh","text":"ls\n"}]}}`, 201, "")
		bo.expect("PUT", acme+"/agents/"+claude.Id+"/skills/"+id, `{"version":1}`, 200, "")
	}
	ticket := acme + "/tickets/" + bo.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails"}`).Id
	bo.expect("PATCH", ticket, `{"status":"backlog"}`, 200, "")
	bo.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	list := `{"description":"For tests","name":"tests","skillId":"` + tests + `","takenAway":false,"version":1}`
	bo.expect("GET", ticket+"/run-preview", "", 200, `"skills":[`+list)
	bo.expect("PATCH", ticket, `{"status":"todo"`+bo.yes(ticket)+`}`, 200, "")

	claim := fmt.Sprintf(`{"question":{"start":1,"count":1},"claim":"%s","projects":["%s"],"places":1}`, messageID(7), project)
	var taken api.ClaimedRun
	text := strings.TrimPrefix(laptop.read("POST", "/api/v1/runner/claims", claim), "200 ")
	if err := json.Unmarshal([]byte(text), &taken); err != nil || taken.Run == nil || taken.Run.Text.Skills == nil || len(*taken.Run.Text.Skills) != 2 {
		t.Fatalf("%s %v", text, err)
	}
	fetch := "/api/v1/runner/runs/" + taken.Run.Id + "/skills/"
	laptop.expect("POST", fetch+tests, "", 200, `{"content":{"description":"For tests","files":[{"path":"scripts/a.sh","text":"ls\n"}],"instructions":"Run `)
	other.expect("POST", fetch+tests, "", 404, "")
	laptop.expect("POST", fetch+unknownID, "", 404, "")
	bo.expect("DELETE", acme+"/agents/"+claude.Id+"/skills/"+words, "", 200, "")
	laptop.expect("POST", fetch+words, "", 200, `{"name":"words"}`)
	bo.expect("GET", acme+"/runs/"+taken.Run.Id+"/sent", "", 200, `"skillId":"`+words+`","takenAway":true`)
}
