package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

// The question names the secrets, and only the computer that took the run gets their values.
func TestARunsSecrets(t *testing.T) {
	log := captureLog(t) // so not parallel
	ana, bo, acme, general := twoInAcme(t)
	laptop, other := bo.connected(acme), bo.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := bo.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	secrets := acme + "/agents/" + claude.Id + "/secrets"
	const first, second = "the-first-made-up-value", "the-second-made-up-value"
	bo.expect("POST", secrets, `{"name":"NPM_TOKEN","website":"registry.npmjs.org","value":"`+first+`"}`, 200, "")
	bo.expect("POST", secrets, `{"name":"OTHER","website":"example.com","value":"`+second+`"}`, 200, "")
	ticket := acme + "/tickets/" + bo.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails"}`).Id
	bo.expect("PATCH", ticket, `{"status":"backlog"}`, 200, "")
	bo.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	bo.expect("GET", ticket+"/run-preview", "", 200, `"secrets":[{"name":"NPM_TOKEN","takenAway":false,"website":"registry.npmjs.org"},{"name":"OTHER"`)

	// The list changes before the yes, so the page has to ask again.
	yes := bo.yes(ticket)
	bo.expect("DELETE", secrets+"/OTHER", "", 200, "")
	bo.expect("POST", secrets, `{"name":"OTHER","website":"example.org","value":"`+second+`"}`, 200, "")
	bo.expect("PATCH", ticket, `{"status":"todo"`+yes+`}`, 409, `"start_needs_yes"`)
	bo.expect("PATCH", ticket, `{"status":"todo"`+bo.yes(ticket)+`}`, 200, "")

	claim := fmt.Sprintf(`{"question":{"start":1,"count":1},"claim":"%s","projects":["%s"],"places":1}`, messageID(7), project)
	var taken api.ClaimedRun
	text := strings.TrimPrefix(laptop.read("POST", "/api/v1/runner/claims", claim), "200 ")
	if err := json.Unmarshal([]byte(text), &taken); err != nil || taken.Run == nil || taken.Run.Text.Secrets == nil || len(*taken.Run.Text.Secrets) != 2 {
		t.Fatalf("%s %v", text, err)
	}
	fetch := "/api/v1/runner/runs/" + taken.Run.Id + "/secrets/"
	laptop.expect("POST", fetch+"NPM_TOKEN", "", 200, `{"value":"`+first+`","website":"registry.npmjs.org"}`)
	other.expect("POST", fetch+"NPM_TOKEN", "", 404, "")
	bo.expect("POST", fetch+"NPM_TOKEN", "", 401, "") // a person, even the owner
	laptop.expect("POST", fetch+"UNKNOWN", "", 404, "")
	bo.expect("DELETE", secrets+"/OTHER", "", 200, "")
	laptop.expect("POST", fetch+"OTHER", "", 200, `{"website":"example.org"}`)

	sent := acme + "/runs/" + taken.Run.Id + "/sent"
	bo.expect("GET", sent, "", 200, `{"name":"OTHER","takenAway":true,"website":"example.org"}`)
	seen := text + log.String() + bo.everything() + bo.read("GET", sent, "") + ana.everything() + ana.read("GET", ticket+"/runs", "")
	if strings.Contains(seen, first) || strings.Contains(seen, second) {
		t.Error("a value can be read somewhere else")
	}
	if all := ana.read("GET", sent, ""); !strings.HasPrefix(all, "200") || strings.Contains(all, "NPM_TOKEN") {
		t.Errorf("Ana sees the names of Bo's secrets: %s", all)
	}

	// The agent loses its computer while it works. That computer gets nothing any more.
	bo.expect("PUT", acme+"/agents/"+claude.Id+"/archive", "", 200, "")
	if got := laptop.read("POST", fetch+"NPM_TOKEN", ""); strings.Contains(got, first) {
		t.Errorf("after archiving: %s", got)
	}

	// Its program crashed too. Everyone who sees the ticket hears why the work is only in the folder.
	laptop.expect("POST", "/api/v1/runner/runs/"+taken.Run.Id+"/end", `{"state":"interrupted","reason":"runner-stopped","detail":"","version":"","model":"","cost":0,"costKnown":false,
		"work":{"folder":"APP-1-1","branch":"","commit":"","saved":false,"files":0,"hidden":0,"leftOut":[],"hooks":[],"unclear":[],"onlyInFolder":"secrets_lost"}}`, 204, "")
	if work := ana.runs(ticket)[0].Work; work == nil || work.Saved || work.OnlyInFolder == nil || *work.OnlyInFolder != api.SecretsLost {
		t.Errorf("Ana hears %+v", work)
	}
}
