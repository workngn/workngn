package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/ai"
	"workbench/internal/aitest"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/messages"
	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

// Not real keys. They are easy to find wherever they turn up.
const (
	goodAIKey  = "good-recognizable-0123456789"
	wrongAIKey = "wrong-recognizable-9876543210"
)

// Keep all requests in one billing month, even across midnight UTC.
func billingTime() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }

// fakeServices sends everything meant for an AI company to the fake one.
func fakeServices(pool *pgxpool.Pool, log *events.Log, fake *aitest.Server, key secrets.Text) *ai.Services {
	return ai.New(pool, log, ai.Settings{
		Now:     billingTime,
		Secrets: secrets.NewBox(key), Local: []netip.AddrPort{fake.Address},
		Bases: map[ai.Company]string{ai.Anthropic: fake.URL(), ai.OpenAI: fake.URL() + "/v1", ai.Google: fake.URL()},
		Prices: func(company ai.Company, model string, at time.Time) (ai.Price, bool) {
			if fake.Before != nil {
				fake.Before()
			}
			return testPrices(company, model, at)
		},
	})
}

// testPrices are $1 for a million tokens sent and $5 for the answer. One model has none.
func testPrices(_ ai.Company, model string, _ time.Time) (ai.Price, bool) {
	return ai.Price{Input: 1000, Output: 5000}, model != "unpriced"
}

func newAIService(company string) string {
	return fmt.Sprintf(`{"company":%q,"key":%q,"paid":true}`, company, goodAIKey)
}

func (b *browser) connectAI(workspace, company string) (service api.AIService) {
	b.t.Helper()
	reply := b.read("POST", workspace+"/ai/services", newAIService(company))
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &service); err != nil || service.Id == "" {
		b.t.Fatalf("connect: %s", reply)
	}
	return service
}

func TestAIServiceJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	all := acme + "/ai/services"
	ana.expect("GET", all, "", 200, `{"secretsKey":"usable","services":[]}`)
	for _, company := range []string{"anthropic", "openai", "google"} {
		service := ana.connectAI(acme, company)
		one := all + "/" + service.Id
		if service.KeyAddedBy != "Ana" || !service.KeyReadable || service.LastTest != nil || time.Since(service.KeyAddedAt) > time.Minute {
			t.Fatalf("%+v", service)
		}
		ana.expect("POST", one+"/models", "", 200, `{"models":[{"name":"small","ownPrice":false,"price":{"input":1000,"output":5000}}],"pricesFrom":"`+ai.PricesFrom+`","service":{`)
		ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"model":"small","works":true}`)
		ana.expect("POST", one+"/test", `{"model":"gone"}`, 200, service.Name+" doesn't offer this model to your key. Choose another model.")

		ana.expect("PUT", one, `{"key":"`+wrongAIKey+`","paid":true}`, 200, `"keyReadable":true,"name"`) // and no last test
		ana.expect("POST", one+"/models", "", 200, `"message":"`+service.Name+` refused the key. Check that you copied all of it, or make a new one there.","works":false}`)
		ana.expect("GET", all, "", 200, `refused the key`)
		ana.expect("PUT", one, `{"key":" `+goodAIKey+`\n","paid":true}`, 200, "")
		ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"works":true`)
		ana.expect("DELETE", one, "", 204, "")
		ana.expect("DELETE", one, "", 204, "")
		ana.expect("POST", one+"/test", `{"model":"small"}`, 404, `"not_found"`)
	}
	ana.expect("GET", all, "", 200, `"services":[]`)
	for _, method := range []string{"GET", "POST"} {
		bo.expect(method, all, newAIService("openai"), 403, `"owners_only"`)
	}
}

// A problem with the list of models ends as soon as the list comes. A test of a model stays.
func TestTheListOfModelsEndsItsOwnProblem(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	service := acme + "/ai/services/" + ana.connectAI(acme, "openai").Id
	ana.fake.Reply = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }
	ana.expect("POST", service+"/models", "", 200, "OpenAI has a problem of its own. Try again later.")
	ana.fake.Reply = nil
	if got := ana.read("POST", service+"/models", ""); strings.Contains(got, "lastTest") {
		t.Error(got)
	}
	ana.expect("POST", service+"/test", `{"model":"gone"}`, 200, `"works":false`)
	ana.expect("POST", service+"/models", "", 200, `"model":"gone"`)
}

