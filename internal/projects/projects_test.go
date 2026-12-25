package projects_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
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
	"workbench/internal/projects"
	"workbench/internal/workspaces"
)

func TestCreateAndList(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	web := s.create(t, "  Web app ", " app ")
	if web.Name != "Web app" || web.Prefix != "APP" || web.HomeChannelID != s.app || web.ID == "" {
		t.Errorf("created %+v", web)
	}
	other := s.create(t, "Web app", "WEB")         // names may repeat, and a channel can have several projects
	for _, person := range []string{s.ana, s.bo} { // Bo isn't in #app, but he can see it
		if list := s.list(t, person); len(list) != 2 || list[0] != web || list[1] != other {
			t.Errorf("list: %+v", list)
		}
	}
}

func TestNamesAndPrefixes(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for _, good := range []string{"AB", "abcdef"} {
		if got, err := s.Create(t.Context(), s.acme, s.ana, newID(), strings.Repeat("é", 80), good, s.app); err != nil || got.Prefix != strings.ToUpper(good) {
			t.Errorf("%q: %+v %v", good, got, err)
		}
	}
	project := s.create(t, "Web", "WEB")
	// The last three turn into ordinary capitals or look like them.
	for _, bad := range []string{"", "A", "ABCDEFG", "A1", "A-B", "A B", "ÄB", "aı", "aſ", "АВ"} {
		if _, err := s.Create(t.Context(), s.acme, s.ana, newID(), "x", bad, s.app); !errors.Is(err, projects.ErrInvalidPrefix) {
			t.Errorf("create with prefix %q: err=%v", bad, err)
		}
		if _, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Prefix: &bad}); !errors.Is(err, projects.ErrInvalidPrefix) {
			t.Errorf("change to prefix %q: err=%v", bad, err)
		}
	}
	for _, bad := range []string{"", " ", "a\nb", "a\x00b", strings.Repeat("a", 81)} {
		if _, err := s.Create(t.Context(), s.acme, s.ana, newID(), bad, "OK", s.app); !errors.Is(err, projects.ErrInvalidName) {
			t.Errorf("create with name %q: err=%v", bad, err)
		}
		if _, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Name: &bad}); !errors.Is(err, projects.ErrInvalidName) {
			t.Errorf("change to name %q: err=%v", bad, err)
		}
	}
}

// The first answer got lost, so the page asks again with the same ID.
func TestCreatingAgainWithTheSameID(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id, home := newID(), s.general(t, s.acme, s.ana)
	again := func(person, home string) (projects.Project, error) {
		return s.Create(t.Context(), s.acme, person, id, "Web app", "APP", home)
	}
	first, err := again(s.ana, home)
	if err != nil || first.ID != id {
		t.Fatalf("%+v %v", first, err)
	}
	before := s.changes(t)
	if second, err := again(s.ana, home); err != nil || second != first {
		t.Errorf("again: %+v %v, want %+v", second, err, first)
	}
	if after := s.changes(t); after != before || len(s.list(t, s.ana)) != 1 {
		t.Errorf("creating again was recorded: %d, before %d", after, before)
	}
	// Someone changed it in the meantime. The answer is how it is now.
	other := "Website"
	changed, err := s.Change(t.Context(), s.acme, id, s.bo, projects.Changes{Name: &other})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again(s.ana, home); err != nil || got != changed {
		t.Errorf("after a change: %+v %v, want %+v", got, err, changed)
	}
	// It has another home, so it isn't the same project.
	if got, err := again(s.ana, s.app); !errors.Is(err, projects.ErrIDTaken) || got != (projects.Project{}) {
		t.Errorf("other home: %+v %v", got, err)
	}
	if _, err := s.Create(t.Context(), s.acme, s.ana, "7", "Web app", "APP", home); !errors.Is(err, projects.ErrInvalidID) {
		t.Errorf("not an ID: %v", err)
	}
	// A project of another workspace can't be noticed.
	if _, err := s.Create(t.Context(), s.other, s.cy, id, "Web app", "APP", s.general(t, s.other, s.cy)); err != nil {
		t.Errorf("other workspace: %v", err)
	}
	// Archiving the home in the meantime doesn't matter. The project is there.
	old := s.app
	inOld, err := s.Create(t.Context(), s.acme, s.ana, newID(), "Old", "OLD", old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.channels.Archive(t.Context(), s.acme, old, s.ana); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Create(t.Context(), s.acme, s.ana, inOld.ID, "Old", "OLD", old); err != nil || got != inOld {
		t.Errorf("archived: %+v %v", got, err)
	}
}

func TestInvisibleNames(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project := s.create(t, "Web", "WEB")
	for _, bad := range []string{
		"\u200b", "\u200b \u200d", "\ufeff", "\u00ad", "\u2060", "\u00a0", "\u202e", "\ufe0f",
		"\u3164", "\uffa0", "\u115f", "\u1160", "\u2800", "\u0301", "\U000e0041",
	} {
		if _, err := s.Create(t.Context(), s.acme, s.ana, newID(), bad, "XX", s.app); !errors.Is(err, projects.ErrInvalidName) {
			t.Errorf("create %+q: %v", bad, err)
		}
		if _, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Name: &bad}); !errors.Is(err, projects.ErrInvalidName) {
			t.Errorf("change %+q: %v", bad, err)
		}
	}
	for _, good := range []string{
		"Größe", "Проект", "プロジェクト", "项目", "프로젝트", "مشروع", "می‌خواهم", "परियोजना", "โครงการ", "🚀", "👩‍💻", "1️⃣", "🇩🇪", "❤️", "e\u0301", "?", "$",
	} {
		if got, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Name: &good}); err != nil || got.Name != good {
			t.Errorf("%q: %+v %v", good, got, err)
		}
	}
}

