package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// unpacked reads an export the way a person would: the names of its files, with their contents.
func unpacked(t *testing.T, export string) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(strings.NewReader(export), int64(len(export)))
	if err != nil {
		t.Fatalf("not a zip file: %v: %.200s", err, export)
	}
	all := map[string]string{}
	for _, one := range archive.File {
		file, err := one.Open()
		if err != nil {
			t.Fatal(one.Name, err)
		}
		content, err := io.ReadAll(file) // checks its checksum too
		if err != nil {
			t.Fatal(one.Name, err)
		}
		all[one.Name] = string(content)
	}
	return all
}

func (b *browser) export(workspace string) map[string]string {
	b.t.Helper()
	got := b.read("GET", workspace+"/export", "")
	export, ok := strings.CutPrefix(got, "200 ")
	if !ok {
		b.t.Fatal(got)
	}
	return unpacked(b.t, export)
}

func fromJSON[T any](t *testing.T, text string) (value T) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return value
}

func TestExport(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	picture := bo.upload(acme, `what? a "plan".txt`, "the plan")
	bo.expect("POST", general+"/messages", messageWith(1, "Hi <@person:"+people["Ana"].Id+"> & <all>", picture.Id), 201, "")
	ana.expect("POST", general+"/messages/"+messageID(1)+"/replies", newMessage(2, "a reply"), 201, "")
	ana.expect("PUT", general+"/messages/"+messageID(1)+"/reactions/"+thumbsUp, "", 204, "")
	ana.expect("POST", general+"/messages", newMessage(3, "taken back"), 201, "")
	ana.expect("DELETE", general+"/messages/"+messageID(3), "", 204, "")
	old := ana.createChannel(acme, "old-计划")
	ana.expect("POST", acme+"/channels/"+old+"/messages", newMessage(4, "long ago"), 201, "")
	ana.expect("PUT", acme+"/channels/"+old+"/archive", "", 200, "")
	home := ana.createChannel(acme, "app")
	project := acme + "/projects/" + ana.createProject(acme, "APP", home)
	label := ana.createLabel(project, "urgent things")
	first := ana.createTicket(project, `{"id":"`+newID()+`","title":"Login fails","description":"Every time"}`)
	second := ana.createTicket(project, `{"id":"`+newID()+`","title":"Release"}`)
	ana.expect("PATCH", acme+"/tickets/"+first.Id, `{"assigneeId":"`+people["Bo"].Id+`","addLabelIds":["`+label+`"]}`, 200, "")
	ana.expect("POST", acme+"/tickets/"+first.Id+"/links", `{"kind":"blocks","ticketId":"`+second.Id+`"}`, 200, "")

	all := ana.export(acme)
	if readme := all["README.txt"]; !strings.Contains(readme, "Private channels and direct messages are left out") {
		t.Errorf("the export doesn't say what is missing: %q", readme)
	}
	about := fromJSON[struct {
		Workspace struct{ Name string }
		LeftOut   string
		Members   []struct{ Name, Role string }
		Channels  []struct {
			Name, File string
			Archived   bool
		}
		Projects []struct{ Prefix, File, HomeChannel string }
	}](t, all["workspace.json"])
	if about.Workspace.Name != "Acme" || !strings.Contains(about.LeftOut, "rivate channels and direct messages") ||
		len(about.Members) != 2 || about.Members[0].Name != "Ana" || about.Members[0].Role != "owner" ||
		len(about.Channels) != 3 || len(about.Projects) != 1 || about.Projects[0].HomeChannel != "app" {
		t.Errorf("%+v", about)
	}
	for _, channel := range about.Channels {
		if all[channel.File] == "" || channel.Archived != (channel.Name == "old-计划") {
			t.Errorf("%+v", channel)
		}
	}
	if strings.Contains(strings.Join([]string{all["workspace.json"], all["channels/general.json"]}, ""), "@example.com") {
		t.Error("the export shows email addresses, which the product never shows to owners")
	}

	type message struct {
		ID, Text, ThreadID string
		Author             struct{ Name string }
		Notice             bool
		Reactions          []struct {
			Emoji  string
			People []struct{ Name string }
		}
		Files []struct{ Name, Path string }
	}
	said := map[string]message{}
	for _, one := range fromJSON[struct{ Messages []message }](t, all["channels/general.json"]).Messages {
		said[one.ID] = one
	}
	hello := said[messageID(1)]
	if hello.Text != "Hi @Ana & <all>" || hello.Author.Name != "Bo" || len(hello.Reactions) != 1 || hello.Reactions[0].People[0].Name != "Ana" {
		t.Errorf("%+v", hello)
	}
	if len(hello.Files) != 1 || hello.Files[0].Name != `what? a "plan".txt` || all[hello.Files[0].Path] != "the plan" || strings.ContainsAny(hello.Files[0].Path, `?"`) {
		t.Errorf("%+v", hello.Files)
	}
	if reply := said[messageID(2)]; reply.ThreadID != messageID(1) || reply.Text != "a reply" {
		t.Errorf("%+v", reply)
	}
	if _, there := said[messageID(3)]; there {
		t.Error("a deleted message is in the export")
	}
	if !strings.Contains(all["channels/old-计划.json"], "long ago") {
		t.Error("an archived channel is empty")
	}

	tickets := fromJSON[struct {
		Tickets []struct {
			Name, Title, Description, Status string
			Assignee                         struct{ Name, Kind string }
			Labels                           []string
			Links                            []struct{ Kind, Ticket string }
		}
	}](t, all["tickets/APP.json"]).Tickets
	if len(tickets) != 2 || tickets[0].Name != "APP-1" || tickets[0].Description != "Every time" || tickets[0].Status != "todo" ||
		tickets[0].Assignee.Name != "Bo" || tickets[0].Assignee.Kind != "person" || len(tickets[0].Labels) != 1 || tickets[0].Labels[0] != "urgent things" ||
		len(tickets[0].Links) != 1 || tickets[0].Links[0].Kind != "blocks" || tickets[0].Links[0].Ticket != "APP-2" ||
		len(tickets[1].Links) != 1 || tickets[1].Links[0].Kind != "blocked_by" || tickets[1].Links[0].Ticket != "APP-1" {
		t.Errorf("%+v", tickets)
	}
}

