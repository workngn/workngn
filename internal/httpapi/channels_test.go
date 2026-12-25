package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

func TestChannelJourney(t *testing.T) {
	t.Parallel()
	ana := newBrowserWith(t, false)
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	acme := "/api/v1/workspaces/" + ana.createWorkspace("Acme")
	bo := ana.another()
	bo.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":"`+ana.invite(acme).Code+`"}`, 201, "")

	var list api.ChannelList
	reply := bo.read("GET", acme+"/channels", "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &list); err != nil || len(list.Channels) != 1 || !list.Channels[0].General || !list.Channels[0].Joined {
		t.Fatalf("a new member should be in #general: %s", reply)
	}
	general := acme + "/channels/" + list.Channels[0].Id
	bo.expect("DELETE", general+"/membership", "", 409, `"general_channel"`)
	bo.expect("PUT", general+"/archive", "", 409, `"general_channel"`)

	// Any member can create and change channels, not only owners.
	reply = bo.read("POST", acme+"/channels", `{"name":"Web App"}`)
	var created api.Channel
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &created); err != nil || created.Name != "web-app" {
		t.Fatal(reply)
	}
	app := acme + "/channels/" + created.Id
	bo.expect("POST", acme+"/channels", `{"name":"web-app"}`, 409, `"name_taken"`)
	bo.expect("POST", acme+"/channels", `{"name":"a/b"}`, 400, `"invalid_request"`)
	ana.expect("GET", acme+"/channels", "", 200, `"joined":false,"name":"web-app"`)
	ana.expect("PUT", app+"/membership", "", 200, `"joined":true`)
	ana.expect("PUT", app+"/notify", `{"notify":"muted"}`, 200, `"notify":"muted"`)
	ana.expect("PUT", app+"/notify", `{"notify":"loud"}`, 400, `"invalid_request"`)
	bo.expect("GET", acme+"/channels", "", 200, `"name":"web-app","notify":"mentions"`) // her choice is her own
	ana.expect("PATCH", app, `{"name":"app"}`, 200, `"name":"app"`)
	ana.expect("PATCH", app, `{"name":"web","nameFrom":"older"}`, 409, `"changed_meanwhile"`)
	ana.expect("PUT", app+"/archive", "", 200, `"archived":true`)
	bo.expect("PATCH", app, `{"name":"web"}`, 409, `"channel_archived"`)
	bo.expect("DELETE", app+"/archive", "", 200, `"archived":false`)
	bo.expect("DELETE", app+"/membership", "", 200, `"joined":false`)
	bo.expect("PATCH", acme+"/channels/"+unknownID, `{"name":"x"}`, 404, `"not_found"`)
}

// Something happens in a channel that Bo can't see, and nothing else. His page must move on, or the
// connection would look at the same changes again and again, and never say that it's alive.
func TestHiddenChangesAreLeftBehind(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	hidden := ana.privateChannel(acme, "secret-plans")
	page := bo.watch(acme, "")
	seen := page.next().Number
	ana.expect("POST", hidden+"/messages", newMessage(1, "secret"), 201, "")
	// The first sign of life may have been on its way before the message.
	var got api.LiveUpdate
	for range 2 {
		if got = page.nextOfAnyKind(); got.Kind != api.Alive {
			t.Fatalf("%+v, want a sign of life", got)
		}
	}
	if got.Number != seen+1 {
		t.Errorf("the page is at number %d, want %d", got.Number, seen+1)
	}
}

// Bo's page is reading a live update. In the middle of that, he loses sight of #app, and Ana changes
// her text. His page may get the old text, but never the new one.
func TestLosingSightDuringALiveUpdate(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	var app api.Channel
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("POST", acme+"/channels", `{"name":"app"}`), "201 ")), &app); err != nil {
		t.Fatal(err)
	}
	inApp := acme + "/channels/" + app.Id
	bo.expect("PUT", inApp+"/membership", "", 200, "")
	// Only the people in a channel can see it. For Bo, the rule waits while the test holds a lock,
	// but not when a change asks it, which has a transaction ID by then.
	if _, err := ana.pool.Exec(t.Context(), `CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid)
		RETURNS TABLE (channel_id uuid) LANGUAGE plpgsql STABLE AS $$ BEGIN
		IF pg_current_xact_id_if_assigned() IS NULL AND EXISTS (SELECT 1 FROM users WHERE id = $2 AND name = 'Bo') THEN PERFORM pg_advisory_xact_lock_shared(1); END IF;
		RETURN QUERY SELECT m.channel_id FROM channel_members AS m WHERE m.workspace_id = $1 AND m.user_id = $2;
		END $$`); err != nil {
		t.Fatal(err)
	}
	page := bo.watch(acme, "")
	page.next()
	holding, err := ana.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Rollback(t.Context())
	if _, err := holding.Exec(t.Context(), "SELECT pg_advisory_xact_lock(1)"); err != nil {
		t.Fatal(err)
	}
	ana.expect("POST", inApp+"/messages", newMessage(1, "old"), 201, "")
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		if err := ana.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event = 'advisory')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ana.pool.Exec(t.Context(), "DELETE FROM channel_members USING users WHERE users.id = user_id AND users.name = 'Bo' AND channel_id = $1", app.Id); err != nil {
		t.Fatal(err)
	}
	ana.expect("PATCH", inApp+"/messages/"+messageID(1), `{"text":"secret"}`, 200, "")
	if err := holding.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	ana.expect("POST", general+"/messages", newMessage(2, "for all"), 201, "")
	for _, want := range []string{"message_sent 1 old", "message_sent 2 for all"} {
		if got := describe(page.next()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

// What Bo wants to hear about is his own business. His pages load the channels again, and nobody else's do.
func TestAChoiceIsLiveOnlyForItsOwner(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	anas, bos := ana.watch(acme, ""), bo.watch(acme, "")
	anas.next()
	bos.next()
	bo.expect("PUT", general+"/notify", `{"notify":"all"}`, 200, `"notify":"all"`)
	if got := describe(bos.next()); got != "channels_changed" {
		t.Errorf("Bo's page gets %q", got)
	}
	ana.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	if got := describe(anas.next()); got != "message_sent 1 Hi" {
		t.Errorf("Ana's page gets %q before the message", got)
	}
}
