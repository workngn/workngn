package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"workbench/internal/api"
)

const unknownID = "00000000-0000-0000-0000-000000000000"

// The only requests that work without signing in. Think twice before adding one.
var public = map[string]bool{
	"GET /api/v1/health":               true,
	"POST /api/v1/accounts":            true,
	"POST /api/v1/session":             true,
	"POST /api/v1/one-time-sign-in":    true,
	"DELETE /api/v1/session":           true,
	"POST /api/v1/invitations/look-up": true, // new people open the link before they have an account
	"POST /api/v1/password-resets":     true, // people who forgot their password can't sign in
	"POST /api/v1/password-resets/use": true,

	"GET /api/v1/tool-sign-in/callback":    true, // a browser comes from somebody else's website, and gets a page
	"GET /api/v1/tool-sign-in/client.json": true, // for the services of tools
}

// The requests from computers. They need a computer's key, and nothing else opens them.
var fromComputers = map[string]bool{
	"POST /api/v1/runner/pairing":                           true,
	"GET /api/v1/runner/pairing":                            true,
	"POST /api/v1/runner/pairing/answer":                    true,
	"GET /api/v1/runner/live":                               true,
	"POST /api/v1/runner/work":                              true,
	"POST /api/v1/runner/claims":                            true,
	"POST /api/v1/runner/runs/{runId}/confirm":              true,
	"POST /api/v1/runner/runs/{runId}/heard":                true,
	"POST /api/v1/runner/runs/{runId}/tools/{toolId}":       true,
	"POST /api/v1/runner/runs/{runId}/calls":                true,
	"POST /api/v1/runner/runs/{runId}/allowed-call":         true,
	"POST /api/v1/runner/runs/{runId}/ended-call":           true,
	"POST /api/v1/runner/runs/{runId}/end":                  true,
	"POST /api/v1/runner/runs/{runId}/pause":                true,
	"POST /api/v1/runner/runs/{runId}/log":                  true,
	"POST /api/v1/runner/runs/{runId}/workspace-requests":   true,
	"POST /api/v1/runner/runs/{runId}/changes":              true,
	"GET /api/v1/runner/projects":                           true,
	"GET /api/v1/runner/projects/{prefix}":                  true,
	"PUT /api/v1/runner/folders":                            true,
	"PUT /api/v1/runner/tools":                              true,
	"PUT /api/v1/runner/programs":                           true,
	"POST /api/v1/runner/answers/take":                      true,
	"POST /api/v1/runner/answers/{answerId}/end":            true,
	"POST /api/v1/runner/runs/{runId}/project":              true,
	"POST /api/v1/runner/runs/{runId}/skills/{skillId}":     true,
	"POST /api/v1/runner/copies":                            true,
	"POST /api/v1/runner/runs/{runId}/secrets/{secretName}": true,
}

// It tries every request in the API description, so a new one can't skip the check unnoticed.
func TestEveryRequestIsGuarded(t *testing.T) {
	t.Parallel()
	ana, bo := twoPeople(t)
	signedOut := ana.another()
	acme := ana.createWorkspace("Acme")

	inWorkspace := 0
	for _, request := range everyRequest() {
		method, path, _ := strings.Cut(request, " ")
		real := strings.ReplaceAll(path, "{workspaceId}", acme)
		if !public[request] && !fromComputers[request] {
			signedOut.expect(method, real, "{}", 401, `"not_signed_in"`)
		}
		if !strings.Contains(path, "/workspaces/") {
			continue
		}
		inWorkspace++
		if !strings.HasPrefix(path, "/api/v1/workspaces/{workspaceId}") {
			t.Errorf("%s: the check doesn't cover this address", request)
		}
		// Real and made-up workspaces must look exactly the same to an outsider.
		hidden := bo.read(method, real, "{}")
		missing := bo.read(method, strings.ReplaceAll(path, "{workspaceId}", unknownID), "{}")
		if !strings.HasPrefix(hidden, "404 ") || !strings.Contains(hidden, `"not_found"`) || hidden != missing {
			t.Errorf("%s as an outsider: %q, for a missing workspace: %q", request, hidden, missing)
		}
	}
	if inWorkspace == 0 {
		t.Fatal("no request inside a workspace was tried")
	}
}

// A proxy in front of the server must never give one person's answer to another.
func TestNobodyKeepsAnswers(t *testing.T) {
	t.Parallel()
	ana, _ := twoPeople(t)
	for address, status := range map[string]int{"/api/v1/me": 200, "/api/v1/workspaces": 200, "/api/v1/workspaces/" + unknownID + "/members": 404, "/api/nothing": 404} {
		if kept := ana.expect("GET", address, "", status, "").Header.Get("Cache-Control"); kept != "no-store" {
			t.Errorf("%s: %q", address, kept)
		}
	}
}

// Beside /api, the same server shows the page for every address. Here a mistake must stay one.
func TestUnknownAddressesAnswerInJSON(t *testing.T) {
	t.Parallel()
	ana, _ := twoPeople(t)
	for _, request := range []string{"GET /api", "GET /api/", "GET /api/v2/me", "GET /api/v1/nothing", "POST /api/v1/health"} {
		method, address, _ := strings.Cut(request, " ")
		if got := ana.read(method, address, ""); !strings.HasPrefix(got, "404 ") || !strings.Contains(got, `"code":"not_found"`) {
			t.Errorf("%s: %s", request, got)
		}
	}
}

