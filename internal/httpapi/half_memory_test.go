package httpapi

import (
	"strings"
	"testing"
)

func TestHalfMemory(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, general := threeInAcme(t)
	people := ana.members(acme)
	shop := ana.privateChannel(acme, "shop")
	ana.expect("PUT", shop+"/members/"+people["Bo"].Id, "", 204, "")
	ana.expect("POST", shop+"/messages", newMessage(1, "How many days?"), 201, "")
	replies := shop + "/messages/" + messageID(1) + "/replies"
	bo.expect("POST", replies, newMessage(2, "Refund window"), 201, "")
	ana.expect("POST", replies, newMessage(3, "ok, then 14"), 201, "")
	bo.expect("POST", general+"/messages", newMessage(4, "Refund status"), 201, "")

	query := `{"words":"refund","person":"` + people["Bo"].Id + `","channel":"` + strings.TrimPrefix(shop, acme+"/channels/") + `","from":"2020-01-01T00:00:00Z","until":"2099-01-01T00:00:00Z"}`
	got := ana.read("POST", acme+"/search/messages", query)
	if !strings.HasPrefix(got, "200 ") || !strings.Contains(got, messageID(2)) || strings.Contains(got, messageID(4)) {
		t.Fatal(got)
	}
	ana.expect("GET", replies, "", 200, "ok, then 14")
	bo.expect("POST", acme+"/linked", linked([]string{messageID(3)}), 200, messageID(1))
	cy.expect("POST", acme+"/search/messages", query, 200, `{"earlier":false,"results":[]}`)
	cy.expect("GET", replies, "", 404, "")
	cy.expect("POST", acme+"/linked", linked([]string{messageID(3)}), 200, `{"messages":[],"tickets":[]}`)
}
