//go:build !windows

package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/backup"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/config"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/inbox"
	"workbench/internal/local"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/skills"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func moveCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Compare every row, counter and upload without printing private content.
// Only the waiting run's stop fields may change on the team server.
func moveSnapshot(t *testing.T, db *pgxpool.Pool, path, waiting string) map[string]string {
	t.Helper()
	ctx := t.Context()
	state := map[string]string{}
	tx, err := db.Begin(ctx)
	moveCheck(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "SET LOCAL TIME ZONE 'UTC'")
	moveCheck(t, err)
	rows, _ := tx.Query(ctx, `SELECT relname::text, relkind::text FROM pg_class WHERE relnamespace='public'::regnamespace AND relkind IN ('r','S')`)
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Name, Kind string }])
	moveCheck(t, err)
	for _, table := range tables {
		var args []any
		value := "to_jsonb(r)"
		if table.Kind == "S" {
			value = "to_jsonb(r.last_value)"
		}
		if table.Name == "runs" && waiting != "" {
			args = []any{waiting}
			value = `CASE WHEN id=$1 THEN to_jsonb(r) - ARRAY['state','reason','stop_asked_at','ended_at'] ELSE to_jsonb(r) END`
		}
		var digest string
		query := `SELECT md5(coalesce(string_agg(v, ',' ORDER BY v COLLATE "C"),''))
    FROM (SELECT (` + value + `)::text v FROM ` + pgx.Identifier{table.Name}.Sanitize() + ` r) s`
		moveCheck(t, tx.QueryRow(ctx, query, args...).Scan(&digest))
		state[table.Name] = digest
	}
	names, err := os.ReadDir(path)
	moveCheck(t, err)
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(path, name.Name()))
		moveCheck(t, err)
		state["files/"+name.Name()] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	return state
}

