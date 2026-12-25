package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

const approvalOne, approvalTwo = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"

func folderList(approvalID, projectID, name string) string {
	return `{"folders":[{"approvalId":"` + approvalID + `","projectId":"` + projectID + `","name":"` + name + `"}]}`
}

const runnerFolders = "/api/v1/runner/folders"

// Bo approves a folder on his computer, and everyone who can see the project sees it on the page.
// Removing it there counts at once, and the computer confirms it.
func TestAFolderIsShownAndRemoved(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Minute)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	bos := bo.connected(acme)
	folders := acme + "/computers/" + bos.id + "/folders"
	bos.expect("GET", "/api/v1/runner/projects/app", "", 200, `"id":"`+project+`"`)
	bos.expect("GET", "/api/v1/runner/projects/NOPE", "", 404, `"not_found"`)
	ana.expect("GET", folders, "", 200, `{"folders":[]}`)
	open := bos.online(hello)
	page := ana.watch(acme, "")
	page.next()

	bos.expect("PUT", runnerFolders, folderList(approvalOne, project, "web-app"), 200, `{"removed":[]}`)
	if news := page.next(); news.Kind != api.ComputersChanged {
		t.Errorf("%+v", news)
	}
	ana.expect("GET", folders, "", 200, `"name":"web-app","prefix":"APP"`)
	ana.expect("DELETE", folders+"/"+project, "", 403, `"not_yours"`) // although she owns the workspace
	bo.expect("DELETE", folders+"/"+unknownID, "", 404, `"not_found"`)
	bo.expect("DELETE", folders+"/"+project, "", 204, "")
	bo.expect("DELETE", folders+"/"+project, "", 204, "")
	ana.expect("GET", folders, "", 200, `"removed":true`)
	if message := open.next(); message.Kind != api.Folders {
		t.Errorf("the computer hears %+v", message)
	}
	// Its list still has the folder. The server names the removed one until it's gone.
	for range 2 {
		bos.expect("PUT", runnerFolders, folderList(approvalOne, project, "web-app"), 200, `{"removed":["`+approvalOne+`"]}`)
	}
	bos.expect("PUT", runnerFolders, `{"folders":[]}`, 200, `{"removed":[]}`)
	ana.expect("GET", folders, "", 200, `{"folders":[]}`)

	// A new yes on the computer counts, also if the page removed the one before it.
	bos.expect("PUT", runnerFolders, folderList(approvalOne, project, "web-app"), 200, "")
	bo.expect("DELETE", folders+"/"+project, "", 204, "")
	bos.expect("PUT", runnerFolders, folderList(approvalTwo, project, "web-app-2"), 200, `{"removed":[]}`)
	ana.expect("GET", folders, "", 200, `"removed":false`)
	bo.expect("DELETE", acme+"/computers/"+bos.id, "", 204, "")
	ana.expect("GET", folders, "", 200, `{"folders":[]}`)
	bos.expect("PUT", runnerFolders, `{"folders":[]}`, 403, `"computer_disconnected"`)
}

// A computer can only name projects that its owner can see. Others look like missing ones.
func TestFoldersOfHiddenProjects(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	secret := ana.privateChannel(acme, "secret-plans")
	project := ana.createProject(acme, "SEC", strings.TrimPrefix(secret, acme+"/channels/"))
	bos, anas := bo.connected(acme), ana.connected(acme)
	bos.expect("GET", "/api/v1/runner/projects/SEC", "", 404, `"not_found"`)
	bos.expect("PUT", runnerFolders, folderList(approvalOne, project, "x"), 200, `{"removed":[]}`)
	ana.expect("GET", acme+"/computers/"+bos.id+"/folders", "", 200, `{"folders":[]}`)
	anas.expect("PUT", runnerFolders, folderList(approvalTwo, project, "plans"), 200, "")
	folders := acme + "/computers/" + anas.id + "/folders"
	ana.expect("GET", folders, "", 200, "plans")
	bo.expect("GET", folders, "", 200, `{"folders":[]}`)
	bo.expect("DELETE", folders+"/"+project, "", 404, `"not_found"`)

	// Bo loses sight of a project after its folder was removed. The computer must still hear that.
	person := secret + "/members/" + ana.members(acme)["Bo"].Id
	ana.expect("PUT", person, "", 204, "")
	bos.expect("PUT", runnerFolders, folderList(approvalOne, project, "x"), 200, "")
	bo.expect("DELETE", acme+"/computers/"+bos.id+"/folders/"+project, "", 204, "")
	ana.expect("DELETE", person, "", 204, "")
	bos.expect("PUT", runnerFolders, folderList(approvalOne, project, "x"), 200, approvalOne)

	other := "/api/v1/workspaces/" + bo.createWorkspace("Second")
	bo.expect("GET", other+"/computers/"+anas.id+"/folders", "", 404, `"not_found"`)
	bo.connected(other).expect("PUT", runnerFolders, folderList(approvalOne, project, "x"), 200, `{"removed":[]}`)
}

