package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/ai"
	"workbench/internal/api"
	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

// The fake service counts 9 tokens sent and 1 received. At testPrices, that costs this much.
const oneTest = 9*1000 + 1*5000

// highestCost is the most that a test of a compatible service can cost at testPrices.
var highestCost = func() ai.Money {
	body, _ := json.Marshal(map[string]any{"model": "small", "max_tokens": 1000, "messages": []map[string]string{{"role": "user", "content": "Reply with the word OK."}}})
	return ai.Money(len(body)*1000 + 1000*5000)
}()

const goodAnswer = `{"choices":[{}],"usage":{"prompt_tokens":9,"completion_tokens":1}}`

func (b *browser) use(workspace, month string) (use api.AIUse) {
	b.t.Helper()
	reply := b.read("GET", workspace+"/ai/use"+month, "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &use); err != nil {
		b.t.Fatal(reply)
	}
	return use
}

// crowd is a workspace with many owners, who can all test at once.
type crowd struct {
	*browser
	services  *ai.Services
	workspace workspaces.Workspace
	service   ai.Service
	people    []string
	path      string
	now       atomic.Pointer[time.Time]
}

func newCrowd(t *testing.T, size int) *crowd {
	t.Helper()
	ana, _, acme, _ := twoInAcme(t)
	c := &crowd{browser: ana, path: acme, workspace: workspaces.Workspace{ID: strings.TrimPrefix(acme, "/api/v1/workspaces/"), Role: workspaces.Owner}}
	c.at(billingTime())
	c.services = ai.New(ana.pool, ana.log, ai.Settings{
		Secrets: secrets.NewBox(secrets.NewKey()), Local: []netip.AddrPort{ana.fake.Address}, Prices: testPrices, Tests: 1000,
		Now: func() time.Time { return *c.now.Load() },
	})
	for n := range size {
		id := messageID(n + 1)
		c.sql(`INSERT INTO users (id, email, name, password_hash) VALUES ($1, $2, $3, 'x')`, id, fmt.Sprintf("%d@example.com", n), fmt.Sprintf("Owner %d", n))
		c.sql(`INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, c.workspace.ID, id)
		c.people = append(c.people, id)
	}
	c.connect()
	return c
}

func (c *crowd) connect() {
	c.t.Helper()
	var err error
	c.service, err = c.services.Connect(c.t.Context(), c.workspace, c.people[0], ai.Compatible, ai.NewKey{Address: c.fake.URL() + "/v1", Key: secrets.NewText(goodAIKey)})
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *crowd) at(now time.Time) { c.now.Store(&now) }

func (c *crowd) sql(sql string, values ...any) {
	c.t.Helper()
	if _, err := c.pool.Exec(c.t.Context(), sql, values...); err != nil {
		c.t.Fatal(err)
	}
}

func (c *crowd) limit(monthly ai.Money) {
	c.t.Helper()
	if err := c.services.SetLimit(c.t.Context(), c.workspace, c.people[0], monthly, nil); err != nil {
		c.t.Fatal(err)
	}
}

func (c *crowd) try(person int) error {
	_, err := c.services.Try(c.t.Context(), c.workspace, c.people[person], c.service.ID, "small")
	return err
}

// counted returns how many requests count in the whole database, and their money.
func (c *crowd) counted() (requests int, cost ai.Money) {
	c.t.Helper()
	if err := c.pool.QueryRow(c.t.Context(), "SELECT count(*), coalesce(sum(cost), 0)::bigint FROM ai_requests").Scan(&requests, &cost); err != nil {
		c.t.Fatal(err)
	}
	return requests, cost
}

// hold keeps the fake service from answering until goOn is called. arrived gets a signal for each question.
func (c *crowd) hold() (arrived chan struct{}, goOn func()) {
	arrived, finish := make(chan struct{}, 1000), make(chan struct{})
	c.fake.Reply = func(w http.ResponseWriter, _ *http.Request) {
		arrived <- struct{}{}
		<-finish
		io.WriteString(w, goodAnswer)
	}
	goOn = sync.OnceFunc(func() { close(finish) })
	c.t.Cleanup(goOn) // otherwise the fake one can't close after a failure
	return arrived, goOn
}

func isFull(err error) bool {
	var full *ai.LimitError
	return errors.As(err, &full)
}

func TestEveryTestIsCounted(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	const month = "2026-12"
	empty := ana.use(acme, "")
	if empty.Month != month || len(empty.Months) != 1 || empty.Limit == nil || *empty.Limit != int64(50*ai.Dollar) || empty.Total.Requests != 0 || len(*empty.People) != 0 {
		t.Fatalf("at the start: %+v", empty)
	}
	page := ana.watch(acme, "")
	page.next()
	for i, company := range []string{"anthropic", "openai", "google"} {
		one := acme + "/ai/services/" + ana.connectAI(acme, company).Id
		ana.expect("POST", one+"/models", "", 200, "") // costs nothing
		ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"works":true`)
		if got := ana.use(acme, ""); got.Total.Requests != int64(i+1) || got.Total.Unsettled != 0 {
			t.Errorf("after %s: %+v", company, got.Total)
		}
	}
	got := ana.use(acme, "?month="+month)
	thought := int64(4 * 5000) // Google counts it apart
	if got.Total.Cost != 3*oneTest+thought || got.Total.Input != 27 || got.Total.Output != 7 {
		t.Errorf("%+v", got.Total)
	}
	if len(*got.People) != 1 || (*got.People)[0].Name != "Ana" || (*got.People)[0].Cost != got.Total.Cost {
		t.Errorf("people: %+v", *got.People)
	}
	// The most expensive one is first.
	if len(got.Services) != 3 || got.Services[0].Name != "Google" || got.Services[0].Cost != oneTest+thought {
		t.Errorf("services: %+v", got.Services)
	}
	if len(got.Models) != 3 || got.Models[0].Name != "small" || *got.Models[0].Service != "Google" {
		t.Errorf("models: %+v", got.Models)
	}
	updates := 0
	for ; updates < 3; updates++ {
		if update := page.next(); update.Kind != "ai_changed" {
			t.Errorf("%+v", update)
		}
	}
	ana.expect("GET", acme+"/ai/use?month=12-2026", "", 400, "must look like 2026-12")
	old := ana.use(acme, "?month=2020-01")
	if old.Month != "2020-01" || old.Total.Requests != 0 {
		t.Errorf("%+v", old)
	}
}

