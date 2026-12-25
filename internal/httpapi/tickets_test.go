package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

func TestTicketJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	home := ana.createChannel(acme, "app") // Bo isn't in it, and may still create tickets
	project := acme + "/projects/" + ana.createProject(acme, "APP", home)
	bo.expect("GET", project+"/tickets", "", 200, `{"tickets":[]}`)

	page := ana.watch(acme, "")
	page.next()
	body := `{"id":"` + newID() + `","title":"Login fails","description":"Only in **Safari**"}`
	first := bo.createTicket(project, body)
	if first.Number != 1 || first.Status != "todo" || first.Creator.Name != "Bo" || first.ChannelId != home || first.Description == nil || *first.Description != "Only in **Safari**" {
		t.Errorf("%+v", first)
	}
	if again := bo.createTicket(project, body); again.Id != first.Id || again.Number != 1 { // because the answer got lost
		t.Errorf("%+v", again)
	}
	if got := page.next(); got.Kind != api.MessageSent || got.Message == nil || got.Message.Text != "Bo created APP-1" || got.Message.Id != first.ThreadId {
		t.Errorf("%+v", got)
	}
	if got := page.next(); got.Kind != api.TicketsChanged || *got.ChannelId != home {
		t.Errorf("%+v", got)
	}

	bo.expect("POST", project+"/tickets", `{"id":"`+newID()+`","title":" "}`, 400, `"invalid_request"`)
	bo.expect("POST", project+"/tickets", `{"id":"`+newID()+`","title":"x","description":"`+strings.Repeat("x", 10_001)+`"}`, 400, `"The description can have up to 10,000 characters."`)
	bo.expect("POST", project+"/tickets", `{"id":"nope","title":"x"}`, 400, `"invalid_request"`)
	bo.expect("POST", acme+"/projects/"+ana.createProject(acme, "WEB", home)+"/tickets", body, 409, `"id_taken"`)
	ana.createTicket(project, `{"id":"`+newID()+`","title":"Search is slow"}`)

	ana.expect("GET", acme+"/tickets/"+first.Id, "", 200, `"description":"Only in **Safari**"`)
	list := ana.read("GET", project+"/tickets", "")
	if !strings.HasPrefix(list, "200 ") || strings.Contains(list, `"description":`) || strings.Index(list, "Search is slow") > strings.Index(list, "Login fails") {
		t.Errorf("newest first, without descriptions: %s", list)
	}
	ana.expect("GET", acme+"/tickets/"+unknownID, "", 404, `{"code":"not_found","message":"This ticket doesn't exist."}`)
	ana.expect("PATCH", project, `{"prefix":"NEW"}`, 409, `"prefix_fixed"`)

	// People in the channel talk in the thread, and others can read it.
	thread := acme + "/channels/" + home + "/messages/" + first.ThreadId
	ana.expect("POST", thread+"/replies", newMessage(1, "Which version?"), 201, "")
	bo.expect("GET", thread+"/replies", "", 200, "Which version?")

	ana.expect("PUT", acme+"/channels/"+home+"/archive", "", 200, "")
	bo.expect("POST", project+"/tickets", `{"id":"`+newID()+`","title":"x"}`, 409, `"channel_archived"`)
	bo.expect("GET", acme+"/tickets/"+first.Id, "", 200, "Login fails")
}

