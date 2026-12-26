package httpapi

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/api"
	"workbench/internal/computers"
	"workbench/internal/events"
)

// The browser goes away at the worst moment: the database is already saving the change, and goes
// on although nobody waits. The computer must still go offline at once.
func TestDisconnectedAlthoughTheBrowserLeft(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(ana, bo *browser, acme string, bos *computer) (method, path, body string){
		"by the person": func(_, _ *browser, acme string, bos *computer) (string, string, string) {
			return "DELETE", acme + "/computers/" + bos.id, ""
		},
		"by a removal": func(ana, _ *browser, acme string, _ *computer) (string, string, string) {
			return "DELETE", acme + "/members/" + ana.members(acme)["Bo"].Id, ""
		},
		"by a reset": func(ana, _ *browser, _ string, _ *computer) (string, string, string) {
			_, code, err := ana.people.CreateReset(t.Context(), "bo@example.com")
			if err != nil {
				t.Fatal(err)
			}
			return "POST", "/api/v1/password-resets/use", `{"code":"` + code + `","password":"a brand new password"}`
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ana, bo, acme, _ := twoInAcmeWith(t, time.Minute) // no beat could help
			bos := bo.connected(acme)
			open := bos.online(hello)
			page := ana.watch(acme, "")
			page.next()
			method, path, body := end(ana, bo, acme, bos)
			release := ana.holdDisconnect()
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			request, err := http.NewRequestWithContext(ctx, method, ana.address+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			request.Header = ana.header.Clone()
			request.Header.Set("Content-Type", "application/json")
			answered := make(chan error, 1)
			go func() {
				reply, err := ana.client.Do(request)
				if err == nil {
					reply.Body.Close()
				}
				answered <- err
			}()
			ana.waitUntil(disconnectWaiting)
			leave()
			if err := <-answered; err == nil {
				t.Fatal("the browser got an answer")
			}
			release()
			start := time.Now()
			open.expectClosed(closeDisconnected)
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("it took %v", took)
			}
			if news := page.next(); news.Kind != api.ComputersChanged && news.Kind != api.MembersChanged {
				t.Errorf("Ana's page hears %+v", news)
			}
		})
	}
}

// Even without any signal, the next beat finds out.
func TestABeatChecksTheKey(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, 50*time.Millisecond)
	anas, bos := ana.connected(acme).online(hello), bo.connected(acme).online(hello)
	ana.exec("UPDATE computers SET disconnected_at = now() WHERE user_id = (SELECT id FROM users WHERE name = 'Ana')")
	anas.expectClosed(closeDisconnected)
	ana.exec("UPDATE members SET removed_at = now() WHERE user_id = (SELECT id FROM users WHERE name = 'Bo')")
	bos.expectClosed(closeDisconnected)
}

// Its connection may still be open for a moment. The list must not call it online.
func TestTheListNeverShowsADisconnectedComputerOnline(t *testing.T) {
	t.Parallel()
	var machines *computers.Service
	ana, _, acme, _ := twoInAcmeWith(t, time.Minute, func(s *server) {
		machines = s.computers
		// GoOnline queues a signal that serveRunner checks after sending Welcome.
		// Give this runner a separate log so that signal can't close the connection.
		s.events = events.New(s.db.(*pgxpool.Pool))
		t.Cleanup(s.events.Stop)
	})
	computer := ana.connected(acme)
	open := computer.online(hello)
	ana.exec("UPDATE computers SET disconnected_at = now()")
	if one := ana.computers(acme)[0]; one.Status != api.ComputerStatusDisconnected {
		t.Errorf("%+v", one)
	}
	if !machines.IsOpen(computer.id) {
		t.Error("the server already removed the connection")
	}
	computer.stillOnline(open)
}

func TestARemovalLeavesOtherWorkspacesAlone(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, 50*time.Millisecond)
	second := "/api/v1/workspaces/" + bo.createWorkspace("Second")
	here, there := bo.connected(acme), bo.connected(second)
	here.online(hello)
	there.online(hello)
	waiting := ana.newComputer()
	bo.claim(second, waiting.start().Code)
	ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
	if list := ana.computers(acme); len(list) != 1 || list[0].Status != api.ComputerStatusDisconnected {
		t.Errorf("Acme: %+v", list)
	}
	if list := bo.computers(second); len(list) != 1 || list[0].Status != api.ComputerStatusOnline {
		t.Errorf("Second: %+v", list)
	}
	waiting.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":true}`, 200, "") // its code still works
}

func TestAResetTellsEveryWorkspace(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	second := "/api/v1/workspaces/" + bo.createWorkspace("Second")
	ana.expect("POST", "/api/v1/invitations/accept", `{"code":"`+bo.invite(second).Code+`"}`, 200, "")
	bo.connected(acme)
	bo.connected(second)
	pages := []*livePage{ana.watch(acme, ""), ana.watch(second, "")}
	for _, page := range pages {
		page.next()
	}
	ana.reset("bo@example.com")
	for i, page := range pages {
		if news := page.next(); news.Kind != api.ComputersChanged {
			t.Errorf("page %d hears %+v", i+1, news)
		}
	}
}

