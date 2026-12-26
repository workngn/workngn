package httpapi

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/events"
)

const laptop = `{"name":"Anas-MacBook","system":"macOS (arm64)","version":"dev"}`

func TestComputerJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	bo.expect("GET", acme+"/computers", "", 200, `{"computers":[]}`)
	computer := ana.newComputer()
	started := computer.start()
	if started.SecondsLeft != 600 {
		t.Errorf("%+v", started)
	}
	code := `{"code":"` + started.Code + `"}`
	computer.expect("GET", "/api/v1/runner/pairing", "", 200, `{}`)
	ana.expect("POST", acme+"/pairings/look-up", code, 200, `{"name":"Anas-MacBook","system":"macOS (arm64)"}`)
	pairing := ana.claim(acme, started.Code)
	computer.expect("GET", "/api/v1/runner/pairing", "", 200, `{"asked":{"email":"ana@example.com","name":"Ana","workspaceName":"Acme"}}`)
	ana.expect("GET", acme+"/pairings/"+pairing, "", 200, `"state":"asked"`)
	ana.expect("GET", acme+"/computers", "", 200, `{"computers":[]}`)
	bo.expect("POST", acme+"/pairings/claim", code, 404, `"code_ended"`)
	bo.expect("GET", acme+"/pairings/"+pairing, "", 404, `"code_ended"`)

	page := bo.watch(acme, "")
	page.next()
	computer.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":true}`, 200, `{"computerName":"Anas-MacBook","workspaceName":"Acme"}`)
	if news := page.next(); string(news.Kind) != string(events.ComputersChanged) {
		t.Errorf("%+v", news)
	}
	ana.expect("GET", acme+"/pairings/"+pairing, "", 200, `"state":"connected"`)
	bo.expect("GET", acme+"/computers", "", 200, `"ownerName":"Ana","status":"offline","system":"macOS (arm64)"`)
	computer.expect("GET", "/api/v1/runner/pairing", "", 404, `"code_ended"`)

	// A second computer, and a no.
	second := ana.newComputer()
	pairing = bo.claim(acme, second.start().Code)
	second.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":false}`, 204, "")
	bo.expect("GET", acme+"/pairings/"+pairing, "", 200, `"state":"refused"`)
	second.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":true}`, 404, `"code_ended"`)
	second.expect("POST", "/api/v1/runner/pairing/answer", `yes`, 400, `"invalid_request"`)
	ana.newComputer().expect("POST", "/api/v1/runner/pairing", `{"name":"a\nb","system":"macOS","version":"dev"}`, 400, `"invalid_request"`)
}

