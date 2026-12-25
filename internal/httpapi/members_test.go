package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

func TestMembersJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	anaID, boID := people["Ana"].Id, people["Bo"].Id
	if len(people) != 2 || people["Ana"].Role != api.Owner || people["Bo"].Role != api.Member || people["Bo"].JoinedAt.IsZero() {
		t.Fatalf("%+v", people)
	}
	bo.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")

	bo.expect("GET", acme+"/members", "", 200, `"name":"Ana","role":"owner"`)
	bo.expect("PATCH", acme+"/members/"+boID, `{"role":"owner"}`, 403, `"owners_only"`)
	bo.expect("DELETE", acme+"/members/"+anaID, "", 403, `"owners_only"`)

	ana.expect("PATCH", acme+"/members/"+boID, `{"role":"admin"}`, 400, `"invalid_request"`)
	ana.expect("PATCH", acme+"/members/"+boID, `{}`, 400, `"invalid_request"`)
	ana.expect("PATCH", acme+"/members/"+unknownID, `{"role":"owner"}`, 404, `"not_found"`)
	ana.expect("PATCH", acme+"/members/"+anaID, `{"role":"member"}`, 409, `"last_owner"`)
	ana.expect("DELETE", acme+"/members/"+anaID, "", 409, `"last_owner"`)

	ana.expect("PATCH", acme+"/members/"+boID, `{"role":"owner"}`, 200, `"name":"Bo","role":"owner"`)
	bo.expect("GET", acme+"/invitations", "", 200, "") // an owner's request, at once
	ana.expect("PATCH", acme+"/members/"+boID, `{"role":"member"}`, 200, `"role":"member"`)
	bo.expect("GET", acme+"/invitations", "", 403, "")

	ana.expect("DELETE", acme+"/members/"+boID, "", 204, "")
	ana.expect("DELETE", acme+"/members/"+boID, "", 204, "")
	ana.expect("GET", general+"/messages", "", 200, `"name":"Bo"`) // the message stays, with its name
	ana.expect("PATCH", acme+"/members/"+boID, `{"role":"owner"}`, 404, `"not_found"`)
	bo.expect("GET", "/api/v1/workspaces", "", 200, `{"workspaces":[]}`)
}

// A member leaves, with a page open, a computer and an agent. Nobody has to help.
func TestAMemberLeaves(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	boID := ana.members(acme)["Bo"].Id
	agent := bo.newAgent(acme, "Bo's agent", bo.connected(acme).id)
	page := bo.watch(acme, "")
	page.next()

	bo.expect("DELETE", acme+"/members/"+boID, "", 204, "")
	if code, _ := page.untilClosed(); code != closeNoAccess {
		t.Errorf("the open page closed with %d", code)
	}
	bo.expect("GET", acme+"/members", "", 404, `"not_found"`)
	bo.expect("GET", "/api/v1/workspaces", "", 200, `{"workspaces":[]}`)
	if _, there := ana.members(acme)["Bo"]; there {
		t.Error("Bo is still in the list")
	}
	var archived, disconnected bool
	if err := ana.pool.QueryRow(t.Context(), `
		SELECT a.archived_at IS NOT NULL, c.disconnected_at IS NOT NULL
		FROM agents AS a JOIN computers AS c ON c.id = a.computer_id WHERE a.id = $1`, agent.Id).Scan(&archived, &disconnected); err != nil || !archived || !disconnected {
		t.Errorf("the agent is archived: %v, the computer is disconnected: %v (%v)", archived, disconnected, err)
	}
}

// Someone who was removed must not even learn that the workspace still exists.
func TestRemovedPeopleAreOutsiders(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
	tried := 0
	for _, request := range everyRequest() {
		method, path, _ := strings.Cut(request, " ")
		rest, inside := strings.CutPrefix(path, "/api/v1/workspaces/{workspaceId}")
		if !inside {
			continue
		}
		tried++
		hidden := bo.read(method, acme+rest, "{}")
		missing := bo.read(method, "/api/v1/workspaces/"+unknownID+rest, "{}")
		if !strings.HasPrefix(hidden, "404 ") || hidden != missing {
			t.Errorf("%s: %q, for a missing workspace: %q", request, hidden, missing)
		}
	}
	if tried == 0 {
		t.Fatal("no request was tried")
	}
}