func TestTheCheckCoversAddressesThatDontExistYet(t *testing.T) {
	t.Parallel()
	ana, bo := twoPeople(t)
	acme := "/api/v1/workspaces/" + ana.createWorkspace("Acme")
	ana.expect("GET", acme+"/later", "", 404, "This address doesn't exist.") // got past the check
	for _, path := range []string{acme + "/later", acme + "/", acme + "//", acme + "/a/../b", acme + "%2Flater", "/api/v1/workspaces//" + unknownID} {
		if got := bo.read("GET", path, ""); !strings.HasPrefix(got, "404 ") || strings.Contains(got, "Acme") {
			t.Errorf("%s: %s", path, got)
		}
	}
	bo.expect("GET", acme+"/later", "", 404, `"not_found"`)
}

func TestWorkspaceJourney(t *testing.T) {
	t.Parallel()
	ana, bo := twoPeople(t)
	ana.expect("GET", "/api/v1/workspaces", "", 200, `{"workspaces":[]}`)
	ana.expect("POST", "/api/v1/workspaces", `{"name":" "}`, 400, `"invalid_request"`)
	acme := ana.createWorkspace("Acme")
	ana.expect("PATCH", "/api/v1/workspaces/"+acme, `{"name":""}`, 400, `"invalid_request"`)
	ana.expect("PATCH", "/api/v1/workspaces/"+acme, `{"name":"Acme Ltd"}`, 200, `"name":"Acme Ltd","role":"owner"`)
	ana.expect("PATCH", "/api/v1/workspaces/"+acme, `{"name":"Shop","nameFrom":"Acme"}`, 409, `"changed_meanwhile"`)
	ana.expect("GET", "/api/v1/workspaces", "", 200, `"Acme Ltd"`)
	bo.expect("GET", "/api/v1/workspaces", "", 200, `{"workspaces":[]}`)

	// Bo joins. Invitations don't exist yet, so the test does it directly.
	if _, err := ana.pool.Exec(t.Context(), `INSERT INTO members (workspace_id, user_id, role)
		SELECT $1, id, 'member' FROM users WHERE email = 'bo@example.com'`, acme); err != nil {
		t.Fatal(err)
	}
	bo.expect("GET", "/api/v1/workspaces", "", 200, `"name":"Acme Ltd","role":"member"`)
	bo.expect("PATCH", "/api/v1/workspaces/"+acme, `{"name":"Bo's"}`, 403, `"owners_only"`)
	ana.expect("GET", "/api/v1/workspaces", "", 200, `"Acme Ltd"`)
}

// everyRequest lists the requests from the generated code, such as "GET /api/v1/me".
func everyRequest() []string {
	var list routeList
	api.HandlerFromMux(server{}, &list)
	return list.patterns
}

type routeList struct {
	http.Handler
	patterns []string
}

func (l *routeList) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	l.patterns = append(l.patterns, pattern)
}

// twoPeople returns the browsers of Ana and Bo, both signed in to the same server.
func twoPeople(t *testing.T) (ana, bo *browser) {
	t.Helper()
	first := newBrowserWith(t, true)
	first.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	second := first.another()
	second.expect("POST", "/api/v1/accounts", strings.ReplaceAll(strings.ReplaceAll(anaDetails, "Ana", "Bo"), "ana@", "bo@"), 201, "")
	return first, second
}

// another returns a second browser for the same server, with its own cookies.
func (b *browser) another() *browser {
	jar, _ := cookiejar.New(nil)
	client := privateClient(b.t, jar)
	if b.address != "" {
		client.Transport = contractTransport{client.Transport, b.t}
	}
	return &browser{t: b.t, client: client, address: b.address, header: http.Header{}, pool: b.pool, log: b.log, files: b.files, ai: b.ai, fake: b.fake, tools: b.tools, tool: b.tool}
}

func (b *browser) createWorkspace(name string) (id string) {
	b.t.Helper()
	reply := b.read("POST", "/api/v1/workspaces", `{"name":"`+name+`"}`)
	var created api.Workspace
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &created); err != nil || created.Id == "" {
		b.t.Fatalf("create workspace: %s", reply)
	}
	return created.Id
}

// read sends a request and returns the status and body as one text.
func (b *browser) read(method, path, body string) string {
	b.t.Helper()
	reply, err := b.try(method, path, body)
	if err != nil {
		b.t.Fatal(err)
	}
	return reply
}

// try is like read, but leaves errors to the caller.
func (b *browser) try(method, path, body string) (string, error) {
	request, err := http.NewRequestWithContext(b.t.Context(), method, b.address+path, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header = b.header.Clone()
	reply, err := b.client.Do(request)
	if err != nil {
		return "", err
	}
	defer reply.Body.Close()
	got, err := io.ReadAll(reply.Body)
	return reply.Status[:4] + string(got), err
}

func TestTheExampleOfAWorkspace(t *testing.T) {
	t.Parallel()
	ana, bo := twoPeople(t)
	acme := "/api/v1/workspaces/" + ana.createWorkspace("Acme")
	bo.expect("POST", "/api/v1/invitations/accept", `{"code":"`+ana.invite(acme).Code+`"}`, 200, "")
	example := acme + "/example"

	ana.expect("GET", "/api/v1/workspaces", "", 200, `"example":"open"`)
	ana.expect("PUT", example, `{"decision":"open"}`, 400, `"invalid_request"`)
	ana.expect("PUT", example, `{"decision":"sent_back"}`, 204, "")
	if list := bo.read("GET", "/api/v1/workspaces", ""); strings.Contains(list, "example") {
		t.Errorf("Bo sees that there is one: %s", list)
	}
	bo.expect("PUT", example, `{"decision":"accepted"}`, 404, `"not_found"`)
	bo.expect("DELETE", example, "", 204, "")
	ana.expect("GET", "/api/v1/workspaces", "", 200, `"example":"sent_back"`)
	ana.expect("DELETE", example, "", 204, "")
	if list := ana.read("GET", "/api/v1/workspaces", ""); strings.Contains(list, "example") {
		t.Errorf("it's still there: %s", list)
	}
}