// Going offline can't be saved. The list is right, because it knows the open connections. But open
// pages only hear about it once the save works.
func TestGoingOfflineIsSavedLater(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	first, second := ana.connected(acme), ana.connected(acme)
	one, two := first.online(hello), second.online(hello)
	page := bo.watch(acme, "")
	page.next()
	// A sequence records even an update that rolls back.
	ana.exec(`CREATE SEQUENCE attempts;
		CREATE FUNCTION attempted() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM nextval('attempts'); RETURN NEW; END $$;
		CREATE TRIGGER attempted BEFORE UPDATE OF last_seen_at ON computers
		FOR EACH ROW EXECUTE FUNCTION attempted()`)
	const broken = "ALTER TABLE computers ADD CONSTRAINT broken CHECK (last_seen_at < '2000-01-01') NOT VALID"
	ana.exec(broken)
	one.CloseNow()
	ana.waitForStatus(acme, first.id, api.ComputerStatusOffline)
	ana.waitUntil("SELECT is_called FROM attempts")
	ana.exec("ALTER TABLE computers DROP CONSTRAINT broken")
	if news := page.next(); news.Kind != api.ComputersChanged {
		t.Errorf("%+v", news)
	}
	page.conn.CloseNow() // it would only answer a goodbye while someone reads

	// If the server stops, it gives up.
	ana.exec("ALTER SEQUENCE attempts RESTART")
	ana.exec(broken)
	two.CloseNow()
	ana.waitForStatus(acme, second.id, api.ComputerStatusOffline)
	ana.waitUntil("SELECT is_called FROM attempts")
	ana.log.Stop()
	limit, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := ana.log.Wait(limit); err != nil {
		t.Errorf("the server can't stop: %v", err)
	}
}

func TestStoppingDoesNotWaitForAGreeting(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	silent, slow := ana.connected(acme), ana.connected(acme)
	conn, _, err := silent.dialRunner()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	late, _, err := slow.dialRunner()
	if err != nil {
		t.Fatal(err)
	}
	defer late.CloseNow()
	ana.createWorkspace("Elsewhere")
	ana.expect("POST", acme+"/channels", `{"name":"news"}`, 201, "") // a signal is no reason to stop
	// Neither silent connection may close on a workspace signal.
	const quietAfterSignal = 100 * time.Millisecond
	time.Sleep(quietAfterSignal)
	open := &runnerConn{late, t}
	open.write(hello)
	if message := open.next(); message.Kind != api.Welcome {
		t.Fatalf("%+v", message)
	}
	late.CloseNow()
	ana.log.Stop()
	limit, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := ana.log.Wait(limit); err != nil {
		t.Errorf("the server can't stop: %v", err)
	}
}

func (b *browser) exec(sql string) {
	b.t.Helper()
	if _, err := b.pool.Exec(b.t.Context(), sql); err != nil {
		b.t.Fatal(err)
	}
}

// throughRelay gives a part of the server a connection to the database that can fail.
func throughRelay(t *testing.T, to **relay, use func(s *server, pool *pgxpool.Pool)) func(*server) {
	return func(s *server) {
		config := s.db.(*pgxpool.Pool).Config()
		*to = newRelay(t, net.JoinHostPort(config.ConnConfig.Host, strconv.Itoa(int(config.ConnConfig.Port))))
		config.ConnConfig.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", strings.TrimPrefix((*to).address, "http://"))
		}
		pool, err := pgxpool.NewWithConfig(t.Context(), config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		use(s, pool)
	}
}

// The database saved the new password, but its answer got lost. So nobody knows how it ended, and
// everyone has to look.
func TestAResetWhoseAnswerIsLost(t *testing.T) {
	t.Parallel()
	var database *relay
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute, throughRelay(t, &database, func(s *server, pool *pgxpool.Pool) {
		s.accounts = accounts.New(pool, false)
		s.computers = computers.New(s.db.(*pgxpool.Pool), s.events, s.accounts)
	}))
	open := bo.connected(acme).online(hello)
	_, code, err := ana.people.CreateReset(t.Context(), "bo@example.com")
	if err != nil {
		t.Fatal(err)
	}
	release := ana.holdDisconnect()
	answered := make(chan string, 1)
	go func() {
		answer, _ := ana.try("POST", "/api/v1/password-resets/use", `{"code":"`+code+`","password":"a brand new password"}`)
		answered <- answer
	}()
	ana.waitUntil(disconnectWaiting)
	database.freeze()
	unfreeze := sync.OnceFunc(database.unfreeze)
	defer unfreeze()
	release()
	ana.waitUntil("SELECT count(*) > 0 FROM computers WHERE disconnected_at IS NOT NULL")
	database.cut()
	unfreeze()
	if answer := <-answered; !strings.HasPrefix(answer, "500 ") {
		t.Fatalf("the answer wasn't lost: %s", answer)
	}
	open.expectClosed(closeDisconnected)
}