// Bo joined with this link. After the removal, it must not make him another account.
func TestAnOldLinkMakesNoNewAccount(t *testing.T) {
	t.Parallel()
	ana := newBrowserWith(t, false)
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	acme := "/api/v1/workspaces/" + ana.createWorkspace("Acme")
	link := `,"invitation":"` + ana.invite(acme).Code + `"}`
	ana.another().expect("POST", "/api/v1/accounts", `{`+boDetails+link, 201, "")
	ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
	again := ana.another()
	again.expect("POST", "/api/v1/accounts", `{`+strings.Replace(boDetails, "bo@", "bob@", 1)+link, 404, `"invitation_ended"`)
	again.expect("GET", acme+"/channels", "", 401, "")
	fresh := `,"invitation":"` + ana.invite(acme).Code + `"}`
	again.expect("POST", "/api/v1/accounts", `{`+strings.Replace(boDetails, "bo@", "bob@", 1)+fresh, 201, "")
}

// Nothing else happens in the workspace, and the regular look at each connection is an hour
// away. So only the removal itself can end the connection.
func TestRemovalEndsAQuietConnection(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Hour)
	id := ana.members(acme)["Bo"].Id
	bos, anas := bo.watch(acme, ""), ana.watch(acme, "")
	bos.next()
	anas.next()
	start := time.Now()
	ana.expect("DELETE", acme+"/members/"+id, "", 204, "")
	if code, updates := bos.untilClosed(); code != closeNoAccess || updates != "" {
		t.Errorf("closed with %d after %q", code, updates)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("it took %v", took)
	}
	if got := anas.next(); got.Kind != api.MembersChanged {
		t.Errorf("Ana's page got %+v", got)
	}
	if _, _, err := bo.dial(acme, ""); err == nil {
		t.Error("Bo could connect again")
	}
}

// A removal always counts as two changes, and the first is only for the removed person. If that
// depended on private channels, the numbers would tell everyone who was in one.
func TestMemberChangesReachOpenPages(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Hour)
	id := ana.members(acme)["Bo"].Id
	link := ana.invite(acme).Code
	bos := bo.watch(acme, "")
	number := bos.next().Number
	cy := ana.another()
	for _, step := range []struct {
		name    string
		numbers int64 // how many changes it counts as
		do      func()
	}{
		{"Bo becomes an owner", 1, func() { ana.expect("PATCH", acme+"/members/"+id, `{"role":"owner"}`, 200, "") }},
		{"Cy joins with a new account", 1, func() {
			cy.expect("POST", "/api/v1/accounts", `{"name":"Cy","email":"cy@example.com","password":"correct horse battery","invitation":"`+link+`"}`, 201, "")
		}},
		{"Cy is removed", 1 + 2, func() { ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Cy"].Id, "", 204, "") }},
		{"Cy comes back", 1, func() {
			cy.expect("POST", "/api/v1/invitations/accept", `{"code":"`+ana.invite(acme).Code+`"}`, 200, "")
		}},
	} {
		step.do()
		got := bos.next()
		if got.Kind == api.MessageSent { // "Cy joined", after the change before. It has a number too
			got = bos.next()
		}
		if got.Kind != api.MembersChanged || got.Number != number+step.numbers {
			t.Fatalf("%s: %+v, want number %d", step.name, got, number+step.numbers)
		}
		number = got.Number
	}
}

// Changes to members and many messages at once: nothing may wait forever or fail.
func TestMembersChangeDuringAConversation(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	id := ana.members(acme)["Bo"].Id
	results := make(chan error, 2)
	go func() {
		var all error
		for n := range 60 {
			reply, err := bo.try("POST", general+"/messages", newMessage(n, "x"))
			if err == nil && !strings.HasPrefix(reply, "201 ") {
				err = errors.New(reply)
			}
			all = errors.Join(all, err)
		}
		results <- all
	}()
	go func() {
		var all error
		for n := range 60 {
			role := []api.Role{api.Owner, api.Member}[n%2]
			reply, err := ana.try("PATCH", acme+"/members/"+id, fmt.Sprintf(`{"role":%q}`, role))
			if err == nil && !strings.HasPrefix(reply, "200 ") {
				err = errors.New(reply)
			}
			all = errors.Join(all, err)
		}
		results <- all
	}()
	if err := errors.Join(<-results, <-results); err != nil {
		t.Fatal(err)
	}
}

// members returns the members by name.
func (b *browser) members(workspace string) map[string]api.Person {
	b.t.Helper()
	var list api.MemberList
	if err := json.Unmarshal([]byte(strings.TrimPrefix(b.read("GET", workspace+"/members", ""), "200 ")), &list); err != nil {
		b.t.Fatal(err)
	}
	people := map[string]api.Person{}
	for _, person := range list.Members {
		people[person.Name] = person
	}
	return people
}
