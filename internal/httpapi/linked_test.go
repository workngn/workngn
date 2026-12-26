package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
)

// linked is the body that asks for these messages and tickets.
func linked(messages []string, tickets ...string) string {
	body, _ := json.Marshal(api.LinkedIds{Messages: append([]string{}, messages...), Tickets: append([]string{}, tickets...)})
	return string(body)
}

// Whoever can see a channel learns where its messages are, and nothing else about them. For everybody else
// the answer is the same as for IDs that don't exist.
func TestLinkedMessagesAndTickets(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, general := threeInAcme(t)
	people := ana.members(acme)
	generalID := strings.TrimPrefix(general, acme+"/channels/")
	const nothing = `{"messages":[],"tickets":[]}`

	bo.expect("POST", general+"/messages", newMessage(1, "a text"), 201, "")
	bo.expect("POST", general+"/messages/"+messageID(1)+"/replies", newMessage(2, "a reply"), 201, "")
	bo.expect("POST", general+"/messages", newMessage(3, "a mistake"), 201, "")
	bo.expect("DELETE", general+"/messages/"+messageID(3), "", 204, "")
	first := `{"channelId":"` + generalID + `","id":"` + messageID(1) + `"}`
	reply := `{"channelId":"` + generalID + `","id":"` + messageID(2) + `","threadId":"` + messageID(1) + `"}`
	deleted := `{"channelId":"` + generalID + `","deleted":true,"id":"` + messageID(3) + `"}`
	for n, want := range map[int]string{1: first, 2: reply, 3: deleted} {
		cy.expect("POST", acme+"/linked", linked([]string{messageID(n), unknownID, "no ID", ""}), 200, `{"messages":[`+want+`],"tickets":[]}`)
	}

	// A private channel with a ticket, and a conversation.
	secret := ana.privateChannel(acme, "secret")
	secretID := strings.TrimPrefix(secret, acme+"/channels/")
	ana.expect("PUT", secret+"/members/"+people["Bo"].Id, "", 204, "")
	ana.expect("POST", secret+"/messages", newMessage(4, "hidden"), 201, "")
	ana.expect("POST", secret+"/messages", newMessage(5, "hidden"), 201, "")
	ana.expect("DELETE", secret+"/messages/"+messageID(5), "", 204, "")
	ticket := ana.createTicket(acme+"/projects/"+ana.createProject(acme, "SEC", secretID), `{"id":"`+newID()+`","title":"a plan"}`)
	ana.expect("POST", ana.talkTo(acme, people["Bo"].Id)+"/messages", newMessage(6, "hidden"), 201, "")
	hidden := linked([]string{messageID(4), messageID(5), messageID(6)}, ticket.Id)
	see := func(b *browser) (ids []string) {
		t.Helper()
		var got api.Linked
		if err := json.Unmarshal([]byte(strings.TrimPrefix(b.read("POST", acme+"/linked", hidden), "200 ")), &got); err != nil {
			t.Fatal(err)
		}
		for _, one := range got.Messages {
			ids = append(ids, one.Id)
		}
		for _, one := range got.Tickets {
			ids = append(ids, one.Id)
		}
		slices.Sort(ids)
		return ids
	}
	everything := []string{messageID(4), messageID(5), messageID(6), ticket.Id}
	slices.Sort(everything)
	if got := see(bo); !slices.Equal(got, everything) {
		t.Errorf("Bo sees %v, want %v", got, everything)
	}
	bo.expect("POST", acme+"/linked", hidden, 200, `"title":"a plan"`)
	cy.expect("POST", acme+"/linked", hidden, 200, nothing)
	cy.expect("POST", acme+"/linked", linked([]string{unknownID}, unknownID), 200, nothing)

	// Bo loses the channel, but not the conversation.
	ana.expect("DELETE", secret+"/members/"+people["Bo"].Id, "", 204, "")
	if got := see(bo); !slices.Equal(got, []string{messageID(6)}) {
		t.Errorf("after losing the channel, Bo sees %v", got)
	}

	// Another workspace knows nothing of them, also for somebody who sees them all.
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	ana.expect("POST", other+"/linked", hidden, 200, nothing)

	// Whoever left the workspace gets the answer for one that doesn't exist.
	ana.expect("DELETE", acme+"/members/"+people["Bo"].Id, "", 204, "")
	if got, missing := bo.read("POST", acme+"/linked", hidden), bo.read("POST", "/api/v1/workspaces/"+unknownID+"/linked", hidden); got != missing || !strings.HasPrefix(got, "404 ") {
		t.Errorf("%s, but for a workspace that doesn't exist: %s", got, missing)
	}

	// Both lists count together.
	fifty := slices.Repeat([]string{unknownID}, 50)
	ana.expect("POST", acme+"/linked", linked(fifty, fifty...), 200, nothing)
	ana.expect("POST", acme+"/linked", linked(append(fifty, messageID(1)), fifty...), 400, `"invalid_request"`)
}
