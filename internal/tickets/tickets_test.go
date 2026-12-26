package tickets_test

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/channels"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/tickets"
	"workbench/internal/unread"
	"workbench/internal/workspaces"
)

func TestCreateListAndGet(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first, err := s.Create(t.Context(), s.acme, s.bo, s.web, newID(), "  Login fails ", "\n\nCapital **letters**\r\n  fail \n", "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Number != 1 || first.Title != "Login fails" || first.Description != "Capital **letters**\n  fail" || first.Status != tickets.Todo ||
		first.ProjectID != s.web || first.CreatorID != s.bo || first.CreatorName != "bo" || first.ChannelID != s.app || first.CreatedAt.IsZero() {
		t.Errorf("%+v", first)
	}
	second := s.create(t, s.ana, "Search is slow")
	if second.Number != 2 || second.Description != "" {
		t.Errorf("%+v", second)
	}
	// Every project counts for itself.
	if other, err := s.Create(t.Context(), s.acme, s.ana, s.project(t, "SHOP"), newID(), "x", "", ""); err != nil || other.Number != 1 {
		t.Errorf("%+v %v", other, err)
	}

	list := s.list(t, s.ana)
	withoutText := first
	withoutText.Description = ""
	if len(list) != 2 || list[0] != second || list[1] != withoutText { // newest first, without descriptions
		t.Errorf("%+v", list)
	}
	if got, err := s.Get(t.Context(), s.acme, first.ID, s.ana); err != nil || got != first {
		t.Errorf("%+v %v", got, err)
	}

	// The thread starts with a line in the home channel, and people can talk below it.
	page, err := s.messages.List(t.Context(), s.acme, s.app, s.ana, 0)
	if err != nil || len(page.Messages) != 3 {
		t.Fatalf("%+v %v", page, err)
	}
	start := page.Messages[0]
	if start.ID != first.ThreadID || start.Text != "bo created WEB-1" || !start.Notice || start.AuthorID != s.bo {
		t.Errorf("%+v", start)
	}
	if _, err := s.messages.SendReply(t.Context(), s.acme, s.app, s.ana, first.ThreadID, newID(), "Which browser?", false); err != nil {
		t.Error(err)
	}
}

func TestTexts(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for _, bad := range []string{"", " ", "a\nb", "a\x00b", "\u200b", strings.Repeat("é", 201)} {
		if _, err := s.Create(t.Context(), s.acme, s.ana, s.web, newID(), bad, "", ""); !errors.Is(err, tickets.ErrInvalidTitle) {
			t.Errorf("title %+q: %v", bad, err)
		}
	}
	for _, bad := range []string{"a\x00b", strings.Repeat("é", 10_001)} {
		if _, err := s.Create(t.Context(), s.acme, s.ana, s.web, newID(), "x", bad, ""); !errors.Is(err, tickets.ErrInvalidDescription) {
			t.Errorf("description of %d bytes: %v", len(bad), err)
		}
	}
	if _, err := s.Create(t.Context(), s.acme, s.ana, s.web, "7", "x", "", ""); !errors.Is(err, tickets.ErrInvalidID) {
		t.Errorf("not an ID: %v", err)
	}
	if got, err := s.Create(t.Context(), s.acme, s.ana, s.web, newID(), strings.Repeat("é", 200), strings.Repeat("é", 10_000), ""); err != nil || got.Number != 1 {
		t.Errorf("the longest: number %d, %v", got.Number, err) // and nothing above took a number
	}
}

// The first answer got lost, so the page asks again with the same ID.
func TestCreatingAgainWithTheSameID(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first := s.create(t, s.ana, "Login fails")
	before := s.recorded(t)
	again := func(person, project string) (tickets.Ticket, error) {
		return s.Create(t.Context(), s.acme, person, project, first.ID, "Something else", "", "")
	}
	if got, err := again(s.ana, s.web); err != nil || got != first {
		t.Errorf("%+v %v", got, err)
	}
	if got, err := again(s.bo, s.project(t, "SHOP")); !errors.Is(err, tickets.ErrIDTaken) || got != (tickets.Ticket{}) {
		t.Errorf("in another project: %+v %v", got, err)
	}
	if after := s.recorded(t); after != before+1 { // the one is the new project
		t.Errorf("%d changes, before %d", after, before)
	}
	// It's there, whatever happened to its channel since.
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if got, err := again(s.ana, s.web); err != nil || got != first {
		t.Errorf("archived: %+v %v", got, err)
	}
	if _, err := s.Create(t.Context(), s.acme, s.ana, s.web, newID(), "x", "", ""); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("a new one in an archived channel: %v", err)
	}
	if got := s.list(t, s.ana); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

// 20 people create 50 tickets each at once, and send every third one twice.
func TestNumbersNeverRepeat(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.exec(t, `INSERT INTO users (name, email, password_hash) SELECT 'p' || n, 'p' || n || '@example.com', '-' FROM generate_series(1, 20) AS n`)
	s.exec(t, `INSERT INTO members (workspace_id, user_id, role) SELECT '`+s.acme+`', id, 'member' FROM users WHERE name LIKE 'p%'`)
	var people []string
	if err := s.pool.QueryRow(t.Context(), "SELECT array_agg(id::text) FROM users WHERE name LIKE 'p%'").Scan(&people); err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for _, person := range people {
		all.Go(func() {
			for n := range 50 {
				id := newID()
				var both sync.WaitGroup
				var got [2]tickets.Ticket
				for try := range 1 + (n%3)/2 {
					both.Go(func() {
						var err error
						if got[try], err = s.Create(t.Context(), s.acme, person, s.web, id, "x", "", ""); err != nil {
							t.Error(err)
						}
					})
				}
				both.Wait()
				if n%3 == 2 && got[0] != got[1] {
					t.Errorf("sent twice: %+v and %+v", got[0], got[1])
				}
			}
		})
	}
	all.Wait()
	list := s.list(t, s.ana)
	slices.Reverse(list)
	if len(list) != 1000 {
		t.Fatalf("%d tickets, want 1000", len(list))
	}
	for i, ticket := range list {
		if ticket.Number != i+1 {
			t.Fatalf("ticket %d has number %d", i+1, ticket.Number)
		}
	}
}

// The save fails at its very last step. Then the number goes to the next ticket, and nobody ever saw it.
func TestAFailedSaveLeavesNothing(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.create(t, s.ana, "one")
	before := s.recorded(t)
	s.exec(t, "ALTER TABLE tickets ADD CONSTRAINT broken CHECK (title <> 'two')")
	if _, err := s.Create(t.Context(), s.acme, s.ana, s.web, newID(), "two", "", ""); err == nil {
		t.Fatal("it was saved")
	}
	page, err := s.messages.List(t.Context(), s.acme, s.app, s.ana, 0)
	if err != nil || len(page.Messages) != 1 || s.recorded(t) != before {
		t.Errorf("%+v %v, %d changes, before %d", page, err, s.recorded(t), before)
	}
	if got := s.create(t, s.ana, "three"); got.Number != 2 {
		t.Errorf("%+v", got)
	}
}

// Ana changes the prefix while Bo creates the first ticket. Whoever is first, the line in the
// channel says the prefix that the project keeps.
func TestTheFirstTicketAndANewPrefix(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for range 20 {
		project := s.project(t, "OLD")
		prefix := "NEW"
		var both sync.WaitGroup
		both.Go(func() {
			if _, err := s.projects.Change(t.Context(), s.acme, project, s.ana, projects.Changes{Prefix: &prefix}); err != nil && !errors.Is(err, projects.ErrPrefixFixed) {
				t.Error(err)
			}
		})
		both.Go(func() {
			if _, err := s.Create(t.Context(), s.acme, s.bo, project, newID(), "x", "", ""); err != nil {
				t.Error(err)
			}
		})
		both.Wait()
		var now, line string
		if err := s.pool.QueryRow(t.Context(), `SELECT p.prefix, m.text FROM projects AS p JOIN tickets AS t ON t.project_id = p.id
			JOIN messages AS m ON m.id = t.thread_id WHERE p.id = $1`, project).Scan(&now, &line); err != nil {
			t.Fatal(err)
		}
		if line != "bo created "+now+"-1" {
			t.Errorf("the prefix is %s, but the line says %q", now, line)
		}
		s.exec(t, "DELETE FROM tickets")
		s.exec(t, "DELETE FROM projects WHERE id = '"+project+"'")
	}
}

func TestOpenPagesHearAboutIt(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	ticket := s.create(t, s.ana, "x")
	list, err := s.log.After(t.Context(), s.acme, before)
	if err != nil || len(list) != 2 || list[0].Kind != events.MessageSent || list[0].MessageID != ticket.ThreadID ||
		list[1].Kind != events.TicketsChanged || list[1].ChannelID != s.app {
		t.Errorf("%+v %v", list, err)
	}
}

func TestWhoMayNot(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ticket := s.create(t, s.ana, "x")
	// Cy asks through their own workspace, where Acme's IDs mean nothing.
	_, createErr := s.Create(t.Context(), s.other, s.cy, s.web, newID(), "x", "", "")
	_, listErr := s.List(t.Context(), s.other, s.web, s.cy)
	_, getErr := s.Get(t.Context(), s.other, ticket.ID, s.cy)
	if !errors.Is(createErr, projects.ErrNotFound) || !errors.Is(listErr, projects.ErrNotFound) || !errors.Is(getErr, tickets.ErrNotFound) {
		t.Errorf("%v, %v, %v", createErr, listErr, getErr)
	}
	for _, id := range []string{missing, "nope"} {
		if _, err := s.Get(t.Context(), s.acme, id, s.ana); !errors.Is(err, tickets.ErrNotFound) {
			t.Errorf("get %s: %v", id, err)
		}
		if _, err := s.List(t.Context(), s.acme, id, s.ana); !errors.Is(err, projects.ErrNotFound) {
			t.Errorf("list %s: %v", id, err)
		}
	}
	// Bo leaves. The tickets that Bo created stay.
	bos := s.create(t, s.bo, "Bo's")
	bos, err := s.Change(t.Context(), s.acme, bos.ID, s.ana, tickets.Changes{AssigneeID: &s.bo})
	if err != nil || bos.AssigneeLeft {
		t.Fatalf("%+v %v", bos, err)
	}
	s.exec(t, "UPDATE members SET removed_at = now() WHERE user_id = '"+s.bo+"'")
	bos.AssigneeLeft = true
	if _, err := s.Create(t.Context(), s.acme, s.bo, s.web, newID(), "x", "", ""); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("after leaving: %v", err)
	}
	if got, err := s.Get(t.Context(), s.acme, bos.ID, s.ana); err != nil || got != bos {
		t.Errorf("%+v %v", got, err)
	}
}

