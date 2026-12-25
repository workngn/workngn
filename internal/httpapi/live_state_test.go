package httpapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"workbench/internal/api"
	"workbench/internal/events"
	"workbench/internal/members"
)

// These tests need a person's own state, and the product has none yet. So they make a small
// one that exists only here: a counter for each person in each workspace.
type counters struct {
	*browser
	mu     sync.Mutex
	during func() // runs once, after the next load has read the counter and before it's sent
}

func newCounters(t *testing.T, b *browser) *counters {
	t.Helper()
	if _, err := b.pool.Exec(t.Context(), "CREATE TABLE counters (workspace_id uuid, user_id uuid, count int, PRIMARY KEY (workspace_id, user_id))"); err != nil {
		t.Fatal(err)
	}
	c := &counters{browser: b}
	b.log.LoadStateWith(func(ctx context.Context, workspaceID, personID string) (any, error) {
		var count int
		err := b.pool.QueryRow(ctx, "SELECT coalesce(sum(count), 0) FROM counters WHERE workspace_id = $1 AND user_id = $2", workspaceID, personID).Scan(&count)
		c.mu.Lock()
		during := c.during
		c.during = nil
		c.mu.Unlock()
		if during != nil {
			during()
		}
		return map[string]int{"count": count}, err
	})
	return c
}

func (c *counters) duringNextLoad(do func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.during = do
}

