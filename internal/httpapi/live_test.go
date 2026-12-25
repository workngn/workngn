package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"workbench/internal/api"
	"workbench/internal/events"
)

func TestLiveJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	page := bo.watch(acme, "")
	ready := page.next()
	if ready.Kind != api.Ready || ready.Reload == nil || !*ready.Reload {
		t.Fatalf("%+v", ready)
	}
	message := general + "/messages/" + messageID(1)
	for _, step := range []struct {
		method, path, body string
		status             int
		want               string // what Bo's page gets
	}{
		{"POST", general + "/messages", newMessage(1, "Helo"), 201, "message_sent 1 Helo"},
		{"PATCH", message, `{"text":"Hello"}`, 200, "message_changed 1 Hello"},
		{"DELETE", message, "", 204, "message_deleted 1 -"},
		{"POST", acme + "/channels", `{"name":"app"}`, 201, "channels_changed"},
		{"PATCH", acme, `{"name":"Acme 2"}`, 200, "workspace_changed"},
	} {
		ana.expect(step.method, step.path, step.body, step.status, "")
		start := time.Now()
		got := page.next()
		if describe(got) != step.want || got.Number != ready.Number+1 {
			t.Fatalf("%s %s: got %q number %d, want %q number %d", step.method, step.path, describe(got), got.Number, step.want, ready.Number+1)
		}
		if waited := time.Since(start); waited > 700*time.Millisecond {
			t.Errorf("it took %v, so the page wasn't told at once", waited)
		}
		ready = got
	}
}

func TestComingBackAfterAnAbsence(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	seen := bo.watch(acme, "").next().Number
	ana.expect("POST", general+"/messages", newMessage(1, "one"), 201, "")
	ana.expect("POST", general+"/messages", newMessage(2, "secret"), 201, "")
	ana.expect("DELETE", general+"/messages/"+messageID(2), "", 204, "")
	ana.expect("PATCH", general+"/messages/"+messageID(1), `{"text":"uno"}`, 200, "")

	page := bo.watch(acme, fmt.Sprint(seen))
	if ready := page.next(); ready.Kind != api.Ready || ready.Number != seen || ready.Reload != nil {
		t.Fatalf("%+v", ready)
	}
	// Messages come as they are now, so a deleted text is never sent, not even as history.
	for _, want := range []string{"message_sent 1 uno", "message_deleted 2 -", "message_deleted 2 -", "message_changed 1 uno"} {
		if got := page.next(); describe(got) != want {
			t.Fatalf("got %q, want %q", describe(got), want)
		}
	}

	if _, err := ana.pool.Exec(t.Context(), "DELETE FROM events WHERE number = $1", seen+1); err != nil {
		t.Fatal(err)
	}
	for _, after := range []string{fmt.Sprint(seen), "999"} {
		ready := bo.watch(acme, after).next()
		if ready.Kind != api.Ready || ready.Reload == nil || !*ready.Reload || ready.Number != seen+4 {
			t.Errorf("after %s: %+v, want to be told to reload", after, ready)
		}
	}
	for _, bad := range []string{"x", "-1", "99999999999999999999"} {
		bo.expect("GET", acme+"/live?after="+bad, "", 400, `"invalid_request"`)
	}
}

// Changes disappear while the page is connected, for example because it was asleep for a week.
func TestAGapWhileConnected(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	page := bo.watch(acme, "")
	seen := page.next().Number
	// The number moves on without an event, and nobody is told.
	if _, err := ana.pool.Exec(t.Context(), "UPDATE workspaces SET last_number = last_number + 1"); err != nil {
		t.Fatal(err)
	}
	ana.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	got := page.next()
	if got.Kind != api.Ready || got.Reload == nil || got.Number <= seen {
		t.Fatalf("%+v, want to be told to reload", got)
	}
	// Every page looks once right after it opens. If that was before the message, the message follows.
	if got.Number == seen+1 {
		got = page.next()
	}
	if got.Number != seen+2 {
		t.Fatalf("%+v, want number %d", got, seen+2)
	}
}

// The promise of phase 1: two people send 200 messages at the same moment while a page loses its
// connection 20 times. That page, and one that stays connected, get all 200 once and in the same order.
func TestNothingIsLostOrRepeated(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	steady, shaky := ana.watch(acme, ""), bo.watch(acme, "")
	steady.next()
	seen := shaky.next().Number

	sent := make(chan error, 2)
	for i, person := range []*browser{ana, bo} {
		go func() {
			var all error
			for n := range 100 {
				reply, err := person.try("POST", general+"/messages", newMessage(1000*i+n, "x"))
				if err == nil && !strings.HasPrefix(reply, "201 ") {
					err = errors.New(reply)
				}
				all = errors.Join(all, err)
			}
			sent <- all
		}()
	}

	var got []string
	for cuts := 0; len(got) < 200; {
		update := shaky.next()
		if update.Kind == api.MessageSent {
			got = append(got, *update.MessageId)
		}
		seen = update.Number
		if cuts < 20 && len(got) >= 8*(cuts+1) {
			cuts++
			shaky.conn.CloseNow() // no goodbye, like a lost connection
			shaky = bo.watch(acme, fmt.Sprint(seen))
			if ready := shaky.next(); ready.Kind != api.Ready || ready.Reload != nil || ready.Number != seen {
				t.Fatalf("cut %d: %+v", cuts, ready)
			}
		}
	}
	if err := errors.Join(<-sent, <-sent); err != nil {
		t.Fatal(err)
	}
	var want []string
	for len(want) < 200 {
		if update := steady.next(); update.Kind == api.MessageSent {
			want = append(want, *update.MessageId)
		}
	}
	unique := map[string]bool{}
	for i := range want {
		unique[want[i]] = true
		if got[i] != want[i] {
			t.Fatalf("message %d: %s on one page, %s on the other", i, got[i], want[i])
		}
	}
	if len(unique) != 200 {
		t.Errorf("%d different messages", len(unique))
	}
}