// An archived agent keeps its ticket, which says so until it comes back.
func TestAnArchivedAgentKeepsItsTicket(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ticket := s.create(t, s.ana, "x")
	s.exec(t, `
		WITH mac AS (
			INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash) VALUES ('`+s.acme+`', '`+s.bo+`', 'Mac', 'macOS', '1', 'x') RETURNING id
		), made AS (
			INSERT INTO agents (id, workspace_id, owner_id, computer_id, name, instructions)
			SELECT gen_random_uuid(), '`+s.acme+`', '`+s.bo+`', id, 'Rex', '' FROM mac RETURNING id
		)
		UPDATE tickets SET agent_id = made.id FROM made WHERE tickets.id = '`+ticket.ID+`'`)
	for _, archived := range []bool{false, true, false} {
		s.exec(t, "UPDATE agents SET archived_at = CASE WHEN "+strconv.FormatBool(archived)+" THEN now() END")
		if got, err := s.Get(t.Context(), s.acme, ticket.ID, s.ana); err != nil || got.AgentName != "Rex" || got.AssigneeLeft != archived {
			t.Errorf("archived %v: %+v %v", archived, got, err)
		}
	}
}

// The line about a new ticket is news for whoever is in the home channel and can see it.
func TestANewTicketIsUnread(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	if _, err := s.channels.Join(t.Context(), s.acme, s.app, s.bo); err != nil {
		t.Fatal(err)
	}
	signals, done := s.log.SubscribeState(s.acme, s.bo)
	defer done()
	hears := func() bool {
		select {
		case <-signals:
			return true
		default:
			return false
		}
	}
	hears() // whatever came before
	news := func(person string) []unread.Place {
		places, err := unread.Load(t.Context(), s.pool, s.acme, person)
		if err != nil {
			t.Fatal(err)
		}
		return places
	}

	s.create(t, s.ana, "Login fails")
	if got := news(s.bo); len(got) != 1 || got[0].ChannelID != s.app || got[0].ThreadID != "" || got[0].First != got[0].Newest {
		t.Errorf("unread for Bo: %+v", got)
	}
	if !hears() {
		t.Error("Bo's open pages weren't told")
	}
	if got := news(s.ana); len(got) != 0 {
		t.Errorf("unread for Ana, who created it: %+v", got)
	}

	s.exec(t, "CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid) LANGUAGE sql STABLE AS "+
		"$$ SELECT id FROM channels WHERE workspace_id = workspace AND (name <> 'app' OR person = '"+s.ana+"') $$")
	s.create(t, s.ana, "Secret")
	if got := news(s.bo); len(got) != 0 {
		t.Errorf("unread in a channel that Bo can't see: %+v", got)
	}
	if hears() {
		t.Error("Bo's open pages were told about a channel that he can't see")
	}
}

