package agents_test

import (
	"crypto/rand"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/workspaces"
)

func TestAnAgentsLife(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	laptop, desktop := w.computer(t, w.acme, w.bo), w.computer(t, w.acme, w.bo)

	made, err := w.agents.Create(t.Context(), w.acme, w.bo, agents.Details{ID: newID(), Name: "  Claude ", Instructions: " Run the tests.\r\nTwice.\n", ComputerID: laptop})
	if err != nil {
		t.Fatal(err)
	}
	if made.Name != "Claude" || made.Instructions != "Run the tests.\nTwice." || made.OwnerID != w.bo || made.OwnerName != "Bo" ||
		made.ComputerID != laptop || made.State != agents.Offline || made.Archived {
		t.Errorf("%+v", made)
	}
	w.expectOne(t, made)

	name, text := "Reviewer", "Be kind.\nBe short."
	for step, change := range map[string]agents.Change{
		"name":         {Name: &agents.Edit{From: "Claude", To: name}},
		"instructions": {Instructions: &agents.Edit{From: "Run the tests.\nTwice.", To: "Be kind.\r\nBe short.\r\n"}},
		"computer":     {ComputerID: &agents.Edit{From: laptop, To: desktop}},
	} {
		if _, err := w.agents.Change(t.Context(), w.acme, w.bo, made.ID, change); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	made.Name, made.Instructions, made.ComputerID = name, text, desktop
	got := w.expectOne(t, made) // each change left the rest alone

	if got, err = w.agents.Archive(t.Context(), w.acme, w.bo, made.ID); err != nil || !got.Archived {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = w.agents.Change(t.Context(), w.acme, w.bo, made.ID, agents.Change{Name: &agents.Edit{From: made.Name, To: name}}); !errors.Is(err, agents.ErrArchived) {
		t.Errorf("changing an archived agent: %v", err)
	}
	if got, err = w.agents.Restore(t.Context(), w.acme, w.bo, made.ID); err != nil || got.Archived {
		t.Fatalf("%+v %v", got, err)
	}
	w.expectOne(t, made)
}

func TestOnlyTheOwnerChangesAnAgent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	anas := w.computer(t, w.acme, w.ana)
	before := w.all(t)
	text := "Do something else"
	for name, try := range map[string]func(workspace, person, agent string) error{
		"instructions": func(workspace, person, agent string) error {
			_, err := w.agents.Change(t.Context(), workspace, person, agent, agents.Change{Instructions: &agents.Edit{To: text}})
			return err
		},
		"move": func(workspace, person, agent string) error {
			_, err := w.agents.Change(t.Context(), workspace, person, agent, agents.Change{ComputerID: &agents.Edit{From: bos.ComputerID, To: anas}})
			return err
		},
		"archive": func(workspace, person, agent string) error {
			_, err := w.agents.Archive(t.Context(), workspace, person, agent)
			return err
		},
		"restore": func(workspace, person, agent string) error {
			_, err := w.agents.Restore(t.Context(), workspace, person, agent)
			return err
		},
	} {
		if err := try(w.acme, w.ana, bos.ID); !errors.Is(err, agents.ErrNotYours) { // Ana owns the workspace
			t.Errorf("%s by a workspace owner: %v", name, err)
		}
		if err := try(w.acme, bos.ID, bos.ID); !errors.Is(err, members.ErrNotFound) {
			t.Errorf("%s by the agent itself: %v", name, err)
		}
		if err := try(w.other, w.ana, bos.ID); !errors.Is(err, agents.ErrNotFound) {
			t.Errorf("%s through another workspace: %v", name, err)
		}
		for _, id := range []string{"x", "00000000-0000-4000-8000-000000000000", w.bo} {
			if err := try(w.acme, w.bo, id); !errors.Is(err, agents.ErrNotFound) {
				t.Errorf("%s of %q: %v", name, id, err)
			}
		}
	}
	if after := w.all(t); after != before {
		t.Errorf("something changed:\n%s\n%s", before, after)
	}
}

// An agent runs only on its owner's own computer, in the same workspace, while that is connected.
func TestOnlyYourOwnComputer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	good, gone := w.computer(t, w.acme, w.ana), w.computer(t, w.acme, w.ana)
	w.exec(t, "UPDATE computers SET disconnected_at = now() WHERE id = $1", gone)
	mine := w.create(t, w.ana, "Claude", good)
	before := w.all(t)
	for name, wrong := range map[string]struct {
		computer string
		want     error
	}{
		"someone else's":  {w.computer(t, w.acme, w.bo), agents.ErrNotYourComputer},
		"elsewhere":       {w.computer(t, w.other, w.ana), computers.ErrNoComputer},
		"disconnected":    {gone, computers.ErrDisconnected},
		"unknown":         {"00000000-0000-4000-8000-000000000000", computers.ErrNoComputer},
		"not even an ID":  {"x", computers.ErrNoComputer},
		"none":            {"", computers.ErrNoComputer},
		"an agent itself": {mine.ID, computers.ErrNoComputer},
	} {
		if _, err := w.agents.Create(t.Context(), w.acme, w.ana, agents.Details{ID: newID(), Name: "New", ComputerID: wrong.computer}); !errors.Is(err, wrong.want) {
			t.Errorf("create on %s: %v", name, err)
		}
		if _, err := w.agents.Change(t.Context(), w.acme, w.ana, mine.ID, agents.Change{ComputerID: &agents.Edit{From: good, To: wrong.computer}}); !errors.Is(err, wrong.want) {
			t.Errorf("move to %s: %v", name, err)
		}
	}
	if after := w.all(t); after != before {
		t.Errorf("something changed:\n%s\n%s", before, after)
	}
}

