package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
)

const hello = `{"kind":"hello","protocol":1,"computer":` + laptop + `}`

func TestAComputerComesAndGoes(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, 50*time.Millisecond)
	computer := ana.connected(acme)
	page := bo.watch(acme, "")
	page.next()
	// The state is new as soon as the page hears that something changed.
	expect := func(want api.ComputerStatus) api.Computer {
		t.Helper()
		if news := page.next(); news.Kind != api.ComputersChanged {
			t.Fatalf("%+v", news)
		}
		one := bo.computers(acme)[0]
		if one.Status != want {
			t.Fatalf("%s, want %s", one.Status, want)
		}
		return one
	}
	// It has a new name since it was connected.
	conn := computer.online(strings.Replace(hello, "Anas-MacBook", "Anas-new-Mac", 1))
	if one := expect(api.ComputerStatusOnline); one.Name != "Anas-new-Mac" {
		t.Errorf("%+v", one)
	}
	if message := conn.next(); message.Kind != api.Beat {
		t.Errorf("%+v, want a sign of life", message)
	}
	if _, err := ana.pool.Exec(t.Context(), "UPDATE computers SET last_seen_at = now() - interval '1 day'"); err != nil {
		t.Fatal(err)
	}
	// It is saved again and again. So after a crash of the server, the time is about right.
	for start := time.Now(); time.Since(bo.computers(acme)[0].LastSeenAt) > time.Minute; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("being online isn't saved")
		}
	}
	if _, err := ana.pool.Exec(t.Context(), "UPDATE computers SET last_seen_at = now() - interval '1 day'"); err != nil {
		t.Fatal(err)
	}
	conn.CloseNow() // no goodbye, like a killed runner
	if one := expect(api.ComputerStatusOffline); time.Since(one.LastSeenAt) > time.Minute {
		t.Errorf("last seen %v", one.LastSeenAt)
	}
	computer.online(hello)
	expect(api.ComputerStatusOnline)
	bo.expect("DELETE", acme+"/computers/"+computer.id, "", 403, `"not_yours"`)
	ana.expect("DELETE", acme+"/computers/"+computer.id, "", 204, "")
	expect(api.ComputerStatusDisconnected)
	ana.expect("DELETE", acme+"/computers/"+computer.id, "", 204, "")
	// Owning another workspace gives no power over this one's computers.
	second := "/api/v1/workspaces/" + bo.createWorkspace("Second")
	other := ana.connected(acme)
	bo.expect("DELETE", second+"/computers/"+other.id, "", 404, `"not_found"`)
	other.online(hello)
	for _, id := range []string{unknownID, "x"} {
		ana.expect("DELETE", acme+"/computers/"+id, "", 404, `"not_found"`)
	}
}

// All five ways end the open connection within a second, and the key never works again.
func TestDisconnectedAtOnce(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(ana, bo *browser, acme string, bos *computer, open *runnerConn){
		"by the person": func(_, bo *browser, acme string, bos *computer, _ *runnerConn) {
			bo.expect("DELETE", acme+"/computers/"+bos.id, "", 204, "")
		},
		"by an owner": func(ana, _ *browser, acme string, bos *computer, _ *runnerConn) {
			ana.expect("DELETE", acme+"/computers/"+bos.id, "", 204, "")
		},
		"by the runner": func(_, _ *browser, _ string, _ *computer, open *runnerConn) { open.write(`{"kind":"disconnect"}`) },
		"from a new one": func(_, _ *browser, _ string, bos *computer, _ *runnerConn) {
			bos.online(`{"kind":"disconnect"}`).expectClosed(closeDisconnected)
		},
		"by a removal": func(ana, _ *browser, acme string, _ *computer, _ *runnerConn) {
			ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
		},
		"by a reset": func(ana, _ *browser, _ string, _ *computer, _ *runnerConn) { ana.reset("bo@example.com") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ana, bo, acme, _ := twoInAcmeWith(t, time.Minute) // no beat could help
			bos, anas := bo.connected(acme), ana.connected(acme)
			open, other := bos.online(hello), anas.online(hello)
			end(ana, bo, acme, bos, open)
			if reason := open.expectClosed(closeDisconnected); (reason == notMember) != (name == "by a removal") {
				t.Errorf("it closed with %q", reason)
			}
			_, reply, err := bos.dialRunner()
			var problem api.Problem
			if err == nil || json.NewDecoder(reply.Body).Decode(&problem) != nil || reply.StatusCode != 403 || problem.Code != api.ComputerDisconnected {
				t.Errorf("the old key: %v %+v", err, problem)
			}
			if said := problem.Message == notMember; said != (name == "by a removal") {
				t.Errorf("the reason: %q", problem.Message)
			}
			for _, one := range ana.computers(acme) {
				if want := map[string]api.ComputerStatus{bos.id: api.ComputerStatusDisconnected, anas.id: api.ComputerStatusOnline}[one.Id]; one.Status != want {
					t.Errorf("%s's computer is %s, want %s", one.OwnerName, one.Status, want)
				}
			}
			anas.stillOnline(other)
		})
	}
}

