package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"workbench/internal/api"
)

func (b *browser) createLabel(project, name string) (id string) {
	b.t.Helper()
	var label api.Label
	got := b.read("POST", project+"/labels", `{"id":"`+newID()+`","name":"`+name+`","color":"teal"}`)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(got, "201 ")), &label); err != nil {
		b.t.Fatalf("%s: %v", got, err)
	}
	return label.Id
}

func TestLabels(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	home := strings.TrimPrefix(general, acme+"/channels/")
	app, web := acme+"/projects/"+ana.createProject(acme, "APP", home), acme+"/projects/"+ana.createProject(acme, "WEB", home)
	bug, other := ana.createLabel(app, "Bug"), ana.createLabel(web, "Bug")
	bo.expect("GET", app+"/labels", "", 200, `{"labels":[{"color":"teal","id":"`+bug+`","name":"Bug"}]}`)

	bo.expect("POST", app+"/labels", `{"id":"`+newID()+`","name":" bug ","color":"pink"}`, 409, "label_taken")
	bo.expect("POST", app+"/labels", `{"id":"`+newID()+`","name":" ","color":"pink"}`, 400, "1 to 30 characters")
	bo.expect("POST", app+"/labels", `{"id":"`+newID()+`","name":"Red","color":"red"}`, 400, "invalid_request")
	bo.expect("PATCH", app+"/labels/"+other, `{"name":"Mine"}`, 404, "not_found") // it's in the other project
	bo.expect("DELETE", app+"/labels/"+other, "", 404, "not_found")
	bo.expect("PATCH", app+"/labels/"+bug, `{"name":"Defect","color":"pink"}`, 200, `"name":"Defect"`)

	ticket := ana.createTicket(app, `{"id":"`+newID()+`","title":"Login fails"}`)
	bo.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"addLabelIds":["`+other+`"]}`, 400, "This label doesn't exist any more.")
	bo.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"addLabelIds":["`+bug+`"]}`, 200, `"labelIds":["`+bug+`"]`)
	bo.expect("GET", app+"/tickets", "", 200, `"labelIds":["`+bug+`"]`)
	bo.expect("DELETE", app+"/labels/"+bug, "", 204, "")
	if got := bo.read("GET", app+"/tickets", ""); strings.Contains(got, bug) {
		t.Errorf("a deleted label is still on a ticket: %s", got)
	}
	bo.expect("GET", acme+"/tickets/"+ticket.Id+"/changes", "", 200, `"to":"Defect"`)
}
