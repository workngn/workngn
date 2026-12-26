package agents_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"workbench/internal/agents"
	"workbench/internal/computers"
	"workbench/internal/members"
	"workbench/internal/workspaces"
)

// Removing someone archives their agents in the same step. They stay archived when the person comes
// back, until that person restores them.
func TestRemovedAndBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	anas := w.create(t, w.ana, "Ana's", w.computer(t, w.acme, w.ana))
	bos := w.create(t, w.bo, "Bo's", w.computer(t, w.acme, w.bo))
	w.exec(t, "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.other, w.bo)
	elsewhere, err := w.agents.Create(t.Context(), w.other, w.bo, agents.Details{ID: newID(), Name: "Bo's", ComputerID: w.computer(t, w.other, w.bo)})
	if err != nil {
		t.Fatal(err)
	}
	w.remove(t, w.bo)
	list := w.list(t)
	if len(list) != 2 || list[0].ID != anas.ID || list[0].Archived || list[0].State != agents.Offline ||
		list[1].ID != bos.ID || !list[1].Archived || list[1].OwnerName != "Bo" {
		t.Fatalf("%+v", list)
	}
	if there, err := w.agents.List(t.Context(), w.other); err != nil || len(there) != 1 || there[0].ID != elsewhere.ID || there[0].Archived {
		t.Errorf("in another workspace: %+v %v", there, err)
	}
	if _, err := w.agents.Restore(t.Context(), w.acme, w.bo, bos.ID); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("restored by someone who was removed: %v", err)
	}
	w.comeBack(t, w.bo)
	if got := w.list(t)[1]; !got.Archived {
		t.Errorf("it came back by itself: %+v", got)
	}
	got, err := w.agents.Restore(t.Context(), w.acme, w.bo, bos.ID)
	if err != nil || got.Archived || got.State != agents.NeedsComputer {
		t.Errorf("%+v %v", got, err)
	}
	next := w.computer(t, w.acme, w.bo)
	got, err = w.agents.Change(t.Context(), w.acme, w.bo, bos.ID, agents.Change{ComputerID: &agents.Edit{From: bos.ComputerID, To: next}})
	if err != nil || got.State != agents.Offline {
		t.Errorf("%+v %v", got, err)
	}
}

