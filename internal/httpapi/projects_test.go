package httpapi

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

func TestProjectJourney(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	home := general[strings.LastIndex(general, "/")+1:]
	bo.expect("GET", acme+"/projects", "", 200, `{"projects":[]}`)
	add := func(prefix, home string) string {
		return `{"id":"` + newID() + `","name":"Web app","prefix":"` + prefix + `","homeChannelId":"` + home + `"}`
	}
	// Any member can create and change projects, not only owners.
	first := add("app", home)
	bo.expect("POST", acme+"/projects", first, 201, `"name":"Web app","prefix":"APP"`)
	bo.expect("POST", acme+"/projects", first, 201, `"prefix":"APP"`) // again, because the answer got lost
	bo.expect("POST", acme+"/projects", strings.Replace(first, home, ana.createChannel(acme, "app"), 1), 409, `"id_taken"`)
	bo.expect("POST", acme+"/projects", `{"id":"nope","name":"x","prefix":"NEW","homeChannelId":"`+home+`"}`, 400, `"invalid_request"`)
	bo.expect("POST", acme+"/projects", add("APP", home), 409, `{"code":"prefix_taken","message":"This prefix can't be used. Choose another one."}`)
	bo.expect("POST", acme+"/projects", add("A1", home), 400, `"invalid_request"`)
	bo.expect("POST", acme+"/projects", add("NEW", unknownID), 404, `"not_found"`)
	talk := bo.talkTo(acme, ana.members(acme)["Ana"].Id)
	bo.expect("POST", acme+"/projects", add("NEW", talk[strings.LastIndex(talk, "/")+1:]), 409, `"direct_message"`)
	bo.expect("POST", acme+"/projects", `{"id":"`+newID()+`","name":" ","prefix":"NEW","homeChannelId":"`+home+`"}`, 400, `"invalid_request"`)

	var list api.ProjectList
	if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", acme+"/projects", ""), "200 ")), &list); err != nil || len(list.Projects) != 1 || list.Projects[0].HomeChannelId != home {
		t.Fatalf("%+v %v", list, err)
	}
	project := acme + "/projects/" + list.Projects[0].Id
	ana.expect("PATCH", project, `{"name":"Website"}`, 200, `"name":"Website","prefix":"APP"`)
	ana.expect("PATCH", project, `{"prefix":"WEB"}`, 200, `"name":"Website","prefix":"WEB"`)
	ana.expect("PATCH", project, `{"name":"Shop","nameFrom":"Web app"}`, 409, `"changed_meanwhile"`)
	ana.expect("PATCH", project, `{"prefix":"SHOP","prefixFrom":"APP"}`, 409, `"changed_meanwhile"`)
	ana.expect("PATCH", acme+"/projects/"+unknownID, `{"name":"x"}`, 404, `"not_found"`)
	if _, err := ana.pool.Exec(t.Context(), "UPDATE projects SET last_ticket = 1"); err != nil {
		t.Fatal(err)
	}
	ana.expect("PATCH", project, `{"prefix":"APP"}`, 409, `"prefix_fixed"`)

	old := ana.createChannel(acme, "old")
	archived := ana.createProject(acme, "OLD", old)
	ana.expect("PUT", acme+"/channels/"+old+"/archive", "", 200, "")
	ana.expect("PATCH", acme+"/projects/"+archived, `{"name":"x"}`, 409, `"channel_archived"`)
}