const onlyMembersSee = `CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid)
	RETURNS TABLE (channel_id uuid) LANGUAGE sql STABLE AS $$
	SELECT m.channel_id FROM channel_members AS m WHERE m.workspace_id = workspace AND m.user_id = person $$`

func TestAHiddenTicketLooksLikeAMissingOne(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ticket := s.create(t, s.ana, "Secret")
	general := s.general(t)
	open, err := s.projects.Create(t.Context(), s.acme, s.ana, newID(), "Open", "OPEN", general)
	if err != nil {
		t.Fatal(err)
	}
	// This one's thread is in #app, but its project is at home in #general.
	mixed, err := s.Create(t.Context(), s.acme, s.ana, open.ID, newID(), "Mixed", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.exec(t, "UPDATE tickets SET thread_id = (SELECT id FROM messages WHERE text = 'hello') WHERE id = '"+mixed.ID+"'")
	// And this one the other way around.
	other := s.create(t, s.ana, "Other way")
	if _, err := s.messages.Send(t.Context(), s.acme, general, s.ana, newID(), "hello all"); err != nil {
		t.Fatal(err)
	}
	s.exec(t, "UPDATE tickets SET thread_id = (SELECT id FROM messages WHERE text = 'hello all') WHERE id = '"+other.ID+"'")
	s.exec(t, onlyMembersSee)

	// Someone else holds everything about the hidden ones. If Bo had to wait, Bo would notice that they exist.
	holding, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Rollback(t.Context())
	if _, err := holding.Exec(t.Context(), "SELECT 1 FROM channels, projects, tickets WHERE channels.name = 'app' AND projects.id = $1 FOR UPDATE", s.web); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, id := range []string{ticket.ID, mixed.ID, other.ID, missing} {
			if got, err := s.Get(t.Context(), s.acme, id, s.bo); !errors.Is(err, tickets.ErrNotFound) || got != (tickets.Ticket{}) {
				t.Errorf("get %s: %+v %v", id, got, err)
			}
			_, changeErr := s.Change(t.Context(), s.acme, id, s.bo, tickets.Changes{Title: to("x")})
			_, _, historyErr := s.History(t.Context(), s.acme, id, s.bo, 0)
			if !errors.Is(changeErr, tickets.ErrNotFound) || !errors.Is(historyErr, tickets.ErrNotFound) {
				t.Errorf("change %s: %v, history: %v", id, changeErr, historyErr)
			}
		}
		for _, id := range []string{s.web, missing} {
			_, listErr := s.List(t.Context(), s.acme, id, s.bo)
			_, createErr := s.Create(t.Context(), s.acme, s.bo, id, newID(), "x", "", "")
			if !errors.Is(listErr, projects.ErrNotFound) || !errors.Is(createErr, projects.ErrNotFound) {
				t.Errorf("project %s: %v, %v", id, listErr, createErr)
			}
		}
		if list, err := s.List(t.Context(), s.acme, open.ID, s.bo); err != nil || len(list) != 0 {
			t.Errorf("the open project shows %+v %v", list, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Bo has to wait")
	}
	if err := holding.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Two tickets can't have one ID, also if Bo can't see the other.
	if got, err := s.Create(t.Context(), s.acme, s.bo, open.ID, ticket.ID, "x", "", ""); !errors.Is(err, tickets.ErrIDTaken) || got != (tickets.Ticket{}) {
		t.Errorf("the ID of a hidden ticket: %+v %v", got, err)
	}
	if list, err := s.List(t.Context(), s.acme, open.ID, s.ana); err != nil || len(list) != 1 {
		t.Errorf("Ana sees %+v %v", list, err)
	}
}

// Bo loses sight of the home channel while waiting to create a ticket.
func TestLosingSightWhileWaiting(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	if _, err := s.channels.Join(t.Context(), s.acme, s.app, s.bo); err != nil {
		t.Fatal(err)
	}
	s.exec(t, onlyMembersSee)
	removing, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer removing.Rollback(t.Context())
	for _, sql := range []string{"SELECT 1 FROM channels WHERE name = 'app' FOR UPDATE", "DELETE FROM channel_members WHERE user_id = '" + s.bo + "'"} {
		if _, err := removing.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.Create(t.Context(), s.acme, s.bo, s.web, newID(), "too late", "", "")
		result <- err
	}()
	s.someoneWaits(t)
	if err := removing.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("err=%v, want projects.ErrNotFound", err)
	}
	if list := s.list(t, s.ana); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

// Everyone locks a channel before a project in it. Here the channel is taken, so the new ticket
// waits for it. Until then it must leave the project free, or two changes could wait for each other.
func TestTheChannelIsLockedBeforeTheProject(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	archiving, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer archiving.Rollback(t.Context())
	if _, err := archiving.Exec(t.Context(), "SELECT 1 FROM channels WHERE id = $1 FOR UPDATE", s.app); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.Create(t.Context(), s.acme, s.bo, s.web, newID(), "x", "", "")
		result <- err
	}()
	s.someoneWaits(t)
	if _, err := archiving.Exec(t.Context(), "SELECT 1 FROM projects WHERE id = $1 FOR UPDATE NOWAIT", s.web); err != nil {
		t.Errorf("the project is already locked: %v", err)
	}
	if err := archiving.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Error(err)
	}
}

