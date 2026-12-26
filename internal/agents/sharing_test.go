package agents_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/agents"
	"workbench/internal/members"
	"workbench/internal/workspaces"
)

// The public page promises this: at first only its owner can use an agent.
func TestWhoMayUseAnAgent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	computer := w.computer(t, w.acme, w.bo)
	bos, second := w.create(t, w.bo, "Claude", computer), w.create(t, w.bo, "Second", computer)
	cleo := w.person(t, "Cleo")
	expect := func(step string, bo, ana bool) {
		t.Helper()
		if gotBo, gotAna := w.mayUse(t, w.bo, bos.ID), w.mayUse(t, w.ana, bos.ID); gotBo != bo || gotAna != ana {
			t.Errorf("%s: Bo %t, Ana %t", step, gotBo, gotAna)
		}
		if w.mayUse(t, cleo, bos.ID) || w.mayUse(t, w.ana, second.ID) {
			t.Errorf("%s: it opened more than one agent for one person", step)
		}
	}
	do := func(got agents.Agent, err error) agents.Agent {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	expect("new", true, false) // although Ana owns the workspace

	got := do(w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, w.ana))
	if want := []agents.Person{{ID: w.ana, Name: "Ana"}}; !reflect.DeepEqual(got.Users, want) || !reflect.DeepEqual(w.stored(t, bos.ID).Users, want) {
		t.Errorf("%+v", got.Users)
	}
	expect("shared", true, true)
	do(w.agents.Archive(t.Context(), w.acme, w.bo, bos.ID))
	expect("archived", false, false)
	do(w.agents.Restore(t.Context(), w.acme, w.bo, bos.ID))
	expect("restored", true, true)
	w.exec(t, "UPDATE computers SET disconnected_at = now()")
	expect("without a computer", true, true) // that is another question

	if got = do(w.agents.Unshare(t.Context(), w.acme, w.bo, bos.ID, w.ana)); len(got.Users) != 0 {
		t.Errorf("%+v", got.Users)
	}
	expect("taken back", true, false)

	for name, try := range map[string][3]string{
		"no person":           {w.acme, "x", bos.ID},
		"no agent":            {w.acme, w.bo, "x"},
		"an unknown agent":    {w.acme, w.bo, newID()},
		"the agent itself":    {w.acme, bos.ID, bos.ID},
		"another workspace":   {w.other, w.bo, bos.ID},
		"nobody and no agent": {w.acme, "", ""},
	} {
		if may, err := w.ask(t, try[0], try[1], try[2]); may || err != nil {
			t.Errorf("%s: %t %v", name, may, err)
		}
	}
}

// Someone who is removed loses the permission for good. An agent whose owner is removed is closed for
// everyone, until the owner is back and restores it.
func TestSharingAndRemovals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	cleo := w.person(t, "Cleo")
	bos, anas := w.create(t, w.bo, "Bo's", w.computer(t, w.acme, w.bo)), w.create(t, w.ana, "Ana's", w.computer(t, w.acme, w.ana))
	for _, share := range [][3]string{{w.bo, bos.ID, cleo}, {w.ana, anas.ID, w.bo}, {w.ana, anas.ID, cleo}} {
		if _, err := w.agents.Share(t.Context(), w.acme, share[0], share[1], share[2]); err != nil {
			t.Fatal(err)
		}
	}
	w.remove(t, w.bo)
	if w.mayUse(t, w.bo, anas.ID) || w.mayUse(t, w.bo, bos.ID) || w.mayUse(t, cleo, bos.ID) {
		t.Error("the removal left something open")
	}
	if !w.mayUse(t, cleo, anas.ID) {
		t.Error("Cleo lost what Ana gave her")
	}
	w.comeBack(t, w.bo)
	if w.mayUse(t, w.bo, anas.ID) || w.mayUse(t, cleo, bos.ID) {
		t.Error("a permission came back by itself")
	}
	if users := w.stored(t, anas.ID).Users; len(users) != 1 || users[0].ID != cleo {
		t.Errorf("%+v", users)
	}
	if _, err := w.agents.Restore(t.Context(), w.acme, w.bo, bos.ID); err != nil {
		t.Fatal(err)
	}
	if !w.mayUse(t, w.bo, bos.ID) || !w.mayUse(t, cleo, bos.ID) {
		t.Error("restoring didn't open it again")
	}
}