// The test replaces the rule for who can see a channel, and then #app doesn't exist for Bo any more.
// Every request about a ticket must notice, and so must the thread, the channel and the live updates.
// A new request that forgets the rule fails here. Bo is an owner, because owners get no exception.
func TestAHiddenChannelHidesItsTicketsEverywhere(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	ana.expect("PATCH", acme+"/members/"+people["Bo"].Id, `{"role":"owner"}`, 200, "")
	app := ana.createChannel(acme, "app")
	secret := acme + "/projects/" + ana.createProject(acme, "SEC", app)
	open := acme + "/projects/" + ana.createProject(acme, "ALL", general[strings.LastIndex(general, "/")+1:])
	ticket := bo.createTicket(secret, `{"id":"`+newID()+`","title":"hush"}`) // even Bo's own
	bosPage := bo.watch(acme, "")
	seen := bosPage.next().Number

	hidden := "CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid) LANGUAGE sql STABLE AS $$" +
		"SELECT id FROM channels WHERE workspace_id = workspace AND (id <> '" + app + "' OR person = '" + people["Ana"].Id + "') $$"
	if _, err := ana.pool.Exec(t.Context(), hidden); err != nil {
		t.Fatal(err)
	}
	before, tried := bo.everything(), 0
	for _, request := range everyRequest() {
		if !strings.Contains(request, "{ticketId}") {
			continue
		}
		tried++
		method, path, _ := strings.Cut(request, " ")
		path = strings.ReplaceAll(path, "/api/v1/workspaces/{workspaceId}", acme)
		got := bo.read(method, withTicket(path, ticket.Id), withTicket(changes[request].body, ticket.Id))
		missing := bo.read(method, withTicket(path, unknownID), withTicket(changes[request].body, unknownID))
		if !strings.HasPrefix(got, "404 ") || got != missing {
			t.Errorf("%s: %s, but for a ticket that doesn't exist: %s", request, got, missing)
		}
	}
	if tried == 0 || bo.everything() != before {
		t.Errorf("tried %d requests, and something changed: %v", tried, bo.everything() != before)
	}
	bo.expect("GET", acme+"/channels/"+app+"/messages/"+ticket.ThreadId+"/replies", "", 404, "")
	bo.expect("GET", general+"/messages/"+ticket.ThreadId+"/replies", "", 404, "")
	ana.expect("GET", acme+"/tickets/"+ticket.Id, "", 200, "hush")

	// Bo's page hears neither about the ticket nor about the line in the channel. It gets the next thing Bo may see.
	ana.createTicket(secret, `{"id":"`+newID()+`","title":"hush too"}`)
	ana.createTicket(open, `{"id":"`+newID()+`","title":"for all"}`)
	back := bo.watch(acme, fmt.Sprint(seen)) // and one that was away
	back.next()
	for name, page := range map[string]*livePage{"open": bosPage, "back": back} {
		if got := page.next(); got.Kind != api.MessageSent || got.Message.Text != "Ana created ALL-1" || got.Number != seen+3 {
			t.Errorf("%s: %+v", name, got)
		}
		if got := page.next(); got.Kind != api.TicketsChanged || got.Number != seen+4 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func withTicket(text, id string) string {
	return strings.NewReplacer("{ticketId}", id, "{otherId}", unknownID, "{kind}", "blocks").Replace(text)
}

func (b *browser) createTicket(project, body string) (created api.Ticket) {
	b.t.Helper()
	reply := b.read("POST", project+"/tickets", body)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &created); err != nil || created.Id == "" {
		b.t.Fatalf("create ticket: %s", reply)
	}
	return created
}

func TestChangingATicket(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	home := ana.createChannel(acme, "app")
	project := acme + "/projects/" + ana.createProject(acme, "APP", home)
	created := ana.createTicket(project, `{"id":"`+newID()+`","title":"Login fails"}`)
	ticket := acme + "/tickets/" + created.Id
	if created.Priority != "none" || created.Assignee != nil || created.Version != 1 || created.DescriptionVersion != 1 {
		t.Errorf("%+v", created)
	}
	bosID := ana.members(acme)["Bo"].Id
	page := ana.watch(acme, "")
	page.next()

	bo.expect("PATCH", ticket, `{"status":"in_progress","assigneeId":"`+bosID+`"}`, 200, `"assignee":{"id":"`+bosID+`","kind":"person","name":"Bo"}`)
	if got := page.next(); got.Kind != api.TicketsChanged || *got.ChannelId != home {
		t.Errorf("%+v", got)
	}
	ana.expect("GET", project+"/tickets", "", 200, `"status":"in_progress"`)
	ana.expect("PATCH", ticket, `{"description":"Ana's","descriptionVersion":1}`, 200, `"descriptionVersion":2`)
	bo.expect("PATCH", ticket, `{"description":"Bo's","descriptionVersion":1}`, 409, `"description_changed"`)
	bo.expect("PATCH", ticket, `{"description":"Bo's"}`, 409, `"description_changed"`)
	bo.expect("PATCH", ticket, `{"status":"later"}`, 400, `"invalid_request"`)
	bo.expect("PATCH", ticket, `{"priority":"later"}`, 400, `"invalid_request"`)
	bo.expect("PATCH", ticket, `{"assigneeId":"`+unknownID+`"}`, 400, `can't see the ticket`)

	var history api.TicketHistory
	if err := json.Unmarshal([]byte(strings.TrimPrefix(bo.read("GET", ticket+"/changes", ""), "200 ")), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Changes) != 3 || history.Earlier {
		t.Fatalf("%+v", history)
	}
	newest, given, moved := history.Changes[0], history.Changes[1], history.Changes[2]
	if newest.Field != "description" || newest.From != nil || newest.To != nil || newest.Person.Name != "Ana" || newest.ChangedAt.IsZero() {
		t.Errorf("%+v", newest)
	}
	if given.Field != "assignee" || given.From != nil || *given.To != "Bo" || *moved.From != "todo" || *moved.To != "in_progress" {
		t.Errorf("%+v %+v", given, moved)
	}
	ana.expect("GET", ticket+"/changes?before=2", "", 200, `"number":1`)
	ana.expect("GET", ticket+"/changes?before=1", "", 200, `{"changes":[],"earlier":false}`)
	ana.expect("GET", ticket+"/changes?before=x", "", 400, `"invalid_request"`)
}

func TestMovingATicket(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	home := ana.createChannel(acme, "app")
	project := acme + "/projects/" + ana.createProject(acme, "APP", home)
	create := func(title, status string) api.Ticket {
		return ana.createTicket(project, `{"id":"`+newID()+`","title":"`+title+`","status":"`+status+`"}`)
	}
	a, b, c := create("a", "todo"), create("b", "in_review"), create("c", "in_review")
	page := ana.watch(acme, "")
	page.next()
	place := func(id string) (place string) {
		t.Helper()
		var ticket api.Ticket
		if err := json.Unmarshal([]byte(strings.TrimPrefix(bo.read("GET", acme+"/tickets/"+id, ""), "200 ")), &ticket); err != nil {
			t.Fatal(err)
		}
		return ticket.Place
	}

	bo.expect("PATCH", acme+"/tickets/"+a.Id, `{"status":"in_review","place":{"below":"`+c.Id+`","above":"`+b.Id+`"}}`, 200, `"status":"in_review"`)
	if got := page.next(); got.Kind != api.TicketsChanged || *got.ChannelId != home {
		t.Errorf("%+v", got)
	}
	if !(place(c.Id) < place(a.Id) && place(a.Id) < place(b.Id)) {
		t.Errorf("c %s, a %s, b %s", place(c.Id), place(a.Id), place(b.Id))
	}
	bo.expect("PATCH", acme+"/tickets/"+a.Id, `{"place":{"above":"`+c.Id+`"}}`, 200, "")
	if place(a.Id) >= place(c.Id) {
		t.Errorf("a %s, c %s", place(a.Id), place(c.Id))
	}
	bo.expect("PATCH", acme+"/tickets/"+a.Id, `{"place":{}}`, 200, `"version":3`) // it's at the top already
	bo.expect("POST", project+"/tickets", `{"id":"`+newID()+`","title":"x","status":"later"}`, 400, `"invalid_request"`)
}

func TestATicketFromAThread(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	app := ana.createChannel(acme, "app")
	open := acme + "/projects/" + ana.createProject(acme, "ALL", general[strings.LastIndex(general, "/")+1:])
	secret := ana.privateChannel(acme, "secret")
	hidden := strings.TrimPrefix(secret, acme+"/channels/")
	inside := acme + "/projects/" + ana.createProject(acme, "SEC", hidden)
	ana.expect("POST", acme+"/channels/"+app+"/messages", newMessage(1, "Login fails"), 201, "")
	ana.expect("POST", secret+"/messages", newMessage(2, "hush"), 201, "")
	from := func(channel, message string) string {
		return `{"id":"` + newID() + `","title":"Login fails","thread":{"channelId":"` + channel + `","messageId":"` + message + `"}}`
	}
	thread := acme + "/channels/" + app + "/messages/" + messageID(1)
	bo.expect("GET", thread+"/ticket", "", 200, `{"taken":false}`)
	ticket := bo.createTicket(open, from(app, messageID(1)))
	if ticket.ChannelId != app || ticket.ThreadId != messageID(1) {
		t.Errorf("%+v", ticket)
	}
	ana.expect("GET", thread+"/ticket", "", 200, `"id":"`+ticket.Id+`"`)
	ana.expect("POST", open+"/tickets", from(app, messageID(1)), 409, `{"code":"thread_has_ticket","message":"This thread already has a ticket."}`)
	ana.expect("POST", open+"/tickets", from(hidden, messageID(2)), 409, `{"code":"thread_not_allowed","message":"You can't link this thread to that project. For a public channel, choose a public project. For a private channel, choose a project that uses this channel as its home."}`)
	bo.expect("POST", thread+"/replies", newMessage(3, "Which browser?"), 409, `"not_joined"`)
	ana.expect("POST", thread+"/replies", newMessage(3, "Which browser?"), 201, "")
	ana.expect("POST", open+"/tickets", from(app, messageID(3)), 400, "Only the first message")

	// For Bo, a hidden thread is one that doesn't exist.
	if got, missing := bo.read("POST", open+"/tickets", from(hidden, messageID(2))), bo.read("POST", open+"/tickets", from(unknownID, messageID(2))); got != missing || !strings.HasPrefix(got, "404 ") {
		t.Errorf("%s, but for a missing one: %s", got, missing)
	}
	ana.createTicket(inside, from(hidden, messageID(2)))
	bo.expect("GET", secret+"/messages/"+messageID(2)+"/ticket", "", 404, "")

	// Later the project's home becomes private. Then others in the thread learn only that it has a ticket.
	ana.expect("POST", general+"/messages", newMessage(4, "Search is slow"), 201, "")
	ana.createTicket(acme+"/projects/"+ana.createProject(acme, "APP", app), from(general[strings.LastIndex(general, "/")+1:], messageID(4)))
	ana.expect("PUT", acme+"/channels/"+app+"/private", "", 200, "")
	bo.expect("GET", general+"/messages/"+messageID(4)+"/ticket", "", 200, `{"taken":true}`)
}

// A conversation is a private channel, and what people say there belongs in no project.
func TestADirectMessageNeverBecomesATicket(t *testing.T) {
	t.Parallel()
	ana, bo, cy, acme, general := threeInAcme(t)
	secret := ana.privateChannel(acme, "secret")
	talk := ana.talkTo(acme, ana.members(acme)["Bo"].Id)
	ana.expect("POST", talk+"/messages", newMessage(1, "just for you"), 201, "")
	ana.expect("POST", secret+"/messages", newMessage(2, "hush"), 201, "")
	idOf := func(address string) string { return address[strings.LastIndex(address, "/")+1:] }
	open := acme + "/projects/" + ana.createProject(acme, "ALL", idOf(general)) + "/tickets"
	inside := acme + "/projects/" + ana.createProject(acme, "SEC", idOf(secret)) + "/tickets"
	from := func(channel, message string) string {
		return `{"id":"` + newID() + `","title":"x","thread":{"channelId":"` + channel + `","messageId":"` + message + `"}}`
	}
	ana.expect("POST", open, from(idOf(talk), messageID(1)), 409, `"direct_message"`)
	ana.expect("POST", inside, from(idOf(talk), messageID(1)), 409, `"direct_message"`)
	bo.expect("POST", open, from(idOf(talk), messageID(1)), 409, `"direct_message"`)

	// Cy isn't in it, and learns as little as about a private channel, or one that doesn't exist.
	missing := cy.read("POST", open, from(unknownID, messageID(1)))
	conversation, private := cy.read("POST", open, from(idOf(talk), messageID(1))), cy.read("POST", open, from(idOf(secret), messageID(2)))
	if !strings.HasPrefix(missing, "404 ") || conversation != missing || private != missing {
		t.Errorf("conversation: %s, private channel: %s, missing: %s", conversation, private, missing)
	}
	missing = cy.read("GET", acme+"/channels/"+unknownID+"/messages/"+messageID(1)+"/ticket", "")
	if got := cy.read("GET", talk+"/messages/"+messageID(1)+"/ticket", ""); got != missing || !strings.HasPrefix(got, "404 ") {
		t.Errorf("its ticket: %s, but for a missing one: %s", got, missing)
	}
	ana.expect("GET", open, "", 200, `{"tickets":[]}`)
	ana.expect("GET", inside, "", 200, `{"tickets":[]}`)
}

// Somebody may have changed a title because it said too much. So the inbox keeps no copy of it.
func TestTheInboxShowsATitleAsItIsNow(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	project := acme + "/projects/" + ana.createProject(acme, "APP", ana.createChannel(acme, "app"))
	created := ana.createTicket(project, `{"id":"`+newID()+`","title":"The password is hunter2"}`)
	ticket := acme + "/tickets/" + created.Id
	ana.expect("PATCH", ticket, `{"assigneeId":"`+ana.members(acme)["Bo"].Id+`"}`, 200, "")
	bo.expect("GET", acme+"/inbox", "", 200, `"text":"Ana assigned APP-1 to you: The password is hunter2"`)
	ana.expect("PATCH", ticket, `{"title":"Sign-in fails"}`, 200, "")
	ana.expect("PATCH", ticket, `{"title":"Slow","titleFrom":"Older"}`, 409, `"changed_meanwhile"`)
	bo.expect("GET", acme+"/inbox", "", 200, `"text":"Ana assigned APP-1 to you: Sign-in fails"`)
	var copies int
	if err := ana.pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox_items WHERE text LIKE '%hunter2%' OR text LIKE '%Sign-in%'").Scan(&copies); err != nil || copies != 0 {
		t.Errorf("%d copies in the database, %v", copies, err)
	}
}

