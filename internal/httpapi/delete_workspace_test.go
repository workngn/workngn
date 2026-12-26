package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

const deleteAcme = `{"name":"Acme","password":"correct horse battery"}`

// Ana deletes a workspace that is in use: pages are open, computers are online, and it has keys.
func TestADeletedWorkspaceIsClosedAtOnce(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Minute) // no beat could help
	id := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	bo.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	anas, bos := ana.connected(acme), bo.connected(acme)
	ana.newAgent(acme, "Helper", anas.id)
	link := ana.invite(acme)
	waiting := bo.newComputer() // Bo has entered its code, and it hasn't answered yet
	bo.claim(acme, waiting.start().Code)
	for _, sql := range []string{
		"INSERT INTO agent_secrets (workspace_id, agent_id, computer_id, name, website, sealed) SELECT workspace_id, id, computer_id, 'NPM_TOKEN', 'example.com', 'x' FROM agents",
		"INSERT INTO ai_services (workspace_id, company, sealed_key, added_by) SELECT workspace_id, 'anthropic', 'x', user_id FROM members WHERE role = 'owner'",
		"INSERT INTO connected_tools (workspace_id, name, address, has_key, sealed_key, added_by) SELECT workspace_id, 'Notes', 'https://example.com', true, 'x', user_id FROM members WHERE role = 'owner'",
	} {
		if _, err := ana.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	pages := []*livePage{ana.watch(acme, ""), bo.watch(acme, "")}
	open := []*runnerConn{anas.online(hello), bos.online(hello)}

	start := time.Now()
	ana.expect("POST", acme+"/deletion", deleteAcme, 204, "")
	for _, page := range pages {
		if code, _ := page.untilClosed(); code != closeNoAccess {
			t.Errorf("an open page closed with %d", code)
		}
	}
	for _, computer := range open {
		computer.expectClosed(closeDisconnected)
	}
	if took := time.Since(start); took > 3*time.Second { // hashing the password takes a while
		t.Errorf("it took %v", took)
	}

	// Every request looks as if the workspace had never been there, also for its owner.
	for _, request := range everyRequest() {
		method, path, _ := strings.Cut(request, " ")
		rest, inside := strings.CutPrefix(path, "/api/v1/workspaces/{workspaceId}")
		if !inside {
			continue
		}
		hidden := ana.read(method, acme+rest, "{}")
		if missing := ana.read(method, "/api/v1/workspaces/"+unknownID+rest, "{}"); !strings.HasPrefix(hidden, "404 ") || hidden != missing {
			t.Errorf("%s: %q, for a missing workspace: %q", request, hidden, missing)
		}
	}
	bos.expect("GET", "/api/v1/runner/projects", "", 403, `"computer_disconnected"`)
	waiting.expect("POST", "/api/v1/runner/pairing/answer", `{"connect":true}`, 404, "")
	bo.another().expect("POST", "/api/v1/invitations/look-up", `{"code":"`+link.Code+`"}`, 404, `"invitation_ended"`)
	var keys int
	if err := ana.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM agent_secrets) + (SELECT count(*) FROM ai_services)
		+ (SELECT count(*) FROM connected_tools) + (SELECT count(*) FROM invitations)`).Scan(&keys); err != nil || keys != 0 {
		t.Errorf("%d keys and links are left (%v)", keys, err)
	}

	back := "/api/v1/deleted-workspaces"
	var list api.DeletedWorkspaceList
	if err := json.Unmarshal([]byte(strings.TrimPrefix(bo.read("GET", back, ""), "200 ")), &list); err != nil || len(list.Workspaces) != 1 ||
		list.Workspaces[0].Id != id || list.Workspaces[0].DeletedBy != "Ana" || list.Workspaces[0].MayRestore {
		t.Errorf("Bo sees %+v (%v)", list, err)
	}
	bo.expect("POST", back+"/"+id+"/restore", "", 403, `"owners_only"`)
	ana.expect("POST", back+"/"+unknownID+"/restore", "", 404, `"not_found"`)
	ana.expect("POST", back+"/"+id+"/restore", "", 200, `"name":"Acme","role":"owner"`)
	ana.expect("POST", back+"/"+id+"/restore", "", 404, `"not_found"`)
	bo.expect("GET", general+"/messages", "", 200, `"Hi"`)
	bo.expect("GET", back, "", 200, `{"workspaces":[]}`)
	bos.expect("GET", "/api/v1/runner/projects", "", 403, `"computer_disconnected"`) // it has to be connected again
	bo.connected(acme)
}

func TestDeletingNeedsTheNameAndThePassword(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	bo.expect("POST", acme+"/deletion", deleteAcme, 403, `"owners_only"`)
	ana.expect("POST", acme+"/deletion", `{"name":"Other","password":"correct horse battery"}`, 409, `"changed_meanwhile"`)
	ana.expect("POST", acme+"/deletion", `{"name":"Acme"}`, 403, `"wrong_credentials"`)
	for range 4 {
		ana.expect("POST", acme+"/deletion", `{"name":"Acme","password":"wrong"}`, 403, `"wrong_credentials"`)
	}
	// Guessing has to wait, even with the right one. But she can still sign in.
	ana.expect("POST", acme+"/deletion", deleteAcme, 429, `"too_many_attempts"`)
	ana.another().expect("POST", "/api/v1/session", anaSignIn, 200, "")
	ana.expect("GET", acme+"/members", "", 200, `"Bo"`)
}

// Whoever has only a name has no password to type. As soon as they have one, it's needed.
func TestDeletingWithoutAPassword(t *testing.T) {
	t.Parallel()
	app := startedByTheApp(t)
	app.openInApp("Ana")
	create := func(name string) string { return "/api/v1/workspaces/" + app.createWorkspace(name) + "/deletion" }
	first, second := create("First"), create("Second")
	app.expect("POST", first, `{"name":"Second"}`, 409, `"changed_meanwhile"`)
	app.expect("POST", first, `{"name":"First"}`, 204, "")
	app.another().expect("POST", second, `{"name":"Second"}`, 401, `"not_signed_in"`)

	app.expect("POST", addPassword, anaSignIn, 200, "")
	app.expect("POST", second, `{"name":"Second"}`, 403, `"wrong_credentials"`)
	app.expect("POST", second, `{"name":"Second","password":""}`, 403, `"wrong_credentials"`)
	app.expect("POST", second, `{"name":"Second","password":"correct horse battery"}`, 204, "")
}