// 100 people ask at the same moment, and the money is enough for 3.
func TestManyAtOnceStayUnderTheLimit(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 100)
	limit := 3*highestCost + highestCost/2
	c.limit(limit)
	arrived, goOn := c.hold()
	var all sync.WaitGroup
	var worked, full atomic.Int32
	for person := range c.people {
		all.Go(func() {
			switch err := c.try(person); {
			case err == nil:
				worked.Add(1)
			case isFull(err):
				if full.Add(1) == 97 {
					goOn() // only now, so that no real cost makes room for another one
				}
			default:
				t.Error(err)
			}
		})
	}
	finished := make(chan struct{})
	go func() { all.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Errorf("it waits: %d were refused", full.Load())
		goOn()
		<-finished
	}
	if worked.Load() != 3 || full.Load() != 97 || len(arrived) != 3 {
		t.Errorf("%d worked, %d were refused, %d arrived at the service", worked.Load(), full.Load(), len(arrived))
	}
	if requests, cost := c.counted(); requests != 3 || cost != 3*oneTest {
		t.Errorf("%d requests for %d", requests, cost)
	}
	// Now the real cost has replaced the highest one, and there is room again.
	if err := c.try(0); err != nil {
		t.Error(err)
	}
}

// The service answers at once here, so money is given back while others ask for it.
func TestTheLimitHoldsAtEveryMoment(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 30)
	limit := 2*highestCost + 40*oneTest
	c.limit(limit)
	c.fake.Reply = func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, goodAnswer) }
	ctx, stop := context.WithCancel(t.Context())
	var watching sync.WaitGroup
	watching.Go(func() {
		for ctx.Err() == nil {
			if _, cost := c.counted(); cost > limit {
				t.Errorf("%d of %d", cost, limit)
				return
			}
		}
	})
	var all sync.WaitGroup
	var worked atomic.Int32
	for person := range c.people {
		all.Go(func() {
			for range 5 {
				err := c.try(person)
				if err == nil {
					worked.Add(1)
				} else if !isFull(err) {
					t.Error(err)
				}
			}
		})
	}
	all.Wait()
	stop()
	watching.Wait()
	if requests, cost := c.counted(); requests != int(worked.Load()) || cost != ai.Money(requests*oneTest) || requests < 2 {
		t.Errorf("%d requests for %d, but %d worked", requests, cost, worked.Load())
	}
}