func TestWhatCannotBeConnected(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	all := acme + "/ai/services"
	for body, want := range map[string]string{
		`{"company":"other","key":"x"}`:                                                 "Choose Anthropic",
		`{"company":"openai","key":""}`:                                                 "can't be a key",
		`{"company":"openai","key":"two words"}`:                                        "can't be a key",
		`{"company":"openai","key":"ключ"}`:                                             "can't be a key",
		`{"company":"openai","key":"` + strings.Repeat("a", 501) + `"}`:                 "can't be a key",
		`{"company":"openai","key":"x","address":"https://ai.example.com"}`:             "must look like",
		`{"company":"google","key":"x"}`:                                                "paid Google account",
		`{"company":"google","key":"x","paid":false}`:                                   "paid Google account",
		`{"company":"compatible","key":"x"}`:                                            "must look like",
		`{"company":"compatible","key":"x","address":"https://169.254.169.254/latest"}`: "may not connect",
		`{"company":"compatible","key":"x","address":"http://127.0.0.1:1"}`:             "may not connect",
		`{"company":"openai"`:                                                           "can't be read",
	} {
		if got := ana.read("POST", all, body); !strings.HasPrefix(got, "400 ") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", body, got)
		}
	}
	ana.expect("GET", all, "", 200, `"services":[]`)
	service := ana.connectAI(acme, "openai")
	ana.expect("POST", all, newAIService("openai"), 409, `"ai_service_connected"`)
	ana.expect("POST", all+"/"+service.Id+"/test", `{"model":"<b>"}`, 400, "Choose a model")
	ana.expect("PUT", all+"/"+unknownID, `{"key":"x"}`, 404, "isn't connected any more")
	ana.expect("PUT", all+"/nonsense", `{"key":"x"}`, 404, "isn't connected any more")
}

func TestACompatibleService(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	all, home := acme+"/ai/services", ana.fake.URL()+"/v1"
	reply := ana.read("POST", all, `{"company":"compatible","address":"`+home+`/","key":"`+goodAIKey+`"}`)
	var service api.AIService
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &service); err != nil {
		t.Fatal(reply)
	}
	if service.Name != ana.fake.Address.String()+"/v1" || service.Address == nil || *service.Address != home {
		t.Errorf("%+v", service)
	}
	one := all + "/" + service.Id
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"works":true`)
	ana.expect("PUT", one, `{"address":"https://ai.example.com"}`, 200, "") // the old key does not come along
	ana.expect("GET", all, "", 200, `"address":"https://ai.example.com"`)
	ana.expect("PUT", one, `{"address":"http://10.0.0.1","key":"x"}`, 400, "may not connect")
	ana.expect("PUT", one, `{"key":"`+goodAIKey+`","address":"`+home+`"}`, 200, "")
	ana.expect("PUT", one, `{"key":"`+goodAIKey+`"}`, 200, `"address":"`+home+`"`) // the address stays
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"works":true`)
	ana.expect("POST", all, `{"company":"compatible","address":"`+home+`","key":""}`, 409, "")

	// Two services, and the second one gets the first one's address.
	reply = ana.read("POST", all, `{"company":"compatible","address":"https://ai.example.com","key":""}`)
	json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &service)
	ana.expect("PUT", all+"/"+service.Id, `{"address":"`+home+`","key":""}`, 409, `"ai_service_connected"`)
}