// Someone who waits for a lock keeps a connection to the database, and there are only a few.
func TestAResetDoesNotWaitForever(t *testing.T) {
	t.Parallel()
	ana, _, _, _ := twoInAcmeWith(t, time.Minute, func(s *server) { s.patience = 2 * time.Second })
	_, code, err := ana.people.CreateReset(t.Context(), "bo@example.com")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := ana.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(t.Context(), "SELECT 1 FROM users FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	answered := make(chan string, 1)
	go func() {
		answer, _ := ana.try("POST", "/api/v1/password-resets/use", `{"code":"`+code+`","password":"a brand new password"}`)
		answered <- answer
	}()
	ana.waitUntil("SELECT count(*) > 0 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'")
	select {
	case answer := <-answered:
		if !strings.HasPrefix(answer, "500 ") {
			t.Error(answer)
		}
	case <-time.After(8 * time.Second):
		t.Error("it still waits")
	}
}

// The database says nothing any more, not even that it can't. The computer may be disconnected, so
// its connection must not stay.
func TestASilentDatabaseEndsTheConnection(t *testing.T) {
	t.Parallel()
	for name, beat := range map[string]time.Duration{"on a signal": time.Minute, "on a beat": 100 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var database *relay
			ana, _, acme, _ := twoInAcmeWith(t, beat, throughRelay(t, &database, func(s *server, pool *pgxpool.Pool) {
				s.computers = computers.New(pool, s.events, s.accounts)
				s.patience = 500 * time.Millisecond
			}))
			open := ana.connected(acme).online(hello)
			database.freeze()
			defer database.unfreeze()
			ana.exec("UPDATE computers SET disconnected_at = now()")
			if beat == time.Minute {
				ana.log.CheckAll()
			}
			open.expectClosed(websocket.StatusInternalError)
		})
	}
}

// Saving that a computer was seen can hang on its own, for example behind a lock.
func TestSavingABeatDoesNotWaitForever(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcmeWith(t, 100*time.Millisecond, func(s *server) { s.patience = 500 * time.Millisecond })
	open := ana.connected(acme).online(hello)
	lock, err := ana.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(t.Context(), "SELECT 1 FROM computers FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	open.expectClosed(websocket.StatusInternalError)
}

// The older connection ends without a word, because a newer one took over. Then the newer one can't
// be saved. The list says Offline, and open pages must hear it.
func TestANewConnectionThatIsNotSaved(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcmeWith(t, time.Minute)
	computer := ana.connected(acme)
	older := computer.online(hello)
	page := ana.watch(acme, "")
	page.next()
	lock, err := ana.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(t.Context(), "SELECT 1 FROM computers FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	newer, _, err := computer.dialRunner()
	if err != nil {
		t.Fatal(err)
	}
	defer newer.CloseNow()
	(&runnerConn{newer, t}).write(hello)
	older.expectClosed(closeTakenOver)
	const waits = "FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'"
	ana.waitUntil("SELECT count(*) > 0 " + waits)
	ana.exec("SELECT pg_cancel_backend(pid) " + waits)
	ana.waitForStatus(acme, computer.id, api.ComputerStatusOffline)
	if err := lock.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if news := page.next(); news.Kind != api.ComputersChanged {
		t.Errorf("%+v", news)
	}
	ana.waitForStatus(acme, computer.id, api.ComputerStatusOffline)
}

func (b *browser) waitUntil(sql string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.t.Context(), 20*time.Second)
	defer cancel()
	for {
		var yes bool
		if err := b.pool.QueryRow(ctx, sql).Scan(&yes); err != nil {
			b.t.Fatalf("waiting for %s: %v", sql, err)
		}
		if yes {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

const disconnectWaiting = "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'advisory')"

// Hold the commit until the browser has gone or the relay has stopped forwarding replies.
func (b *browser) holdDisconnect() func() {
	b.t.Helper()
	b.exec(`CREATE FUNCTION slow() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
			PERFORM pg_advisory_xact_lock(790);
			RETURN NULL;
		EXCEPTION WHEN query_canceled THEN
			PERFORM pg_advisory_xact_lock(790);
			RETURN NULL;
		END $$;
		CREATE CONSTRAINT TRIGGER slow AFTER UPDATE OF disconnected_at ON computers
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION slow()`)
	lock, err := b.pool.Begin(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { lock.Rollback(context.Background()) })
	if _, err := lock.Exec(b.t.Context(), "SELECT pg_advisory_xact_lock(790)"); err != nil {
		b.t.Fatal(err)
	}
	return func() {
		if err := lock.Rollback(b.t.Context()); err != nil {
			b.t.Fatal(err)
		}
	}
}
