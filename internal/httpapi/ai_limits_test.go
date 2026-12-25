package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/ai"
	"workbench/internal/aitest"
	"workbench/internal/api"
	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

// Each running test takes memory and a connection, and one can last 2 minutes.
func TestOneTestAtATimeForEachPerson(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	ana.expect("PATCH", acme+"/members/"+ana.members(acme)["Bo"].Id, `{"role":"owner"}`, 200, "")
	one := acme + "/ai/services/" + ana.connectAI(acme, "openai").Id
	arrived, finish := make(chan struct{}, 10), make(chan struct{})
	ana.fake.Reply = func(w http.ResponseWriter, _ *http.Request) {
		arrived <- struct{}{}
		<-finish
		io.WriteString(w, `{"choices":[{}]}`)
	}
	answers := make(chan string, 2)
	for _, who := range []*browser{ana, bo} { // one person doesn't keep another one waiting
		go func() {
			reply, err := who.try("POST", one+"/test", `{"model":"small"}`)
			answers <- fmt.Sprint(reply, err)
		}()
		<-arrived
	}
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	elsewhere := other + "/ai/services/" + ana.connectAI(other, "openai").Id
	for _, path := range []string{one + "/test", one + "/models", elsewhere + "/test"} {
		ana.expect("POST", path, `{"model":"small"}`, 429, `{"code":"ai_busy","message":"You already have a test running. Wait until it ends, then try again."}`)
	}
	close(finish)
	for range 2 {
		if got := <-answers; !strings.HasPrefix(got, "200 ") {
			t.Error(got)
		}
	}
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"works":true`)
	ana.expect("POST", one+"/test", `{"model":"<b>"}`, 400, "") // also after a failure
	ana.expect("POST", acme+"/ai/services/"+unknownID+"/test", `{"model":"small"}`, 404, "")
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"works":true`)
}