// Before a yes, the computer names everyone else who can use an agent there.
func TestWhoAFolderOpensTo(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	bos := bo.connected(acme)
	people := func() string {
		var project api.RunnerProject
		if err := json.Unmarshal([]byte(strings.TrimPrefix(bos.read("GET", "/api/v1/runner/projects/APP", ""), "200 ")), &project); err != nil {
			t.Fatal(err)
		}
		return strings.Join(project.People, ",")
	}
	agent := newID()
	bo.expect("POST", acme+"/agents", `{"id":"`+agent+`","name":"Claude","instructions":"","computerId":"`+bos.id+`"}`, 201, "")
	if got := people(); got != "" {
		t.Errorf("%q, but only Bo can", got)
	}
	bo.expect("PUT", acme+"/agents/"+agent+"/users/"+ana.members(acme)["Ana"].Id, "", 200, "")
	if got := people(); got != "Ana" {
		t.Errorf("%q", got)
	}
	bo.expect("PUT", acme+"/agents/"+agent+"/archive", "", 200, "")
	if got := people(); got != "" {
		t.Errorf("%q, but the agent is archived", got)
	}
}

// The app's window offers these projects. A computer hears only of those that its owner can see now.
func TestProjectsToChooseFrom(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	const address = "/api/v1/runner/projects"
	bos, anas := bo.connected(acme), ana.connected(acme)
	bos.expect("GET", address, "", 200, `{"projects":[]}`)
	open := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	secret := ana.privateChannel(acme, "secret-plans")
	hidden := ana.createProject(acme, "SEC", strings.TrimPrefix(secret, acme+"/channels/"))
	sees := func(who string, got string, wantHidden bool) {
		t.Helper()
		if !strings.HasPrefix(got, "200 ") || !strings.Contains(got, open) || !strings.Contains(got, `"prefix":"APP"`) ||
			strings.Contains(got, hidden) != wantHidden || strings.Contains(got, "SEC") != wantHidden {
			t.Errorf("%s: %s", who, got)
		}
	}
	sees("Ana", anas.read("GET", address, ""), true)
	sees("Bo, not in the channel", bos.read("GET", address, ""), false)
	person := secret + "/members/" + ana.members(acme)["Bo"].Id
	ana.expect("PUT", person, "", 204, "")
	sees("Bo, in the channel", bos.read("GET", address, ""), true)
	ana.expect("DELETE", person, "", 204, "")
	sees("Bo, removed from it", bos.read("GET", address, ""), false)

	// In another workspace, the same person's computer hears nothing of this one.
	other := "/api/v1/workspaces/" + bo.createWorkspace("Second")
	bo.connected(other).expect("GET", address, "", 200, `{"projects":[]}`)

	ana.expect("PUT", secret+"/archive", "", 200, "") // makes its projects read-only
	sees("Ana, after archiving", anas.read("GET", address, ""), false)
	bo.expect("DELETE", acme+"/computers/"+bos.id, "", 204, "")
	bos.expect("GET", address, "", 403, `"computer_disconnected"`)
	bo.expect("GET", address, "", 401, "") // a person's sign-in is no key
}

func TestBadFolderLists(t *testing.T) {
	t.Parallel()
	_, bo, acme, _ := twoInAcme(t)
	bos := bo.connected(acme)
	one := strings.TrimSuffix(strings.TrimPrefix(folderList(approvalOne, unknownID, "x"), `{"folders":[`), `]}`)
	for _, body := range []string{
		`{"folders":[` + one + `,` + one + `]}`, folderList("x", unknownID, "x"), folderList(approvalOne, "x", "x"),
		folderList(approvalOne, unknownID, ""), folderList(approvalOne, unknownID, strings.Repeat("a", 256)), folderList(approvalOne, unknownID, `a\nb`),
	} {
		bos.expect("PUT", runnerFolders, body, 400, `"invalid_request"`)
	}
}