// Every way to lose a computer leaves the agent there, waiting for another one.
func TestWithoutAComputer(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(w *world, computer string) error{
		"disconnected by its owner": func(w *world, computer string) error {
			return w.computers.Disconnect(t.Context(), w.acme, w.bo, computer)
		},
		"disconnected by a workspace owner": func(w *world, computer string) error {
			return w.computers.Disconnect(t.Context(), w.acme, w.ana, computer)
		},
		"password reset": func(w *world, _ string) error { return w.reset(t.Context()) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			first, second := w.computer(t, w.acme, w.bo), ""
			bos := w.create(t, w.bo, "Claude", first)
			if err := lose(w, first); err != nil {
				t.Fatal(err)
			}
			bos.State = agents.NeedsComputer
			w.expectOne(t, bos) // not archived, and nothing else changed
			second = w.computer(t, w.acme, w.bo)
			got, err := w.agents.Change(t.Context(), w.acme, w.bo, bos.ID, agents.Change{ComputerID: &agents.Edit{From: first, To: second}})
			if err != nil || got.State != agents.Offline {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
}

// A computer that is just being disconnected can't get an agent.
func TestMovingToAComputerThatIsLeaving(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bos, next := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo)), w.computer(t, w.acme, w.bo)
	leaving, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer leaving.Rollback(context.Background())
	if _, err := leaving.Exec(t.Context(), "UPDATE computers SET disconnected_at = now() WHERE id = $1", next); err != nil {
		t.Fatal(err)
	}
	moved := make(chan error, 1)
	go func() {
		_, err := w.agents.Change(t.Context(), w.acme, w.bo, bos.ID, agents.Change{ComputerID: &agents.Edit{From: bos.ComputerID, To: next}})
		moved <- err
	}()
	w.waitForLock(t)
	// It waits for the computer before it holds the agent. The other way round, a removal could wait
	// for it while it waits for the removal.
	if _, err := w.pool.Exec(t.Context(), "SELECT FROM agents WHERE id = $1 FOR UPDATE NOWAIT", bos.ID); err != nil {
		t.Errorf("the agent is locked already: %v", err)
	}
	if err := leaving.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-moved; !errors.Is(err, computers.ErrDisconnected) {
		t.Errorf("moved: %v", err)
	}
}

// Everything that touches Bo, his computers or his agents, at the same moment. Two steps that lock
// in a different order would wait for each other until the database refuses one.
func TestNothingWaitsForever(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const rounds = 15
	var bos [2]agents.Agent
	for i := range bos {
		bos[i] = w.create(t, w.bo, fmt.Sprint("Claude ", i), w.computer(t, w.acme, w.bo))
	}
	change := func(_ agents.Agent, err error) error { return err }
	ctx := t.Context()
	jobs := map[string]func(n int) error{
		"create": func(n int) error {
			return change(w.agents.Create(ctx, w.acme, w.bo, agents.Details{ID: newID(), Name: fmt.Sprint("New ", n), ComputerID: w.newestComputer(t)}))
		},
		"move": func(n int) error {
			now := w.stored(t, bos[n%2].ID)
			return change(w.agents.Change(ctx, w.acme, w.bo, now.ID, agents.Change{ComputerID: &agents.Edit{From: now.ComputerID, To: w.newestComputer(t)}}))
		},
		"instructions": func(n int) error {
			now := w.stored(t, bos[n%2].ID)
			return change(w.agents.Change(ctx, w.acme, w.bo, now.ID, agents.Change{Instructions: &agents.Edit{From: now.Instructions, To: fmt.Sprint(n)}}))
		},
		"archive":        func(n int) error { return change(w.agents.Archive(ctx, w.acme, w.bo, bos[n%2].ID)) },
		"restore":        func(n int) error { return change(w.agents.Restore(ctx, w.acme, w.bo, bos[n%2].ID)) },
		"connect":        func(int) error { w.computer(t, w.acme, w.bo); return nil },
		"disconnect":     func(int) error { return w.computers.Disconnect(ctx, w.acme, w.ana, w.newestComputer(t)) },
		"disconnect own": func(int) error { return w.computers.Disconnect(ctx, w.acme, w.bo, w.newestComputer(t)) },
		"reset": func(n int) error {
			if n%4 != 0 {
				return nil // hashing a password is slow
			}
			return w.reset(ctx)
		},
		"remove and return": func(int) error {
			if err := w.workspaces.Remove(ctx, workspaces.Workspace{ID: w.acme}, w.ana, w.bo); err != nil {
				return err
			}
			w.comeBack(t, w.bo)
			return nil
		},
	}
	var all sync.WaitGroup
	for name, job := range jobs {
		all.Go(func() {
			for n := range rounds {
				err := job(n)
				expected := err == nil
				for _, fine := range []error{members.ErrNotFound, computers.ErrDisconnected, agents.ErrArchived, agents.ErrChangedMeanwhile} {
					expected = expected || errors.Is(err, fine)
				}
				if !expected {
					t.Errorf("%s: %v", name, err)
					return
				}
			}
		})
	}
	all.Wait()
	w.remove(t, w.bo)
	for _, agent := range w.list(t) {
		if !agent.Archived {
			t.Errorf("still in use after the removal: %+v", agent)
		}
	}
}

// Someone creates and restores agents as fast as they can, from several pages, while they are removed.
// Whatever comes first, no agent may be in use afterwards.
func TestNoAgentOutlivesARemoval(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for round := range 15 {
		computer := w.computer(t, w.acme, w.bo)
		old := w.create(t, w.bo, fmt.Sprint("Old ", round), computer)
		if _, err := w.agents.Archive(t.Context(), w.acme, w.bo, old.ID); err != nil {
			t.Fatal(err)
		}
		var all sync.WaitGroup
		start := make(chan struct{})
		created := make(chan struct{}, 6)
		for page := range 6 {
			all.Go(func() {
				<-start
				for n := range 100 {
					_, err := w.agents.Create(t.Context(), w.acme, w.bo, agents.Details{ID: newID(), Name: fmt.Sprint(round, page, " ", n), ComputerID: computer})
					if err == nil && n == 0 {
						created <- struct{}{}
					}
					if err == nil && page%2 == 0 {
						_, err = w.agents.Restore(t.Context(), w.acme, w.bo, old.ID)
					}
					if errors.Is(err, members.ErrNotFound) {
						return
					}
					if err != nil {
						t.Errorf("page %d: %v", page, err)
						return
					}
				}
			})
		}
		close(start)
		for range round % 7 {
			select {
			case <-created:
			case <-time.After(20 * time.Second):
				t.Fatalf("round %d: waiting for agent creation before removal", round)
			}
		}
		w.remove(t, w.bo)
		all.Wait()
		for _, agent := range w.list(t) {
			if !agent.Archived {
				t.Fatalf("round %d: still in use after the removal: %+v", round, agent)
			}
		}
		w.comeBack(t, w.bo)
	}
}

// The same without luck: the removal is under way, and each change has to wait for it.
func TestEveryChangeWaitsForARemoval(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(w *world, agent agents.Agent) error{
		"create": func(w *world, agent agents.Agent) error {
			_, err := w.agents.Create(t.Context(), w.acme, w.bo, agents.Details{ID: newID(), Name: "New", ComputerID: agent.ComputerID})
			return err
		},
		"change": func(w *world, agent agents.Agent) error {
			_, err := w.agents.Change(t.Context(), w.acme, w.bo, agent.ID, agents.Change{Instructions: &agents.Edit{To: "New"}})
			return err
		},
		"share": func(w *world, agent agents.Agent) error {
			_, err := w.agents.Share(t.Context(), w.acme, w.bo, agent.ID, w.ana)
			return err
		},
		"unshare": func(w *world, agent agents.Agent) error {
			_, err := w.agents.Unshare(t.Context(), w.acme, w.bo, agent.ID, w.ana)
			return err
		},
		"archive": func(w *world, agent agents.Agent) error {
			_, err := w.agents.Archive(t.Context(), w.acme, w.bo, agent.ID)
			return err
		},
		"restore": func(w *world, agent agents.Agent) error {
			_, err := w.agents.Restore(t.Context(), w.acme, w.bo, agent.ID)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			agent := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
			removal, err := w.pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer removal.Rollback(context.Background())
			if _, err := removal.Exec(t.Context(), "UPDATE members SET removed_at = clock_timestamp() WHERE workspace_id = $1 AND user_id = $2", w.acme, w.bo); err != nil {
				t.Fatal(err)
			}
			before := w.all(t)
			done := make(chan error, 1)
			go func() { done <- change(w, agent) }()
			w.waitForLock(t)
			if err := removal.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, members.ErrNotFound) {
				t.Errorf("%v", err)
			}
			if after := w.all(t); after != before {
				t.Errorf("something changed:\n%s\n%s", before, after)
			}
		})
	}
}

