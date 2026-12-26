package httpapi

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"workbench/internal/api"
)

func TestBackAfterHalfAYear(t *testing.T) {
	t.Parallel()
	for _, namesake := range []bool{false, true} {
		name := "alone"
		if namesake {
			name = "another Cem joined"
		}
		t.Run(name, func(t *testing.T) {
			backAfterHalfAYear(t, namesake)
		})
	}
}

func backAfterHalfAYear(t *testing.T, namesake bool) {
	ana, cem, w, general := twoInAcme(t)
	LoadOwnState(ana.log, ana.pool)
	cem.expect("PUT", "/api/v1/me/name", `{"name":"Cem"}`, 200, "")
	people := ana.members(w)
	id, anaID := people["Cem"].Id, people["Ana"].Id
	ana.expect("PATCH", w+"/members/"+id, `{"role":"owner"}`, 200, "")
	home := ana.createChannel(w, "app")
	app := w + "/channels/" + home
	cem.expect("PUT", app+"/membership", "", 200, "")
	secret := ana.privateChannel(w, "plans")
	ana.expect("PUT", secret+"/members/"+id, "", 204, "")
	ana.expect("POST", secret+"/messages", newMessage(1, "Plans"), 201, "")
	private := secret + "/messages/" + messageID(1)
	cem.expect("PUT", private+"/following", "", 204, "")
	direct := cem.talkTo(w, anaID)
	cem.expect("POST", direct+"/messages", newMessage(2, "Lunch?"), 201, "")
	sent := cem.upload(w, "map.txt", "North")
	unsent := cem.upload(w, "draft.txt", "South")
	cem.expect("POST", general+"/messages", messageWith(3, "Map", sent.Id), 201, "")
	thread := general + "/messages/" + messageID(3) + "/replies"
	cem.expect("PUT", general+"/notify", `{"notify":"muted"}`, 200, "")
	cem.expect("PUT", w+"/notifications", `{"off":true,"hideText":true}`, 204, "")
	// Cem works in this channel too. Ana closes it while Cem is away.
	budget := ana.createChannel(w, "budget")
	money := w + "/channels/" + budget
	moneyProject := w + "/projects/" + ana.createProject(w, "BUD", budget)
	cem.expect("PUT", money+"/membership", "", 200, "")
	cem.expect("POST", money+"/messages", newMessage(20, "Offers"), 201, "")
	cem.expect("PUT", money+"/messages/"+messageID(20)+"/following", "", 204, "")
	costs := cem.createTicket(moneyProject, `{"id":"`+newID()+`","title":"Costs","assigneeId":"`+id+`"}`)
	project := w + "/projects/" + ana.createProject(w, "APP", home)
	ticket := func(title string) api.Ticket {
		return cem.createTicket(project, `{"id":"`+newID()+`","title":"`+title+`","assigneeId":"`+id+`"}`)
	}
	open, done := ticket("Build"), ticket("Plan")
	first, second := w+"/tickets/"+open.Id, w+"/tickets/"+done.Id
	cem.expect("PATCH", second, `{"status":"done"}`, 200, "")
	comments := app + "/messages/" + open.ThreadId + "/replies"
	cem.expect("POST", comments, newMessage(4, "Started"), 201, "")
	computer := cem.connected(w).id
	mine := cem.newAgent(w, "Builder", computer)
	shared := ana.newAgent(w, "Reader", ana.connected(w).id)
	agent := w + "/agents/" + shared.Id
	ana.expect("PUT", agent+"/users/"+id, "", 200, id)
	skill := w + "/skills/" + cem.newSkill(w, "build-app").Id
	mention := "<@person:" + id + ">"
	ana.expect("POST", general+"/messages", newMessage(5, "Before "+mention), 201, "")
	ana.expect("POST", thread, newMessage(6, "Which way?"), 201, "")
	hasMessage := func(page api.InboxPage, n int) bool {
		for _, item := range page.Items {
			if item.Message != nil && item.Message.Id == messageID(n) && item.Kind == "mention" {
				return true
			}
		}
		return false
	}
	if !hasMessage(cem.inbox(w), 5) {
		t.Fatal("missing mention before leaving")
	}
	cem.expect("GET", thread, "", 200, `"following":true`)
	oldLink := ana.invite(w).Code
	seen := cem.watch(w, "").next().Number
	cem.expect("DELETE", w+"/members/"+id, "", 204, "")

	// Move the membership dates together so the absence lasts six calendar months.
	if tag, err := ana.pool.Exec(t.Context(), `UPDATE members SET joined_at = joined_at - interval '6 months',
		removed_at = removed_at - interval '6 months' WHERE user_id = $1 AND removed_at IS NOT NULL`, id); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("date the departure: %v, %v", tag, err)
	}
	otherID := ""
	if namesake {
		other := ana.another()
		details := strings.NewReplacer("Bo", "Cem", "bo@example.com", "second@example.com").Replace(boDetails)
		other.expect("POST", "/api/v1/accounts", `{`+details+`,"invitation":"`+ana.invite(w).Code+`"}`, 201, "")
		otherID = ana.members(w)["Cem"].Id
		other.expect("POST", general+"/messages", newMessage(7, "New here"), 201, "")
		ana.expect("PATCH", w+"/members/"+otherID, `{"role":"owner"}`, 200, "")
	}
	author := api.Author{Id: id, Name: "Cem"}
	assigned := func(ticket api.Ticket, left bool) bool {
		a := ticket.Assignee
		return ticket.Creator == author && a != nil && a.Id == id && a.Name == "Cem" && (a.Left != nil && *a.Left) == left
	}
	get := func(b *browser, path string) string { return b.read("GET", path, "") }
	if old := decode[api.Thread](t, get(ana, thread)).First; old.Author != author || old.Text != "Map" {
		t.Error("old message lost its author or text")
	}
	for _, path := range []string{first, second} {
		if !assigned(decode[api.Ticket](t, get(ana, path)), true) {
			t.Errorf("%s lost its creator or former assignee", path)
		}
	}
	ana.expect("GET", direct+"/messages", "", 200, "Lunch?")
	ana.expect("POST", direct+"/messages", newMessage(8, "Friday?"), 409, "conversation_closed")
	ana.expect("PATCH", app, `{"name":"mobile"}`, 200, "")
	ana.expect("POST", app+"/messages", newMessage(9, "New name"), 201, "")
	ana.expect("POST", private+"/replies", newMessage(10, "Revised plans"), 201, "")
	ana.expect("POST", general+"/messages", newMessage(11, "Away "+mention), 201, `"unreached"`)
	ana.expect("POST", thread, newMessage(12, "East"), 201, "")
	ana.expect("PATCH", first, `{"priority":"high"}`, 200, "")
	ana.expect("PATCH", second, `{"title":"Planned"}`, 200, "")
	ana.expect("POST", comments, newMessage(13, "Continue"), 201, "")
	ana.expect("PATCH", agent, `{"name":{"from":"Reader","to":"Reviewer"}}`, 200, "")
	ana.expect("POST", skill+"/versions/1/restore", `{"from":2}`, 200, "")
	// "Cedar" is only written where Cem can't look.
	ana.expect("PUT", money+"/membership", "", 200, "")
	ana.expect("PUT", money+"/private", "", 200, "")
	ana.expect("POST", money+"/messages", newMessage(21, "Cedar "+mention), 201, "")
	ana.expect("POST", money+"/messages/"+messageID(20)+"/replies", newMessage(22, "Cedar costs less"), 201, "")
	ana.expect("PATCH", w+"/tickets/"+costs.Id, `{"title":"Cedar costs"}`, 200, "")
	ana.expect("POST", secret+"/messages", newMessage(23, "Cedar it is"), 201, "")
	cem.expect("GET", w+"/channels", "", 404, "")
	cem.expect("POST", "/api/v1/invitations/accept", `{"code":"`+oldLink+`"}`, 404, "")
	cem.expect("POST", "/api/v1/invitations/accept", `{"code":"`+ana.invite(w).Code+`"}`, 200, "")

	for _, path := range []string{
		money, money + "/messages", money + "/messages/" + messageID(20) + "/replies",
		secret, private + "/replies", w + "/tickets/" + costs.Id, moneyProject, moneyProject + "/tickets",
	} {
		if got := get(cem, path); !strings.HasPrefix(got, "404 ") && !strings.HasPrefix(got, "405 ") {
			t.Errorf("GET %s after the return: %s", path, got)
		}
	}
	everything := ""
	for _, path := range []string{"/channels", "/projects", "/inbox", "/inbox?done=true", "/my-tickets", "/my-runs", "/direct-messages", "/agents"} {
		got := get(cem, w+path)
		if !strings.HasPrefix(got, "200 ") {
			t.Errorf("GET %s: %s", path, got)
		}
		everything += got
	}
	for _, kind := range []string{"messages", "tickets"} {
		search := func(b *browser) string { return b.read("POST", w+"/search/"+kind, `{"words":"Cedar"}`) }
		if !strings.Contains(search(ana), "Cedar") {
			t.Errorf("Ana finds no %s, so this proves nothing: %s", kind, search(ana))
		}
		everything += search(cem)
	}
	// Use IDs throughout. The usual members helper keeps only one person per name.
	members := map[string]api.Person{}
	for _, p := range decode[api.MemberList](t, get(cem, w+"/members")).Members {
		members[p.Id] = p
	}
	channels := map[string]api.Channel{}
	for _, c := range decode[api.ChannelList](t, get(cem, w+"/channels")).Channels {
		channels[c.Id] = c
	}
	main := channels[strings.TrimPrefix(general, w+"/channels/")]
	agents := map[string]api.Agent{}
	for _, a := range cem.agents(w) {
		agents[a.Id] = a
	}
	computers := map[string]api.Computer{}
	for _, c := range cem.computers(w) {
		computers[c.Id] = c
	}
	inbox := cem.inbox(w)
	finished := decode[api.InboxPage](t, get(cem, w+"/inbox?done=true"))
	messages := map[string]api.Message{}
	for _, message := range decode[api.MessagePage](t, get(cem, general+"/messages")).Messages {
		messages[message.Id] = message
	}
	onlyInHistory := func(n int) bool {
		mentions := messages[messageID(n)].Mentions
		return mentions != nil && len(*mentions) == 1 && (*mentions)[0] == author &&
			!hasMessage(inbox, n) && !hasMessage(finished, n)
	}
	talks := decode[api.ConversationList](t, get(cem, w+"/direct-messages")).Conversations
	now := decode[api.Ticket](t, get(cem, first))
	closed := decode[api.Ticket](t, get(cem, second))
	replies := decode[api.Thread](t, get(cem, comments))
	public := decode[api.Thread](t, get(cem, thread))
	history := decode[api.SkillHistory](t, get(cem, skill))
	page := cem.watch(w, "")
	var state api.PersonState
	for range 5 {
		if update := page.next(); update.Kind == api.OwnState {
			data, err := json.Marshal(update.State)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &state); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	for _, row := range []struct {
		name string
		ok   bool
	}{
		{"public channels", main.Joined && channels[home].Name == "mobile" && !channels[home].Joined && strings.Contains(get(cem, app+"/messages"), "New name")},
		{"private channel", channels[strings.TrimPrefix(secret, w+"/channels/")].Id == "" && strings.HasPrefix(get(cem, secret+"/messages"), "404 ")},
		{"direct conversation", len(talks) == 1 && !talks[0].Closed && w+"/channels/"+talks[0].Id == direct && strings.Contains(get(cem, direct+"/messages"), "Lunch?")},
		{"earlier mention", onlyInHistory(5)},
		{"mention while away", onlyInHistory(11)},
		{"unread marks", state.Unread != nil && len(state.Unread) == 0},
		{"open ticket", assigned(now, false) && now.Status == "todo" && now.Priority == "high"},
		{"finished ticket", assigned(closed, false) && closed.Status == "done" && closed.Title == "Planned"},
		{"comments", len(replies.Replies) == 2 && replies.Replies[0].Author == author && replies.Replies[0].Text == "Started" && replies.Replies[1].Text == "Continue"},
		{"followed threads", public.Following && replies.Following && public.First.Author == author && len(public.Replies) == 2 && public.Replies[1].Text == "East"},
		{"notification choices", main.Notify == "mentions" && state.Notifications.Off && state.Notifications.HideText},
		{"agent", agents[mine.Id].OwnerId == id && agents[mine.Id].Archived},
		{"shared agent", agents[shared.Id].Name == "Reviewer" && len(agents[shared.Id].Users) == 0},
		{"computer", computers[computer].OwnerId == id && computers[computer].Status == "disconnected"},
		{"skill", history.Skill.Version == 3 && history.Skill.AuthorId == anaID && len(history.Versions) == 3 && history.Versions[1].AuthorId == id},
		{"sent file", get(cem, w+"/files/"+sent.Id) == "200 North"},
		{"unsent file", strings.HasPrefix(get(cem, w+"/files/"+unsent.Id), "404 ")},
		{"role", members[id].Name == "Cem" && members[id].Role == "member"},
		{"namesake", !namesake || otherID != id && members[otherID].Name == "Cem" && members[otherID].Role == "owner" && messages[messageID(7)].Author.Id == otherID},
	} {
		if !row.ok {
			t.Errorf("unexpected return: %s", row.name)
		}
	}
	// An old page of Cem's gets the changes from the time away, without what was closed.
	old := cem.watch(w, strconv.FormatInt(seen, 10))
	if ready := old.next(); ready.Reload != nil {
		t.Errorf("%+v, so this proves nothing", ready)
	}
	ana.expect("POST", general+"/messages", newMessage(24, "The end"), 201, "")
	for last := false; !last; {
		update, err := json.Marshal(old.next())
		if err != nil {
			t.Fatal(err)
		}
		last = strings.Contains(string(update), "The end")
		everything += string(update)
	}
	for _, hidden := range []string{"Cedar", budget, strings.TrimPrefix(secret, w+"/channels/"), costs.Id} {
		if strings.Contains(everything, hidden) {
			t.Errorf("Cem hears of %s, which was closed: %s", hidden, everything)
		}
	}

	cem.expect("POST", direct+"/messages", newMessage(14, "Friday"), 201, "")
	ana.expect("PUT", secret+"/members/"+id, "", 204, "")
	cem.expect("GET", private+"/replies", "", 200, `"following":false`)
	cem.expect("GET", private+"/replies", "", 200, "Revised plans")
	cem.expect("GET", money+"/messages", "", 404, "")
}
