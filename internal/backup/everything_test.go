package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"workbench/internal/agents"
	"workbench/internal/ai"
	"workbench/internal/aitest"
	"workbench/internal/answers"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/connected"
	"workbench/internal/connectedtest"
	"workbench/internal/database"
	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/secrets"
	"workbench/internal/skills"
	"workbench/internal/tickets"
	"workbench/internal/unread"
	"workbench/internal/workspaces"
)

// Every table has at least one row, and all of it is there after a restore. Whoever adds a table fills it here.
func TestRestoreEveryTable(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	old := newPlace(t)
	old.fill()
	log := events.New(old.db)
	spaces := workspaces.New(old.db, log)
	space, err := spaces.Access(ctx, old.workspace, old.ana)
	old.check(err)
	_, invite, err := spaces.Invite(ctx, space, old.ana, "Welcome")
	old.check(err)
	cancelled, ended, err := spaces.Invite(ctx, space, old.ana, "")
	old.check(err)
	old.check(spaces.CancelInvitation(ctx, space, old.ana, cancelled.ID))
	// Move both dates back together so the seven-day link has expired.
	stale, expired, err := spaces.Invite(ctx, space, old.ana, "")
	old.check(err)
	_, err = old.db.Exec(ctx, `UPDATE invitations SET created_at = created_at - interval '8 days',
		expires_at = expires_at - interval '8 days' WHERE id = $1`, stale.ID)
	old.check(err)
	bo, session, err := old.people.SignUp(ctx, "Bo", "bo@example.com", password)
	old.check(err)
	_, err = spaces.Join(ctx, invite, bo.ID)
	old.check(err)
	old.people.SetUpMail(discardMail{}, "https://example.com")
	_, _, err = old.people.ChangeEmail(ctx, session, password, "new@example.com")
	old.check(err)
	old.check(old.people.Wait(ctx))
	_, _, err = old.people.CreateReset(ctx, "ana@example.com")
	old.check(err)

	box := secrets.NewBox(secrets.NewKey())
	old.configureAI(space, log, box)
	lastTicket, open, computer := old.makeRuns(space, log, box, bo.ID, session)

	read, err := old.chat.Send(ctx, space.ID, old.channel, old.ana, old.id(), "Ready?")
	old.check(err)
	old.check(old.chat.MarkRead(ctx, space.ID, old.channel, "", old.ana, read.Number))
	last, err := old.chat.Send(ctx, space.ID, old.channel, bo.ID, old.id(), "Yes, <@person:"+old.ana+">")
	old.check(err)
	old.check(old.chat.React(ctx, space.ID, old.channel, read.ID, bo.ID, "👍", true))
	old.check(old.chat.SetNotifications(ctx, space.ID, old.ana, inbox.Notifications{HideText: true}))
	mark := func(p *place) unread.Place {
		places, err := unread.Load(ctx, p.db, space.ID, old.ana)
		p.check(err)
		for _, m := range places {
			if m.ChannelID == old.channel && m.ThreadID == "" {
				return m
			}
		}
		t.Fatal("missing unread mark")
		return unread.Place{}
	}
	before := mark(old)
	if before.ReadTo != read.Number || before.First != last.Number {
		t.Fatalf("wrong starting mark: %+v", before)
	}
	old.checkTables()
	if name := os.Getenv("KEEP_BACKUP"); name != "" { // for testdata/released, see docs/release.md
		copied, _ := old.backUp()
		old.check(os.WriteFile(name, copied, 0o600))
	}
	fresh := old.restoreCopy()
	fresh.check(database.Migrate(ctx, fresh.address))
	fresh.open()
	if after := mark(fresh); after != before {
		t.Errorf("mark was %+v, now %+v", before, after)
	}
	ana, _, err := fresh.people.SignIn(ctx, "ana@example.com", password, "127.0.0.1")
	fresh.check(err)
	if ana.ID != old.ana {
		t.Fatal("signed in to another account")
	}
	log = events.New(fresh.db)
	spaces = workspaces.New(fresh.db, log)
	to, err := spaces.LookUp(ctx, invite)
	fresh.check(err)
	if to.WorkspaceName != space.Name || to.InvitedBy != "Ana" || to.Welcome != "Welcome" {
		t.Error("invite changed")
	}
	sent, err := fresh.chat.Send(ctx, space.ID, old.channel, ana.ID, fresh.id(), "Back")
	fresh.check(err)
	page, err := fresh.chat.List(ctx, space.ID, old.channel, ana.ID, 0)
	fresh.check(err)
	n := len(page.Messages)
	if sent.Number <= last.Number || n < 2 || page.Messages[n-2].ID != last.ID || page.Messages[n-1].ID != sent.ID {
		t.Errorf("expected the new message (%d) immediately after the last restored message (%d)", sent.Number, last.Number)
	}
	guest, _, err := fresh.people.SignUp(ctx, "Sam", "sam@example.com", password)
	fresh.check(err)
	for why, code := range map[string]string{"cancelled": ended, "expired": expired} {
		if _, err := spaces.Join(ctx, code, guest.ID); !errors.Is(err, workspaces.ErrInvitationEnded) {
			t.Errorf("%s invitation: %v", why, err)
		}
	}
	joined, err := spaces.Join(ctx, invite, guest.ID)
	fresh.check(err)
	if joined.ID != space.ID {
		t.Error("joined another workspace")
	}
	queue := runs.New(fresh.db, log, tickets.Rights{})
	next, err := tickets.New(fresh.db, log, queue).Create(ctx, space.ID, ana.ID, lastTicket.ProjectID, fresh.id(), "Next", "", tickets.Todo)
	fresh.check(err)
	if next.Number != lastTicket.Number+1 {
		t.Errorf("ticket %d followed %d", next.Number, lastTicket.Number)
	}

	// Starting the server gives the runner time to return. A restarted runner
	// that no longer has the run reports that loss on its next contact.
	fresh.check(queue.Check(ctx))
	checkState := func(want runs.State) {
		list, err := queue.OfTicket(ctx, space.ID, ana.ID, open.TicketID)
		fresh.check(err)
		if len(list) != 1 || list[0].ID != open.ID || list[0].State != want {
			t.Fatalf("expected the restored run to be %s", want)
		}
	}
	checkState(runs.Working)
	_, _, err = queue.Hear(ctx, computer, runs.Holds{Question: runs.Question{Start: 2, Count: 1}})
	fresh.check(err)
	checkState(runs.Interrupted)
}