// Whoever left may use nothing, even if a line about them were left behind.
func TestWhoeverLeftMayUseNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	if _, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, w.ana); err != nil {
		t.Fatal(err)
	}
	for name, person := range map[string]string{"the owner": w.bo, "someone it is shared with": w.ana} {
		w.exec(t, "UPDATE members SET removed_at = now() WHERE workspace_id = $1 AND user_id = $2", w.acme, person)
		if w.mayUse(t, person, bos.ID) {
			t.Errorf("%s left, and may use it", name)
		}
	}
}

// Leaving one workspace changes nothing in another.
func TestSharingInTwoWorkspaces(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec(t, "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.other, w.bo)
	there, err := w.agents.Create(t.Context(), w.other, w.ana, agents.Details{ID: newID(), Name: "Claude", ComputerID: w.computer(t, w.other, w.ana)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.agents.Share(t.Context(), w.other, w.ana, there.ID, w.bo); err != nil {
		t.Fatal(err)
	}
	w.remove(t, w.bo) // from Acme
	if may, err := w.ask(t, w.other, w.bo, there.ID); err != nil || !may {
		t.Errorf("%t %v", may, err)
	}
}

func TestUsersAreSortedByName(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	for _, person := range []string{w.person(t, "Dan"), w.person(t, "cleo"), w.person(t, "Eve"), w.ana} {
		if _, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, person); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, person := range w.stored(t, bos.ID).Users {
		got = append(got, person.Name)
	}
	if want := []string{"Ana", "cleo", "Dan", "Eve"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

func TestOnlyTheOwnerShares(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	cleo, dan := w.person(t, "Cleo"), w.person(t, "Dan")
	w.remove(t, dan)
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	if _, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, cleo); err != nil {
		t.Fatal(err)
	}
	before := w.all(t)
	for name, change := range map[string]func(ctx context.Context, workspaceID, userID, agentID, personID string) (agents.Agent, error){
		"share": w.agents.Share, "unshare": w.agents.Unshare,
	} {
		for _, try := range []struct {
			who, workspace, user, agent string
			want                        error
		}{
			{"a workspace owner", w.acme, w.ana, bos.ID, agents.ErrNotYours},
			{"someone who may use it", w.acme, cleo, bos.ID, agents.ErrNotYours},
			{"the agent itself", w.acme, bos.ID, bos.ID, members.ErrNotFound},
			{"someone who was removed", w.acme, dan, bos.ID, members.ErrNotFound},
			{"through another workspace", w.other, w.ana, bos.ID, agents.ErrNotFound},
			{"an unknown agent", w.acme, w.bo, newID(), agents.ErrNotFound},
		} {
			for _, person := range []string{w.ana, cleo} {
				if _, err := change(t.Context(), try.workspace, try.user, try.agent, person); !errors.Is(err, try.want) {
					t.Errorf("%s, %s: %v", name, try.who, err)
				}
			}
		}
	}
	for name, nobody := range map[string]string{"removed": dan, "an agent": bos.ID, "unknown": newID(), "no ID": "x", "empty": ""} {
		if _, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, nobody); !errors.Is(err, agents.ErrNoSuchPerson) {
			t.Errorf("share with %s: %v", name, err)
		}
		if _, err := w.agents.Unshare(t.Context(), w.acme, w.bo, bos.ID, nobody); err != nil {
			t.Errorf("take back from %s: %v", name, err) // they don't have it, and that was the wish
		}
	}
	// What is true already isn't a change.
	for name, change := range map[string]func() (agents.Agent, error){
		"shared twice":          func() (agents.Agent, error) { return w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, cleo) },
		"shared with the owner": func() (agents.Agent, error) { return w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, w.bo) },
		"taken from the owner":  func() (agents.Agent, error) { return w.agents.Unshare(t.Context(), w.acme, w.bo, bos.ID, w.bo) },
		"taken from a non-user": func() (agents.Agent, error) { return w.agents.Unshare(t.Context(), w.acme, w.bo, bos.ID, w.ana) },
	} {
		if got, err := change(); err != nil || len(got.Users) != 1 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	if after := w.all(t); after != before {
		t.Errorf("something changed:\n%s\n%s", before, after)
	}

	if _, err := w.agents.Archive(t.Context(), w.acme, w.bo, bos.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, w.ana); !errors.Is(err, agents.ErrArchived) {
		t.Errorf("share an archived agent: %v", err)
	}
	if got, err := w.agents.Unshare(t.Context(), w.acme, w.bo, bos.ID, cleo); err != nil || len(got.Users) != 0 {
		t.Errorf("taking away always works: %+v %v", got, err)
	}
}

func TestTheDatabaseRefusesWrongUsers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	for name, line := range map[string][3]string{
		"someone from outside the workspace": {w.acme, bos.ID, newID()},
		"an agent of another workspace":      {w.other, bos.ID, w.ana},
	} {
		if _, err := w.pool.Exec(t.Context(), "INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", line[0], line[1], line[2]); err == nil {
			t.Errorf("%s got in", name)
		}
	}
}

// Other packages ask in the middle of their own step, with their own locks. So the question must
// neither wait for anybody nor make anybody wait.
func TestAskingLocksNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	if _, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, w.ana); err != nil {
		t.Fatal(err)
	}
	const lockAll = "SELECT FROM agents, members, agent_users, computers FOR UPDATE NOWAIT"
	asking, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer asking.Rollback(context.Background())
	if may, err := agents.MayUse(t.Context(), asking, w.acme, w.ana, bos.ID); err != nil || !may {
		t.Fatalf("%t %v", may, err)
	}
	other, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Rollback(context.Background())
	if _, err := other.Exec(t.Context(), lockAll); err != nil {
		t.Fatalf("asking left a lock: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if may, err := agents.MayUse(ctx, asking, w.acme, w.ana, bos.ID); err != nil || !may {
		t.Errorf("asking waits for others: %t %v", may, err)
	}
}