// Even code that forgets every check can't do it.
func TestTheDatabaseRefusesAWrongComputer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	mine := w.create(t, w.ana, "Claude", w.computer(t, w.acme, w.ana))
	refused := func(name, sql string, args ...any) {
		t.Helper()
		_, err := w.pool.Exec(t.Context(), sql, args...)
		var problem *pgconn.PgError
		if !errors.As(err, &problem) || problem.Code != "23503" { // it points to something that isn't there
			t.Errorf("%s: %v", name, err)
		}
	}
	const insert = "INSERT INTO agents (id, workspace_id, owner_id, computer_id, name, instructions) VALUES (gen_random_uuid(), $1, $2, $3, 'New', '')"
	const move = "UPDATE agents SET computer_id = $1 WHERE id = $2"
	for name, computer := range map[string]string{"someone else's": w.computer(t, w.acme, w.bo), "elsewhere": w.computer(t, w.other, w.ana)} {
		refused("create on "+name, insert, w.acme, w.ana, computer)
		refused("move to "+name, move, computer, mine.ID)
	}
	refused("give it away", "UPDATE agents SET owner_id = $1 WHERE id = $2", w.bo, mine.ID)
	refused("another workspace", "UPDATE agents SET workspace_id = $1 WHERE id = $2", w.other, mine.ID)
	// Nor can it take the place of a person.
	refused("a member", "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, mine.ID)
	refused("signed in", "INSERT INTO sessions (code_hash, user_id) VALUES ('x', $1)", mine.ID)
}