func waitForRequests(t *testing.T, want int, count func() int) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		got := count()
		if got >= want {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("waiting for %d requests, saw %d", want, got)
		}
	}
}

// An owner lowers the limit while everybody asks. From the moment it's saved, nothing more goes out.
func TestALowerLimitCountsAtOnce(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 40)
	c.limit(1000 * highestCost)
	arrived, goOn := c.hold()
	var all sync.WaitGroup
	var worked, full atomic.Int32
	lowered := make(chan struct{})
	for person := range c.people {
		all.Go(func() {
			if person >= 30 { // so some always ask after it, however quick the others are
				<-lowered
			}
			if err := c.try(person); err == nil {
				worked.Add(1)
			} else if isFull(err) {
				full.Add(1)
			} else {
				t.Error(err)
			}
		})
	}
	defer all.Wait()
	defer goOn()
	low := sync.OnceFunc(func() { close(lowered) })
	defer low()
	waitForRequests(t, 1, func() int { return len(arrived) })
	c.limit(highestCost / 2) // less than what already runs
	atThatMoment, _ := c.counted()
	low()
	waitForRequests(t, len(c.people), func() int { return len(arrived) + int(full.Load()) })
	if later, _ := c.counted(); later != atThatMoment {
		t.Errorf("%d were asked, and then %d", atThatMoment, later)
	}
	goOn()
	all.Wait()
	if int(worked.Load()) != atThatMoment || worked.Load()+full.Load() != 40 {
		t.Errorf("%d worked, %d were refused, %d were counted", worked.Load(), full.Load(), atThatMoment)
	}
}

// Whatever owners do meanwhile, every question that went out is counted, and nobody waits forever.
func TestEverythingAtOnceIsStillCounted(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 24)
	c.limit(1000 * highestCost)
	var asked atomic.Int32
	c.fake.Reply = func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		io.WriteString(w, goodAnswer)
	}
	allowed := func(err error) bool {
		return err == nil || isFull(err) || errors.Is(err, ai.ErrNotFound) || errors.Is(err, ai.ErrKeyChanged) || errors.Is(err, ai.ErrConnected)
	}
	entered := ai.NewKey{Address: c.fake.URL() + "/v1", Key: secrets.NewText(goodAIKey)}
	var current atomic.Value
	current.Store(c.service.ID)
	id := func() string { return current.Load().(string) }
	do := map[int]func(person string, round int) error{
		0: func(person string, round int) error {
			return c.services.SetLimit(t.Context(), c.workspace, person, ai.Money(round+1)*highestCost, nil)
		},
		1: func(person string, _ int) error {
			_, err := c.services.Replace(t.Context(), c.workspace, person, id(), entered)
			return err
		},
		2: func(person string, _ int) error {
			_, err := c.services.SetPrice(t.Context(), c.workspace, person, id(), "small", &ai.Price{Input: 1000, Output: 5000}, nil)
			return err
		},
		3: func(person string, round int) error {
			if round%5 != 4 {
				return nil
			}
			if err := c.services.Remove(t.Context(), c.workspace, person, id()); err != nil {
				return err
			}
			service, err := c.services.Connect(t.Context(), c.workspace, person, ai.Compatible, entered)
			if err == nil {
				current.Store(service.ID)
			}
			return err
		},
	}
	var all sync.WaitGroup
	for n, person := range c.people {
		all.Go(func() {
			for round := range 20 {
				var err error
				if change := do[n]; change != nil {
					err = change(person, round)
				} else {
					_, err = c.services.Try(t.Context(), c.workspace, person, id(), "small")
				}
				if !allowed(err) {
					t.Errorf("person %d: %v", n, err)
				}
			}
		})
	}
	all.Wait()
	requests, cost := c.counted()
	if requests != int(asked.Load()) || cost != ai.Money(requests*oneTest) || requests == 0 {
		t.Errorf("%d were asked, but %d are counted for %d", asked.Load(), requests, cost)
	}
}