func TestLinkingTickets(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	project := acme + "/projects/" + ana.createProject(acme, "APP", ana.createChannel(acme, "app"))
	one := ana.createTicket(project, `{"id":"`+newID()+`","title":"one"}`)
	two := ana.createTicket(project, `{"id":"`+newID()+`","title":"two"}`)
	links, others := acme+"/tickets/"+one.Id+"/links", acme+"/tickets/"+two.Id+"/links"
	bo.expect("GET", links, "", 200, `{"links":[],"unseenBlocks":false}`)
	bo.expect("POST", links, `{"kind":"blocked_by","ticketId":"`+two.Id+`"}`, 200, `"title":"two"`)
	bo.expect("GET", others, "", 200, `"kind":"blocks"`)
	bo.expect("GET", project+"/tickets", "", 200, `"blocked":true`)
	ana.expect("GET", acme+"/tickets/"+one.Id+"/changes", "", 200, `"field":"blocked_by"`)
	ana.expect("GET", acme+"/tickets/"+one.Id+"/changes", "", 200, `"to":"APP-2"`)
	ana.expect("POST", links, `{"kind":"blocks","ticketId":"`+two.Id+`"}`, 409, `"link_not_allowed"`)
	ana.expect("POST", links, `{"kind":"blocks","ticketId":"`+one.Id+`"}`, 409, `"link_not_allowed"`)
	ana.expect("POST", links, `{"kind":"likes","ticketId":"`+two.Id+`"}`, 400, `"invalid_request"`)
	ana.expect("DELETE", others+"/blocks/"+one.Id, "", 200, `"links":[]`)
	if got := bo.read("GET", project+"/tickets", ""); strings.Contains(got, "blocked") {
		t.Error(got)
	}
}