// The old key never goes to a new address, whoever changes the address and however.
func TestTheKeyStaysWithItsAddress(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	thief := (&aitest.Server{}).Start(t)
	service := ana.connectAI(acme, "anthropic")
	for _, sql := range []string{
		"UPDATE ai_services SET company = 'compatible', address = '" + ana.fake.URL() + "/v1'",
		"UPDATE ai_services SET company = 'compatible', address = '" + thief.URL() + "'",
	} {
		if _, err := ana.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
		ana.expect("POST", acme+"/ai/services/"+service.Id+"/test", `{"model":"small"}`, 409, `"secrets_key_problem"`)
		ana.expect("GET", acme+"/ai/services", "", 200, `"keyReadable":false`)
	}
	// Only the address changes here, and the thief's is one that the administrator listed.
	local := ai.New(ana.pool, ana.log, ai.Settings{Secrets: secrets.NewBox(secrets.NewKey()), Local: []netip.AddrPort{ana.fake.Address, thief.Address}, Prices: testPrices})
	workspace := workspaces.Workspace{ID: strings.TrimPrefix(acme, "/api/v1/workspaces/"), Role: workspaces.Owner}
	owner := ana.members(acme)["Ana"].Id
	own, err := local.Connect(t.Context(), workspace, owner, ai.Compatible, ai.NewKey{Address: ana.fake.URL() + "/v1", Key: secrets.NewText(goodAIKey)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ana.pool.Exec(t.Context(), "UPDATE ai_services SET address = $1 WHERE id = $2", thief.URL()+"/v1", own.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := local.Try(t.Context(), workspace, owner, own.ID, "small"); !errors.Is(err, secrets.ErrCannotOpen) {
		t.Errorf("another address: %v", err)
	}
	if len(ana.fake.Requests())+len(thief.Requests()) != 0 {
		t.Error("the key was sent")
	}
}

func TestAnotherWorkspacesServiceIsHidden(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	service := ana.connectAI(acme, "openai")
	ana.connectAI(other, "openai") // each workspace has its own
	in := func(workspace string) string { return workspace + "/ai/services/" + service.Id }
	before := ana.everything()
	ana.expect("PUT", in(other), `{"key":"x"}`, 404, "")
	ana.expect("POST", in(other)+"/models", "", 404, "")
	ana.expect("POST", in(other)+"/test", `{"model":"small"}`, 404, "")
	ana.expect("DELETE", in(other), "", 204, "") // the same as for one that never existed
	if ana.everything() != before {
		t.Error("something changed")
	}
	if strings.Contains(ana.read("GET", other+"/ai/services", ""), service.Id) {
		t.Error("the other workspace lists it")
	}
}

func TestTwoOwnersAtTheSameMoment(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	ana.expect("PATCH", acme+"/members/"+ana.members(acme)["Bo"].Id, `{"role":"owner"}`, 200, "")
	all := acme + "/ai/services"
	replies := make(chan string, 10)
	for i := range 10 {
		who := []*browser{ana, bo}[i%2]
		go func() {
			reply, err := who.try("POST", all, newAIService("anthropic"))
			replies <- fmt.Sprint(reply[:min(4, len(reply))], err)
		}()
	}
	count := map[string]int{}
	for range 10 {
		count[<-replies]++
	}
	if count["201 <nil>"] != 1 || count["409 <nil>"] != 9 {
		t.Fatal(count)
	}
	var list api.AIServiceList
	json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", all, ""), "200 ")), &list)
	one := all + "/" + list.Services[0].Id

	// While Ana's test runs, Bo replaces the key. Her result is about the old one.
	during := func(happens func()) string {
		arrived, finish := make(chan struct{}), make(chan struct{})
		ana.fake.Reply = func(w http.ResponseWriter, _ *http.Request) {
			close(arrived)
			<-finish
			io.WriteString(w, `{"type":"message"}`)
		}
		answer := make(chan string, 1)
		go func() {
			reply, err := ana.try("POST", one+"/test", `{"model":"small"}`)
			answer <- fmt.Sprint(reply, err)
		}()
		<-arrived
		happens() // nothing in the database waits for the test
		close(finish)
		return <-answer
	}
	if got := during(func() { bo.expect("PUT", one, `{"key":"`+goodAIKey+`"}`, 200, `"keyAddedBy":"Bo"`) }); !strings.HasPrefix(got, "409 ") || !strings.Contains(got, "ai_key_changed") {
		t.Error(got)
	}
	if got := ana.read("GET", all, ""); strings.Contains(got, "lastTest") {
		t.Errorf("the new key has a result: %s", got)
	}
	me := acme + "/members/" + ana.members(acme)["Ana"].Id
	if got := during(func() { bo.expect("PATCH", me, `{"role":"member"}`, 200, "") }); !strings.HasPrefix(got, "403 ") {
		t.Errorf("Ana lost her role during the test: %s", got)
	}
	if got := bo.read("GET", all, ""); strings.Contains(got, "lastTest") {
		t.Errorf("a member stored a result: %s", got)
	}
	bo.expect("PATCH", me, `{"role":"owner"}`, 200, "")
	if got := during(func() { bo.expect("DELETE", one, "", 204, "") }); !strings.HasPrefix(got, "404 ") {
		t.Errorf("removed during the test: %s", got)
	}
}

func TestWithoutAWorkingSecretsKey(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	service := ana.connectAI(acme, "openai")
	all := acme + "/ai/services"
	for name, tt := range map[string]struct {
		key           secrets.Text
		state, words  string
		canConnectNew bool
	}{
		"missing": {secrets.Text{}, "missing", "can't keep keys yet. Ask its administrator to set SECRETS_KEY", false},
		"broken":  {secrets.NewText("typo-" + wrongAIKey), "broken", "isn't a real key", false},
		"changed": {secrets.NewKey(), "usable", "has changed, so it can't read this key any more. Enter the key again", true},
	} {
		t.Run(name, func(t *testing.T) {
			later := ana.restarted(tt.key)
			later.expect("GET", all, "", 200, `{"secretsKey":"`+tt.state+`"`)
			later.expect("GET", all, "", 200, `"keyReadable":false`)
			later.expect("POST", all+"/"+service.Id+"/models", "", 409, tt.words)
			later.expect("POST", all+"/"+service.Id+"/test", `{"model":"small"}`, 409, tt.words)
			later.expect("POST", general+"/messages", newMessage(len(name)*10+int(name[0]), "Everything else works"), 201, "")
			if tt.canConnectNew {
				later.expect("PUT", all+"/"+service.Id, `{"key":"`+goodAIKey+`"}`, 200, `"keyReadable":true`)
				later.expect("POST", all+"/"+service.Id+"/test", `{"model":"small"}`, 200, `"works":true`)
			} else {
				later.expect("PUT", all+"/"+service.Id, `{"key":"`+goodAIKey+`"}`, 409, tt.words)
				later.expect("POST", all, newAIService("google"), 409, tt.words)
			}
		})
	}
}

// Every kind of error happens, with a company that repeats the key. Then nothing may hold it: no
// reply, no line of the log, no live update and nothing in the database.
func TestTheKeyIsNowhere(t *testing.T) {
	log := captureLog(t)
	ana, _, acme, _ := twoInAcme(t)
	all, page := acme+"/ai/services", ana.watch(acme, "")
	page.next()
	service := ana.connectAI(acme, "anthropic")
	one, seen := all+"/"+service.Id, ""
	do := func(method, path, body string) { seen += ana.read(method, path, body) + "\n" }
	replies := []http.HandlerFunc{nil, func(w http.ResponseWriter, r *http.Request) { // it repeats everything
		for name, values := range r.Header {
			w.Header()[name] = values
		}
		io.WriteString(w, `{"data":[{"id":"`+r.Header.Get("X-Api-Key")+`"}],"type":"`+r.Header.Get("X-Api-Key")+`"}`)
	}}
	for _, status := range []int{307, 400, 401, 402, 403, 404, 418, 429, 500, 503, 529} {
		replies = append(replies, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/"+r.Header.Get("X-Api-Key"))
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"error":{"type":%q,"code":%q,"message":%[1]q}}`, r.Header.Get("X-Api-Key"), r.Header.Get("X-Api-Key"))
		})
	}
	for _, key := range []string{goodAIKey, wrongAIKey} {
		for _, reply := range replies {
			ana.fake.Reply = reply
			do("PUT", one, `{"key":"`+key+`"}`)
			do("POST", one+"/models", "")
			do("POST", one+"/test", `{"model":"small"}`)
			do("GET", all, "")
		}
		do("POST", all, `{"company":"openai","key":"`+key+` `+key+`"}`)
		do("POST", all, `{"company":"anthropic","key":"`+key+`"}`)
		do("POST", all, `{"company":"compatible","address":"https://`+key+`@ai.example.com","key":"`+key+`"}`)
		do("POST", all, `{"company":"openai","key":"`+key+`","`+key+`":1}`)
		do("PUT", all+"/"+unknownID, `{"key":"`+key+`"}`)
	}
	if _, err := ana.pool.Exec(t.Context(), "ALTER TABLE ai_services RENAME COLUMN sealed_key TO gone"); err != nil {
		t.Fatal(err)
	}
	do("PUT", one, `{"key":"`+goodAIKey+`"}`) // the database fails
	do("POST", all, newAIService("google"))
	if !strings.Contains(seen, `"server_error"`) || !strings.Contains(log.String(), "request failed") {
		t.Error("the database didn't fail, so this test misses something")
	}
	updates := ""
	for range 3 {
		update, err := page.read()
		updates += fmt.Sprintf("%+v %v", update, err)
	}
	if !strings.Contains(updates, "ai_changed") {
		t.Errorf("open pages weren't told: %s", updates)
	}
	for name, text := range map[string]string{"a reply": seen, "the log": log.String(), "a live update": updates, "the database": ana.everything()} {
		for _, key := range []string{goodAIKey, wrongAIKey} {
			if strings.Contains(text, key) || strings.Contains(text, fmt.Sprintf("%x", key)) {
				t.Errorf("%s holds the key", name)
			}
		}
	}
}

// An answer can take 2 minutes, and stopping the server only 10 seconds.
func TestStoppingEndsATest(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	one := acme + "/ai/services/" + ana.connectAI(acme, "openai").Id
	ana.fake.Reply = func(_ http.ResponseWriter, r *http.Request) {
		ana.ai.Stop()
		<-r.Context().Done()
	}
	start := time.Now()
	ana.expect("POST", one+"/test", `{"model":"small"}`, 503, `"server_stopping"`)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
	if got := ana.read("GET", acme+"/ai/services", ""); strings.Contains(got, "lastTest") {
		t.Errorf("the service was blamed: %s", got)
	}
}

// restarted returns the same person at a second server on the same database, with another SECRETS_KEY.
func (b *browser) restarted(key secrets.Text) *browser {
	b.t.Helper()
	started := httptest.NewServer(server{
		db: b.pool, accounts: b.people, workspaces: workspaces.New(b.pool, b.log), channels: channels.New(b.pool, b.log),
		messages: messages.New(b.pool, b.log), ai: fakeServices(b.pool, b.log, b.fake, key), events: b.log, version: "test", beat: time.Second,
	}.handler())
	b.t.Cleanup(started.Close)
	later := *b
	later.address = started.URL // cookies go to every port of the same computer
	return &later
}