// The test replaces the rule for who can see a channel, and then #app doesn't exist for Bo any more.
// Every request about a project there must notice, and so must the list and the live updates.
// A new request that forgets the rule fails here. Bo is an owner, because owners get no exception.
func TestAHiddenChannelHidesItsProjectsEverywhere(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	people := ana.members(acme)
	ana.expect("PATCH", acme+"/members/"+people["Bo"].Id, `{"role":"owner"}`, 200, "")
	app := ana.createChannel(acme, "app")
	secret := ana.createProject(acme, "SEC", app)
	ana.createProject(acme, "ALL", general[strings.LastIndex(general, "/")+1:])
	bo.expect("GET", acme+"/projects", "", 200, `"SEC"`)
	anasPage, bosPage := ana.watch(acme, ""), bo.watch(acme, "")
	seen := anasPage.next().Number
	bosPage.next()

	hidden := "CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid) LANGUAGE sql STABLE AS $$" +
		"SELECT id FROM channels WHERE workspace_id = workspace AND (id <> '" + app + "' OR person = '" + people["Ana"].Id + "') $$"
	if _, err := ana.pool.Exec(t.Context(), hidden); err != nil {
		t.Fatal(err)
	}
	before, tried := bo.everything(), 0
	for _, request := range everyRequest() {
		if !strings.Contains(request, "{projectId}") {
			continue
		}
		tried++
		method, path, _ := strings.Cut(request, " ")
		path = strings.ReplaceAll(path, "/api/v1/workspaces/{workspaceId}", acme)
		got := bo.read(method, strings.ReplaceAll(path, "{projectId}", secret), changes[request].body)
		missing := bo.read(method, strings.ReplaceAll(path, "{projectId}", unknownID), changes[request].body)
		if !strings.HasPrefix(got, "404 ") || got != missing {
			t.Errorf("%s: %s, but for a project that doesn't exist: %s", request, got, missing)
		}
	}
	add := `{"id":"` + newID() + `","name":"x","prefix":"NEW","homeChannelId":"%s"}`
	if got, missing := bo.read("POST", acme+"/projects", fmt.Sprintf(add, app)), bo.read("POST", acme+"/projects", fmt.Sprintf(add, unknownID)); !strings.HasPrefix(got, "404 ") || got != missing {
		t.Errorf("a new project: %s, but in a channel that doesn't exist: %s", got, missing)
	}
	if tried == 0 || bo.everything() != before {
		t.Errorf("tried %d requests, and something changed: %v", tried, bo.everything() != before)
	}
	if list := bo.read("GET", acme+"/projects", ""); strings.Contains(list, "SEC") || strings.Contains(list, app) || !strings.Contains(list, "ALL") {
		t.Errorf("Bo's list: %s", list)
	}
	ana.expect("GET", acme+"/projects", "", 200, `"SEC"`)

	// Bo's page hears nothing about it, and then gets the next thing that he may see.
	ana.expect("PATCH", acme+"/projects/"+secret, `{"name":"Still secret"}`, 200, "")
	ana.createProject(acme, "SECB", app)
	ana.createProject(acme, "ALLB", general[strings.LastIndex(general, "/")+1:])
	back := bo.watch(acme, fmt.Sprint(seen)) // and one that was away
	back.next()
	for name, page := range map[string]*livePage{"open": bosPage, "back": back} {
		if got := page.next(); got.Kind != api.ProjectsChanged || got.Number != seen+3 || *got.ChannelId == app {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := anasPage.next(); got.Kind != api.ProjectsChanged || *got.ChannelId != app || got.Number != seen+1 {
		t.Errorf("Ana may see it, but got %+v", got)
	}
}

func newID() string {
	id := make([]byte, 16)
	rand.Read(id) // never fails
	return fmt.Sprintf("%x-%x-4%03x-8%03x-%x", id[:4], id[4:6], int(id[6])<<4, int(id[7])<<4, id[8:14])
}

func (b *browser) createProject(workspace, prefix, homeChannelID string) (id string) {
	b.t.Helper()
	reply := b.read("POST", workspace+"/projects", `{"id":"`+newID()+`","name":"`+prefix+`","prefix":"`+prefix+`","homeChannelId":"`+homeChannelID+`"}`)
	var created api.Project
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &created); err != nil || created.Id == "" {
		b.t.Fatalf("create project: %s", reply)
	}
	return created.Id
}

func (b *browser) createChannel(workspace, name string) (id string) {
	b.t.Helper()
	reply := b.read("POST", workspace+"/channels", `{"name":"`+name+`"}`)
	var created api.Channel
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "201 ")), &created); err != nil || created.Id == "" {
		b.t.Fatalf("create channel: %s", reply)
	}
	return created.Id
}
