//go:build darwin || linux

package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/api"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/projects"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
	"workbench/internal/runs"
	"workbench/internal/skills"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func invoiceCopy(t *testing.T, runID string) (desk, copies.Copy) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	write(t, filepath.Join(home, ".gitconfig"), "[user]\n name = Example\n email = test@example.com\n")
	project := filepath.Join(home, "project")
	for _, args := range [][]string{{"init", "-q", "-b", "main", project}, {"-C", project, "commit", "-q", "--allow-empty", "-m", "start"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	c, err := copies.New(filepath.Join(home, "runs"), filepath.Join(home, "settings"))
	if err != nil {
		t.Fatal(err)
	}
	made, err := c.Make(t.Context(), copies.Order{Project: project, Ticket: "APP-1", Run: 1, RunID: runID})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prepare(t.Context(), made.Name, "", time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	return desk{copies: c}, made
}

func invoiceServer(content api.SkillContent) server {
	return server{key: newKey(), address: "https://example.com", client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		data, err := json.Marshal(api.SkillForRun{Name: "invoice", Content: &content})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, err
	})}}
}

func TestSkillWriteFailureNamesFile(t *testing.T) {
	d, made := invoiceCopy(t, aRun.Id)
	run := aRun
	run.Text.Skills = &[]api.AgentTextSkill{{SkillId: testsID, Name: "invoice", Version: 1}}
	// The first file prevents the runner from making the next file's folder.
	const path = "templates/invoices/international/invoice.txt"
	from := invoiceServer(api.SkillContent{Instructions: "Read the invoice", Files: []api.SkillFile{{Path: "templates", Text: "first"}, {Path: path, Text: "second"}}})
	var log string
	folder, list, err := d.giveSkills(t.Context(), from, made, run, func(e tool.Event) { log += e.Text })
	if err == nil || folder != "" || len(list) != 0 {
		t.Fatalf("started with %v, %q: %v", list, folder, err)
	}
	end := notStarted(err, false)
	if end.State != tool.Failed || end.Reason != "no-skills" || !end.Known() || end.Cost != 0 || !strings.Contains(log, path) || strings.Contains(log, made.Folder) {
		t.Errorf("%+v, log %q, error %v", end, log, err)
	}
	if _, err := os.Stat(made.Folder + "-skills"); !os.IsNotExist(err) {
		t.Errorf("partial skill left: %v", err)
	}
}

// A folder import arrives at the server with its source and reviewed texts.
func invoiceImport() skills.Content {
	c := skills.Content{Description: "For invoices", Instructions: "See templates/invoice.txt and tables/items.csv.", Files: []skills.File{
		{Path: "templates/invoice.txt", Text: "Total: {{total}}\n"},
		{Path: "tables/items.csv", Text: "item,price\r\npen,2\r\n"},
		{Path: "scripts/total.sh", Text: "echo total\n"},
		{Path: "scripts/check.sh", Text: "echo check\n"},
	}}
	for i := 0; i < 26; i++ {
		c.Files = append(c.Files, skills.File{Path: fmt.Sprintf("templates/parts/%02d.txt", i), Text: fmt.Sprintf("  Part %d €\n", i)})
	}
	return c
}

