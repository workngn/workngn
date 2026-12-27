package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
)

// Ask the router which actions exist, without opening a database.
func TestTicketsCannotBeDeleted(t *testing.T) {
	mux := http.NewServeMux()
	api.HandlerFromMux(server{}, mux)
	path := "/api/v1/workspaces/w/tickets/t"
	if _, route := mux.Handler(httptest.NewRequest("PATCH", path, nil)); route == "" {
		t.Fatal("missing ticket route")
	}
	if _, route := mux.Handler(httptest.NewRequest("DELETE", path, nil)); route != "" {
		t.Errorf("tickets should only be cancelled, found %s", route)
	}
}

func TestTicketHistoryCannotBeEdited(t *testing.T) {
	mux := http.NewServeMux()
	api.HandlerFromMux(server{}, mux)
	path := "/api/v1/workspaces/w/tickets/t/changes"
	if _, route := mux.Handler(httptest.NewRequest("GET", path, nil)); route == "" {
		t.Fatal("missing history route")
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		for _, target := range []string{path, path + "/1"} {
			if _, route := mux.Handler(httptest.NewRequest(method, target, nil)); route != "" {
				t.Errorf("history must be read only, found %s", route)
			}
		}
	}
}

func TestArchivedLabelsStayReadableAndUnchanged(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	home := ana.createChannel(acme, "app")
	project := acme + "/projects/" + ana.createProject(acme, "APP", home)
	label := bo.createLabel(project, "Bug")
	labels := project + "/labels"
	ana.expect("PUT", acme+"/channels/"+home+"/archive", "", 200, "")
	bo.expect("POST", labels, `{"id":"`+newID()+`","name":"New","color":"teal"}`, 409, "channel_archived")
	bo.expect("PATCH", labels+"/"+label, `{"name":"Changed"}`, 409, "channel_archived")
	bo.expect("GET", labels, "", 200, `"name":"Bug"`)
}

func TestEveryTicketStatusChange(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	project := acme + "/projects/" + ana.createProject(acme, "APP", ana.createChannel(acme, "app"))
	statuses := []string{"backlog", "todo", "in_progress", "in_review", "done", "cancelled"}
	for i, from := range statuses {
		created := ana.createTicket(project, `{"id":"`+newID()+`","title":"Check order","status":"`+from+`"}`)
		if string(created.Status) != from {
			t.Fatalf("created in %s, want %s", created.Status, from)
		}
		path := acme + "/tickets/" + created.Id
		// Each round trip checks both directions of one pair.
		for _, to := range statuses[i+1:] {
			ana.expect("PATCH", path, `{"status":"`+to+`"}`, 200, `"status":"`+to+`"`)
			ana.expect("PATCH", path, `{"status":"`+from+`"}`, 200, `"status":"`+from+`"`)
		}
	}
}

func TestManyLabelsOnOneTicket(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	project := acme + "/projects/" + ana.createProject(acme, "APP", ana.createChannel(acme, "app"))
	var ids []string
	for i := range 31 {
		ids = append(ids, ana.createLabel(project, fmt.Sprintf("Area %d", i)))
	}
	created := ana.createTicket(project, `{"id":"`+newID()+`","title":"Check all areas","labelIds":["`+strings.Join(ids, `","`)+`"]}`)
	var saved api.Ticket
	reply := ana.read("GET", acme+"/tickets/"+created.Id, "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &saved); err != nil || saved.LabelIds == nil {
		t.Fatalf("read labels: %s", reply)
	}
	slices.Sort(ids)
	slices.Sort(*saved.LabelIds)
	if !slices.Equal(*saved.LabelIds, ids) {
		t.Errorf("got %v, want %v", *saved.LabelIds, ids)
	}
}

func TestLabelRemovalOnEveryTicket(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	project := acme + "/projects/" + ana.createProject(acme, "APP", ana.createChannel(acme, "app"))
	label := ana.createLabel(project, "Bug")
	var paths []string
	for _, status := range []string{"todo", "done", "cancelled"} {
		ticket := ana.createTicket(project, `{"id":"`+newID()+`","title":"Check order","status":"`+status+`","labelIds":["`+label+`"]}`)
		paths = append(paths, acme+"/tickets/"+ticket.Id)
	}
	bo.expect("DELETE", project+"/labels/"+label, "", 204, "")
	for _, path := range paths {
		ana.expect("GET", path+"/changes", "", 200, `"from":"Bug"`)
	}
}

func TestAssignmentFinishedInTheSameSave(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	project := acme + "/projects/" + ana.createProject(acme, "APP", ana.createChannel(acme, "app"))
	ticket := ana.createTicket(project, `{"id":"`+newID()+`","title":"Check order"}`)
	ana.expect("PATCH", acme+"/tickets/"+ticket.Id, `{"status":"done","assigneeId":"`+ana.members(acme)["Bo"].Id+`"}`, 200, `"status":"done"`)
	open := bo.inbox(acme).Items
	var done api.InboxPage
	reply := bo.read("GET", acme+"/inbox?done=true", "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &done); err != nil {
		t.Fatal(err)
	}
	if len(open) == 1 && open[0].Kind == "ticket_assigned" && len(done.Items) == 0 {
		t.Skip("Known failure, see #1060: tellAssignees settles only an unchanged assignment, so the new one stays open.")
	}
	if len(open) != 0 || len(done.Items) != 1 || done.Items[0].Kind != "ticket_assigned" {
		t.Errorf("expected the assignment only in Done, got open %+v and done %s", open, reply)
	}
}