// add changes a person's counter the way a real feature would. Then it runs the other steps
// before anything is saved.
func (c *counters) add(workspace, personID string, others ...func()) error {
	ctx, workspaceID := c.t.Context(), strings.TrimPrefix(workspace, "/api/v1/workspaces/")
	return c.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, personID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO counters VALUES ($1, $2, 1)
			ON CONFLICT (workspace_id, user_id) DO UPDATE SET count = counters.count + 1`, workspaceID, personID); err != nil {
			return err
		}
		if err := events.StateChanged(tx, personID); err != nil {
			return err
		}
		for _, other := range others {
			other()
		}
		return nil
	})
}

func (c *counters) mustAdd(workspace, personID string) {
	c.t.Helper()
	if err := c.add(workspace, personID); err != nil {
		c.t.Fatal(err)
	}
}

// count returns what an update says about the counter, or -1 if it isn't about that.
func count(update api.LiveUpdate) int {
	state, ok := update.State.(map[string]any)
	if update.Kind != api.OwnState || !ok {
		return -1
	}
	return int(state["count"].(float64))
}

func (p *livePage) wantCount(want int) {
	p.t.Helper()
	if update := p.next(); count(update) != want {
		p.t.Fatalf("got %+v, want the count %d", update, want)
	}
}

func (p *livePage) wantKind(want api.LiveUpdateKind) api.LiveUpdate {
	p.t.Helper()
	update := p.next()
	if update.Kind != want {
		p.t.Fatalf("got %+v, want %s", update, want)
	}
	return update
}

func TestOnlyThePersonsOwnPagesGetTheirState(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	counters := newCounters(t, ana)
	other := "/api/v1/workspaces/" + bo.createWorkspace("Other")
	boID := ana.members(acme)["Bo"].Id
	laptop, phone, elsewhere, anas := bo.watch(acme, ""), bo.watch(acme, ""), bo.watch(other, ""), ana.watch(acme, "")
	var number int64
	for _, page := range []*livePage{laptop, phone, elsewhere, anas} {
		number = page.wantKind(api.Ready).Number
		page.wantCount(0)
	}

	counters.mustAdd(acme, boID)
	for _, page := range []*livePage{laptop, phone} {
		start := time.Now()
		update := page.next()
		if count(update) != 1 || update.Number != number {
			t.Errorf("%+v, want the count 1 and still number %d", update, number)
		}
		if waited := time.Since(start); waited > 700*time.Millisecond {
			t.Errorf("it took %v, so the page wasn't told at once", waited)
		}
	}
	// The next thing the others hear is something else.
	ana.expect("PATCH", acme, `{"name":"Acme 2"}`, 200, "")
	bo.expect("PATCH", other, `{"name":"Other 2"}`, 200, "")
	for _, page := range []*livePage{anas, elsewhere, laptop, phone} {
		page.wantKind(api.WorkspaceChanged)
	}
}

func TestStateAfterALostConnection(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	counters := newCounters(t, ana)
	boID := ana.members(acme)["Bo"].Id
	page := bo.watch(acme, "")
	seen := page.wantKind(api.Ready).Number
	page.wantCount(0)
	page.conn.CloseNow()
	counters.mustAdd(acme, boID)
	ana.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	counters.mustAdd(acme, boID)

	page = bo.watch(acme, fmt.Sprint(seen))
	page.wantKind(api.Ready)
	page.wantKind(api.MessageSent)
	page.wantCount(2)
	ana.expect("PATCH", acme, `{"name":"Acme 2"}`, 200, "")
	page.wantKind(api.WorkspaceChanged) // so the state came once
}

func TestManyQuickChangesEndWithTheNewestState(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	counters := newCounters(t, ana)
	boID := ana.members(acme)["Bo"].Id
	page := bo.watch(acme, "")
	page.wantKind(api.Ready)
	page.wantCount(0)
	var all sync.WaitGroup
	for range 10 {
		all.Go(func() {
			for range 10 {
				if err := counters.add(acme, boID); err != nil {
					t.Error(err)
				}
			}
		})
	}
	last, sent := 0, 0
	for last < 100 {
		update := page.next()
		if count(update) < last {
			t.Fatalf("%+v came after the count %d", update, last)
		}
		last, sent = count(update), sent+1
	}
	all.Wait()
	if sent > 100 {
		t.Errorf("100 changes were sent %d times", sent)
	}
}

// The counter changes just after it was read, so what was read is already old.
func TestAChangeDuringALoadIsSentToo(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	counters := newCounters(t, ana)
	boID := ana.members(acme)["Bo"].Id
	page := bo.watch(acme, "")
	page.wantKind(api.Ready)
	page.wantCount(0)
	counters.duringNextLoad(func() {
		if err := counters.add(acme, boID); err != nil {
			t.Error(err)
		}
	})
	counters.mustAdd(acme, boID)
	page.wantCount(1)
	page.wantCount(2)
}

func TestLosingAccessEndsTheStateToo(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		end  func(ana, bo *browser, person string) (reply string, err error)
		code websocket.StatusCode
	}{
		"removed": {func(ana, _ *browser, person string) (string, error) { return ana.try("DELETE", person, "") }, 4404},
		"signed out": {func(_, bo *browser, _ string) (string, error) {
			return bo.try("DELETE", "/api/v1/session", "")
		}, 4401},
	} {
		for _, when := range []string{"before the change", "while it's loaded"} {
			t.Run(name+" "+when, func(t *testing.T) {
				t.Parallel()
				ana, bo, acme, _ := twoInAcmeWith(t, time.Minute) // so only the change makes the server look
				counters := newCounters(t, ana)
				boID := ana.members(acme)["Bo"].Id
				page := bo.watch(acme, "")
				page.wantKind(api.Ready)
				page.wantCount(0)
				end := func() {
					if reply, err := tt.end(ana, bo, acme+"/members/"+boID); err != nil || !strings.HasPrefix(reply, "204") {
						t.Errorf("%s %v", reply, err)
					}
				}
				if when == "before the change" {
					end()
				} else {
					counters.duringNextLoad(end)
				}
				// Someone else's change can still reach the state of a person who was removed.
				err := ana.log.Save(t.Context(), strings.TrimPrefix(acme, "/api/v1/workspaces/"), func(tx pgx.Tx) error {
					return events.StateChanged(tx, boID)
				})
				if err != nil {
					t.Fatal(err)
				}
				if code, updates := page.untilClosed(); code != tt.code || strings.Contains(updates, "own_state") {
					t.Errorf("closed with %d after %q, want %d", code, updates, tt.code)
				}
			})
		}
	}
}

// Bo's own change is held open, and he makes many more. Messages must neither wait nor change their order.
func TestStateNeverHoldsUpMessages(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	counters := newCounters(t, ana)
	people := ana.members(acme)
	page := bo.watch(acme, "")
	number := page.wantKind(api.Ready).Number
	page.wantCount(0)
	err := counters.add(acme, people["Bo"].Id, func() {
		sent := make(chan string, 1)
		go func() {
			reply, err := ana.try("POST", general+"/messages", newMessage(1, "Hi"))
			sent <- fmt.Sprint(reply, err)
		}()
		select {
		case reply := <-sent:
			if !strings.HasPrefix(reply, "201 ") {
				t.Error(reply)
			}
		case <-time.After(10 * time.Second):
			t.Error("the message waits for Bo's own state")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := page.wantKind(api.MessageSent); got.Number != number+1 {
		t.Errorf("%+v", got)
	}
	number++

	ctx, stop := context.WithCancel(t.Context())
	var busy sync.WaitGroup
	busy.Go(func() {
		for ctx.Err() == nil {
			if err := counters.add(acme, people["Bo"].Id); err != nil {
				t.Error(err)
				return
			}
		}
	})
	defer busy.Wait()
	defer stop()
	for n := range 50 {
		ana.expect("POST", general+"/messages", newMessage(10+n, "x"), 201, "")
	}
	for n := 0; n < 50; {
		update := page.next()
		if update.Kind == api.OwnState {
			if update.Number != number {
				t.Fatalf("the state says number %d, but the page has seen %d", update.Number, number)
			}
			continue
		}
		if update.Number != number+1 || describe(update) != fmt.Sprintf("message_sent %d x", 10+n) {
			t.Fatalf("message %d: got %s with number %d after %d", n, describe(update), update.Number, number)
		}
		number, n = update.Number, n+1
	}
}

// Bo's state changes all the time, also together with a numbered change, while he is removed and comes back.
func TestStateAndRemovalNeverWaitForEachOther(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	counters := newCounters(t, ana)
	boID := ana.members(acme)["Bo"].Id
	workspaceID := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	bo.watch(acme, "")
	ctx, stop := context.WithCancel(t.Context())
	var busy sync.WaitGroup
	for range 4 {
		busy.Go(func() {
			for ctx.Err() == nil {
				if err := counters.add(acme, boID); err != nil && !errors.Is(err, members.ErrNotFound) {
					t.Error(err)
					return
				}
			}
		})
		busy.Go(func() {
			for ctx.Err() == nil {
				err := counters.log.Save(t.Context(), workspaceID, func(tx pgx.Tx) error {
					if _, err := members.Lock(t.Context(), tx, workspaceID, boID); err != nil {
						return err
					}
					if err := events.StateChanged(tx, boID); err != nil {
						return err
					}
					_, err := events.Record(t.Context(), tx, workspaceID, events.Event{Kind: events.ChannelsChanged})
					return err
				})
				if err != nil && !errors.Is(err, members.ErrNotFound) {
					t.Error(err)
					return
				}
			}
		})
	}
	defer busy.Wait()
	defer stop()
	for n := range 10 {
		start := time.Now()
		ana.expect("DELETE", acme+"/members/"+boID, "", 204, "")
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("the removal took %v", took)
		}
		ana.expect("POST", general+"/messages", newMessage(n, "x"), 201, "")
		bo.expect("POST", "/api/v1/invitations/accept", `{"code":"`+ana.invite(acme).Code+`"}`, 200, "")
	}
}

// The state fails until all messages have arrived, and at least twice. So they can't have waited for it.
// The server tries again after growing pauses.
func TestAStateThatCannotBeLoaded(t *testing.T) {
	t.Parallel()
	for name, broken := range map[string]func() (any, error){
		"an error": func() (any, error) { return nil, errors.New("broken") },
		"not JSON": func() (any, error) { return make(chan int), nil },
		"a panic":  func() (any, error) { panic("broken") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ana, bo, acme, general := twoInAcme(t)
			boID := ana.members(acme)["Bo"].Id
			var loads atomic.Int64
			var arrived atomic.Bool
			ana.log.LoadStateWith(func(context.Context, string, string) (any, error) {
				if loads.Add(1) <= 2 || !arrived.Load() {
					return broken()
				}
				return map[string]int{"count": 7}, nil
			})
			page := bo.watch(acme, "")
			page.wantKind(api.Ready)
			start := time.Now()
			for n := range 20 { // more changes don't make it try more often
				if err := ana.log.Save(t.Context(), strings.TrimPrefix(acme, "/api/v1/workspaces/"), func(tx pgx.Tx) error {
					return events.StateChanged(tx, boID)
				}); err != nil {
					t.Fatal(err)
				}
				ana.expect("POST", general+"/messages", newMessage(n, "x"), 201, "")
				page.wantKind(api.MessageSent)
			}
			// Six tries need at least 15 seconds, also on a slow machine.
			if tries := loads.Load(); tries > 5 {
				t.Errorf("it tried %d times in %v", tries, time.Since(start))
			}
			arrived.Store(true)
			page.wantCount(7)
			if took := time.Since(start); took < 1400*time.Millisecond {
				t.Errorf("the state came after %v, want pauses of up to 1 and 2 seconds", took)
			}
		})
	}
}

// After a failure is over, everything is as if it had never happened.
func TestStateAfterARecovery(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	boID := ana.members(acme)["Bo"].Id
	var loads atomic.Int64
	ana.log.LoadStateWith(func(context.Context, string, string) (any, error) {
		n := loads.Add(1)
		if n <= 2 || n == 5 {
			return nil, errors.New("broken")
		}
		return map[string]int{"count": int(n)}, nil
	})
	change := func() {
		t.Helper()
		if err := ana.log.Save(t.Context(), strings.TrimPrefix(acme, "/api/v1/workspaces/"), func(tx pgx.Tx) error {
			return events.StateChanged(tx, boID)
		}); err != nil {
			t.Fatal(err)
		}
	}
	page := bo.watch(acme, "")
	page.wantKind(api.Ready)
	page.wantCount(3)
	start := time.Now()
	change()
	page.wantCount(4)
	if took := time.Since(start); took > 400*time.Millisecond {
		t.Errorf("after the recovery, a change took %v", took)
	}
	start = time.Now()
	change()
	page.wantCount(6)
	if took := time.Since(start); took > 1700*time.Millisecond {
		t.Errorf("after a new failure, the state took %v. The pause must be short again", took)
	}
}

func TestPausesGrowUpToALimit(t *testing.T) {
	t.Parallel()
	var pause time.Duration
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		if pause = nextPause(pause); pause != want*time.Second {
			t.Errorf("got %v, want %v", pause, want*time.Second)
		}
	}
	different := map[time.Duration]bool{}
	for range 200 {
		got := spread(pause)
		if got < pause/2 || got > pause {
			t.Errorf("%v isn't between half of %v and all of it", got, pause)
		}
		different[got] = true
	}
	if len(different) < 100 {
		t.Errorf("200 pages would come back at only %d different moments", len(different))
	}
}

// Every load hangs in the database. They may only use half of its connections, and a page that
// waits for its turn still gets messages.
func TestHangingLoadsLeaveRoomForOthers(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Minute)
	half := int64(ana.pool.Config().MaxConns / 2)
	pages := 2*half + 4
	var loading, most atomic.Int64
	ana.log.LoadStateWith(func(ctx context.Context, _, _ string) (any, error) {
		now := loading.Add(1)
		defer loading.Add(-1)
		for old := most.Load(); now > old && !most.CompareAndSwap(old, now); old = most.Load() {
		}
		_, err := ana.pool.Exec(ctx, "SELECT pg_sleep(30)")
		return nil, err
	})
	got := make(chan time.Time, pages)
	for range pages {
		page := bo.watch(acme, "")
		go func() {
			for {
				update, err := page.read()
				if err != nil {
					return
				}
				if update.Kind == api.MessageSent {
					got <- time.Now()
				}
			}
		}()
	}
	for start := time.Now(); loading.Load() < half; time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("only %d loads at once, want %d", loading.Load(), half)
		}
	}
	start := time.Now()
	ana.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	if took := time.Since(start); took > 700*time.Millisecond {
		t.Errorf("Ana's request took %v", took)
	}
	quick := int64(0)
	for range pages {
		select {
		case at := <-got:
			if at.Sub(start) < time.Second {
				quick++
			}
		case <-time.After(10 * time.Second):
			t.Fatal("a page never got the message")
		}
	}
	if quick < pages-half {
		t.Errorf("only %d of %d pages got the message at once, want at least %d", quick, pages, pages-half)
	}
	if most.Load() > half {
		t.Errorf("%d loads at once, want at most %d", most.Load(), half)
	}
}

func TestNilSendsNothing(t *testing.T) {
	t.Parallel()
	var nothing *int // inside an any, this isn't equal to nil
	for name, state := range map[string]any{"nil": nil, "a nil pointer": nothing} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ana, _, acme, _ := twoInAcme(t)
			ana.log.LoadStateWith(func(context.Context, string, string) (any, error) { return state, nil })
			page := ana.watch(acme, "")
			page.wantKind(api.Ready)
			if update := page.nextOfAnyKind(); update.Kind != api.Alive {
				t.Errorf("got %+v", update)
			}
		})
	}
}

// Loading takes forever. Messages must arrive anyway, and the server must be able to stop.
func TestAStateThatHangs(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Minute)
	loading := make(chan struct{}, 10)
	ana.log.LoadStateWith(func(ctx context.Context, _, _ string) (any, error) {
		loading <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	page := bo.watch(acme, "")
	page.wantKind(api.Ready)
	<-loading
	start := time.Now()
	ana.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	page.wantKind(api.MessageSent)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the message took %v", took)
	}
	<-loading
	closed := make(chan string, 1)
	go func() { // a page always listens, and answers the goodbye
		code, updates := page.untilClosed()
		closed <- fmt.Sprintf("%d %q", code, updates)
	}()
	ana.log.Stop()
	soon, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := ana.log.Wait(soon); err != nil {
		t.Errorf("the server can't stop: %v", err)
	}
	if got := <-closed; got != `1001 ""` {
		t.Errorf("closed with %s", got)
	}
}

// A page that is far behind gets its state between the changes, not only after the last one.
func TestStateDoesNotWaitForAllMessages(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	newCounters(t, ana)
	workspaceID := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	seen, err := ana.log.Last(t.Context(), workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	const changes = 6000 // 30 times what is sent at once
	err = ana.log.Save(t.Context(), workspaceID, func(tx pgx.Tx) error {
		for range changes {
			if _, err := events.Record(t.Context(), tx, workspaceID, events.Event{Kind: events.ChannelsChanged}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	page := bo.watch(acme, fmt.Sprint(seen))
	page.wantKind(api.Ready)
	last, stateAt := seen+changes, int64(0)
	for seen < last {
		update := page.next()
		if update.Kind == api.OwnState {
			if stateAt = update.Number; stateAt != seen {
				t.Fatalf("the state says number %d, but the page has seen %d", stateAt, seen)
			}
			continue
		}
		if seen++; update.Number != seen {
			t.Fatalf("got number %d, want %d", update.Number, seen)
		}
	}
	if stateAt == 0 {
		t.Error("the state only came after every change")
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("%d changes took %v, so the server paused between them", changes, took)
	}
}

// A page that left must not be counted as open, or stopping the server would wait for it.
func TestAPageThatLeftIsForgotten(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	page := ana.watch(acme, "")
	page.wantKind(api.Ready)
	page.conn.CloseNow()
	ana.log.Stop()
	soon, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := ana.log.Wait(soon); err != nil {
		t.Error(err)
	}
}