type discardMail struct{}

func (discardMail) Send(context.Context, string, string, string) error { return nil }

func (p *place) id() string {
	var id string
	p.check(p.db.QueryRow(p.t.Context(), "SELECT uuidv7()::text").Scan(&id))
	return id
}

func (old *place) checkTables() {
	t := old.t
	rows, _ := old.db.Query(t.Context(), `SELECT format('%I.%I', schemaname, tablename) FROM pg_tables
		WHERE schemaname NOT LIKE 'pg\_%' AND schemaname <> 'information_schema' ORDER BY 1`)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	old.check(err)
	for _, table := range tables {
		var filled bool
		old.check(old.db.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM "+table+")").Scan(&filled))
		if !filled {
			t.Errorf("nothing is in the table %s. Fill it in this test, so that a restore is checked for it too", table)
		}
	}
}

func (old *place) restoreCopy() *place {
	t := old.t
	// No exceptions. Compare all rows, counters and files before startup
	// or another sign-in can change them.
	before := old.content()
	copied, report := old.backUp()
	fresh := emptyPlace(t)
	restored, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(copied))
	fresh.check(err)
	if report.Missing != 0 || restored != report {
		t.Fatalf("backup %+v, restore %+v", report, restored)
	}
	if after := fresh.content(); after != before {
		t.Fatalf("before:\n%safter:\n%s", before, after)
	}
	return fresh
}

// A backup from the version before the newest change of the tables. Today's code fills them first, because it
// may not fit the tables of that version. Then the newest change is taken back.
func TestRestorePreviousSchema(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	old := newPlace(t)
	old.fill()
	config, err := pgx.ParseConfig(old.address)
	old.check(err)
	db := stdlib.OpenDB(*config)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../database/migrations"))
	old.check(err)
	sources := provider.ListSources()
	previous := sources[len(sources)-2].Version
	_, err = provider.DownTo(ctx, previous)
	old.check(err)
	fresh := old.restoreCopy()
	fresh.open()
	version, err := database.Version(ctx, fresh.db)
	fresh.check(err)
	if version != previous || previous >= database.Latest() {
		t.Fatalf("restored version %d, expected previous version %d", version, previous)
	}
	fresh.check(database.Migrate(ctx, fresh.address))
	fresh.check(database.CheckVersion(ctx, fresh.db))
	fresh.workspace, fresh.channel, fresh.ana = old.workspace, old.channel, old.ana
	fresh.say("After upgrade", "another file")
}