// Ana is being removed while Bo shares his agent with her. Sharing has to wait, and then refuse.
// Otherwise she would have the permission when she comes back.
func TestSharingWaitsForARemoval(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	cleo := w.person(t, "Cleo")
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	removal, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer removal.Rollback(context.Background())
	if _, err := removal.Exec(t.Context(), "UPDATE members SET removed_at = clock_timestamp() WHERE workspace_id = $1 AND user_id = $2", w.acme, cleo); err != nil {
		t.Fatal(err)
	}
	shared := make(chan error, 1)
	go func() {
		_, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, cleo)
		shared <- err
	}()
	w.waitForLock(t)
	if err := removal.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-shared; !errors.Is(err, agents.ErrNoSuchPerson) {
		t.Errorf("%v", err)
	}
}

// Someone starts to use the agent, and the owner takes it back at the same moment. Whoever starts
// holds their own line in members. So taking it back waits, and the answer stays true until then.
func TestTakingBackWaitsForAUse(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bos := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	if _, err := w.agents.Share(t.Context(), w.acme, w.bo, bos.ID, w.ana); err != nil {
		t.Fatal(err)
	}
	using, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer using.Rollback(context.Background())
	if _, err := members.Lock(t.Context(), using, w.acme, w.ana); err != nil {
		t.Fatal(err)
	}
	taken := make(chan error, 1)
	go func() {
		_, err := w.agents.Unshare(t.Context(), w.acme, w.bo, bos.ID, w.ana)
		taken <- err
	}()
	w.waitForLock(t)
	if may, err := agents.MayUse(t.Context(), using, w.acme, w.ana, bos.ID); err != nil || !may {
		t.Errorf("%t %v", may, err)
	}
	if err := using.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-taken; err != nil || w.mayUse(t, w.ana, bos.ID) {
		t.Errorf("not taken back: %v", err)
	}
}

