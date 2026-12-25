package httpapi

import (
	"strings"
	"testing"
)

func TestSearchingForMessages(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, general := threeInAcme(t)
	people := ana.members(acme)
	secret, talk := bo.privateChannel(acme, "secret-plans"), bo.talkTo(acme, people["Cy"].Id)
	bo.expect("POST", general+"/messages", newMessage(1, "A treasure for all"), 201, "")
	bo.expect("POST", secret+"/messages", newMessage(2, "A treasure in the channel"), 201, "")
	bo.expect("POST", secret+"/messages/"+messageID(2)+"/replies", newMessage(3, "A treasure in a thread"), 201, "")
	bo.expect("POST", talk+"/messages", newMessage(4, "A treasure in the conversation"), 201, "")

	search := acme + "/search/messages"
	finds := func(who *browser, want ...int) {
		t.Helper()
		for _, query := range []string{`{"words":"treas"}`, `{"person":"` + people["Bo"].Id + `"}`, `{"from":"2020-01-01T00:00:00+01:00"}`} {
			got := who.read("POST", search, query)
			for n := 1; n <= 4; n++ {
				hoped := false
				for _, one := range want {
					hoped = hoped || one == n
				}
				if !strings.HasPrefix(got, "200 ") || strings.Contains(got, `"id":"`+messageID(n)+`"`) != hoped {
					t.Errorf("%s, message %d: %s", query, n, got)
				}
			}
		}
	}
	finds(bo, 1, 2, 3, 4)
	finds(cy, 1, 4)
	finds(ana, 1) // an owner

	bo.expect("POST", search, `{"words":"thread"}`, 200, `"channelId":"`+strings.TrimPrefix(secret, acme+"/channels/")+`"`)
	bo.expect("POST", search, `{"words":"thread"}`, 200, `"threadId":"`+messageID(2)+`"`)
	nothing := `{"earlier":false,"results":[]}`
	for _, query := range []string{
		`{}`, `{"words":""}`, `{"words":"nowhere"}`, `{"until":"2020-01-01T00:00:00Z"}`, `{"words":"treasure","before":1}`, `{"channel":"` + unknownID + `"}`,
		`{"channel":"` + strings.TrimPrefix(secret, acme+"/channels/") + `"}`, `{"channel":"` + strings.TrimPrefix(talk, acme+"/channels/") + `"}`,
	} {
		ana.expect("POST", search, query, 200, nothing)
	}
	for _, query := range []string{
		"", `{"words":"` + strings.Repeat("ä", 201) + `"}`, `{"person":"x"}`, `{"channel":"x"}`, `{"from":"yesterday"}`, `{"until":""}`, `{"before":-1}`, `{"before":"x"}`, `{"word":"x"}`,
	} {
		ana.expect("POST", search, query, 400, "invalid_request")
	}

	// A stranger, somebody who isn't signed in, and somebody who was removed.
	dee := ana.another()
	dee.expect("POST", search, `{"words":"treasure"}`, 401, "")
	dee.expect("POST", "/api/v1/accounts", `{"name":"Dee","email":"dee@example.com","password":"a few random words","invitation":"`+ana.invite("/api/v1/workspaces/"+ana.createWorkspace("Other")).Code+`"}`, 201, "")
	dee.expect("POST", search, `{"words":"treasure"}`, 404, "")
	ana.expect("DELETE", acme+"/members/"+people["Bo"].Id, "", 204, "")
	bo.expect("POST", search, `{"words":"treasure"}`, 404, "")
}

func TestSearchingForTickets(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, general := threeInAcme(t)
	people := ana.members(acme)
	secret := bo.privateChannel(acme, "secret-plans")
	id := func(channel string) string { return strings.TrimPrefix(channel, acme+"/channels/") }
	hidden := bo.createTicket(acme+"/projects/"+bo.createProject(acme, "SEC", id(secret)), `{"id":"`+newID()+`","title":"A treasure","description":"in the channel"}`)
	open := bo.createTicket(acme+"/projects/"+bo.createProject(acme, "ALL", id(general)), `{"id":"`+newID()+`","title":"A treasure for all"}`)

	search := acme + "/search/tickets"
	nothing := `{"earlier":false,"tickets":[]}`
	bo.expect("POST", search, `{"words":"treas"}`, 200, hidden.Id)
	bo.expect("POST", search, `{"words":"sec-1"}`, 200, `"description":"in the channel"`)
	for _, who := range []*browser{ana, cy} { // Ana is an owner
		for _, query := range []string{`{"words":"treas"}`, `{"person":"` + people["Bo"].Id + `"}`, `{"from":"2020-01-01T00:00:00Z"}`} {
			if got := who.read("POST", search, query); !strings.HasPrefix(got, "200 ") || !strings.Contains(got, open.Id) || strings.Contains(got, hidden.Id) {
				t.Errorf("%s: %s", query, got)
			}
		}
		for _, query := range []string{
			`{}`, `{"words":"SEC-1"}`, `{"words":"SEC-2"}`, `{"channel":"` + id(secret) + `"}`, `{"channel":"` + unknownID + `"}`,
			`{"words":"treasure","before":"` + hidden.Id + `"}`, `{"words":"treasure","before":"` + unknownID + `"}`,
		} {
			who.expect("POST", search, query, 200, nothing)
		}
	}
	for _, query := range []string{"", `{"words":"` + strings.Repeat("ä", 201) + `"}`, `{"person":"x"}`, `{"channel":"x"}`, `{"from":"x"}`, `{"words":"x","before":"x"}`, `{"word":"x"}`} {
		ana.expect("POST", search, query, 400, "invalid_request")
	}

	// A stranger, and somebody who was removed.
	dee := ana.another()
	dee.expect("POST", search, `{"words":"treasure"}`, 401, "")
	dee.expect("POST", "/api/v1/accounts", `{"name":"Dee","email":"dee@example.com","password":"a few random words","invitation":"`+ana.invite("/api/v1/workspaces/"+ana.createWorkspace("Other")).Code+`"}`, 201, "")
	dee.expect("POST", search, `{"words":"treasure"}`, 404, "")
	ana.expect("DELETE", acme+"/members/"+people["Bo"].Id, "", 204, "")
	bo.expect("POST", search, `{"words":"treasure"}`, 404, "")
}