func (p *place) configureAI(space workspaces.Workspace, log *events.Log, box *secrets.Box) {
	ctx := p.t.Context()
	fake := new(aitest.Server).Start(p.t)
	service := ai.New(p.db, log, ai.Settings{Secrets: box, Local: []netip.AddrPort{fake.Address}, Bases: map[ai.Company]string{}})
	defer service.Stop()
	provider, err := service.Connect(ctx, space, p.ana, ai.Compatible, ai.NewKey{Address: fake.URL() + "/v1"})
	p.check(err)
	_, err = service.SetPrice(ctx, space, p.ana, provider.ID, "small", &ai.Price{Input: 1, Output: 2}, nil)
	p.check(err)
	_, err = service.Try(ctx, space, p.ana, provider.ID, "small")
	p.check(err)
	p.check(service.CloseNotice(ctx, space, p.ana))
	p.check(service.TurnOn(ctx, space, p.ana, ai.Summaries, provider.ID, "small"))
	p.check(service.AllowPrivate(ctx, space, p.ana, true))
	room, err := channels.New(p.db, log).CreatePrivate(ctx, space.ID, p.ana, "reports")
	p.check(err)
	p.check(service.TurnOnIn(ctx, space.ID, room.ID, p.ana, map[ai.Kind]ai.Agreed{ai.Summaries: {ServiceID: provider.ID, Name: provider.Name()}}))
}

func (p *place) configureTools(space workspaces.Workspace, log *events.Log, box *secrets.Box, owner, agent, program string) string {
	ctx := p.t.Context()
	fake := new(connectedtest.Tool).Start(p.t)
	login := (&connectedtest.Tool{SignIn: &connectedtest.SignIn{}}).Start(p.t)
	tools := connected.New(p.db, log, box, []netip.AddrPort{fake.Address, login.Address})
	defer tools.Stop()
	tools.SetUpSignIn("http://localhost")
	other, err := tools.Add(ctx, space, p.ana, connected.NewTool{Name: "Reports", Address: login.URL()})
	p.check(err)
	_, err = tools.StartSignIn(ctx, space, p.ana, other.ID, tools.Home(), "workngn", nil)
	p.check(err)
	tool, err := tools.Add(ctx, space, p.ana, connected.NewTool{Name: "Errors", Address: fake.URL()})
	p.check(err)
	_, err = tools.Check(ctx, space, p.ana, tool.ID)
	p.check(err)
	for _, id := range []string{tool.ID, program} {
		_, err = tools.SetTool(ctx, space.ID, owner, agent, id, true)
		p.check(err)
	}
	_, err = tools.LimitAction(ctx, space.ID, owner, agent, tool.ID, "close_error", connected.Blocked)
	p.check(err)
	return tool.ID
}

func (p *place) makeAgent(log *events.Log, box *secrets.Box, bo, session, project string) (computers.Known, string, string) {
	ctx := p.t.Context()
	machines := computers.New(p.db, log, p.people)
	hash := computers.HashKey(rand.Text())
	code, err := machines.Start(ctx, hash, computers.Details{Name: "Laptop", System: "macOS", Version: "1"}, "127.0.0.1")
	p.check(err)
	_, err = machines.Claim(ctx, session, p.workspace, bo, code)
	p.check(err)
	_, err = machines.Accept(ctx, hash)
	p.check(err)
	computer, err := machines.Find(ctx, hash)
	p.check(err)
	_, err = machines.SaveFolders(ctx, computer, []computers.Folder{{ApprovalID: p.id(), ProjectID: project, Name: "app", Answers: true}})
	p.check(err)
	p.check(machines.SaveTools(ctx, computer, computers.Tools{Git: "ready", Coding: []computers.Tool{{Tool: "claude", State: "ready", Version: "1.0.0", Key: "unknown"}}}))
	program := p.id()
	p.check(machines.SavePrograms(ctx, computer, []computers.Program{{ID: program, Name: "Notes"}}))

	team := agents.New(p.db, log, machines)
	team.KeepSecrets(box)
	agent, err := team.Create(ctx, p.workspace, bo, agents.Details{ID: p.id(), Name: "Helper", ComputerID: computer.ID})
	p.check(err)
	on := true
	_, err = team.Change(ctx, p.workspace, bo, agent.ID, agents.Change{WorkspaceTools: &on})
	p.check(err)
	_, err = team.Share(ctx, p.workspace, bo, agent.ID, p.ana)
	p.check(err)
	p.check(team.SetDefault(ctx, p.workspace, bo, agent.ID))
	_, err = team.AddSecret(ctx, p.workspace, bo, agent.ID, agents.NewSecret{Name: "REPORTS", Website: "example.com", Value: secrets.NewText(rand.Text())})
	p.check(err)
	library := skills.New(p.db, log)
	skill, err := library.Create(ctx, p.workspace, bo, skills.Details{ID: p.id(), Name: "review", Content: skills.Content{
		Description: "Review changes", Instructions: "Read the checklist", Files: []skills.File{{Path: "checklist.md", Text: "Check spelling"}},
	}})
	p.check(err)
	_, err = library.Give(ctx, p.workspace, bo, agent.ID, skill.ID, 1)
	p.check(err)
	ask := answers.New(p.db, log).Asking(p.workspace, bo, answers.Ask{AgentID: agent.ID, ProjectID: project, ComputerID: computer.ID})
	_, err = p.chat.SendWith(ctx, p.workspace, p.channel, bo, p.id(), "<@agent:"+agent.ID+"> Where are the tests?", ask)
	p.check(err)
	return computer, agent.ID, program
}