func TestLosingAccessEndsTheConnection(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		end  func(ana, bo *browser)
		code websocket.StatusCode
	}{
		"removed": {func(ana, bo *browser) {
			if _, err := ana.pool.Exec(t.Context(), "UPDATE members SET removed_at = now() WHERE role = 'member'"); err != nil {
				t.Fatal(err)
			}
		}, 4404},
		"signed out": {func(ana, bo *browser) { bo.expect("DELETE", "/api/v1/session", "", 204, "") }, 4401},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ana, bo, acme, general := twoInAcme(t)
			quiet, busy := bo.watch(acme, ""), bo.watch(acme, "")
			quiet.next()
			busy.next()
			start := time.Now()
			tt.end(ana, bo)
			// Nothing written after that may arrive.
			ana.expect("POST", general+"/messages", newMessage(1, "secret"), 201, "")
			for _, page := range []*livePage{quiet, busy} {
				if code, updates := page.untilClosed(); code != tt.code || strings.Contains(updates, "message") {
					t.Errorf("closed with %d after %q, want %d", code, updates, tt.code)
				}
			}
			if took := time.Since(start); took > time.Second {
				t.Errorf("it took %v", took)
			}
		})
	}
}

// Bo is removed while his page reads a live update, and then a text changes. The page must not get
// the new text, so access is checked after reading.
func TestLosingAccessDuringALiveUpdate(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Minute)
	workspaceID, channelID := strings.TrimPrefix(acme, "/api/v1/workspaces/"), general[strings.LastIndex(general, "/")+1:]
	ana.expect("POST", general+"/messages", newMessage(1, "old"), 201, "")
	page := bo.watch(acme, "")
	page.next()
	writing, err := ana.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer writing.Rollback(t.Context())
	if _, err := writing.Exec(t.Context(), "LOCK TABLE messages"); err != nil { // now nobody can read them
		t.Fatal(err)
	}
	if err := ana.log.Save(t.Context(), workspaceID, func(tx pgx.Tx) error {
		_, err := events.Record(t.Context(), tx, workspaceID, events.Event{Kind: events.MessageChanged, ChannelID: channelID, MessageID: messageID(1)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		if err := ana.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
	if _, err := writing.Exec(t.Context(), "UPDATE messages SET text = 'secret'"); err != nil {
		t.Fatal(err)
	}
	if err := writing.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code, updates := page.untilClosed(); code != closeNoAccess || updates != "" {
		t.Errorf("closed with %d after %q", code, updates)
	}
}

// Some changes are missing, so the page would have to load everything again. But Bo was removed.
func TestAGapAfterLosingAccess(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute)
	page := bo.watch(acme, "")
	page.next()
	for _, sql := range []string{
		"UPDATE workspaces SET last_number = last_number + 1",
		"UPDATE members SET removed_at = now() WHERE role = 'member'",
	} {
		if _, err := ana.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	ana.log.Announce(strings.TrimPrefix(acme, "/api/v1/workspaces/"))
	if code, updates := page.untilClosed(); code != closeNoAccess || updates != "" {
		t.Errorf("closed with %d after %q", code, updates)
	}
}

// Even when nothing happens in the workspace, the connection ends soon after signing out.
func TestAQuietConnectionIsCheckedToo(t *testing.T) {
	t.Parallel()
	_, bo, acme, _ := twoInAcme(t)
	page := bo.watch(acme, "")
	page.next()
	if update := page.nextOfAnyKind(); update.Kind != api.Alive {
		t.Fatalf("%+v, want a sign of life", update)
	}
	bo.expect("DELETE", "/api/v1/session", "", 204, "")
	if code, _ := page.untilClosed(); code != 4401 {
		t.Errorf("closed with %d", code)
	}
}

func TestOtherWorkspacesStayQuiet(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	page := ana.watch(other, "")
	page.next()
	ana.expect("POST", general+"/messages", newMessage(1, "in Acme"), 201, "")
	ana.expect("PATCH", acme, `{"name":"Acme 2"}`, 200, "")
	ana.expect("PATCH", other, `{"name":"Other 2"}`, 200, "")
	if got := page.next(); got.Kind != api.WorkspaceChanged || got.Number != 1 {
		t.Errorf("%+v", got)
	}
}

func TestOtherWebsitesCannotWatch(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	ana.header.Set("Origin", "https://evil.example")
	conn, reply, err := ana.dial(acme, "")
	if err == nil {
		conn.CloseNow()
		t.Fatal("another website could read the workspace")
	}
	if reply == nil || reply.StatusCode != http.StatusForbidden {
		t.Errorf("reply %+v, err %v", reply, err)
	}
	ana.header.Set("Origin", ana.address)
	ana.watch(acme, "").next()
}

func TestStoppingTheServerEndsConnections(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	page := ana.watch(acme, "")
	page.next()
	ana.log.Stop()
	if code, _ := page.untilClosed(); code != websocket.StatusGoingAway {
		t.Errorf("closed with %d", code)
	}
}

// twoInAcme signs up Ana, who owns Acme, and Bo, who joined it.
func twoInAcme(t *testing.T) (ana, bo *browser, acme, general string) {
	t.Helper()
	return twoInAcmeWith(t, time.Second)
}

func twoInAcmeWith(t *testing.T, beat time.Duration, change ...func(*server)) (ana, bo *browser, acme, general string) {
	t.Helper()
	ana = newBrowserWithBeat(t, false, beat, change...)
	bo, acme, general = ana.andBoInAcme()
	return ana, bo, acme, general
}

// andBoInAcme is for a server that nobody has used yet. b becomes Ana.
func (b *browser) andBoInAcme() (bo *browser, acme, general string) {
	b.t.Helper()
	ana, t := b, b.t
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	acme = "/api/v1/workspaces/" + ana.createWorkspace("Acme")
	bo = ana.another()
	bo.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
	var list api.ChannelList
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", acme+"/channels", ""), "200 ")), &list); err != nil {
		t.Fatal(err)
	}
	return bo, acme, acme + "/channels/" + list.Channels[0].Id
}

func messageID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func newMessage(n int, text string) string {
	return fmt.Sprintf(`{"id":%q,"text":%q}`, messageID(n), text)
}

// describe turns an update into one short text.
func describe(update api.LiveUpdate) string {
	if update.MessageId == nil {
		return string(update.Kind)
	}
	text := "-"
	if update.Message != nil {
		text = update.Message.Text
	}
	return fmt.Sprintf("%s %s %s", update.Kind, strings.TrimLeft((*update.MessageId)[24:], "0"), text)
}

// livePage is an open page that gets live updates.
type livePage struct {
	t    *testing.T
	conn *websocket.Conn
}

func (b *browser) dial(workspace, after string) (*websocket.Conn, *http.Response, error) {
	address := b.address + workspace + "/live"
	if after != "" {
		address += "?after=" + after
	}
	return websocket.Dial(b.t.Context(), address, &websocket.DialOptions{HTTPClient: b.client, HTTPHeader: b.header})
}

func (b *browser) watch(workspace, after string) *livePage {
	b.t.Helper()
	conn, _, err := b.dial(workspace, after)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { conn.CloseNow() })
	return &livePage{b.t, conn}
}

func (p *livePage) read() (update api.LiveUpdate, err error) {
	ctx, cancel := context.WithTimeout(p.t.Context(), 10*time.Second)
	defer cancel()
	_, data, err := p.conn.Read(ctx)
	if err == nil {
		err = json.Unmarshal(data, &update)
	}
	return update, err
}

func (p *livePage) nextOfAnyKind() api.LiveUpdate {
	p.t.Helper()
	update, err := p.read()
	if err != nil {
		p.t.Fatal(err)
	}
	return update
}

// next skips the signs of life, but doesn't wait forever for something that never comes.
func (p *livePage) next() (update api.LiveUpdate) {
	p.t.Helper()
	for start := time.Now(); time.Since(start) < 10*time.Second; {
		if update = p.nextOfAnyKind(); update.Kind != api.Alive {
			return update
		}
	}
	p.t.Fatal("only signs of life came")
	return update
}

// untilClosed returns the code the server closed with, and what it sent before.
// The code is -1 if the connection stays open.
func (p *livePage) untilClosed() (code websocket.StatusCode, updates string) {
	for start := time.Now(); time.Since(start) < 5*time.Second; {
		update, err := p.read()
		if err != nil {
			return websocket.CloseStatus(err), updates
		}
		updates += describe(update) + " "
	}
	return -1, updates
}

// A browser can't add a header to a live connection, so the address says whose page it is.
func TestLiveUpdatesOnlyReachTheirOwnPage(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	people := ana.members(acme)
	dial := func(account string) (*websocket.Conn, *http.Response, error) {
		address := ana.address + acme + "/live?account=" + account
		return websocket.Dial(t.Context(), address, &websocket.DialOptions{HTTPClient: ana.client})
	}
	conn, reply, err := dial(people["Bo"].Id) // Bo's page, but the browser belongs to Ana now
	if err == nil {
		conn.CloseNow()
		t.Fatal("Bo's page listens as Ana")
	}
	if reply == nil || reply.StatusCode != 401 {
		t.Fatalf("reply %v, want 401", reply)
	}
	conn, _, err = dial(people["Ana"].Id)
	if err != nil {
		t.Fatal(err)
	}
	conn.CloseNow()
}
