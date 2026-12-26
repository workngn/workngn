package httpapi

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestExportPublicDetails(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	id := ana.members(acme)["Bo"].Id
	agent := ana.newAgent(acme, "Helper", ana.connected(acme).id)
	text := "<@person:" + id + "> and <@agent:" + agent.Id + ">"
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 7, 3))); err != nil {
		t.Fatal(err)
	}
	file := bo.upload(acme, "aux.png", picture.String())
	bo.expect("POST", general+"/messages", messageWith(1, text, file.Id), 201, "")
	home := ana.createChannel(acme, "con")
	projectID := ana.createProject(acme, "NUL", home)
	project := acme + "/projects/" + projectID
	label := ana.createLabel(project, "Urgent")
	ticket := ana.createTicket(project, `{"id":"`+newID()+`","title":"Plan","description":"- [x] `+text+`"}`)
	ana.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"addLabelIds":["`+label+`"],"assigneeId":"`+id+`"}`, 200, "")
	ana.expect("DELETE", acme+"/members/"+id, "", 204, "")

	type name struct{ ID, Name string }
	for _, want := range []string{"Bo", "Deleted person"} {
		if want != "Bo" {
			bo.expect("POST", deletion, goodbye(), 204, "")
		}
		all := ana.export(acme)
		about := fromJSON[struct {
			FormerMembers []name
			Projects      []struct{ HomeChannel, File string }
			Channels      []struct {
				Name    string
				General bool
			}
		}](t, all["workspace.json"])
		if len(about.FormerMembers) != 1 || about.FormerMembers[0] != (name{id, want}) ||
			len(about.Projects) != 1 || about.Projects[0].HomeChannel != "con" || about.Projects[0].File != "tickets/_NUL.json" || all["channels/_con.json"] == "" {
			t.Fatal(about)
		}
		for _, c := range about.Channels {
			if c.General != (c.Name == "general") {
				t.Error(c)
			}
		}
		checkNames := func(got []name) {
			t.Helper()
			if len(got) != 2 || got[0] != (name{id, want}) || got[1] != (name{agent.Id, "Helper"}) {
				t.Error(got)
			}
		}
		channel := fromJSON[struct {
			Messages []struct {
				ID, Text, Original string
				Mentions           []name
				Files              []struct {
					Path          string
					Width, Height int
				}
			}
		}](t, all["channels/general.json"])
		found := false
		for _, m := range channel.Messages {
			if m.ID != messageID(1) {
				continue
			}
			found = true
			checkNames(m.Mentions)
			if m.Text != "@"+want+" and @Helper" || m.Original != text ||
				len(m.Files) != 1 || m.Files[0].Width != 7 || m.Files[0].Height != 3 ||
				all[m.Files[0].Path] != picture.String() || !strings.HasSuffix(m.Files[0].Path, "/_aux.png") {
				t.Error(m)
			}
		}
		if !found {
			t.Error("missing message")
		}
		list := fromJSON[struct {
			Tickets []struct {
				Place, Description string
				Labels             []string
				LabelDetails       []struct{ ID, Name, Color string }
				Mentions           []name
				Assignee           struct {
					Left bool
					Name string
				}
			}
		}](t, all["tickets/_NUL.json"])
		if len(list.Tickets) != 1 {
			t.Fatal(list)
		}
		one := list.Tickets[0]
		checkNames(one.Mentions)
		if one.Place == "" || one.Description != "- [x] "+text ||
			!one.Assignee.Left || one.Assignee.Name != want ||
			len(one.Labels) != 1 || one.Labels[0] != "Urgent" || len(one.LabelDetails) != 1 ||
			one.LabelDetails[0].ID != label || one.LabelDetails[0].Color != "teal" || one.LabelDetails[0].Name != "Urgent" {
			t.Error(one)
		}
	}
}

func TestExportDetailsStayPublic(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	people := ana.members(acme)
	computer := ana.connected(acme)
	publicAgent := ana.newAgent(acme, "Helper", computer.id)
	agent := ana.newAgent(acme, "OnlyInside", computer.id)
	private := ana.privateChannel(acme, "closed")
	dm := ana.talkTo(acme, people["Bo"].Id)
	home := ana.createChannel(acme, "plans")
	projectID := ana.createProject(acme, "APP", home)
	project := acme + "/projects/" + projectID
	label := ana.createLabel(project, "InsideLabel")
	ticket := ana.createTicket(project, `{"id":"`+newID()+`","title":"InsideTicket","description":"<@agent:`+agent.Id+`>"}`)
	ana.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"addLabelIds":["`+label+`"]}`, 200, "")
	// The same answer in a public channel, a private one and a direct message.
	// Give each its own branch so a leak of just the metadata is visible.
	forbidden := []string{agent.Id, "OnlyInside", label, ticket.Id, ticket.ThreadId, home, projectID, "InsideLabel", "InsideTicket", "inside-branch", "direct-branch"}
	for i, channel := range []string{general, private, dm} {
		asked := agent
		if i == 0 {
			asked = publicAgent
		}
		n := i*2 + 1
		branch := []string{"open-branch", "inside-branch", "direct-branch"}[i]
		file := ana.upload(acme, branch+".txt", branch)
		ana.expect("POST", channel+"/messages", messageWith(n, "<@agent:"+asked.Id+">", file.Id), 201, "")
		ana.expect("POST", channel+"/messages/"+messageID(n)+"/replies", newMessage(n+1, "answer"), 201, "")
		if i > 0 {
			forbidden = append(forbidden, strings.TrimPrefix(channel, acme+"/channels/"), file.Id, messageID(n), messageID(n+1))
		}
		done, err := ana.pool.Exec(t.Context(), `
			WITH q AS (
				INSERT INTO agent_answers (workspace_id, question_id, channel_id, agent_id, asker_id, project_id, computer_id, state, taken_at, ended_at, branch, commit_id, cut)
				SELECT workspace_id, id, channel_id, $2, author_id, $3, $4, 'answered', now(), now(), $5, '3f2a91c', true
				FROM messages WHERE id = $1 AND workspace_id = $6 RETURNING id, workspace_id)
			UPDATE messages AS m SET notice = true, answer_id = q.id FROM q WHERE m.workspace_id = q.workspace_id AND m.id = $7`,
			messageID(n), asked.Id, projectID, computer.id, branch, strings.TrimPrefix(acme, "/api/v1/workspaces/"), messageID(n+1))
		if err != nil || done.RowsAffected() != 1 {
			t.Fatal(done, err)
		}
	}
	before := ana.export(acme)["channels/general.json"]
	for _, part := range []string{agent.Id, "OnlyInside", "inside-branch", "direct-branch"} {
		if strings.Contains(before, part) {
			t.Errorf("public channel reveals %s", part)
		}
	}
	for _, part := range []string{`"asked":`, `"state":"answered"`, `"answer":`, `"branch":"open-branch"`, `"cut":true`, `"project":"APP"`} {
		if !strings.Contains(before, part) {
			t.Errorf("missing %s in %s", part, before)
		}
	}
	ana.expect("PUT", acme+"/channels/"+home+"/private", "", 200, "")
	forbidden = append(forbidden, `"branch"`, "3f2a91c", `"project":"APP"`)
	for path, data := range ana.export(acme) {
		for _, part := range forbidden {
			if strings.Contains(path+data, part) {
				t.Errorf("%s reveals %s", path, part)
			}
		}
	}
}