// Computers in two workspaces and a waiting code all end with a reset.
func TestAResetEndsEverything(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	second := "/api/v1/workspaces/" + bo.createWorkspace("Second")
	one, two, waiting := bo.connected(acme).online(hello), bo.connected(second).online(hello), ana.newComputer()
	bo.claim(second, waiting.start().Code)
	page := ana.watch(acme, "")
	page.next()
	ana.reset("bo@example.com")
	if news := page.next(); news.Kind != api.ComputersChanged {
		t.Errorf("Ana's page hears %+v", news)
	}
	one.expectClosed(closeDisconnected)
	two.expectClosed(closeDisconnected)
	waiting.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":true}`, 404, `"code_ended"`)
	if list := ana.computers(acme); len(list) != 1 || list[0].Status != api.ComputerStatusDisconnected {
		t.Errorf("%+v", list)
	}
}

func TestTheNewestConnectionWins(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	computer := ana.connected(acme)
	older := computer.online(hello)
	page := ana.watch(acme, "")
	before := page.next().Number
	for range 10 {
		newer := computer.online(hello)
		older.expectClosed(closeTakenOver)
		last, err := ana.log.Last(t.Context(), strings.TrimPrefix(acme, "/api/v1/workspaces/"))
		if err != nil || last != before {
			t.Fatalf("takeover changed event number from %d to %d: %v", before, last, err)
		}
		if one := ana.computers(acme)[0]; one.Status != api.ComputerStatusOnline {
			t.Fatalf("%+v", one)
		}
		older = newer
	}
	computer.stillOnline(older)
	older.CloseNow()
	if news := page.next(); news.Kind != api.ComputersChanged || news.Number != before+1 {
		t.Fatalf("expected only the offline update, got %+v", news)
	}
	if one := ana.computers(acme)[0]; one.Status != api.ComputerStatusOffline {
		t.Errorf("%+v", one)
	}
}

// A computer comes online at the moment when its owner is removed, or resets their password.
func TestRemovingWhileConnecting(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	person := acme + "/members/" + ana.members(acme)["Bo"].Id
	for round := range 20 {
		if _, err := ana.pool.Exec(t.Context(), "DELETE FROM sign_in_attempts"); err != nil {
			t.Fatal(err)
		}
		computer := bo.connected(acme)
		ended := make(chan error, 1)
		go func() {
			conn, _, err := computer.dialRunner()
			if err == nil {
				err = errors.New("still open")
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				conn.Write(ctx, websocket.MessageText, []byte(hello))
				for ctx.Err() == nil {
					if _, _, reading := conn.Read(ctx); reading != nil {
						if code := websocket.CloseStatus(reading); code == closeDisconnected {
							err = nil
						}
						break
					}
				}
			} else {
				err = nil // refused at the door
			}
			ended <- err
		}()
		ana.expect("DELETE", person, "", 204, "")
		if err := <-ended; err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		for _, one := range ana.computers(acme) {
			if one.Status != api.ComputerStatusDisconnected {
				t.Fatalf("round %d: %+v", round, one)
			}
		}
		bo.expect("POST", "/api/v1/invitations/accept", `{"code":"`+ana.invite(acme).Code+`"}`, 200, "")
	}
}