// The month changes at midnight in UTC, wherever the server stands. What was asked before counts before.
func TestTheMonthChangesInUTC(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 20)
	c.limit(2 * highestCost)
	arrived, goOn := c.hold()
	ask := func(from, to int) (worked int) {
		results := make(chan error, to-from)
		for person := from; person < to; person++ {
			go func() { results <- c.try(person) }()
		}
		for range to - from - 2 {
			if err := <-results; !isFull(err) {
				t.Error(err)
			}
		}
		go func() {
			for range 2 {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			arrived <- struct{}{}
		}()
		return
	}
	midnight := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	c.at(midnight.Add(-time.Second).In(time.FixedZone("", 14*3600))) // there it's already January
	ask(0, 10)
	c.at(midnight.In(time.FixedZone("", -10*3600))) // and there it's still December
	ask(10, 20)
	if requests, cost := c.counted(); requests != 4 || cost != 4*highestCost {
		t.Errorf("%d requests for %d", requests, cost)
	}
	goOn()
	for range 6 { // four questions, and both groups
		select {
		case <-arrived:
		case <-time.After(10 * time.Second):
			t.Fatal("something still waits")
		}
	}
	for _, month := range []time.Month{12, 1} {
		at := time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC)
		if month == 1 {
			at = midnight
		}
		use, err := c.services.Use(t.Context(), c.workspace, c.people[0], at)
		if err != nil || use.Total.Requests != 2 || use.Total.Cost != 2*oneTest || len(use.Months) != 2 {
			t.Errorf("%v: %+v %v", at, use, err)
		}
	}
	if now, err := c.services.Use(t.Context(), c.workspace, c.people[0], time.Time{}); err != nil || !now.Month.Equal(midnight) {
		t.Errorf("%v %v", now.Month, err)
	}
}