// The page needs the name of the runner's program, so it learns the channel, but never the whole version.
func TestThePageLearnsWhichRunnerAComputerHas(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	computer := ana.connected(acme)
	claude := ana.newAgent(acme, "Claude", computer.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails"}`).Id
	ana.expect("PATCH", ticket, `{"status":"backlog"}`, 200, "") // so that nothing starts
	ana.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	// The same computer changes its version, and each connection says it anew.
	for _, step := range [][2]string{{"0.1.0", ""}, {"0.1.0-beta.3", `"channel":"beta"`}, {"0.1.0-canary.812", `"channel":"canary"`}, {"0.1.0-pull.549", `"channel":"pull"`}, {"dev", ""}} {
		version, want := step[0], step[1]
		computer.online(strings.Replace(hello, `"version":"dev"`, `"version":"`+version+`"`, 1))
		for _, path := range []string{acme + "/computers", ticket + "/run-preview"} {
			got := ana.read("GET", path, "")
			if !strings.HasPrefix(got, "200 ") || !strings.Contains(got, want) || strings.Contains(got, `"channel"`) != (want != "") || strings.Contains(got, `"`+version+`"`) {
				t.Errorf("%s: %s", version, got)
			}
		}
	}
}

// Every request in the API description is tried with a computer's key, before and after the yes.
// And a person's sign-in is tried on every request for computers.
func TestTheKeyOpensNothingElse(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	waiting, connected := ana.newComputer(), ana.newComputer()
	waiting.start()
	ana.claim(acme, connected.start().Code)
	connected.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":true}`, 200, "")
	session := ""
	for _, cookie := range ana.expect("POST", "/api/v1/session", anaSignIn, 200, "").Cookies() {
		session = cookie.Value
	}
	if session == "" {
		t.Fatal("no session")
	}
	tried := 0
	for _, request := range everyRequest() {
		method, path, _ := strings.Cut(request, " ")
		path = strings.ReplaceAll(path, "{workspaceId}", strings.TrimPrefix(acme, "/api/v1/workspaces/"))
		if fromComputers[request] {
			tried++
			ana.expect(method, path, laptop, 401, `"unknown_key"`) // with her cookie
			thief := ana.newComputer()
			for _, key := range []string{session, "", "Bearer", strings.ToLower(waiting.key), waiting.key + "A", unknownKey} {
				if (key == unknownKey || key == session) && request == "POST /api/v1/runner/pairing" {
					continue // anyone may ask for a code, with any new key
				}
				thief.header.Set("Authorization", "Bearer "+key)
				body := laptop
				if strings.HasSuffix(path, "/answer") {
					body = `{"connect":true}`
				}
				thief.expect(method, path, body, 401, `"unknown_key"`)
			}
			continue
		}
		if public[request] {
			continue
		}
		waiting.expect(method, path, "{}", 401, `"not_signed_in"`)
		connected.expect(method, path, "{}", 401, `"not_signed_in"`)
		for _, computer := range []*computer{waiting, connected} { // the key as if it were a session
			guest := ana.another()
			guest.header.Set("Cookie", sessionCookie+"="+computer.key)
			guest.expect(method, path, "{}", 401, `"not_signed_in"`)
		}
	}
	if tried != len(fromComputers) {
		t.Errorf("tried %d requests for computers, but the list has %d", tried, len(fromComputers))
	}
}

func TestTooManyCodes(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	for range 5 {
		ana.expect("POST", acme+"/pairings/look-up", `{"code":"BBBB-BBBB"}`, 404, `"code_ended"`)
	}
	if reply := ana.expect("POST", acme+"/pairings/claim", `{"code":"BBBB-BBBB"}`, 429, `"too_many_attempts"`); reply.Header.Get("Retry-After") == "" {
		t.Error("it doesn't say how long to wait")
	}
}

// Every way to fail, and then a look at the log and at every reply. It isn't parallel, because
// there is only one log.
func TestKeysAndCodesStayOutOfTheLog(t *testing.T) {
	ana, _, acme, _ := twoInAcme(t)
	log := captureLog(t)
	computer := ana.newComputer()
	code := computer.start().Code
	bodies := []string{`{"code":"` + code + `"}`, `{"code":"` + code + `","x":1}`, code, `{"connect":true}`, `{"name":"` + code + `\n","system":"x","version":"x"}`, laptop}
	paths := []string{acme + "/pairings/look-up", acme + "/pairings/claim", "/api/v1/runner/pairing", "/api/v1/runner/pairing/answer"}
	var replies strings.Builder
	tryAll := func() {
		for _, path := range paths {
			for _, body := range bodies {
				replies.WriteString(ana.read("POST", path, body))
				computer.expectAny("POST", path, body, &replies)
				computer.expectAny("GET", path, "", &replies)
			}
		}
	}
	tryAll()
	// Now the database itself complains about a new code, and it likes to quote values.
	if _, err := ana.pool.Exec(t.Context(), "ALTER TABLE pairings ADD CONSTRAINT broken CHECK (version <> 'dev') NOT VALID"); err != nil {
		t.Fatal(err)
	}
	another := ana.newComputer()
	another.expectAny("POST", "/api/v1/runner/pairing", laptop, &replies)
	if !strings.Contains(log.String(), "database error 23514 broken") {
		t.Fatalf("the test no longer reaches the database's own error: %s", log)
	}
	ana.pool.Close()
	tryAll()
	if !strings.Contains(log.String(), "unexpected *errors.errorString") {
		t.Fatal("the test no longer reaches a broken database")
	}
	for name, secret := range map[string]string{"key": computer.key, "other key": another.key, "code": code, "code without its dash": strings.ReplaceAll(code, "-", "")} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log shows the %s", name)
		}
		if strings.Contains(replies.String(), secret) {
			t.Errorf("a reply shows the %s", name)
		}
	}
}

const unknownKey = "AAAAAAAAAAAAAAAAAAAAAAAAAA"

// computer talks to the server like the runner: with its key, and without cookies.
type computer struct {
	id string // empty until it is connected
	*browser
	key string
}

func (b *browser) newComputer() *computer {
	c := &computer{browser: b.another(), key: rand.Text()}
	c.header.Set("Authorization", "Bearer "+c.key)
	return c
}

func (c *computer) start() (started api.NewCode) {
	c.t.Helper()
	if err := json.Unmarshal([]byte(strings.TrimPrefix(c.read("POST", "/api/v1/runner/pairing", laptop), "201 ")), &started); err != nil || started.Code == "" {
		c.t.Fatalf("%+v %v", started, err)
	}
	return started
}

func (c *computer) expectAny(method, path, body string, replies *strings.Builder) {
	replies.WriteString(c.read(method, path, body))
}

// claim enters a code on the page and returns the pairing's ID.
func (b *browser) claim(workspace, code string) string {
	b.t.Helper()
	var pairing api.Pairing
	reply := b.read("POST", workspace+"/pairings/claim", `{"code":"`+code+`"}`)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &pairing); err != nil || pairing.State != api.PairingStateAsked {
		b.t.Fatalf("%s %v", reply, err)
	}
	return pairing.Id
}