const missing = "00000000-0000-0000-0000-000000000000"

// Ana owns Acme and is in #app, the home of the project WEB. Bo is a member, but not in #app. Cy owns another workspace.
type setup struct {
	*tickets.Service
	pool                               *pgxpool.Pool
	log                                *events.Log
	channels                           *channels.Service
	messages                           *messages.Service
	projects                           *projects.Service
	acme, other, ana, bo, cy, app, web string
}

func setUp(t *testing.T) setup {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := events.New(pool)
	places := workspaces.New(pool, log)
	s := setup{Service: tickets.New(pool, log, runs.New(pool, log, tickets.Rights{})), pool: pool, log: log, channels: channels.New(pool, log), messages: messages.New(pool, log), projects: projects.New(pool, log)}
	for name, id := range map[string]*string{"ana": &s.ana, "bo": &s.bo, "cy": &s.cy} {
		if err := pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id::text", name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	acme, err1 := places.Create(t.Context(), s.ana, "Acme")
	other, err2 := places.Create(t.Context(), s.cy, "Other")
	_, code, err3 := places.Invite(t.Context(), acme, s.ana, "")
	_, err4 := places.Join(t.Context(), code, s.bo)
	app, err5 := s.channels.Create(t.Context(), acme.ID, s.ana, "app")
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		t.Fatal(err)
	}
	s.acme, s.other, s.app = acme.ID, other.ID, app.ID
	s.web = s.project(t, "WEB")
	return s
}