func TestAPrefixIsUsedOnce(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.create(t, "Web app", "APP")
	web := s.create(t, "Website", "WEB")
	if _, err := s.Create(t.Context(), s.acme, s.bo, newID(), "Other", "app", s.app); !errors.Is(err, projects.ErrPrefixTaken) {
		t.Errorf("create: err=%v", err)
	}
	name, taken := "New name", "app"
	if _, err := s.Change(t.Context(), s.acme, web.ID, s.bo, projects.Changes{Name: &name, Prefix: &taken}); !errors.Is(err, projects.ErrPrefixTaken) {
		t.Errorf("change: err=%v", err)
	}
	if list := s.list(t, s.ana); len(list) != 2 || list[1] != web {
		t.Errorf("a refused change was saved in part: %+v", list)
	}
	general := s.general(t, s.other, s.cy)
	if _, err := s.Create(t.Context(), s.other, s.cy, newID(), "Web app", "APP", general); err != nil {
		t.Errorf("another workspace may use the same prefix: %v", err)
	}
}

func TestSamePrefixAtTheSameMoment(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first, second := s.create(t, "One", "ONE"), s.create(t, "Two", "TWO")
	app := "APP"
	var all sync.WaitGroup
	results := make(chan error, 12)
	for i := range 12 {
		all.Go(func() {
			var err error
			person := []string{s.ana, s.bo}[i/2%2]
			switch i % 2 {
			case 0:
				_, err = s.Create(t.Context(), s.acme, person, newID(), "x", app, s.app)
			case 1:
				_, err = s.Change(t.Context(), s.acme, []string{first.ID, second.ID}[i/2%2], person, projects.Changes{Prefix: &app})
			}
			results <- err
		})
	}
	all.Wait()
	close(results)
	for err := range results {
		if err != nil && !errors.Is(err, projects.ErrPrefixTaken) {
			t.Error(err)
		}
	}
	count := 0
	for _, project := range s.list(t, s.ana) {
		if project.Prefix == app {
			count++
		}
	}
	if count != 1 {
		t.Errorf("%d projects have the prefix, want 1", count)
	}
}

// Two people want to swap the prefixes of two projects. Each change needs what the other one
// holds. One must be refused, and the two must never wait for each other.
func TestSwappingPrefixes(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	one, two := s.create(t, "One", "ONE"), s.create(t, "Two", "TWO")
	for range 30 {
		var all sync.WaitGroup
		for _, change := range []struct{ project, person, prefix string }{{one.ID, s.ana, "TWO"}, {two.ID, s.bo, "ONE"}} {
			all.Go(func() {
				if _, err := s.Change(t.Context(), s.acme, change.project, change.person, projects.Changes{Prefix: &change.prefix}); !errors.Is(err, projects.ErrPrefixTaken) {
					t.Errorf("err=%v, want ErrPrefixTaken", err)
				}
			})
		}
		all.Wait()
	}
}