// Ana and Bo share with each other and take it back, while Cleo, who gets both agents too, is removed
// and comes back. Nobody may wait forever, and Cleo never comes back with a permission.
func TestSharingStorm(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	cleo := w.person(t, "Cleo")
	bos, anas := w.create(t, w.bo, "Bo's", w.computer(t, w.acme, w.bo)), w.create(t, w.ana, "Ana's", w.computer(t, w.acme, w.ana))
	for round := range 100 {
		var all sync.WaitGroup
		for _, share := range [][3]string{{w.bo, bos.ID, w.ana}, {w.ana, anas.ID, w.bo}, {w.bo, bos.ID, cleo}, {w.ana, anas.ID, cleo}} {
			all.Go(func() {
				change := w.agents.Share
				if share[2] != cleo && round%2 == 1 {
					change = w.agents.Unshare
				}
				if _, err := change(t.Context(), w.acme, share[0], share[1], share[2]); err != nil && !errors.Is(err, agents.ErrNoSuchPerson) {
					t.Errorf("round %d: %v", round, err)
				}
			})
		}
		all.Go(func() {
			if err := w.workspaces.Remove(t.Context(), workspaces.Workspace{ID: w.acme}, w.ana, cleo); err != nil {
				t.Errorf("round %d: %v", round, err)
			}
		})
		all.Wait()
		w.comeBack(t, cleo)
		if w.mayUse(t, cleo, bos.ID) || w.mayUse(t, cleo, anas.ID) {
			t.Fatalf("round %d: Cleo came back with a permission", round)
		}
		if want := round%2 == 0; w.mayUse(t, w.ana, bos.ID) != want || w.mayUse(t, w.bo, anas.ID) != want {
			t.Fatalf("round %d: Ana and Bo should have it: %t", round, want)
		}
	}
}

// person adds another member to Acme.
func (w *world) person(t *testing.T, name string) string {
	t.Helper()
	account, _, err := w.people.SignUp(t.Context(), name, name+"@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	w.exec(t, "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, account.ID)
	return account.ID
}

func (w *world) ask(t *testing.T, workspaceID, personID, agentID string) (may bool, err error) {
	err = pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		may, err = agents.MayUse(t.Context(), tx, workspaceID, personID, agentID)
		return err
	})
	return may, err
}

func (w *world) mayUse(t *testing.T, personID, agentID string) bool {
	t.Helper()
	may, err := w.ask(t, w.acme, personID, agentID)
	if err != nil {
		t.Fatal(err)
	}
	return may
}

func TestSharingOnlyTellsThePersonWhoseAccessChanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	cleo := w.person(t, "Cleo")
	computer := w.computer(t, w.acme, w.bo)
	claude := w.create(t, w.bo, "Claude", computer)
	other := w.create(t, w.bo, "Second", computer)
	check := func(want string) {
		t.Helper()
		var got string
		err := w.pool.QueryRow(ctx, `
			SELECT string_agg(u.name || ': ' || i.text, ', ' ORDER BY u.name, i.text)
			FROM inbox_items AS i JOIN users AS u ON u.id = i.user_id WHERE i.done_at IS NULL`).Scan(&got)
		if err != nil || got != want {
			t.Fatalf("open items: %q, %v, want %q", got, err, want)
		}
	}
	for _, pair := range [][2]string{{claude.ID, w.ana}, {other.ID, w.ana}, {claude.ID, cleo}} {
		if _, err := w.agents.Share(ctx, w.acme, w.bo, pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	check("Ana: Bo shared Claude with you, Ana: Bo shared Second with you, Cleo: Bo shared Claude with you")
	if _, err := w.agents.Unshare(ctx, w.acme, w.bo, claude.ID, w.ana); err != nil {
		t.Fatal(err)
	}
	check("Ana: Bo shared Second with you, Ana: Bo stopped sharing Claude with you, Cleo: Bo shared Claude with you")
}
