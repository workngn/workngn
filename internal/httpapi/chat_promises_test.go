package httpapi

import (
	"errors"
	"strings"
	"testing"

	"workbench/internal/files"
	"workbench/internal/messages"
)

func TestSharedFileAndTypedNameSurviveAccountDeletion(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	plan := bo.upload(acme, "plan.txt", "Monday")
	bo.expect("POST", general+"/messages", messageWith(1, "Ask Bo on Friday", plan.Id), 201, "")
	bo.expect("POST", deletion, goodbye(), 204, "")
	ana.expect("GET", general+"/messages", "", 200, "Ask Bo on Friday")
	ana.expect("GET", general+"/messages", "", 200, plan.Id)
	ana.expect("GET", acme+"/files/"+plan.Id, "", 200, "Monday")
}

func TestRestoringBringsBackTicketsAndFiles(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	project := acme + "/projects/" + ana.createProject(acme, "APP", ana.createChannel(acme, "shop"))
	ticket := bo.createTicket(project, `{"id":"`+newID()+`","title":"Missing orders"}`)
	plan := ana.upload(acme, "orders.txt", "Order one")
	ana.expect("POST", general+"/messages", messageWith(1, "", plan.Id), 201, "")
	ana.expect("POST", acme+"/deletion", deleteAcme, 204, "")
	id := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	ana.expect("POST", "/api/v1/deleted-workspaces/"+id+"/restore", "", 200, "")
	bo.expect("GET", acme+"/tickets/"+ticket.Id, "", 200, "Missing orders")
	bo.expect("GET", general+"/messages", "", 200, plan.Id)
	bo.expect("GET", acme+"/files/"+plan.Id, "", 200, "Order one")
}

func TestTwentyWaitingFilesAcrossWorkspaces(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	other := ana.createWorkspace("Other")
	writer := ana.members(acme)["Ana"].Id
	for range 19 {
		ana.upload(acme, "notes.txt", "a")
	}
	upload := func() error {
		_, err := ana.files.Upload(t.Context(), other, writer, "plan.txt", 1, strings.NewReader("b"))
		return err
	}
	if err := upload(); err != nil {
		t.Fatal(err)
	}
	if err := upload(); !errors.Is(err, files.ErrUnsent) {
		t.Errorf("file 21: %v", err)
	}
	bo.upload(acme, "notes.txt", "c")
}

func TestWorkspacesShareFileSpace(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	other := ana.createWorkspace("Other")
	writer := ana.members(acme)["Ana"].Id
	folder, err := files.OpenFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := files.New(ana.pool, folder, 2)
	upload := func(workspace string) error {
		_, err := store.Upload(t.Context(), workspace, writer, "plan.txt", 1, strings.NewReader("a"))
		return err
	}
	for _, id := range []string{strings.TrimPrefix(acme, "/api/v1/workspaces/"), other} {
		if err := upload(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := upload(other); !errors.Is(err, files.ErrFull) {
		t.Errorf("third byte: %v", err)
	}
}

func TestReactionsLeaveTheInboxEmpty(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	ana.expect("POST", general+"/messages", newMessage(1, "Lunch?"), 201, "")
	people := ana.members(acme)
	service := messages.New(ana.pool, ana.log)
	id := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	channel := strings.TrimPrefix(general, acme+"/channels/")
	if err := service.React(t.Context(), id, channel, messageID(1), people["Bo"].Id, "👍", true); err != nil {
		t.Fatal(err)
	}
	ana.expect("GET", general+"/messages", "", 200, `"emoji":"👍"`)
	page, err := service.Inbox(t.Context(), id, people["Ana"].Id, false, "")
	if err != nil || len(page.Items) != 0 {
		t.Errorf("writer's inbox after a reaction: %d items (%v)", len(page.Items), err)
	}
}

func wantChatMatches(t *testing.T, ana *browser, acme, words string, want int) []messages.Result {
	t.Helper()
	service := messages.New(ana.pool, ana.log)
	id := strings.TrimPrefix(acme, "/api/v1/workspaces/")
	page, err := service.Search(t.Context(), id, ana.members(acme)["Ana"].Id, messages.Search{Words: words})
	if err != nil || len(page.Results) != want {
		t.Fatalf("%q: got %d matches, want %d (%v)", words, len(page.Results), want, err)
	}
	return page.Results
}

func TestSearchCannotCombineTwoFileNames(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	first := ana.upload(acme, "winter-plan.txt", "a")
	second := ana.upload(acme, "summer-costs.txt", "b")
	ana.expect("POST", general+"/messages", messageWith(1, "", first.Id, second.Id), 201, "")
	found := wantChatMatches(t, ana, acme, "winter plan", 1)[0].Message.Files
	if len(found) != 2 || found[0].Name != first.Name || found[1].Name != second.Name {
		t.Errorf("the result should name both files: %v", found)
	}
	wantChatMatches(t, ana, acme, "summer costs", 1)
	wantChatMatches(t, ana, acme, "winter costs", 0)
}

func TestSearchRejectsATypo(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	ana.expect("POST", general+"/messages", newMessage(1, "Delivery"), 201, "")
	wantChatMatches(t, ana, acme, "delivery", 1)
	wantChatMatches(t, ana, acme, "delivrey", 0)
}
