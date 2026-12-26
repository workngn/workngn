package httpapi

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/events"
	"workbench/internal/runs"
	ticketsPackage "workbench/internal/tickets"
	"workbench/internal/workspaces"
)

const (
	deletion = "/api/v1/me/deletion"
	boSignIn = `{"email":"bo@example.com","password":"correct horse battery"}`
)

func goodbye(alone ...string) string {
	list, _ := json.Marshal(append([]string{}, alone...))
	return `{"password":"correct horse battery","workspaces":` + string(list) + `}`
}

// Bo deletes his account while he is signed in twice, his computer is online and agents work for him.
func TestADeletedAccount(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Minute) // no beat could help
	id := bo.members(acme)["Bo"].Id
	bo.expect("PUT", "/api/v1/me/name", `{"name":"Robert"}`, 200, "") // notices still have the first one
	bo.expect("PUT", "/api/v1/me/name", `{"name":"Bo"}`, 200, "")
	bo.expect("PUT", "/api/v1/me/name", `{"name":"Bobby"}`, 200, "")
	bo.expect("POST", general+"/messages", newMessage(1, "The plan is ready"), 201, "")
	ana.expect("POST", general+"/messages", newMessage(2, "Thanks <@person:"+id+">"), 201, "")
	talk := bo.talkTo(acme, ana.members(acme)["Ana"].Id)
	bo.expect("POST", talk+"/messages", newMessage(3, "Only for you"), 201, "")
	team := ana.privateChannel(acme, "team")
	ana.expect("PUT", team+"/members/"+id, "", 204, "")
	bo.expect("PUT", general+"/notify", `{"notify":"all"}`, 200, "")
	own := bo.createWorkspace("Own notes")

	bos, anas := bo.connected(acme), ana.connected(acme)
	helper, claude := bo.newAgent(acme, "Helper", bos.id), ana.newAgent(acme, "Claude", anas.id)
	ana.expect("PUT", acme+"/agents/"+claude.Id+"/users/"+id, "", 200, "")
	bo.expect("PUT", acme+"/agents/"+claude.Id+"/default", "", 204, "")
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	bos.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	var tickets []string
	for _, agent := range []string{helper.Id, claude.Id} { // his own, and one that Ana shares with him
		ticket := bo.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
		bo.expect("PATCH", acme+"/tickets/"+ticket, `{"agentId":"`+agent+`"}`, 200, "")
		bo.expect("PATCH", acme+"/tickets/"+ticket, `{"status":"todo"`+bo.yes(acme+"/tickets/"+ticket)+`}`, 200, "")
		tickets = append(tickets, acme+"/tickets/"+ticket)
	}
	bo.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Mine","assigneeId":"`+id+`"}`)
	for _, sql := range []string{
		"INSERT INTO agent_secrets (workspace_id, agent_id, computer_id, name, website, sealed) SELECT workspace_id, id, computer_id, 'NPM_TOKEN', 'example.com', 'x' FROM agents WHERE name = 'Helper'",
		"INSERT INTO run_questions (workspace_id, run_id, number, text, asked_at) SELECT workspace_id, id, 1, 'Which?', now() FROM runs",
		"INSERT INTO run_parts (workspace_id, run_id, number, kind, author, chosen_by, text, original, question, sent_at) SELECT workspace_id, id, 99, 'answer', 'Bo', 'Bo', 'This', 'x', 1, now() FROM runs",
	} {
		ana.exec(sql)
	}
	phone := bo.another()
	phone.expect("POST", "/api/v1/session", boSignIn, 200, "")
	ana.exec("INSERT INTO sign_in_attempts (key, attempts) VALUES ('reset-email:bo@example.com', 1)") // he asked for it by email
	if _, _, err := ana.people.CreateReset(t.Context(), "bo@example.com"); err != nil {               // a link that he never used
		t.Fatal(err)
	}

	bo.expect("GET", deletion, "", 200, `{"alone":[{"id":"`+own+`","name":"Own notes"}],"onlyOwner":[]}`)
	page, online := ana.watch(acme, ""), bos.online(hello)
	bo.expect("POST", deletion, goodbye(own), 204, "")
	online.expectClosed(closeDisconnected)
	page.nextOfAnyKind()

	// Nothing of his opens any more, and his address is free for somebody new.
	for _, browser := range []*browser{bo, phone} {
		browser.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	}
	bos.expect("GET", "/api/v1/runner/projects", "", 403, `"computer_disconnected"`)
	ana.expect("GET", acme+"/members", "", 200, `"Ana"`)

	// What he wrote stays with the others.
	ana.expect("GET", general+"/messages", "", 200, "The plan is ready")
	ana.expect("GET", general+"/messages", "", 200, `"name":"Deleted person"`)
	ana.expect("GET", talk+"/messages", "", 200, "Only for you")
	ana.expect("GET", tickets[0], "", 200, "Deleted person")

	// No agent goes on for him, neither his own nor the one of Ana.
	if err := runs.New(ana.pool, events.New(ana.pool), ticketsPackage.Rights{}).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	for i, reason := range []string{"agent-archived", "no-right"} {
		if run := ana.runs(tickets[i])[0]; run.State != "stopped" || string(run.Reason) != reason {
			t.Errorf("%d: %s %s", i, run.State, run.Reason)
		}
	}

	// His name and address are nowhere, and no workspace that was only his is left.
	if err := workspaces.New(ana.pool, events.New(ana.pool)).Erase(t.Context(), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	rows, _ := ana.pool.Query(t.Context(), "SELECT relname::text FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace")
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) < 50 {
		t.Fatal(tables, err)
	}
	his := regexp.MustCompile(`(?i)\bbo\b|bobby|robert|own notes|npm_token`)
	for _, table := range tables {
		if all := ana.text("SELECT coalesce(string_agg(t::text, E'\n'), '') FROM " + table + " AS t"); his.MatchString(all) {
			t.Errorf("%s still has something of him:\n%s", table, all)
		}
	}
	for _, table := range []string{"sessions", "password_resets", "notification_choices", "read_marks", "inbox_items", "agent_users", "thread_followers", "pairings", "default_agents"} {
		if n := ana.text("SELECT count(*)::text FROM " + table + " WHERE user_id = '" + id + "'"); n != "0" {
			t.Errorf("%s lines are left in %s", n, table)
		}
	}
	phone.expect("POST", "/api/v1/session", boSignIn, 401, `"wrong_credentials"`)
	link := ana.invite(acme)
	phone.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"invitation":"`+link.Code+`"}`, 201, "")
	if now := phone.members(acme)["Bo"].Id; now == id {
		t.Error("the new account is the old one")
	}
}

func TestDeletingAnAccountIsRefused(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	id := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	// Ana is the only owner, and Bo would be left without one.
	ana.expect("GET", deletion, "", 200, `"onlyOwner":[{"id":"`+id+`","name":"Acme"}]`)
	ana.expect("POST", deletion, goodbye(), 409, "only owner of Acme.")
	ana.expect("POST", deletion, goodbye(id), 409, `"last_owner"`)
	ana.expect("PATCH", acme+"/members/"+bo.members(acme)["Bo"].Id, `{"role":"owner"}`, 200, "")

	// She didn't see that this one goes too.
	own := ana.createWorkspace("Own")
	ana.expect("POST", deletion, goodbye(), 409, `"changed_meanwhile"`)
	ana.expect("POST", deletion, `{"workspaces":["`+own+`"]}`, 403, `"wrong_credentials"`)
	ana.expect("POST", deletion, `{"name":"Ana","workspaces":["`+own+`"]}`, 403, `"wrong_credentials"`)
	ana.another().expect("POST", deletion, goodbye(own), 401, `"not_signed_in"`)
	ana.expect("GET", acme+"/members", "", 200, `"Ana"`)
	ana.expect("GET", "/api/v1/me", "", 200, "ana@example.com")

	// Two tabs at once: one does it, and the other finds nobody.
	answers := make(chan string, 2)
	for range 2 {
		go func() { answers <- ana.read("POST", deletion, goodbye(own))[:3] }()
	}
	if got := (<-answers) + (<-answers); got != "204401" && got != "401204" {
		t.Error(got)
	}
	bo.expect("GET", acme+"/members", "", 200, `"owner"`)
}

// Nobody is left on the server, and no stranger may take it over.
func TestTheLastAccountIsDeleted(t *testing.T) {
	t.Parallel()
	ana := newBrowserWithBeat(t, false, time.Second)
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	ana.expect("POST", deletion, goodbye(), 204, "")
	stranger := ana.another()
	stranger.expect("GET", "/api/v1/me", "", 401, `"setup_code_needed"`)
	stranger.expect("POST", "/api/v1/accounts", `{`+boDetails+`}`, 403, `"wrong_setup_code"`)
	code, err := ana.people.RequireSetupCode(t.Context()) // the next start
	if err != nil || code == "" {
		t.Fatal(code, err)
	}
	stranger.expect("POST", "/api/v1/accounts", `{`+boDetails+`,"setupCode":"`+code+`"}`, 201, "")
}

func TestDeletingAnAccountWithOnlyAName(t *testing.T) {
	t.Parallel()
	app := startedByTheApp(t)
	app.openInApp("Ana")
	acme := app.createWorkspace("Acme")
	app.expect("POST", deletion, `{"workspaces":["`+acme+`"]}`, 400, "isn't your name")
	app.expect("POST", deletion, `{"name":"Bo","workspaces":["`+acme+`"]}`, 400, "isn't your name")
	app.expect("POST", deletion, `{"name":" Ana ","workspaces":["`+acme+`"]}`, 204, "")
	app.expect("GET", "/api/v1/me", "", 401, `"opens_in_app"`)
	app.expect("POST", "/api/v1/accounts", anaDetails, 403, `"wrong_setup_code"`)
	app.openInApp("Cem") // the app asks for a name again
	app.expect("GET", "/api/v1/workspaces", "", 200, `{"workspaces":[]}`)
}