// Each test can wait for minutes. So one workspace can't take all the places on the server.
func TestAFewTestsForEachWorkspaceAndTheServer(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	arrived, finish := make(chan struct{}, 100), make(chan struct{})
	ana.fake.Reply = func(w http.ResponseWriter, _ *http.Request) {
		arrived <- struct{}{}
		<-finish
		io.WriteString(w, `{"choices":[{}]}`)
	}
	results, people := make(chan error, ai.MostTests), 0
	sql := func(sql string, values ...any) {
		t.Helper()
		if _, err := ana.pool.Exec(t.Context(), sql, values...); err != nil {
			t.Fatal(err)
		}
	}
	// fill lets new owners start as many tests as fit in one workspace.
	fill := func(address, serviceID string) {
		workspace := workspaces.Workspace{ID: strings.TrimPrefix(address, "/api/v1/workspaces/"), Role: workspaces.Owner}
		for range ai.MostTestsEach {
			people++
			id := messageID(people)
			sql(`INSERT INTO users (id, email, name, password_hash) VALUES ($1, $2, 'Owner', 'x')`, id, fmt.Sprintf("%d@example.com", people))
			sql(`INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, workspace.ID, id)
			go func() {
				_, err := ana.ai.Try(t.Context(), workspace, id, serviceID, "small")
				results <- err
			}()
			<-arrived
		}
	}
	service := func(workspace string) (id, test string) {
		id = ana.connectAI(workspace, "openai").Id
		return id, workspace + "/ai/services/" + id + "/test"
	}
	first, inAcme := service(acme)
	fill(acme, first)
	ana.expect("POST", inAcme, `{"model":"small"}`, 429, "Others in this workspace are testing AI services right now. Try again in a few minutes.")
	for people < ai.MostTests {
		other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
		id, _ := service(other)
		fill(other, id) // there is still room for others
	}
	_, inLast := service("/api/v1/workspaces/" + ana.createWorkspace("Last"))
	ana.expect("POST", inLast, `{"model":"small"}`, 429, "Too many people are testing AI services right now. Try again in a few minutes.")
	close(finish)
	for range people {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	ana.expect("POST", inAcme, `{"model":"small"}`, 200, `"works":true`)
}

// Two owners change the addresses of two services, each to the other one's.
func TestSwappingAddressesWaitsForNobodyForever(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	ana.expect("PATCH", acme+"/members/"+ana.members(acme)["Bo"].Id, `{"role":"owner"}`, 200, "")
	all := acme + "/ai/services"
	addresses := []string{"https://one.example.com", "https://two.example.com"}
	var ids [2]string
	for i, address := range addresses {
		var service api.AIService
		reply := ana.read("POST", all, `{"company":"compatible","key":"","address":"`+address+`"}`)
		if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &service); err != nil {
			t.Fatal(reply)
		}
		ids[i] = service.Id
	}
	for range 60 {
		var both sync.WaitGroup
		for i, who := range []*browser{ana, bo} {
			both.Go(func() {
				reply, err := who.try("PUT", all+"/"+ids[i], `{"key":"","address":"`+addresses[1-i]+`"}`)
				if err != nil || !strings.HasPrefix(reply, "409 ") { // the other one has it
					t.Errorf("%s %v", reply, err)
				}
			})
		}
		both.Wait()
		if t.Failed() {
			return
		}
	}
}

// Without a key, a new address gets no key at all. The old one belongs to a colleague, perhaps.
func TestABlankKeyIsNotTheOldKey(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	thief := (&aitest.Server{}).Start(t)
	services := ai.New(ana.pool, ana.log, ai.Settings{Secrets: secrets.NewBox(secrets.NewKey()), Local: []netip.AddrPort{ana.fake.Address, thief.Address}, Prices: testPrices})
	workspace := workspaces.Workspace{ID: strings.TrimPrefix(acme, "/api/v1/workspaces/"), Role: workspaces.Owner}
	owner := ana.members(acme)["Ana"].Id
	service, err := services.Connect(t.Context(), workspace, owner, ai.Compatible, ai.NewKey{Address: ana.fake.URL() + "/v1", Key: secrets.NewText(goodAIKey)})
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{thief.URL() + "/v1", ""} { // the second time, the address stays
		for _, blank := range []string{"", " \n"} {
			if _, err := services.Replace(t.Context(), workspace, owner, service.ID, ai.NewKey{Address: address, Key: secrets.NewText(blank)}); err != nil {
				t.Fatal(err)
			}
			if _, err := services.Try(t.Context(), workspace, owner, service.ID, "small"); err != nil {
				t.Fatal(err)
			}
		}
	}
	seen := thief.Requests()
	if len(seen) != 4 {
		t.Errorf("%d requests", len(seen))
	}
	for _, request := range seen {
		if len(request.Header["Authorization"]) != 0 {
			t.Errorf("it got a key: %v", request.Header)
		}
	}
}

// Asking costs money, so it isn't enough to refuse the result.
func TestTheServiceIsNotAskedForAMember(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	one := acme + "/ai/services/" + ana.connectAI(acme, "openai").Id
	bo.expect("POST", one+"/models", "", 403, `"owners_only"`)
	bo.expect("POST", one+"/test", `{"model":"small"}`, 403, `"owners_only"`)
	if asked := len(ana.fake.Requests()); asked != 0 {
		t.Errorf("it was asked %d times", asked)
	}
}

// Someone who can change the database, but doesn't have SECRETS_KEY, can't use a key elsewhere.
func TestAKeyOpensOnlyInItsPlace(t *testing.T) {
	t.Parallel()
	for name, move := range map[string]string{
		"another workspace": "UPDATE ai_services SET workspace_id = $2 WHERE id = $1 RETURNING id::text",
		"another line":      "UPDATE ai_services SET id = uuidv7() WHERE id = $1 AND workspace_id <> $2 RETURNING id::text",
	} {
		t.Run(name, func(t *testing.T) {
			ana, _, acme, _ := twoInAcme(t)
			other := ana.createWorkspace("Other")
			service := ana.connectAI(acme, "openai")
			var moved string
			if err := ana.pool.QueryRow(t.Context(), move, service.Id, other).Scan(&moved); err != nil {
				t.Fatal(err)
			}
			in := acme
			if name == "another workspace" {
				in = "/api/v1/workspaces/" + other
			}
			ana.expect("POST", in+"/ai/services/"+moved+"/test", `{"model":"small"}`, 409, `"secrets_key_problem"`)
			if asked := len(ana.fake.Requests()); asked != 0 {
				t.Error("the key was sent")
			}
		})
	}
	t.Run("another purpose", func(t *testing.T) {
		ana, _, acme, _ := twoInAcme(t)
		workspace := workspaces.Workspace{ID: strings.TrimPrefix(acme, "/api/v1/workspaces/"), Role: workspaces.Owner}
		box, owner := secrets.NewBox(secrets.NewKey()), ana.members(acme)["Ana"].Id
		services := ai.New(ana.pool, ana.log, ai.Settings{Secrets: box, Bases: map[ai.Company]string{ai.OpenAI: ana.fake.URL()}, Local: []netip.AddrPort{ana.fake.Address}, Prices: testPrices})
		service, err := services.Connect(t.Context(), workspace, owner, ai.OpenAI, ai.NewKey{Key: secrets.NewText(goodAIKey)})
		if err != nil {
			t.Fatal(err)
		}
		for purpose, want := range map[string]error{"ai service key": nil, "agent secret": secrets.ErrCannotOpen} {
			sealed, err := box.Seal(secrets.At(purpose, workspace.ID, service.ID, "openai", ""), secrets.NewText(goodAIKey))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ana.pool.Exec(t.Context(), "UPDATE ai_services SET sealed_key = $1", sealed); err != nil {
				t.Fatal(err)
			}
			if _, err := services.Try(t.Context(), workspace, owner, service.ID, "small"); !errors.Is(err, want) {
				t.Errorf("%s: %v", purpose, err)
			}
		}
	})
}

// A person may type or paste anything as the name of a model. It is stored and shown.
func TestTheKeyIsNoModelToTest(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	one := acme + "/ai/services/" + ana.connectAI(acme, "openai").Id
	ana.expect("POST", one+"/test", `{"model":"`+strings.ToUpper(goodAIKey[:20])+`"}`, 400, "Choose a model")
	if strings.Contains(ana.everything(), strings.ToUpper(goodAIKey[:20])) || len(ana.fake.Requests()) != 0 {
		t.Error("it was used")
	}
}

// Two owners with old pages. Nobody undoes what the other has just saved without seeing it.
func TestOwnersSeeEachOthersLimitsAndPrices(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	ana.expect("PATCH", acme+"/members/"+ana.members(acme)["Bo"].Id, `{"role":"owner"}`, 200, "")
	limit := acme + "/ai/limit"
	first := strconv.FormatInt(*ana.use(acme, "").Limit, 10)
	ana.expect("PUT", limit, `{"monthly":5000000000,"from":`+first+`}`, 204, "")
	bo.expect("PUT", limit, `{"monthly":40000000000,"from":`+first+`}`, 409, `{"code":"changed_meanwhile","message":"Someone changed the limit to $5.00 in the meantime, so nothing was saved. Save again to use yours.","monthly":5000000000}`)
	if now := *bo.use(acme, "").Limit; now != 5000000000 {
		t.Errorf("the limit is %d", now)
	}
	ana.expect("PUT", limit, `{"monthly":5000000000,"from":`+first+`}`, 204, "") // her first answer got lost
	bo.expect("PUT", limit, `{"monthly":40000000000,"from":5000000000}`, 204, "")

	price := acme + "/ai/services/" + ana.connectAI(acme, "openai").Id + "/price"
	set := func(input, output int, from string) string {
		return fmt.Sprintf(`{"model":"unpriced","price":{"input":%d,"output":%d},"from":%s}`, input, output, from)
	}
	const old = `{"price":{"input":1000,"output":5000}}`
	ana.expect("PUT", price, set(1000, 5000, `{}`), 200, "")
	bo.expect("PUT", price, set(1000, 1000, `{}`), 409, `"model":{"name":"unpriced","ownPrice":true,"price":{"input":1000,"output":5000}}`)
	ana.expect("PUT", price, set(2000, 5000, old), 200, "")
	bo.expect("PUT", price, set(1000, 7000, old), 409, `"model":{"name":"unpriced","ownPrice":true,"price":{"input":2000,"output":5000}}`)
	bo.expect("PUT", price, `{"model":"unpriced","from":`+old+`}`, 409, "changed_meanwhile")
	ana.expect("PUT", price, set(2000, 5000, old), 200, "") // the same again
	bo.expect("PUT", price, `{"model":"unpriced","from":{"price":{"input":2000,"output":5000}}}`, 200, `{"name":"unpriced","ownPrice":false}`)
	ana.expect("PUT", price, set(3000, 5000, `{"price":{"input":2000,"output":5000}}`), 409, `"model":{"name":"unpriced","ownPrice":false}`)

	// Both at the same moment: exactly one of them wins.
	var saved atomic.Int32
	var both sync.WaitGroup
	for i, one := range []*browser{ana, bo} {
		both.Go(func() {
			if strings.HasPrefix(one.read("PUT", limit, fmt.Sprintf(`{"monthly":%d,"from":40000000000}`, i+1)), "204") {
				saved.Add(1)
			}
		})
	}
	both.Wait()
	if saved.Load() != 1 {
		t.Errorf("%d of 2 limits were saved", saved.Load())
	}
}

// With a very small limit, the last request that fits ends far below 80%. Owners must still hear that AI help
// has stopped.
func TestTheNoticeWithAVerySmallLimit(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 1)
	c.at(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	notice := func() ai.Notice {
		t.Helper()
		notice, err := c.services.Notice(t.Context(), c.workspace, c.people[0])
		if err != nil {
			t.Fatal(err)
		}
		return notice
	}
	c.limit(ai.Dollar / 100) // a summary can cost a little more than 2 cents
	if notice().Show {
		t.Error("nothing is on, so nothing has stopped")
	}
	if err := c.services.TurnOn(t.Context(), c.workspace, c.people[0], ai.Summaries, c.service.ID, "small"); err != nil {
		t.Fatal(err)
	}
	if got := notice(); !got.Show || !got.Stopped {
		t.Errorf("no request fits: %+v", got)
	}
	c.limit(5 * ai.Dollar / 100)
	if got := notice(); got.Show || got.Stopped {
		t.Errorf("two requests fit: %+v", got)
	}
	c.sql(`INSERT INTO ai_requests (workspace_id, user_id, month, asked_at, company, address, model, input_price, output_price, cost, settled)
		VALUES ($1, $2, date_trunc($$month$$, $3::timestamptz AT TIME ZONE $$UTC$$), $3, $$openai$$, $$$$, $$small$$, 1, 1, $4, true)`, c.workspace.ID, c.people[0], *c.now.Load(), 3*ai.Dollar/100)
	if got := notice(); !got.Show || !got.Stopped {
		t.Errorf("at 60%%, nothing fits any more: %+v", got)
	}
	c.limit(0)
	if notice().Show {
		t.Error("the owner switched it off")
	}
}