// If we don't know the real cost, the highest one counts, also when the server stops.
func TestAnUnknownCostStaysReserved(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		reply func(c *crowd) http.HandlerFunc
		cost  ai.Money
	}{
		"the connection breaks": {func(*crowd) http.HandlerFunc {
			return func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
		}, highestCost},
		"the server stops": {func(c *crowd) http.HandlerFunc {
			return func(_ http.ResponseWriter, r *http.Request) { c.services.Stop(); <-r.Context().Done() }
		}, highestCost},
		"no usage": {func(*crowd) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"choices":[{}]}`) }
		}, highestCost},
		"it was refused": {func(*crowd) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCrowd(t, 2)
			c.fake.Reply = tt.reply(c)
			c.try(0)
			if requests, cost := c.counted(); requests != 1 || cost != tt.cost {
				t.Errorf("%d requests for %d, want %d", requests, cost, tt.cost)
			}
			use, err := c.services.Use(t.Context(), c.workspace, c.people[0], time.Time{})
			if unknown := tt.cost == highestCost; err != nil || (use.Total.Unsettled == 1) != unknown {
				t.Errorf("%+v %v", use.Total, err)
			}
		})
	}
}

// A service can say any number. It never takes more of the month than what was reserved, and the
// owner hears about it.
func TestAnImpossibleCountTakesNoMoreThanWasReserved(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 1)
	c.limit(3 * highestCost)
	count := `100000000,"completion_tokens":100000000`
	c.fake.Reply = func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"choices":[{}],"usage":{"prompt_tokens":`+count+`}}`)
	}
	check := func(requests int64, cost ai.Money, overcounted int64) {
		t.Helper()
		if err := c.try(0); err != nil {
			t.Error(err)
		}
		use, err := c.services.Use(t.Context(), c.workspace, c.people[0], time.Time{})
		if total := use.Total; err != nil || total.Requests != requests || total.Cost != cost || total.Overcounted != overcounted ||
			total.Unsettled != 0 || total.Input > 1000 || use.Services[0].Overcounted != overcounted {
			t.Errorf("%+v %v", use, err)
		}
	}
	check(1, highestCost, 1)
	count = `9,"completion_tokens":1200` // a little too much
	check(2, 2*highestCost, 2)
	sent := (highestCost - 1000*5000) / 1000
	count = fmt.Sprintf(`%d,"completion_tokens":1000`, sent) // exactly all that was possible
	check(3, 3*highestCost, 2)
}

// Every workspace has its own limit and its own month.
func TestOtherWorkspacesDoNotUseUpTheLimit(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 1)
	c.limit(highestCost)
	other := strings.TrimPrefix("/api/v1/workspaces/"+c.createWorkspace("Other"), "/api/v1/workspaces/")
	c.sql("INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'owner')", other, c.people[0])
	c.sql(`INSERT INTO ai_requests (workspace_id, user_id, month, asked_at, company, address, model, input_price, output_price, cost, settled)
		VALUES ($1, $2, date_trunc('month', $4::timestamptz AT TIME ZONE 'UTC'), $4, 'openai', '', 'small', 1, 1, $3, true)`, other, c.people[0], 40*ai.Dollar, *c.now.Load())
	if err := c.try(0); err != nil {
		t.Error(err)
	}
	if err := c.try(0); !isFull(err) {
		t.Errorf("its own use counts: %v", err)
	}
}

// The person closes the page. The answer still came, or never does.
func TestAClosedPageIsStillCounted(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 1)
	ctx, leave := context.WithCancel(t.Context())
	c.fake.Reply = func(_ http.ResponseWriter, r *http.Request) { leave(); <-r.Context().Done() }
	if _, err := c.services.Try(ctx, c.workspace, c.people[0], c.service.ID, "small"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if requests, cost := c.counted(); requests != 1 || cost != highestCost {
		t.Errorf("%d requests for %d", requests, cost)
	}
}

// The answer came, and the page closes while its cost is being stored.
func TestAPageThatClosesLateIsStillCounted(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 1)
	arrived, goOn := c.hold()
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	answer := make(chan error, 1)
	go func() {
		_, err := c.services.Try(ctx, c.workspace, c.people[0], c.service.ID, "small")
		answer <- err
	}()
	waitForRequests(t, 1, func() int { return len(arrived) })
	other, err := c.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Rollback(context.Background())
	if _, err := other.Exec(t.Context(), "SELECT FROM ai_requests FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	goOn()
	c.waitUntil("SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')")
	leave() // cancel returns only after the page context is done
	if err := other.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-answer:
	case <-time.After(20 * time.Second):
		t.Fatal("waiting for the cost to be saved after the page closed")
	}
	if requests, cost := c.counted(); requests != 1 || cost != oneTest {
		t.Errorf("%d requests for %d", requests, cost)
	}
}