func TestNamesAndInstructions(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	computer := w.computer(t, w.acme, w.ana)
	mine := w.create(t, w.ana, "Claude", computer)
	for _, name := range []string{"", "  ", "\u200b", "\u2800", "a\nb", "a\x00b", strings.Repeat("a", 81)} {
		if _, err := w.agents.Create(t.Context(), w.acme, w.ana, agents.Details{ID: newID(), Name: name, ComputerID: computer}); !errors.Is(err, agents.ErrInvalidName) {
			t.Errorf("%q: %v", name, err)
		}
		if _, err := w.agents.Change(t.Context(), w.acme, w.ana, mine.ID, agents.Change{Name: &agents.Edit{From: mine.Name, To: name}}); !errors.Is(err, agents.ErrInvalidName) {
			t.Errorf("renamed to %q: %v", name, err)
		}
	}
	for _, text := range []string{"a\x00b", strings.Repeat("a", 10_001)} {
		if _, err := w.agents.Create(t.Context(), w.acme, w.ana, agents.Details{ID: newID(), Name: "New", Instructions: text, ComputerID: computer}); !errors.Is(err, agents.ErrInvalidInstructions) {
			t.Errorf("%.5q: %v", text, err)
		}
		if _, err := w.agents.Change(t.Context(), w.acme, w.ana, mine.ID, agents.Change{Instructions: &agents.Edit{To: text}}); !errors.Is(err, agents.ErrInvalidInstructions) {
			t.Errorf("changed to %.5q: %v", text, err)
		}
	}
	w.create(t, w.ana, strings.Repeat("é", 80), computer)

	// One person can't have two with the same name, also when one is archived. Two people can.
	if _, err := w.agents.Archive(t.Context(), w.acme, w.ana, mine.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.agents.Create(t.Context(), w.acme, w.ana, agents.Details{ID: newID(), Name: "CLAUDE", ComputerID: computer}); !errors.Is(err, agents.ErrNameTaken) {
		t.Errorf("the same name: %v", err)
	}
	second, same := w.create(t, w.ana, "Second", computer), "claude"
	if _, err := w.agents.Change(t.Context(), w.acme, w.ana, second.ID, agents.Change{Name: &agents.Edit{From: "Second", To: same}}); !errors.Is(err, agents.ErrNameTaken) {
		t.Errorf("renamed to the same: %v", err)
	}
	w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	elsewhere, err := w.agents.Create(t.Context(), w.other, w.ana, agents.Details{ID: newID(), Name: "Claude", ComputerID: w.computer(t, w.other, w.ana)})
	if err != nil || elsewhere.Name != "Claude" {
		t.Errorf("in another workspace: %v", err)
	}
}

// The first answer got lost, so the page sends the same agent again.
func TestTheSameAgentTwice(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	laptop := w.computer(t, w.acme, w.bo)
	details := agents.Details{ID: newID(), Name: "Claude", Instructions: "Run the tests.", ComputerID: laptop}
	first, err := w.agents.Create(t.Context(), w.acme, w.bo, details)
	if err != nil || first.ID != details.ID {
		t.Fatalf("%+v %v", first, err)
	}
	w.exec(t, "UPDATE computers SET disconnected_at = now() WHERE id = $1", laptop) // meanwhile
	first.State = agents.NeedsComputer
	if again, err := w.agents.Create(t.Context(), w.acme, w.bo, details); err != nil || !reflect.DeepEqual(again, first) {
		t.Errorf("got  %+v %v\nwant %+v", again, err, first)
	}
	w.expectOne(t, first)
	w.expectEvents(t, 1)

	// Nobody else gets it with that ID, and no other workspace.
	details.ComputerID = w.computer(t, w.acme, w.ana)
	if _, err := w.agents.Create(t.Context(), w.acme, w.ana, details); !errors.Is(err, agents.ErrIDTaken) {
		t.Errorf("by someone else: %v", err)
	}
	details.ComputerID = w.computer(t, w.other, w.ana)
	if _, err := w.agents.Create(t.Context(), w.other, w.ana, details); !errors.Is(err, agents.ErrIDTaken) {
		t.Errorf("in another workspace: %v", err)
	}
	for _, bad := range []string{"", "x"} {
		details.ID = bad
		if _, err := w.agents.Create(t.Context(), w.acme, w.ana, details); !errors.Is(err, agents.ErrInvalidID) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// An old page still shows what was there before. It must not put that back.
func TestAnOldPageOverwritesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	laptop, desktop, third := w.computer(t, w.acme, w.bo), w.computer(t, w.acme, w.bo), w.computer(t, w.acme, w.bo)
	want := w.create(t, w.bo, "Claude", laptop)
	change := func(change agents.Change) error {
		_, err := w.agents.Change(t.Context(), w.acme, w.bo, want.ID, change)
		return err
	}
	if err := change(agents.Change{Name: &agents.Edit{From: "Claude", To: "Zoe"}, Instructions: &agents.Edit{To: "New"}, ComputerID: &agents.Edit{From: laptop, To: desktop}}); err != nil {
		t.Fatal(err)
	}
	want.Name, want.Instructions, want.ComputerID = "Zoe", "New", desktop
	for field, old := range map[string]agents.Change{
		"name":         {Name: &agents.Edit{From: "Claude", To: "Max"}},
		"instructions": {Instructions: &agents.Edit{To: "Old"}},
		"computer":     {ComputerID: &agents.Edit{From: laptop, To: third}},
		"one of two":   {Name: &agents.Edit{From: "Zoe", To: "Max"}, Instructions: &agents.Edit{To: "Old"}},
	} {
		if err := change(old); !errors.Is(err, agents.ErrChangedMeanwhile) {
			t.Errorf("%s: %v", field, err)
		}
		w.expectOne(t, want)
	}
	// Both pages wrote the same, or the first answer got lost.
	if err := change(agents.Change{Instructions: &agents.Edit{To: "New\n"}}); err != nil {
		t.Error(err)
	}
	w.expectOne(t, want)
}

// Open pages hear about each change once, and about nothing that changed nothing.
func TestChangesAreRecordedOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	computer := w.computer(t, w.acme, w.ana)
	mine := w.create(t, w.ana, "Claude", computer)
	w.expectEvents(t, 1)
	same := "Claude"
	steps := []struct {
		run  func() (agents.Agent, error)
		want int
	}{
		{func() (agents.Agent, error) {
			return w.agents.Change(t.Context(), w.acme, w.ana, mine.ID, agents.Change{Name: &agents.Edit{From: same, To: same}, ComputerID: &agents.Edit{From: computer, To: computer}})
		}, 1},
		{func() (agents.Agent, error) { return w.agents.Restore(t.Context(), w.acme, w.ana, mine.ID) }, 1},
		{func() (agents.Agent, error) { return w.agents.Archive(t.Context(), w.acme, w.ana, mine.ID) }, 2},
		{func() (agents.Agent, error) { return w.agents.Archive(t.Context(), w.acme, w.ana, mine.ID) }, 2},
		{func() (agents.Agent, error) { return w.agents.Restore(t.Context(), w.acme, w.ana, mine.ID) }, 3},
	}
	for i, step := range steps {
		if _, err := step.run(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		w.expectEvents(t, step.want)
	}
}

// newID does what the page does.
func newID() string {
	id := pgtype.UUID{Valid: true}
	rand.Read(id.Bytes[:])
	return id.String()
}

type world struct {
	agents      *agents.Service
	computers   *computers.Service
	workspaces  *workspaces.Service
	people      *accounts.Service
	pool        *pgxpool.Pool
	acme, other string // Ana owns both. Bo is a member of Acme
	ana, bo     string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log, people := events.New(pool), accounts.New(pool, true)
	machines := computers.New(pool, log, people)
	w := &world{agents: agents.New(pool, log, machines), computers: machines, workspaces: workspaces.New(pool, log), people: people, pool: pool}
	for name, id := range map[string]*string{"Ana": &w.ana, "Bo": &w.bo} {
		account, _, err := people.SignUp(t.Context(), name, strings.ToLower(name)+"@example.com", "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		*id = account.ID
	}
	for name, id := range map[string]*string{"Acme": &w.acme, "Other": &w.other} {
		made, err := w.workspaces.Create(t.Context(), w.ana, name)
		if err != nil {
			t.Fatal(err)
		}
		*id = made.ID
	}
	w.exec(t, "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, w.bo)
	return w
}

// computer connects a new computer, without the steps that a person would go through.
func (w *world) computer(t *testing.T, workspaceID, ownerID string) (id string) {
	t.Helper()
	err := w.pool.QueryRow(t.Context(), `
		INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash)
		VALUES ($1, $2, 'Laptop', 'macOS', '1', uuid_send(gen_random_uuid())) RETURNING id::text`, workspaceID, ownerID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (w *world) create(t *testing.T, ownerID, name, computerID string) agents.Agent {
	t.Helper()
	made, err := w.agents.Create(t.Context(), w.acme, ownerID, agents.Details{ID: newID(), Name: name, ComputerID: computerID})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func (w *world) list(t *testing.T) []agents.Agent {
	t.Helper()
	list, err := w.agents.List(t.Context(), w.acme)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// expectOne checks the only agent in Acme. It doesn't look at the time, which moves.
func (w *world) expectOne(t *testing.T, want agents.Agent) agents.Agent {
	t.Helper()
	list := w.list(t)
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	want.LastSeenAt = list[0].LastSeenAt
	if !reflect.DeepEqual(list[0], want) {
		t.Errorf("got  %+v\nwant %+v", list[0], want)
	}
	return list[0]
}

// all returns everything about agents and what changed.
func (w *world) all(t *testing.T) (all string) {
	t.Helper()
	err := w.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM events) || E'\n' ||
		coalesce((SELECT string_agg(a::text, E'\n' ORDER BY a.id) FROM agents AS a), '') ||
		coalesce((SELECT string_agg(u::text, E'\n' ORDER BY u.agent_id, u.user_id) FROM agent_users AS u), '')`).Scan(&all)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func (w *world) expectEvents(t *testing.T, want int) {
	t.Helper()
	var got int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM events WHERE kind = 'agents_changed'").Scan(&got); err != nil || got != want {
		t.Errorf("%d events %v, want %d", got, err, want)
	}
}

func (w *world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