func (p *place) makeRuns(space workspaces.Workspace, log *events.Log, box *secrets.Box, bo, session string) (tickets.Ticket, runs.Run, computers.Known) {
	ctx := p.t.Context()
	all := projects.New(p.db, log)
	app, err := all.Create(ctx, p.workspace, p.ana, p.id(), "Application", "APP", p.channel)
	p.check(err)
	label, err := all.CreateLabel(ctx, p.workspace, app.ID, p.ana, p.id(), "Review", "teal")
	p.check(err)
	computer, agent, program := p.makeAgent(log, box, bo, session, app.ID)
	tool := p.configureTools(space, log, box, bo, agent, program)
	queue := runs.New(p.db, log, tickets.Rights{})
	board := tickets.New(p.db, log, queue)
	ticket := func(title string) tickets.Ticket {
		item, err := board.Create(ctx, p.workspace, p.ana, app.ID, p.id(), title, "", tickets.Todo)
		p.check(err)
		return item
	}
	first := ticket("Write the guide")
	second := ticket("Read the guide")
	_, err = board.AddLink(ctx, p.workspace, first.ID, p.ana, tickets.RelatesTo, second.ID)
	p.check(err)
	_, err = board.Change(ctx, p.workspace, first.ID, p.ana, tickets.Changes{AddLabels: []string{label.ID}})
	p.check(err)
	_, err = p.chat.SendReply(ctx, p.workspace, p.channel, bo, first.ThreadID, p.id(), "I can help", false)
	p.check(err)

	var count int64
	start := func(item tickets.Ticket) runs.Run {
		offer, err := queue.Preview(ctx, p.workspace, bo, item.ID, agent, "", nil)
		p.check(err)
		_, err = board.Change(ctx, p.workspace, item.ID, bo, tickets.Changes{AgentID: &agent, Yes: &offer.Yes, Seen: offer.Seen})
		p.check(err)
		count++
		run, err := queue.Take(ctx, computer, runs.Taking{Question: runs.Question{Start: 1, Count: count}, Claim: p.id(), Projects: []string{app.ID}, Places: 2, GoesOn: true})
		p.check(err)
		if run == nil || run.TicketID != item.ID {
			p.t.Fatalf("did not take APP-%d", item.Number)
		}
		return *run
	}
	done := start(first)
	p.check(queue.AddLog(ctx, computer, done.ID, []runs.LogLine{{Number: 1, HappenedAt: time.Now(), Kind: "said", Text: "Writing"}}))
	_, err = queue.LookUp(ctx, computer, done.ID, runs.Lookup{Number: 1, Kind: "suggest-change", About: fmt.Sprintf("APP-%d", second.Number), Change: tickets.Suggested{Title: "Review the guide"}})
	p.check(err)
	_, _, err = queue.OpenTool(ctx, computer, done.ID, tool)
	p.check(err)
	_, err = queue.KeepActions(ctx, computer, done.ID, tool, false)
	p.check(err)
	_, err = queue.NoteCall(ctx, computer, done.ID, runs.Call{Number: 1, ToolID: tool, Action: "close_error", Fields: `{"id":"1"}`})
	p.check(err)
	result := runs.Result{State: runs.Finished, Branch: "agent/APP-1-1", Commit: "abc", Work: &runs.Work{Folder: "APP-1-1", Saved: true, Files: 1}}
	_, err = queue.End(ctx, computer, done.ID, result)
	p.check(err)
	p.check(queue.AddChanges(ctx, computer, done.ID, runs.Piece{Branch: result.Branch, Commit: result.Commit, Work: *result.Work, Shown: true, Last: true,
		Files: []runs.Change{{ChangedFile: runs.ChangedFile{Number: 1, Name: "guide.md", Kind: "added", Added: 1}, Parts: []runs.Place{{NewStart: 1, Lines: []string{"+Welcome"}}}}},
	}))
	_, err = queue.AddComment(ctx, p.workspace, p.ana, done.ID, runs.NewComment{ID: p.id(), Text: "Add an example"})
	p.check(err)

	paused := start(second)
	_, err = queue.Pause(ctx, computer, paused.ID, runs.Result{Stretch: 1, State: runs.Finished, Branch: "agent/APP-2-1", Commit: "def", Work: &runs.Work{Folder: "APP-2-1", Saved: true}}, runs.Asked{Text: "Who will read it?"})
	p.check(err)
	last := ticket("Publish the guide")
	return last, start(last), computer
}