// Its result may not be stored any more, but it did cost something.
func TestWhatHappensDuringATestDoesNotHideItsCost(t *testing.T) {
	t.Parallel()
	for name, happens := range map[string]func(c *crowd) error{
		"another key": func(c *crowd) error {
			_, err := c.services.Replace(c.t.Context(), c.workspace, c.people[0], c.service.ID, ai.NewKey{Key: secrets.NewText("another")})
			return err
		},
		"no service any more": func(c *crowd) error {
			return c.services.Remove(c.t.Context(), c.workspace, c.people[0], c.service.ID)
		},
		"another price": func(c *crowd) error {
			_, err := c.services.SetPrice(c.t.Context(), c.workspace, c.people[0], c.service.ID, "small", &ai.Price{Input: 7, Output: 7}, nil)
			return err
		},
		"the person was removed": func(c *crowd) error {
			c.sql("UPDATE members SET removed_at = now() WHERE user_id = $1", c.people[1])
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCrowd(t, 2)
			arrived, goOn := c.hold()
			answer := make(chan error, 1)
			go func() { answer <- c.try(1) }()
			<-arrived
			if err := happens(c); err != nil {
				t.Error(err)
			}
			goOn()
			<-answer
			use, err := c.services.Use(t.Context(), c.workspace, c.people[0], time.Time{})
			if err != nil || use.Total.Requests != 1 || use.Total.Cost != oneTest || len(use.People) != 1 || use.People[0].Name != "Owner 1" ||
				use.Services[0].Name != c.fake.Address.String()+"/v1" {
				t.Errorf("%+v %v", use, err)
			}
			if removed := name == "the person was removed"; use.People[0].Removed != removed {
				t.Errorf("%+v", use.People)
			}
		})
	}
}