// Two swaps rarely meet at the worst moment, so this checks what prevents it. A change waits for the
// project that has the wanted prefix, and until then it doesn't hold its own, which has the higher ID.
func TestAWantedPrefixIsLockedFirst(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	one, two := s.create(t, "One", "ONE"), s.create(t, "Two", "TWO")
	if one.ID > two.ID {
		one, two = two, one
	}
	holding, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Rollback(t.Context())
	if _, err := holding.Exec(t.Context(), "SELECT 1 FROM projects WHERE id = $1 FOR UPDATE", one.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		wanted := one.Prefix
		_, err := s.Change(t.Context(), s.acme, two.ID, s.bo, projects.Changes{Prefix: &wanted})
		result <- err
	}()
	s.waitForLocks(t, 1)
	if _, err := holding.Exec(t.Context(), "SELECT 1 FROM projects WHERE id = $1 FOR UPDATE NOWAIT", two.ID); err != nil {
		t.Errorf("the change already holds its own project: %v", err)
	}
	if err := holding.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, projects.ErrPrefixTaken) {
		t.Errorf("err=%v, want ErrPrefixTaken", err)
	}
}

// Ana changes the name and Bo the prefix, both from the same old page. Neither may undo the other.
func TestTwoPeopleChangeOneProject(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project := s.create(t, "Web", "WEB")
	// Both wait for the project, so both have started before either of them is done.
	holding, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Rollback(t.Context())
	if _, err := holding.Exec(t.Context(), "SELECT 1 FROM projects WHERE id = $1 FOR UPDATE", project.ID); err != nil {
		t.Fatal(err)
	}
	name, prefix := "Web app", "APP"
	var all sync.WaitGroup
	for person, changes := range map[string]projects.Changes{s.ana: {Name: &name}, s.bo: {Prefix: &prefix}} {
		all.Go(func() {
			if _, err := s.Change(t.Context(), s.acme, project.ID, person, changes); err != nil {
				t.Error(err)
			}
		})
	}
	s.waitForLocks(t, 2)
	if err := holding.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	all.Wait()
	if got := s.list(t, s.ana)[0]; got.Name != name || got.Prefix != prefix || got.HomeChannelID != s.app {
		t.Errorf("%+v", got)
	}
}

func TestThePrefixStaysOnceThereIsATicket(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project := s.create(t, "Web", "WEB")
	if _, err := s.pool.Exec(t.Context(), "UPDATE projects SET last_ticket = 1"); err != nil {
		t.Fatal(err)
	}
	name, same, prefix := "Web app", "web", "APP"
	if _, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Prefix: &prefix}); !errors.Is(err, projects.ErrPrefixFixed) {
		t.Errorf("err=%v, want ErrPrefixFixed", err)
	}
	if got, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Name: &name, Prefix: &same}); err != nil || got.Name != name || got.Prefix != "WEB" {
		t.Errorf("the name can still change: %+v %v", got, err)
	}
}

func TestAnArchivedHomeChannelMakesItReadOnly(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project := s.create(t, "Web", "WEB")
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	name := "New"
	if _, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Name: &name}); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("change: err=%v", err)
	}
	if _, err := s.Create(t.Context(), s.acme, s.ana, newID(), "x", "XX", s.app); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("create: err=%v", err)
	}
	if list := s.list(t, s.bo); len(list) != 1 || list[0] != project {
		t.Errorf("it can still be read: %+v", list)
	}
	if _, err := s.channels.Restore(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Change(t.Context(), s.acme, project.ID, s.ana, projects.Changes{Name: &name}); err != nil || got.Name != name {
		t.Errorf("after restoring: %+v %v", got, err)
	}
}

