package httpapi

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/agents"
	"workbench/internal/api"
	"workbench/internal/secrets"
)

// withSecrets returns the agents of a server where agents can have secrets.
func withSecrets(service *agents.Service) *agents.Service {
	service.KeepSecrets(secrets.NewBox(secrets.NewKey()))
	return service
}

func TestAnAgentsSecretsJourney(t *testing.T) {
	log := captureLog(t) // so not parallel
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	agent := bo.newAgent(acme, "Claude", bo.connected(acme).id)
	ana.expect("GET", "/api/v1/workspaces", "", 200, `"agentSecrets":true`)
	page := ana.watch(acme, "")
	page.next()
	all := acme + "/agents/" + agent.Id + "/secrets"
	one := all + "/NPM_TOKEN"
	const first, second = "the-first-value", "the-second-value"
	add := func(name, website, value string) string {
		return `{"name":"` + name + `","website":"` + website + `","value":"` + value + `"}`
	}
	var answers []string
	ask := func(b *browser, method, path, body, want string) {
		t.Helper()
		got := b.read(method, path, body)
		answers = append(answers, got)
		if !strings.HasPrefix(got, want[:4]) || !strings.Contains(got, want[4:]) {
			t.Errorf("%s %s: %s, want %s", method, path, got, want)
		}
	}
	ask(bo, "GET", all, "", `200 {"secrets":[]}`)
	ask(bo, "POST", all, add("NPM_TOKEN", "registry.npmjs.org", first), `200 {"changedAt":"`)
	ask(bo, "GET", all, "", `200 "name":"NPM_TOKEN","website":"registry.npmjs.org"}`)
	ask(bo, "PUT", one, `{"value":"`+second+`"}`, `200 "NPM_TOKEN"`)
	ask(bo, "POST", all, add("NPM_TOKEN", "registry.npmjs.org", first), `409 "name_taken"`)
	ask(bo, "POST", all, add("npm token", "registry.npmjs.org", first), `400 capital letters`)
	ask(bo, "POST", all, add("A", "https://example.com", first), `400 the name of one website`)
	ask(bo, "POST", all, add("A", "example.com", "short"), `400 one line`)
	ask(bo, "POST", all, `{"value":"`+first+`",`, `400 can't be read`)
	ask(bo, "PUT", all+"/OTHER", `{"value":"`+first+`"}`, `404 This secret is gone`)

	// Ana owns the workspace, and gets nothing.
	ask(ana, "GET", all, "", `403 "not_yours"`)
	ask(ana, "POST", all, add("A", "example.com", first), `403 "not_yours"`)
	ask(ana, "PUT", one, `{"value":"`+first+`"}`, `403 "not_yours"`)
	ask(ana, "DELETE", one, "", `403 "not_yours"`)

	// Her page hears nothing of all that. The next news is that Bo archived the agent.
	bo.expect("PUT", acme+"/agents/"+agent.Id+"/archive", "", 200, "")
	news := page.next()
	if news.Kind != api.AgentsChanged {
		t.Errorf("%+v", news)
	}
	ask(bo, "GET", all, "", `200 {"secrets":[]}`)
	ask(bo, "DELETE", one, "", `200 {"secrets":[]}`)

	bo.expect("DELETE", acme+"/agents/"+agent.Id+"/archive", "", 200, "")
	ask(bo, "POST", all, add("NPM_TOKEN", "registry.npmjs.org", first), `200 "NPM_TOKEN"`)
	seen := strings.Join(answers, "\n") + log.String() + ana.everything() + ana.read("GET", acme+"/agents", "")
	for _, value := range []string{first, second} {
		if strings.Contains(seen, value) {
			t.Errorf("%q can be read somewhere", value)
		}
	}
}

// Until computers can use them, the real server has none, and looks as if it had never heard of them.
func TestSecretsAreOff(t *testing.T) {
	t.Parallel()
	_, bo, acme, _ := twoInAcmeWith(t, time.Minute, func(s *server) {
		s.agents = agents.New(s.db.(*pgxpool.Pool), s.events, s.computers)
	})
	all := acme + "/agents/" + bo.newAgent(acme, "Claude", bo.connected(acme).id).Id + "/secrets"
	if got := bo.read("GET", "/api/v1/workspaces", ""); strings.Contains(got, "agentSecrets") {
		t.Error(got)
	}
	bo.expect("GET", all, "", 404, "This address doesn't exist")
	bo.expect("POST", all, `{"name":"A","website":"example.com","value":"a-made-up-value"}`, 404, "This address doesn't exist")
	bo.expect("PUT", all+"/A", `{"value":"a-made-up-value"}`, 404, "This address doesn't exist")
	bo.expect("DELETE", all+"/A", "", 404, "This address doesn't exist")
}