func TestMoveFromMacToTeam(t *testing.T) {
	ctx := t.Context()
	check := func(err error) { t.Helper(); moveCheck(t, err) }
	mac := &local.Place{Folder: aHome(t), Port: 8470}
	programs := postgresFolder(t)
	t.Setenv("PATH", filepath.Join(programs, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	app, err := mac.StartDatabase(ctx, programs)
	check(err)
	defer func() { check(app.Stop()) }()
	check(app.Update(ctx, io.Discard))
	db, err := database.Open(ctx, app.Address)
	check(err)
	defer db.Close()
	id := func() string {
		var v string
		check(db.QueryRow(ctx, "SELECT uuidv7()::text").Scan(&v))
		return v
	}
	people := accounts.New(db, false)
	_, err = people.StartHere(ctx, nil)
	check(err)
	code, err := people.SignInHere(ctx, "Ana")
	check(err)
	ana, session, err := people.UseOneTimeCode(ctx, code)
	check(err)
	if ana.Email != "" {
		t.Fatal("expected only a name")
	}
	folder, err := files.OpenFolder(mac.Files())
	check(err)
	// A backup for this Mac still works with only a name. The Backups
	// page warns before saving that a move needs a password.
	beforeName := moveSnapshot(t, db, mac.Files(), "")
	_, err = app.SaveBackup(ctx, io.Discard)
	check(err)
	if !maps.Equal(beforeName, moveSnapshot(t, db, mac.Files(), "")) {
		t.Fatal("saving the name-only account changed its data")
	}
	password := rand.Text()
	ana, err = people.AddPassword(ctx, session, "ana@example.com", password)
	check(err)
	log := events.New(db)
	space, err := workspaces.New(db, log).Create(ctx, ana.ID, "Acme")
	check(err)
	w, u := space.ID, ana.ID
	rooms := channels.New(db, log)
	room, err := rooms.CreatePrivate(ctx, w, u, "plans")
	check(err)
	_, err = rooms.SetNotify(ctx, w, room.ID, u, channels.NotifyAll)
	check(err)
	chat := messages.New(db, log)
	check(chat.SetNotifications(ctx, w, u, inbox.Notifications{HideText: true}))
	first, err := chat.Send(ctx, w, room.ID, u, id(), "Read the plan")
	check(err)
	check(chat.MarkRead(ctx, w, room.ID, "", u, first.Number))
	all := projects.New(db, log)
	project, err := all.Create(ctx, w, u, id(), "Application", "APP", room.ID)
	check(err)
	label, err := all.CreateLabel(ctx, w, project.ID, u, id(), "Review", "teal")
	check(err)
	machines := computers.New(db, log, people)
	hash := computers.HashKey(rand.Text())
	pairing, err := machines.Start(ctx, hash, computers.Details{Name: "Laptop", System: "macOS", Version: "1"}, "127.0.0.1")
	check(err)
	_, err = machines.Claim(ctx, session, w, u, pairing)
	check(err)
	_, err = machines.Accept(ctx, hash)
	check(err)
	machine, err := machines.Find(ctx, hash)
	check(err)
	_, err = machines.SaveFolders(ctx, machine, []computers.Folder{{ApprovalID: id(), ProjectID: project.ID, Name: "app"}})
	check(err)
	check(machines.SaveTools(ctx, machine, computers.Tools{Git: "ready", Coding: []computers.Tool{{Tool: "claude", State: "ready", Version: "1.0.0", Key: "unknown"}}}))
	team := agents.New(db, log, machines)
	agent, err := team.Create(ctx, w, u, agents.Details{ID: id(), Name: "Helper", ComputerID: machine.ID})
	check(err)
	check(team.SetDefault(ctx, w, u, agent.ID))
	library := skills.New(db, log)
	skill, err := library.Create(ctx, w, u, skills.Details{ID: id(), Name: "review", Content: skills.Content{Description: "Check changes", Instructions: "Read the plan"}})
	check(err)
	_, err = library.Give(ctx, w, u, agent.ID, skill.ID, 1)
	check(err)
	queue := runs.New(db, log, tickets.Rights{})
	board := tickets.New(db, log, queue)
	uploads := files.New(db, folder, 1<<20)
	upload := func(text string) string {
		f, err := uploads.Upload(ctx, w, u, "plan.txt", int64(len(text)), strings.NewReader(text))
		check(err)
		return f.ID
	}
	upload("chosen but unsent")
	var waiting string
	var movedTickets []string
	for i, title := range []string{"Write", "Read", "Publish"} {
		item, err := board.Create(ctx, w, u, project.ID, id(), title, "The plan", tickets.Todo)
		check(err)
		movedTickets = append(movedTickets, item.ID)
		links := fmt.Sprintf("%s/w/%s/", mac.Address(), w)
		_, err = chat.SendReply(ctx, w, room.ID, u, item.ThreadID, id(), links+"c/"+room.ID+"?message="+first.ID+" "+links+"p/"+project.ID+"/t/"+item.ID, false, upload(title))
		check(err)
		_, err = board.Change(ctx, w, item.ID, u, tickets.Changes{AddLabels: []string{label.ID}})
		check(err)
		offer, err := queue.Preview(ctx, w, u, item.ID, agent.ID, "", nil)
		check(err)
		_, err = board.Change(ctx, w, item.ID, u, tickets.Changes{AgentID: &agent.ID, Yes: &offer.Yes, Seen: offer.Seen})
		check(err)
		if i == 2 {
			check(db.QueryRow(ctx, "SELECT id::text FROM runs WHERE state='waiting' AND ticket_id=$1", item.ID).Scan(&waiting))
			break
		}
		run, err := queue.Take(ctx, machine, runs.Taking{Question: runs.Question{Start: 1, Count: int64(i + 1)}, Claim: id(), Projects: []string{project.ID}, Places: 1, GoesOn: true})
		check(err)
		if run == nil || run.TicketID != item.ID {
			t.Fatal("agent did not take its ticket")
		}
		check(queue.AddLog(ctx, machine, run.ID, []runs.LogLine{{Number: 1, HappenedAt: time.Now(), Kind: "said", Text: title}}))
		_, err = queue.End(ctx, machine, run.ID, runs.Result{State: runs.Finished, Branch: fmt.Sprintf("agent/APP-%d-1", i+1), Commit: "abc"})
		check(err)
	}
	check(queue.Check(ctx))
	original := moveSnapshot(t, db, mac.Files(), "")
	expected := moveSnapshot(t, db, mac.Files(), waiting)
	saved, err := app.SaveBackup(ctx, io.Discard)
	check(err)
	if saved.Files != 4 || saved.Missing != 0 {
		t.Fatal("the backup missed an upload")
	}
	data, err := os.ReadFile(saved.Path)
	check(err)
	target := dbtest.Empty(t)
	path := t.TempDir()
	dest, err := files.OpenFolder(path)
	check(err)
	server, err := database.Open(ctx, target)
	check(err)
	defer server.Close()
	empty := moveSnapshot(t, server, path, "")
	_, err = backup.RestoreBeside(ctx, target, dest, bytes.NewReader(data), database.Latest()-1)
	if !errors.Is(err, database.ErrNewer) || !strings.Contains(err.Error(), "newer") || !maps.Equal(empty, moveSnapshot(t, server, path, "")) {
		t.Fatal("older server did not refuse safely")
	}
	_, err = backup.Restore(ctx, target, dest, bytes.NewReader(data[:len(data)/2]))
	if err == nil || !strings.Contains(err.Error(), "complete backup") || !maps.Equal(empty, moveSnapshot(t, server, path, "")) {
		t.Fatal("cut-off backup did not fail safely", err)
	}
	const public = "https://team.example.com"
	settings := map[string]string{"DATABASE_URL": target, "FILES_FOLDER": path, "PUBLIC_URL": public, "ONLY_PUBLIC_URL": "true"}
	cfg, err := config.Load(environment(settings))
	check(err)
	var output bytes.Buffer
	check(restoreFrom(ctx, cfg, bytes.NewReader(data), &output))
	if !strings.Contains(output.String(), "connect the computer again") {
		t.Fatal("the team restore missed the app marker")
	}
	if !maps.Equal(expected, moveSnapshot(t, server, path, waiting)) {
		t.Fatal("restored rows, counters or uploads differ")
	}
	var stopped bool
	check(server.QueryRow(ctx, "SELECT state='stopped' AND reason='computer-gone' AND ended_at IS NOT NULL FROM runs WHERE id=$1", waiting).Scan(&stopped))
	if !stopped {
		t.Fatal("run still waits for the Mac")
	}
	used := moveSnapshot(t, server, path, "")
	_, err = backup.Restore(ctx, target, dest, bytes.NewReader(data))
	if !errors.Is(err, backup.ErrDatabaseUsed) || !strings.Contains(err.Error(), "empty") || !maps.Equal(used, moveSnapshot(t, server, path, "")) {
		t.Fatal("used server did not refuse safely")
	}
	check(database.Migrate(ctx, target))
	address, stop := startServer(t, settings)
	defer func() {
		if stop() != 0 {
			t.Error("server did not stop cleanly")
		}
	}()
	req, err := http.NewRequestWithContext(ctx, "GET", address+"/api/v1/health", nil)
	check(err)
	req.Host = "team.example.com"
	reply, err := visitor.Do(req)
	check(err)
	reply.Body.Close()
	if reply.StatusCode != 200 {
		t.Fatal(reply.StatusCode)
	}
	owner, _, err := accounts.New(server, false).SignIn(ctx, ana.Email, password, "127.0.0.1")
	check(err)
	if owner.ID != u {
		t.Fatal("different owner")
	}
	restoredLog := events.New(server)
	restoredQueue := runs.New(server, restoredLog, tickets.Rights{})
	for i, want := range []runs.State{runs.Finished, runs.Finished, runs.Stopped} {
		history, err := restoredQueue.OfTicket(ctx, w, u, movedTickets[i])
		check(err)
		if len(history) != 1 || history[0].State != want || history[0].AgentID != agent.ID {
			t.Errorf("wrong run history for ticket %d", i+1)
		}
	}
	spaces := workspaces.New(server, restoredLog)
	restored, err := spaces.Access(ctx, w, u)
	check(err)
	_, invite, err := spaces.Invite(ctx, restored, u, "Welcome")
	check(err)
	to, err := spaces.LookUp(ctx, invite)
	check(err)
	if to.WorkspaceName != space.Name {
		t.Fatal("wrong workspace")
	}
	if !maps.Equal(original, moveSnapshot(t, db, mac.Files(), "")) {
		t.Error("the Mac changed")
	}
	again, err := os.ReadFile(saved.Path)
	check(err)
	if !bytes.Equal(data, again) {
		t.Error("the saved backup changed")
	}
}