func TestOnlyRealChangesAreRecorded(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	project := s.create(t, "Web", "WEB")
	name, same := "Web app", "web"
	for _, changes := range []projects.Changes{{}, {Prefix: &same}, {Name: &name}, {Name: &name}} {
		if _, err := s.Change(t.Context(), s.acme, project.ID, s.bo, changes); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(t.Context(), s.acme, s.ana, newID(), "x", "WEB", s.app); err == nil {
		t.Fatal("the prefix should be taken")
	}
	list, err := s.log.After(t.Context(), s.acme, before)
	if err != nil || len(list) != 2 { // create, and the new name
		t.Fatalf("%+v %v", list, err)
	}
	for _, event := range list {
		if event.Kind != events.ProjectsChanged || event.ChannelID != s.app { // the channel decides who hears it
			t.Errorf("%+v", event)
		}
	}
}

func TestSomeoneWhoLeavesTheWorkspace(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project, err := s.Create(t.Context(), s.acme, s.bo, newID(), "Web", "WEB", s.app)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.workspaces.Remove(t.Context(), workspaces.Workspace{ID: s.acme}, s.ana, s.bo); err != nil {
		t.Fatal(err)
	}
	if list := s.list(t, s.ana); len(list) != 1 || list[0] != project {
		t.Errorf("Bo's project should stay: %+v", list)
	}
	name := "Bo's"
	_, changeErr := s.Change(t.Context(), s.acme, project.ID, s.bo, projects.Changes{Name: &name})
	_, createErr := s.Create(t.Context(), s.acme, s.bo, newID(), "x", "XX", s.app)
	if !errors.Is(changeErr, members.ErrNotFound) || !errors.Is(createErr, members.ErrNotFound) {
		t.Errorf("change: %v, create: %v", changeErr, createErr)
	}
}

func TestProjectsOfOtherWorkspacesDontExist(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project := s.create(t, "Web", "WEB")
	name := "Cy's"
	for _, id := range []string{project.ID, missing, "not an ID", ""} {
		if got, err := s.Change(t.Context(), s.other, id, s.cy, projects.Changes{Name: &name}); !errors.Is(err, projects.ErrNotFound) || got != (projects.Project{}) {
			t.Errorf("change %q: %+v %v", id, got, err)
		}
	}
	for _, home := range []string{s.app, missing, "not an ID", ""} {
		if got, err := s.Create(t.Context(), s.other, s.cy, newID(), "x", "XX", home); !errors.Is(err, channels.ErrNotFound) || got != (projects.Project{}) {
			t.Errorf("create in %q: %+v %v", home, got, err)
		}
	}
	if list := s.list(t, s.cy, s.other); len(list) != 0 {
		t.Errorf("Cy sees %+v", list)
	}
	// Even if our code had a mistake, the database refuses to mix workspaces.
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO projects (workspace_id, name, prefix, home_channel_id) VALUES ($1, 'x', 'XX', $2)", s.other, s.app); err == nil {
		t.Error("the database accepted a home channel of another workspace")
	}
}

// From here on, the rule is stricter than today's: only the people in a channel can see it.
// Private channels will need this. Ana is in #app, and Bo isn't.

const onlyMembersSee = `CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid)
	RETURNS TABLE (channel_id uuid) LANGUAGE sql STABLE AS $$
	SELECT m.channel_id FROM channel_members AS m WHERE m.workspace_id = workspace AND m.user_id = person $$`