func TestPricesThatOwnersEnter(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	all := acme + "/ai/services"
	reply := ana.read("POST", all, `{"company":"compatible","address":"`+ana.fake.URL()+`/v1","key":"`+goodAIKey+`"}`)
	var service api.AIService
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &service); err != nil {
		t.Fatal(reply)
	}
	one := all + "/" + service.Id
	ana.fake.Models = []string{"small", "unpriced"}
	ana.expect("POST", one+"/models", "", 200, `{"name":"unpriced","ownPrice":false}`)
	ana.expect("POST", one+"/test", `{"model":"unpriced"}`, 409, `{"code":"ai_no_price","message":"We don't know what this model costs. Enter its price first`)
	if got := len(ana.fake.Requests()); got != 1 {
		t.Errorf("%d requests, but only the list of models may go out", got)
	}
	for body, want := range map[string]string{
		`{"model":"unpriced","price":{"input":-1,"output":0}}`:         "between $0 and $10,000",
		`{"model":"unpriced","price":{"input":0,"output":10000001}}`:   "between $0 and $10,000",
		`{"model":"<b>","price":{"input":0,"output":0}}`:               "Choose a model",
		`{"model":"` + goodAIKey + `","price":{"input":0,"output":0}}`: "Choose a model", // it would be stored and shown
		`{"model":"unpriced","price":{"input":0.5,"output":0}}`:        "can't be read",
		`{"model":"unpriced","price":{"input":0,"output":0,"more":1}}`: "can't be read",
	} {
		ana.expect("PUT", one+"/price", body, 400, want)
	}
	ana.expect("PUT", one+"/price", `{"model":"unpriced","price":{"input":0,"output":0}}`, 200, `{"name":"unpriced","ownPrice":true,"price":{"input":0,"output":0}}`)
	ana.expect("POST", one+"/test", `{"model":"unpriced"}`, 200, `"works":true`)
	ana.expect("PUT", acme+"/ai/limit", `{"monthly":0}`, 204, "")
	ana.expect("POST", one+"/test", `{"model":"unpriced"}`, 200, `"works":true`) // it costs nothing, so it fits
	ana.expect("POST", one+"/test", `{"model":"small"}`, 409, `"ai_limit_reached","message":"This could cost up to $0.01, and only $0.00 of this month's limit of $0.00 is left.`)
	ana.expect("PUT", acme+"/ai/limit", `{"monthly":1000000000}`, 204, "")

	// Our own price is corrected. What was counted before keeps its price.
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, "")
	ana.expect("PUT", one+"/price", `{"model":"small","price":{"input":2000,"output":7000}}`, 200, "")
	ana.expect("POST", one+"/models", "", 200, `{"name":"small","ownPrice":true,"price":{"input":2000,"output":7000}}`)
	if got := ana.use(acme, "").Total.Cost; got != oneTest {
		t.Errorf("the past changed: %d", got)
	}
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, "")
	if got := ana.use(acme, "").Total.Cost; got != oneTest+9*2000+7000 {
		t.Errorf("with the new price: %d", got)
	}
	ana.expect("PUT", acme+"/ai/limit", `{"monthly":0}`, 204, "")
	ana.expect("POST", one+"/test", `{"model":"unpriced"}`, 200, `"works":true`) // also when the month is over the limit
	ana.expect("PUT", acme+"/ai/limit", `{"monthly":1000000000}`, 204, "")
	ana.expect("PUT", one+"/price", `{"model":"small"}`, 200, `{"name":"small","ownPrice":false,"price":{"input":1000,"output":5000}}`)

	// Someone else runs the server at a new address, so its prices are unknown again.
	ana.expect("PUT", one, `{"key":"`+goodAIKey+`","address":"`+ana.fake.URL()+`/v1"}`, 200, "")
	ana.expect("POST", one+"/test", `{"model":"unpriced"}`, 200, "") // the same address
	ana.expect("PUT", one, `{"key":"x","address":"https://ai.example.com/v1"}`, 200, "")
	ana.expect("POST", one+"/test", `{"model":"unpriced"}`, 409, `"ai_no_price"`)

	bo.expect("PUT", one+"/price", `{"model":"small","price":{"input":0,"output":0}}`, 403, "")
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	ana.expect("PUT", other+"/ai/services/"+service.Id+"/price", `{"model":"small","price":{"input":0,"output":0}}`, 404, "")
	for _, body := range []string{`{"monthly":-1}`, `{"monthly":1000000000000001}`} {
		ana.expect("PUT", acme+"/ai/limit", body, 400, "between $0 and $1,000,000")
	}
}

func TestWhoSeesWhichUse(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	people := ana.members(acme)
	me := acme + "/members/" + people["Bo"].Id
	ana.expect("PATCH", me, `{"role":"owner"}`, 200, "")
	one := acme + "/ai/services/" + ana.connectAI(acme, "openai").Id
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, "")
	bo.expect("POST", one+"/test", `{"model":"small"}`, 200, "")
	bo.expect("POST", one+"/test", `{"model":"small"}`, 200, "")
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	elsewhere := other + "/ai/services/" + ana.connectAI(other, "openai").Id
	ana.expect("POST", elsewhere+"/test", `{"model":"small"}`, 200, "")

	if got := bo.use(acme, ""); got.Total.Requests != 3 || len(*got.People) != 2 || (*got.People)[0].Name != "Bo" {
		t.Errorf("an owner: %+v", got)
	}
	ana.expect("PATCH", me, `{"role":"member"}`, 200, "")
	got := bo.use(acme, "")
	if got.Total.Requests != 2 || got.Total.Cost != 2*oneTest || got.Models[0].Requests != 2 || got.Services[0].Requests != 2 {
		t.Errorf("a member: %+v", got)
	}
	if reply := bo.read("GET", acme+"/ai/use", ""); strings.Contains(reply, "Ana") || strings.Contains(reply, `"people"`) || strings.Contains(reply, `"limit"`) {
		t.Errorf("a member sees %s", reply)
	}
	// Months in which only someone else asked say something about them.
	if _, err := ana.pool.Exec(t.Context(), "INSERT INTO ai_requests (workspace_id, user_id, month, asked_at, company, address, model, input_price, output_price, cost) SELECT $1, $2, '2026-01-01', now(), 'openai', '', 'small', 1, 1, 1", strings.TrimPrefix(acme, "/api/v1/workspaces/"), people["Ana"].Id); err != nil {
		t.Fatal(err)
	}
	if got := bo.use(acme, ""); len(got.Months) != 1 {
		t.Errorf("%v", got.Months)
	}
	if got := ana.use(acme, ""); len(got.Months) != 2 || got.Months[1] != "2026-01" {
		t.Errorf("%v", got.Months)
	}
	bo.expect("PUT", acme+"/ai/limit", `{"monthly":1}`, 403, "")
	bo.expect("GET", acme+"/ai/notice", "", 403, "")
	bo.expect("DELETE", acme+"/ai/notice", "", 403, "")

	// Bo is removed, and still counts.
	ana.expect("DELETE", me, "", 204, "")
	bo.expect("GET", acme+"/ai/use", "", 404, "")
	left := ana.use(acme, "")
	if line := (*left.People)[0]; left.Total.Requests != 3 || line.Name != "Bo" || line.Removed == nil || !*line.Removed {
		t.Errorf("%+v", left)
	}
}