func newID() string {
	id := make([]byte, 16)
	rand.Read(id) // never fails
	return fmt.Sprintf("%x-%x-4%03x-8%03x-%x", id[:4], id[4:6], int(id[6])<<4, int(id[7])<<4, id[8:14])
}

func (s setup) project(t *testing.T, prefix string) (id string) {
	t.Helper()
	created, err := s.projects.Create(t.Context(), s.acme, s.ana, newID(), prefix, prefix, s.app)
	if err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func (s setup) create(t *testing.T, person, title string) tickets.Ticket {
	t.Helper()
	created, err := s.Create(t.Context(), s.acme, person, s.web, newID(), title, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func (s setup) list(t *testing.T, person string) []tickets.Ticket {
	t.Helper()
	list, err := s.List(t.Context(), s.acme, s.web, person)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (s setup) general(t *testing.T) (id string) {
	t.Helper()
	if err := s.pool.QueryRow(t.Context(), "SELECT id::text FROM channels WHERE name = 'general' AND workspace_id = $1", s.acme).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.messages.Send(t.Context(), s.acme, s.app, s.ana, newID(), "hello"); err != nil {
		t.Fatal(err)
	}
	return id
}

func (s setup) recorded(t *testing.T) (count int) {
	t.Helper()
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM events").Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// someoneWaits returns as soon as a change waits for a lock.
func (s setup) someoneWaits(t *testing.T) {
	t.Helper()
	for start, waiting := time.Now(), 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if time.Since(start) > 10*time.Second {
			t.Fatal("nobody waits")
		}
	}
}

func (s setup) exec(t *testing.T, sql string) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}