func checkInvoice(t *testing.T, run api.RunForRunner, content skills.Content) {
	t.Helper()
	d, made := invoiceCopy(t, run.Id)
	reply := api.SkillContent{Description: content.Description, Instructions: content.Instructions}
	for _, f := range content.Files {
		reply.Files = append(reply.Files, api.SkillFile{Path: f.Path, Text: f.Text})
	}
	folder, list, err := d.giveSkills(t.Context(), invoiceServer(reply), made, run, func(tool.Event) {})
	if err != nil || len(list) != 1 || list[0].File != filepath.Join(folder, "invoice", "SKILL.md") {
		t.Fatalf("skills %v: %v", list, err)
	}
	original := invoiceImport()
	want := append(original.Files, skills.File{Path: "SKILL.md", Text: original.Instructions})
	if len(content.Files) != 30 {
		t.Errorf("got %d files", len(content.Files))
	}
	for _, f := range want {
		path := filepath.Join(folder, "invoice", f.Path)
		got, err := os.ReadFile(path)
		if err != nil || string(got) != f.Text {
			t.Errorf("%s changed: %v", f.Path, err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0111 != 0 {
			t.Errorf("%s missing or executable", f.Path)
		}
	}
	gone, err := process.CheckGone(filepath.Join(t.TempDir(), "record"), run.Id)
	if err != nil {
		t.Fatal(err)
	}
	result, err := d.copies.Save(t.Context(), made.Name, gone, nil)
	if err != nil || len(result.Files) != 0 || result.Commit != "" {
		t.Fatalf("project changes: %+v, %v", result, err)
	}
}

func TestThirtyFilesBesideCopy(t *testing.T) {
	run := aRun
	run.Text.Skills = &[]api.AgentTextSkill{{SkillId: testsID, Name: "invoice", Version: 1}}
	checkInvoice(t, run, invoiceImport())
}

func TestThirtyFilesFromApprovedImport(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := database.Open(ctx, dbtest.Pooled(dbtest.Ready(t, database.Migrate)))
	must(err)
	defer pool.Close()
	log := events.New(pool)
	owner, _, err := accounts.New(pool, true).SignUp(ctx, "Ana", "ana@example.com", newUUID())
	must(err)
	space, err := workspaces.New(pool, log).Create(ctx, owner.ID, "Acme")
	must(err)
	var channel, agent string
	computer := computers.Known{WorkspaceID: space.ID}
	must(pool.QueryRow(ctx, "SELECT id::text FROM channels WHERE workspace_id=$1 LIMIT 1", space.ID).Scan(&channel))
	project, err := projects.New(pool, log).Create(ctx, space.ID, owner.ID, newUUID(), "App", "APP", channel)
	must(err)
	must(pool.QueryRow(ctx, `INSERT INTO computers(workspace_id,user_id,name,system,version,key_hash)
 VALUES ($1,$2,'Laptop','macOS','1',uuid_send(gen_random_uuid())) RETURNING id::text`, space.ID, owner.ID).Scan(&computer.ID))
	must(pool.QueryRow(ctx, `INSERT INTO agents(id,workspace_id,owner_id,computer_id,name,instructions)
 VALUES(gen_random_uuid(),$1,$2,$3,'Reviewer','') RETURNING id::text`, space.ID, owner.ID, computer.ID).Scan(&agent))
	_, err = pool.Exec(ctx, `INSERT INTO approved_folders(computer_id,workspace_id,project_id,approval_id,folder)
 VALUES ($1,$2,$3,gen_random_uuid(),'app')`, computer.ID, space.ID, project.ID)
	must(err)

	all := skills.New(pool, log)
	saved, err := all.Create(ctx, space.ID, owner.ID, skills.Details{ID: testsID, Name: "invoice", Source: "the folder invoice", Content: invoiceImport()})
	must(err)
	_, err = all.Give(ctx, space.ID, owner.ID, agent, saved.ID, 1)
	must(err)
	queue := runs.New(pool, log, tickets.Rights{})
	board := tickets.New(pool, log, queue)
	ticket, err := board.Create(ctx, space.ID, owner.ID, project.ID, newUUID(), "Check invoice", "", tickets.Backlog)
	must(err)
	offer, err := queue.Preview(ctx, space.ID, owner.ID, ticket.ID, agent, "", nil)
	must(err)
	todo := tickets.Todo
	_, err = board.Change(ctx, space.ID, ticket.ID, owner.ID, tickets.Changes{Status: &todo, AgentID: &agent, Yes: &offer.Yes, Seen: offer.Seen})
	must(err)
	taken, err := queue.Take(ctx, computer, runs.Taking{Question: runs.Question{Start: 1, Count: 1}, Claim: newUUID(), Projects: []string{project.ID}, Places: 1})
	must(err)
	if taken == nil {
		t.Fatal("run not offered")
	}
	text, err := queue.ForAgent(ctx, *taken)
	must(err)
	if len(text.Skills) != 1 || text.Skills[0].Number != 1 {
		t.Fatalf("approved skills: %v", text.Skills)
	}
	approved := text.Skills[0]
	run := aRun
	run.Id = taken.ID
	run.Text.Skills = &[]api.AgentTextSkill{{SkillId: approved.ID, Name: approved.Name, Version: approved.Number}}

	// Save and accept a replacement between choosing the run and reading its files.
	number, err := queue.FetchSkill(ctx, computer, run.Id, approved.ID)
	must(err)
	_, err = all.Edit(ctx, space.ID, owner.ID, saved.ID, 1, skills.Content{Description: "New", Instructions: "Different"}, "")
	must(err)
	_, err = all.Give(ctx, space.ID, owner.ID, agent, saved.ID, 2)
	must(err)
	again, err := queue.FetchSkill(ctx, computer, run.Id, approved.ID)
	must(err)
	if number != 1 || again != 1 {
		t.Fatalf("versions %d, %d", number, again)
	}
	name, content, err := all.ForAgent(ctx, space.ID, approved.ID, again)
	must(err)
	if name != approved.Name {
		t.Fatal(name)
	}
	checkInvoice(t, run, content)
}
