package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/api"
	"workbench/internal/messages"
)

// unreadNow waits until the page hears a state with this many unread places, and skips everything before it.
func (p *livePage) unreadNow(want int) []api.UnreadPlace {
	p.t.Helper()
	for range 50 {
		update := p.next()
		if update.Kind != api.OwnState {
			continue
		}
		data, _ := json.Marshal(update.State)
		var state api.PersonState
		if err := json.Unmarshal(data, &state); err != nil || state.Unread == nil {
			p.t.Fatalf("%s %v", data, err)
		}
		if len(state.Unread) == want {
			return state.Unread
		}
	}
	p.t.Fatalf("no state with %d unread places came", want)
	return nil
}

func TestUnreadMarksAreLive(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	LoadOwnState(ana.log, ana.pool)
	ana.expect("POST", general+"/messages", newMessage(1, "one"), 201, "")
	laptop, phone, anas := bo.watch(acme, ""), bo.watch(acme, ""), ana.watch(acme, "")
	anas.unreadNow(0)
	for _, page := range []*livePage{laptop, phone} {
		place := page.unreadNow(1)[0]
		if !strings.HasSuffix(general, place.ChannelId) || place.ThreadId != nil || place.First != place.Newest || place.ReadTo >= place.First {
			t.Errorf("%+v", place)
		}
	}

	// He reads on one device, and both know it. It's Bo's own business, so Ana hears nothing.
	newest := func() int64 {
		var number int64
		if err := ana.pool.QueryRow(t.Context(), "SELECT max(number) FROM messages").Scan(&number); err != nil {
			t.Fatal(err)
		}
		return number
	}
	read := func(place string) {
		t.Helper()
		bo.expect("PUT", place+"/read", fmt.Sprintf(`{"upTo":%d}`, newest()), 204, "")
	}
	read(general)
	laptop.unreadNow(0)
	phone.unreadNow(0)

	// Everything else that changes what is unread reaches him too.
	first := general + "/messages/" + messageID(1)
	bo.expect("POST", first+"/replies", newMessage(2, "two"), 201, "")
	if place := anas.unreadNow(1)[0]; place.ThreadId == nil || *place.ThreadId != messageID(1) {
		t.Errorf("%+v", place)
	}
	ana.expect("POST", first+"/replies", newMessage(3, "three"), 201, "")
	phone.unreadNow(1)
	read(first)
	phone.unreadNow(0)
	ana.expect("POST", first+"/replies", newMessage(4, "four"), 201, "")
	phone.unreadNow(1)
	ana.expect("DELETE", general+"/messages/"+messageID(4), "", 204, "")
	phone.unreadNow(0)
	ana.expect("POST", first+"/replies", newMessage(5, "five"), 201, "")
	phone.unreadNow(1)
	bo.expect("DELETE", first+"/following", "", 204, "")
	phone.unreadNow(0)

	ana.expect("POST", general+"/messages", newMessage(7, "seven"), 201, "")
	phone.unreadNow(1)
	ana.expect("DELETE", general+"/messages/"+messageID(7), "", 204, "")
	phone.unreadNow(0)
	workspaceID, channelID := strings.TrimPrefix(acme, "/api/v1/workspaces/"), strings.TrimPrefix(general, acme+"/channels/")
	err := ana.log.Save(t.Context(), workspaceID, func(tx pgx.Tx) error {
		place, err := messages.LockPlace(t.Context(), tx, workspaceID, channelID, ana.members(acme)["Ana"].Id, "")
		if err != nil {
			return err
		}
		_, err = place.PostNotice(t.Context(), "Ana created APP-12")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	phone.unreadNow(1)
	read(general)
	phone.unreadNow(0)

	var app api.Channel
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("POST", acme+"/channels", `{"name":"app"}`), "201 ")), &app); err != nil {
		t.Fatal(err)
	}
	inApp := acme + "/channels/" + app.Id
	bo.expect("PUT", inApp+"/membership", "", 200, "")
	ana.expect("POST", inApp+"/messages", newMessage(6, "six"), 201, "")
	phone.unreadNow(1)
	ana.expect("PUT", inApp+"/archive", "", 200, "")
	phone.unreadNow(0)
	ana.expect("DELETE", inApp+"/archive", "", 200, "")
	phone.unreadNow(1)
	bo.expect("DELETE", inApp+"/membership", "", 200, "")
	phone.unreadNow(0)
}

func TestMarksThatMakeNoSense(t *testing.T) {
	t.Parallel()
	ana, _, _, general := twoInAcme(t)
	ana.expect("POST", general+"/messages", newMessage(1, "one"), 201, "")
	for _, body := range []string{`{"upTo":0}`, `{"upTo":-1}`, `{}`, `{"upTo":"x"}`, ``} {
		ana.expect("PUT", general+"/read", body, 400, "")
		ana.expect("PUT", general+"/messages/"+messageID(1)+"/read", body, 400, "")
	}
	ana.expect("PUT", general+"/messages/"+unknownID+"/read", `{"upTo":1}`, 404, "")
}