func TestTheNoticeAt80Percent(t *testing.T) {
	t.Parallel()
	c := newCrowd(t, 2)
	december := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	c.at(december)
	shown := func(person int) bool {
		t.Helper()
		notice, err := c.services.Notice(t.Context(), c.workspace, c.people[person])
		if err != nil {
			t.Fatal(err)
		}
		return notice.Show
	}
	spend := func(cost ai.Money) {
		c.sql(`INSERT INTO ai_requests (workspace_id, user_id, month, asked_at, company, address, model, input_price, output_price, cost, settled)
			VALUES ($1, $2, date_trunc('month', $3::timestamptz AT TIME ZONE 'UTC'), $3, 'openai', '', 'small', 1, 1, $4, true)`, c.workspace.ID, c.people[0], *c.now.Load(), cost)
	}
	if shown(0) {
		t.Error("without any use")
	}
	spend(40*ai.Dollar - 1)
	if shown(0) {
		t.Error("just below 80%")
	}
	// A running test may still turn out cheaper, so it doesn't count here.
	arrived, goOn := c.hold()
	answer := make(chan error, 1)
	go func() { answer <- c.try(0) }()
	<-arrived
	if shown(0) {
		t.Error("because of a running test")
	}
	c.at(december.Add(4 * time.Minute)) // nobody answers any more, as after a stop of the server
	if !shown(0) {
		t.Error("the unknown cost doesn't count")
	}
	c.at(december)
	goOn()
	if err := <-answer; err != nil {
		t.Fatal(err)
	}
	if !shown(0) || !shown(1) {
		t.Error("at 80%, both owners should see it")
	}
	close := func() {
		if err := c.services.CloseNotice(t.Context(), c.workspace, c.people[0]); err != nil {
			t.Fatal(err)
		}
	}
	close()
	close()
	if shown(0) || !shown(1) {
		t.Error("it closes only for who closed it")
	}
	c.limit(1000 * ai.Dollar)
	if shown(1) {
		t.Error("the limit is far away now")
	}
	c.limit(41 * ai.Dollar)
	if shown(0) || !shown(1) {
		t.Error("once a month is enough")
	}
	c.at(december.AddDate(0, 1, 0))
	if shown(0) || shown(1) {
		t.Error("nothing was used in January")
	}
	c.limit(50 * ai.Dollar)
	spend(40 * ai.Dollar) // exactly 80%
	if !shown(0) || !shown(1) {
		t.Error("January has its own notice")
	}
	c.limit(0)
	if shown(1) {
		t.Error("whoever sets $0 knows it")
	}
}