// A pulled cable says nothing. Only the silence shows it.
func TestASilentComputerIsOffline(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcmeWith(t, time.Minute, func(s *server) { s.silence = 500 * time.Millisecond })
	silent, lively := ana.connected(acme), ana.connected(acme)
	start := time.Now() // before the silent one says its last word, because connecting takes long on a busy computer
	silent.online(hello)
	conn := lively.online(hello)
	for { // the silent one says nothing, and the other one goes on
		conn.write(`{"kind":"beat"}`)
		states := map[string]api.ComputerStatus{}
		for _, one := range ana.computers(acme) {
			states[one.Id] = one.Status
		}
		if states[lively.id] != api.ComputerStatusOnline {
			t.Fatal("a sign of life doesn't help")
		}
		if states[silent.id] == api.ComputerStatusOffline {
			break
		}
		if time.Since(start) > 10*time.Second {
			t.Fatal("the silent one is still online")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if time.Since(start) < 300*time.Millisecond {
		t.Error("it was given up too early")
	}
}

func TestStrangeRunners(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	computer := ana.connected(acme)
	for _, first := range []string{`{"kind":"hello","protocol":0,"computer":` + laptop + `}`, `{"kind":"hello","protocol":2,"computer":` + laptop + `}`,
		`{"kind":"hello"}`, `{"kind":"hello","protocol":1}`, `{"kind":"beat"}`, `hello`, `{"kind":"hello","protocol":1,"computer":{"name":"\u3164","system":"x","version":"x"}}`} {
		computer.online(first).expectClosed(closeWrongVersion)
	}
	if one := ana.computers(acme)[0]; one.Status != api.ComputerStatusOffline {
		t.Errorf("%+v", one)
	}
	if conn, reply, err := ana.newComputer().dialRunner(); err == nil || reply.StatusCode != 401 {
		conn.CloseNow()
		t.Errorf("an unknown key: %v", err)
	}
	computer.expect("POST", "/api/v1/runner/pairing", laptop, 409, `"key_used"`)
	computer.header.Set("Origin", "https://bad.example.com")
	if conn, _, err := computer.dialRunner(); err == nil {
		conn.CloseNow()
		t.Error("a website can connect")
	}
}

func TestStoppingTheServerSavesWhoWasThere(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	conn := ana.connected(acme).online(hello)
	if _, err := ana.pool.Exec(t.Context(), "UPDATE computers SET last_seen_at = now() - interval '1 day'"); err != nil {
		t.Fatal(err)
	}
	ana.log.Stop()
	conn.expectClosed(websocket.StatusGoingAway)
	if err := ana.log.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if one := ana.computers(acme)[0]; one.Status != api.ComputerStatusOffline || time.Since(one.LastSeenAt) > time.Minute {
		t.Errorf("%+v", one)
	}
}

// connected returns a new computer of this person, after its yes.
func (b *browser) connected(workspace string) *computer {
	b.t.Helper()
	before := map[string]bool{}
	for _, one := range b.computers(workspace) {
		before[one.Id] = true
	}
	computer := b.newComputer()
	b.claim(workspace, computer.start().Code)
	computer.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":true}`, 200, "")
	for _, one := range b.computers(workspace) {
		if !before[one.Id] {
			computer.id = one.Id
		}
	}
	return computer
}

func (b *browser) computers(workspace string) []api.Computer {
	b.t.Helper()
	var list api.ComputerList
	if err := json.Unmarshal([]byte(strings.TrimPrefix(b.read("GET", workspace+"/computers", ""), "200 ")), &list); err != nil {
		b.t.Fatal(err)
	}
	return list.Computers
}

// reset gives someone a new password, as with a link from an email.
func (b *browser) reset(email string) {
	b.t.Helper()
	_, code, err := b.people.CreateReset(b.t.Context(), email)
	if err != nil {
		b.t.Fatal(err)
	}
	b.expect("POST", "/api/v1/password-resets/use", `{"code":"`+code+`","password":"a brand new password"}`, 204, "")
}

func (c *computer) dialRunner() (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(c.t.Context(), 10*time.Second)
	defer cancel()
	return websocket.Dial(ctx, c.address+"/api/v1/runner/live", &websocket.DialOptions{HTTPClient: &http.Client{Transport: c.client.Transport}, HTTPHeader: c.header})
}

// runnerConn is a computer's open connection.
type runnerConn struct {
	*websocket.Conn
	t *testing.T
}

// online opens a connection and says something first. After hello, it waits for the welcome.
func (c *computer) online(first string) *runnerConn {
	c.t.Helper()
	conn, _, err := c.dialRunner()
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { conn.CloseNow() })
	open := &runnerConn{conn, c.t}
	open.write(first)
	if strings.Contains(first, `"hello","protocol":1,"computer":{"name":"Ana`) {
		if message := open.next(); message.Kind != api.Welcome {
			c.t.Fatalf("%+v", message)
		}
	}
	return open
}

func (r *runnerConn) write(text string) {
	r.t.Helper()
	if err := r.Write(r.t.Context(), websocket.MessageText, []byte(text)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *runnerConn) read() (message api.RunnerMessage, err error) {
	ctx, cancel := context.WithTimeout(r.t.Context(), 10*time.Second)
	defer cancel()
	kind, data, err := r.Read(ctx)
	if err == nil {
		checkNews(r.t, "GET /api/v1/runner/live", kind, data)
		err = json.Unmarshal(data, &message)
	}
	return message, err
}

func (r *runnerConn) next() api.RunnerMessage {
	r.t.Helper()
	message, err := r.read()
	if err != nil {
		r.t.Fatal(err)
	}
	return message
}

func (r *runnerConn) expectClosed(want websocket.StatusCode) (reason string) {
	r.t.Helper()
	for {
		if _, err := r.read(); err != nil {
			if code := websocket.CloseStatus(err); code != want {
				r.t.Errorf("closed with %d (%v), want %d", code, err, want)
			}
			var closed websocket.CloseError
			errors.As(err, &closed)
			return closed.Reason
		}
	}
}

// stillOnline proves that the connection works in both directions.
func (c *computer) stillOnline(open *runnerConn) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 5*time.Second)
	defer cancel()
	open.CloseRead(ctx)
	if err := open.Ping(ctx); err != nil {
		c.t.Errorf("no longer online: %v", err)
	}
}