func TestAHiddenProjectLooksLikeAMissingOne(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project := s.create(t, "Secret", "SEC")
	s.exec(t, onlyMembersSee)
	if list := s.list(t, s.bo); len(list) != 0 {
		t.Errorf("Bo sees %+v", list)
	}
	if list := s.list(t, s.ana); len(list) != 1 {
		t.Errorf("Ana sees %+v", list)
	}
	// Someone else is changing the project and its channel. If Bo had to wait, he would notice that they exist.
	holding, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Rollback(t.Context())
	if _, err := holding.Exec(t.Context(), "SELECT 1 FROM channels, projects WHERE channels.id = home_channel_id FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	name, prefix := "Bo's", "BO"
	for _, id := range []string{project.ID, missing} {
		if got, err := s.Change(ctx, s.acme, id, s.bo, projects.Changes{Name: &name, Prefix: &prefix}); !errors.Is(err, projects.ErrNotFound) || got != (projects.Project{}) {
			t.Errorf("change %s: %+v %v", id, got, err)
		}
	}
	// The channel is checked before the prefix, so SEC says nothing more here.
	for _, home := range []string{s.app, missing} {
		if _, err := s.Create(ctx, s.acme, s.bo, newID(), "x", "SEC", home); !errors.Is(err, channels.ErrNotFound) {
			t.Errorf("create in %s: %v", home, err)
		}
	}
	if err := holding.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The owner accepted this one: a prefix has to be unique, so a taken one can be noticed.
	if _, err := s.Create(t.Context(), s.acme, s.bo, newID(), "x", "SEC", s.general(t, s.acme, s.bo)); !errors.Is(err, projects.ErrPrefixTaken) {
		t.Errorf("err=%v, want ErrPrefixTaken", err)
	}
}

// Bo loses sight of the home channel while he waits to change something. Then there is no such project for him.
func TestLosingSightWhileWaiting(t *testing.T) {
	t.Parallel()
	for name, try := range map[string]func(s setup, project string) error{
		"change": func(s setup, project string) error {
			name := "too late"
			if _, err := s.Change(t.Context(), s.acme, project, s.bo, projects.Changes{Name: &name}); !errors.Is(err, projects.ErrNotFound) {
				return fmt.Errorf("err=%w, want ErrNotFound", err)
			}
			return nil
		},
		"create": func(s setup, _ string) error {
			if _, err := s.Create(t.Context(), s.acme, s.bo, newID(), "too late", "XX", s.app); !errors.Is(err, channels.ErrNotFound) {
				return fmt.Errorf("err=%w, want ErrNotFound", err)
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			project := s.create(t, "Web", "WEB")
			if _, err := s.channels.Join(t.Context(), s.acme, s.app, s.bo); err != nil {
				t.Fatal(err)
			}
			s.exec(t, onlyMembersSee)
			removing, err := s.pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer removing.Rollback(t.Context())
			for _, sql := range []string{
				"SELECT 1 FROM channels WHERE name = 'app' FOR UPDATE",
				"DELETE FROM channel_members USING users WHERE users.id = user_id AND users.name = 'bo'",
			} {
				if _, err := removing.Exec(t.Context(), sql); err != nil {
					t.Fatal(err)
				}
			}
			result := make(chan error, 1)
			go func() { result <- try(s, project.ID) }()
			s.waitForLocks(t, 1)
			if err := removing.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-result; err != nil {
				t.Error(err)
			}
		})
	}
}

func newID() string {
	id := make([]byte, 16)
	rand.Read(id) // never fails
	return fmt.Sprintf("%x-%x-4%03x-8%03x-%x", id[:4], id[4:6], int(id[6])<<4, int(id[7])<<4, id[8:14])
}

// changes counts what was ever recorded.
func (s setup) changes(t *testing.T) (count int) {
	t.Helper()
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM events").Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

const missing = "00000000-0000-0000-0000-000000000000"

// Ana owns Acme and is in #app. Bo is a member, but not in #app. Cy owns another workspace.
type setup struct {
	*projects.Service
	pool                          *pgxpool.Pool
	log                           *events.Log
	channels                      *channels.Service
	workspaces                    *workspaces.Service
	acme, other, ana, bo, cy, app string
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
	s := setup{Service: projects.New(pool, log), pool: pool, log: log, channels: channels.New(pool, log), workspaces: workspaces.New(pool, log)}
	for name, id := range map[string]*string{"ana": &s.ana, "bo": &s.bo, "cy": &s.cy} {
		if err := pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id::text", name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	acme, err1 := s.workspaces.Create(t.Context(), s.ana, "Acme")
	other, err2 := s.workspaces.Create(t.Context(), s.cy, "Other")
	_, code, err3 := s.workspaces.Invite(t.Context(), acme, s.ana)
	_, err4 := s.workspaces.Join(t.Context(), code, s.bo)
	app, err5 := s.channels.Create(t.Context(), acme.ID, s.ana, "app")
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		t.Fatal(err)
	}
	s.acme, s.other, s.app = acme.ID, other.ID, app.ID
	return s
}

func (s setup) create(t *testing.T, name, prefix string) projects.Project {
	t.Helper()
	created, err := s.Create(t.Context(), s.acme, s.ana, newID(), name, prefix, s.app)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func (s setup) list(t *testing.T, person string, workspace ...string) []projects.Project {
	t.Helper()
	list, err := s.List(t.Context(), append(workspace, s.acme)[0], person)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (s setup) general(t *testing.T, workspace, person string) (id string) {
	t.Helper()
	list, err := s.channels.List(t.Context(), workspace, person)
	if err != nil {
		t.Fatal(err)
	}
	for _, channel := range list {
		if channel.General {
			return channel.ID
		}
	}
	t.Fatal("no #general")
	return ""
}

func (s setup) exec(t *testing.T, sql string) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

// waitForLocks returns when this many changes wait for a lock.
func (s setup) waitForLocks(t *testing.T, count int) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= count {
			return
		}
	}
	t.Fatal("nobody waits")
}
