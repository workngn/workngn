package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"workbench/internal/api"
)

const boDetails = `"name":"Bo","email":"bo@example.com","password":"correct horse battery"`

func TestInvitationJourney(t *testing.T) {
	t.Parallel()
	ana := newBrowserWith(t, false) // sign-up is closed after the first person
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	acme := "/api/v1/workspaces/" + ana.createWorkspace("Acme")
	ana.expect("GET", acme+"/invitations", "", 200, `{"invitations":[]}`)
	link := ana.invite(acme)
	if list := ana.read("GET", acme+"/invitations", ""); !strings.Contains(list, link.Invitation.Id) || strings.Contains(list, link.Code) {
		t.Errorf("the list must show the link, but not its code: %s", list)
	}

	// Bo is new: a look at the link, then an account and membership in one step.
	bo := ana.another()
	bo.expect("POST", "/api/v1/invitations/look-up", `{"code":"`+link.Code+`"}`, 200, `{"invitedBy":"Ana","workspaceName":"Acme"}`)
	bo.expect("POST", "/api/v1/accounts", `{`+boDetails+`}`, 403, `"sign_up_closed"`)
	bo.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":""}`, 403, `"sign_up_closed"`)
	bo.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":"nope"}`, 404, `"invitation_ended"`)
	bo.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":"`+link.Code+`"}`, 201, `"name":"Bo"`)
	bo.expect("GET", "/api/v1/workspaces", "", 200, `"name":"Acme","role":"member"`)
	bo.expect("POST", acme+"/invitations", "", 403, `"owners_only"`)
	bo.expect("GET", acme+"/invitations", "", 403, `"owners_only"`)
	bo.expect("DELETE", acme+"/invitations/"+link.Invitation.Id, "", 403, `"owners_only"`)

	// Bo already has an account when Ana's second workspace invites him.
	second := "/api/v1/workspaces/" + ana.createWorkspace("Second")
	other := ana.invite(second)
	bo.expect("POST", "/api/v1/invitations/accept", `{"code":"`+other.Code+`"}`, 200, `"name":"Second","role":"member"`)

	ana.expect("POST", acme+"/invitations", `{"welcome":"`+strings.Repeat("a", 201)+`"}`, 400, `at most 200 characters`)
	var welcoming api.NewInvitation
	reply := ana.read("POST", acme+"/invitations", `{"welcome":"We plan the shop here."}`)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &welcoming); err != nil {
		t.Fatalf("%v: %s", err, reply)
	}
	ana.another().expect("POST", "/api/v1/invitations/look-up", `{"code":"`+welcoming.Code+`"}`, 200, `{"invitedBy":"Ana","welcome":"We plan the shop here.","workspaceName":"Acme"}`)

	ana.expect("DELETE", acme+"/invitations/"+link.Invitation.Id, "", 204, "")
	bo.expect("POST", "/api/v1/invitations/look-up", `{"code":"`+link.Code+`"}`, 404, `"invitation_ended"`)
	bo.expect("POST", "/api/v1/invitations/accept", `{"code":"`+link.Code+`"}`, 404, `"invitation_ended"`)
}

func TestARefusedSignUpLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	ana := newBrowserWith(t, false)
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	link := ana.invite("/api/v1/workspaces/" + ana.createWorkspace("Acme"))
	cy := ana.another()
	taken := strings.TrimSuffix(anaDetails, "}") + `,"invitation":"` + link.Code + `"}`
	cy.expect("POST", "/api/v1/accounts", taken, 409, `"email_taken"`)
	cy.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":"nope"}`, 404, "")
	var people, members int
	if err := ana.pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM members)").Scan(&people, &members); err != nil || people != 1 || members != 1 {
		t.Errorf("%d people and %d members, want 1 and 1 (%v)", people, members, err)
	}
}

func (b *browser) invite(workspace string) (link api.NewInvitation) {
	b.t.Helper()
	reply := b.read("POST", workspace+"/invitations", "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &link); err != nil || link.Code == "" {
		b.t.Fatalf("invite: %s", reply)
	}
	return link
}