// Ana is in the private channel and the conversation herself. An export still has nothing of them, and
// doesn't even say that they exist, because it's made to be passed on.
func TestExportLeavesPrivateThingsOut(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	inside := func(channel string, n int) {
		file := ana.upload(acme, "hidden.txt", "hidden content")
		ana.expect("POST", channel+"/messages", messageWith(n, "hidden", file.Id), 201, "")
	}
	secret := ana.privateChannel(acme, "secret-plans")
	inside(secret, 1)
	inside(ana.talkTo(acme, people["Bo"].Id), 2)
	ana.upload(acme, "unsent-hidden.txt", "hidden content")
	hiddenProject := acme + "/projects/" + ana.createProject(acme, "SEC", strings.TrimPrefix(secret, acme+"/channels/"))
	ana.createLabel(hiddenProject, "hidden label")
	hidden := ana.createTicket(hiddenProject, `{"id":"`+newID()+`","title":"hidden ticket"}`)
	openProject := acme + "/projects/" + ana.createProject(acme, "OPEN", ana.createChannel(acme, "open"))
	open := ana.createTicket(openProject, `{"id":"`+newID()+`","title":"for all"}`)
	if _, err := ana.pool.Exec(t.Context(), "INSERT INTO ticket_links SELECT workspace_id, $1, 'blocks', $2 FROM tickets WHERE id = $1", hidden.Id, open.Id); err != nil {
		t.Fatal(err)
	}
	// This ticket's project is public, but its thread is in a channel that became private afterwards.
	later := ana.newChannel(acme, `{"name":"later"}`).Id
	ana.expect("POST", acme+"/channels/"+later+"/messages", newMessage(5, "hidden from now on"), 201, "")
	thread := ana.read("POST", openProject+"/tickets", `{"id":"`+newID()+`","title":"hidden with its thread","thread":{"channelId":"`+later+`","messageId":"`+messageID(5)+`"}}`)
	if !strings.HasPrefix(thread, "201 ") {
		t.Fatal(thread)
	}
	ana.expect("PUT", acme+"/channels/"+later+"/private", "", 200, "")
	// Another workspace of the same people.
	other := "/api/v1/workspaces/" + ana.createWorkspace("Hidden Inc")
	ana.createChannel(other, "hidden-too")

	bo.expect("GET", acme+"/export", "", 403, `"owners_only"`)
	ana.expect("GET", "/api/v1/workspaces/"+unknownID+"/export", "", 404, `"not_found"`)
	bo.expect("GET", other+"/export", "", 404, `"not_found"`)
	ana.expect("POST", general+"/messages", newMessage(6, "for everyone"), 201, "")

	all := ana.export(acme)
	if !strings.Contains(all["channels/general.json"], "for everyone") || !strings.Contains(all["tickets/OPEN.json"], "for all") {
		t.Errorf("the public part is missing: %v", all)
	}
	for name, content := range all {
		for _, part := range []string{"idden", "secret", "SEC", "later", hidden.Id, hidden.ThreadId, messageID(1), messageID(2), messageID(5)} {
			if strings.Contains(name+content, part) {
				t.Errorf("%s shows %q: %s", name, part, content)
			}
		}
	}
}