// Everyone locks computers before agents, and agents in the order of their IDs. Here a removal meets
// someone who holds the first of two agents.
func TestARemovalLocksInOrder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	computer := w.computer(t, w.acme, w.bo)
	ids := []string{"00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"}
	for i, name := range []string{"A", "Z"} { // the second is stored first, and its name comes first
		if _, err := w.agents.Create(t.Context(), w.acme, w.bo, agents.Details{ID: ids[1-i], Name: name, ComputerID: computer}); err != nil {
			t.Fatal(err)
		}
	}
	holder, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())
	if _, err := holder.Exec(t.Context(), "SELECT FROM agents WHERE id = $1 FOR UPDATE", ids[0]); err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	go func() { removed <- w.workspaces.Remove(t.Context(), workspaces.Workspace{ID: w.acme}, w.ana, w.bo) }()
	w.waitForLock(t)
	if _, err := w.pool.Exec(t.Context(), "SELECT FROM agents WHERE id = $1 FOR UPDATE NOWAIT", ids[1]); err != nil {
		t.Errorf("the second agent is locked before the first: %v", err)
	}
	if _, err := w.pool.Exec(t.Context(), "SELECT FROM computers WHERE id = $1 FOR UPDATE NOWAIT", computer); err == nil {
		t.Error("the agents are locked before the computer")
	}
	var released time.Time
	if err := w.pool.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&released); err != nil {
		t.Fatal(err)
	}
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	// The time is when it happened, not when the removal began to wait.
	var late int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM agents WHERE archived_at > $1", released).Scan(&late); err != nil || late != 2 {
		t.Errorf("%d agents were archived after the wait: %v", late, err)
	}
}

func (w *world) remove(t *testing.T, personID string) {
	t.Helper()
	if err := w.workspaces.Remove(t.Context(), workspaces.Workspace{ID: w.acme}, w.ana, personID); err != nil {
		t.Fatal(err)
	}
}

// comeBack does what a new invite link does.
func (w *world) comeBack(t *testing.T, personID string) {
	t.Helper()
	_, code, err := w.workspaces.Invite(t.Context(), workspaces.Workspace{ID: w.acme}, w.ana, "")
	if err == nil {
		_, err = w.workspaces.Join(t.Context(), code, personID)
	}
	if err != nil {
		t.Error(err)
	}
}

// reset gives Bo a new password.
func (w *world) reset(ctx context.Context) error {
	_, link, err := w.people.CreateReset(ctx, "bo@example.com")
	if err != nil {
		return err
	}
	return w.people.ResetPassword(ctx, link, "a brand new password")
}

// newestComputer returns the last computer that Bo connected. It may be disconnected by now.
func (w *world) newestComputer(t *testing.T) (id string) {
	if err := w.pool.QueryRow(t.Context(), "SELECT id::text FROM computers WHERE user_id = $1 ORDER BY id DESC LIMIT 1", w.bo).Scan(&id); err != nil {
		t.Error(err)
	}
	return id
}

// stored returns an agent as it is now.
func (w *world) stored(t *testing.T, id string) agents.Agent {
	t.Helper()
	for _, agent := range w.list(t) {
		if agent.ID == id {
			return agent
		}
	}
	t.Error("the agent is gone")
	return agents.Agent{}
}

// waitForLock returns once something in the test's database waits for its turn.
func (w *world) waitForLock(t *testing.T) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(5 * time.Millisecond) {
		var waiting bool
		err := w.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
	}
	t.Fatal("nothing waits")
}