// The texts are from one moment. But a big export takes a while, and during that time a person can delete
// a file, a channel can become private, or the owner who downloads can stop being one.
func TestExportWhileThingsChange(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	ana.expect("PATCH", acme+"/members/"+people["Bo"].Id, `{"role":"owner"}`, 200, "")
	big := strings.Repeat("x", 20<<20) // more than the connection holds by itself, so the server has to wait
	for n, content := range []string{big, "second content"} {
		file := ana.upload(acme, "file.txt", content)
		ana.expect("POST", general+"/messages", messageWith(n+1, "with a file", file.Id), 201, "")
	}
	plans := ana.newChannel(acme, `{"name":"plans"}`).Id // after #general, so its file comes last
	file := ana.upload(acme, "plan.txt", "the plan")
	ana.expect("POST", acme+"/channels/"+plans+"/messages", messageWith(4, "with a file", file.Id), 201, "")
	begin := func() *http.Response {
		request, err := http.NewRequestWithContext(t.Context(), "GET", bo.address+acme+"/export", nil)
		if err != nil {
			t.Fatal(err)
		}
		reply, err := bo.client.Do(request)
		if err != nil || reply.StatusCode != 200 {
			t.Fatal(reply, err)
		}
		return reply
	}

	reply := begin()
	ana.expect("DELETE", general+"/messages/"+messageID(2), "", 204, "")
	ana.expect("PUT", acme+"/channels/"+plans+"/private", "", 200, "")
	got, err := io.ReadAll(reply.Body)
	reply.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	all := unpacked(t, string(got))
	if missing := all["missing-files.txt"]; !strings.Contains(missing, "/file.txt") || !strings.Contains(missing, "/plan.txt") {
		t.Errorf("it doesn't say which files are missing: %q", missing)
	}
	for name, content := range all {
		if content == "second content" || content == "the plan" {
			t.Errorf("%s was deleted or became private before it was sent", name)
		}
	}

	file = ana.upload(acme, "third.txt", "third content")
	ana.expect("POST", general+"/messages", messageWith(3, "", file.Id), 201, "")
	reply = begin()
	ana.expect("PATCH", acme+"/members/"+people["Bo"].Id, `{"role":"member"}`, 200, "")
	got, err = io.ReadAll(reply.Body)
	reply.Body.Close()
	if err == nil || bytes.Contains(got, []byte("third content")) {
		t.Errorf("somebody who isn't an owner any more got everything (%v)", err)
	}
}

func TestExportLeavesOutPrivateProjectWithPublicThread(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	home := ana.createChannel(acme, "app")
	public := ana.createChannel(acme, "plans")
	project := acme + "/projects/" + ana.createProject(acme, "APP", home)
	plans := acme + "/projects/" + ana.createProject(acme, "PLAN", public)
	ana.expect("POST", acme+"/channels/"+public+"/messages", newMessage(1, "public discussion"), 201, "")
	ticket := ana.createTicket(project, `{"id":"`+newID()+`","title":"Login fails","thread":{"channelId":"`+public+`","messageId":"`+messageID(1)+`"}}`)
	open := ana.createTicket(plans, `{"id":"`+newID()+`","title":"Release"}`)
	ana.expect("POST", acme+"/tickets/"+open.Id+"/links", `{"kind":"blocks","ticketId":"`+ticket.Id+`"}`, 200, "")
	before := ana.export(acme)
	if !strings.Contains(before["tickets/APP.json"], ticket.Id) || !strings.Contains(before["tickets/PLAN.json"], "APP-1") {
		t.Fatal("the public ticket or its link is missing")
	}

	ana.expect("PUT", acme+"/channels/"+home+"/private", "", 200, "")
	after := ana.export(acme)
	if !strings.Contains(after["channels/plans.json"], "public discussion") || !strings.Contains(after["tickets/PLAN.json"], open.Id) {
		t.Error("the public thread or ticket is missing")
	}
	if strings.Contains(after["tickets/PLAN.json"], "APP-1") {
		t.Error("the public ticket still links to the private ticket")
	}
	for name, content := range after {
		if name == "tickets/APP.json" || strings.Contains(content, ticket.Id) {
			t.Errorf("%s includes the private ticket", name)
		}
	}
}
