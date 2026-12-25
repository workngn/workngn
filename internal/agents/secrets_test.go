package agents_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/agents"
	"workbench/internal/computers"
	"workbench/internal/members"
	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

const aValue = "a-made-up-value"

func npm(value string) agents.NewSecret {
	return agents.NewSecret{Name: "NPM_TOKEN", Website: "registry.npmjs.org", Value: secrets.NewText(value)}
}

// newSecretWorld is a world where agents can have secrets. For everyone else that is still off.
func newSecretWorld(t *testing.T) (*world, agents.Agent) {
	w := newWorld(t)
	w.agents.KeepSecrets(secrets.NewBox(secrets.NewKey()))
	return w, w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
}

func (w *world) addSecret(t *testing.T, agentID string) {
	t.Helper()
	if _, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agentID, npm(aValue)); err != nil {
		t.Fatal(err)
	}
}

func (w *world) countSecrets(t *testing.T) (count int) {
	t.Helper()
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM agent_secrets").Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestASecretsLife(t *testing.T) {
	t.Parallel()
	w, agent := newSecretWorld(t)
	entered := agents.NewSecret{Name: " NPM_TOKEN ", Website: " Registry.NPMjs.org ", Value: secrets.NewText(" " + aValue + "\n")}
	list, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agent.ID, entered)
	if err != nil || len(list) != 1 || list[0].Name != "NPM_TOKEN" || list[0].Website != "registry.npmjs.org" || !list[0].Readable || list[0].ChangedAt.IsZero() {
		t.Fatalf("%+v %v", list, err)
	}
	sealed := func() (sealed string) {
		if err := w.pool.QueryRow(t.Context(), "SELECT s::text || encode(sealed, 'escape') FROM agent_secrets AS s").Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		return sealed
	}
	first := sealed()
	if strings.Contains(first, aValue) {
		t.Error("the database shows the value")
	}
	if _, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agent.ID, npm("another-value")); !errors.Is(err, agents.ErrSecretTaken) {
		t.Errorf("the same name again: %v", err)
	}
	if sealed() != first {
		t.Error("a refused one replaced the old one")
	}
	list, err = w.agents.ReplaceSecret(t.Context(), w.acme, w.bo, agent.ID, "NPM_TOKEN", secrets.NewText("another-value"))
	if err != nil || len(list) != 1 || !list[0].Readable || list[0].Website != "registry.npmjs.org" || sealed() == first {
		t.Errorf("replaced: %+v %v", list, err)
	}
	if _, err := w.agents.ReplaceSecret(t.Context(), w.acme, w.bo, agent.ID, "OTHER", secrets.NewText(aValue)); !errors.Is(err, agents.ErrNoSuchSecret) {
		t.Errorf("replaced one that isn't there: %v", err)
	}
	for range 2 { // the second time it's already gone
		if list, err = w.agents.DeleteSecret(t.Context(), w.acme, w.bo, agent.ID, "NPM_TOKEN"); err != nil || len(list) != 0 {
			t.Errorf("deleted: %+v %v", list, err)
		}
	}
	w.expectEvents(t, 1) // only that the agent was made. Nobody hears about secrets
}

func TestWhatASecretMustLookLike(t *testing.T) {
	t.Parallel()
	w, agent := newSecretWorld(t)
	add := func(name, website, value string) error {
		_, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agent.ID, agents.NewSecret{Name: name, Website: website, Value: secrets.NewText(value)})
		return err
	}
	for _, name := range []string{"", "npm", "1A", "A B", "A-B", "A=B", "A\nB", "É", strings.Repeat("A", 101)} {
		if err := add(name, "example.com", aValue); !errors.Is(err, agents.ErrInvalidSecretName) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	for _, website := range []string{"", "https://example.com", "example.com/a", "example.com:80", "*.example.com", "localhost", "127.0.0.1", "[::1]", "a b.com", "example.com\n.org", "user@example.com", strings.Repeat("a.", 100) + "com"} {
		if err := add("A", website, aValue); !errors.Is(err, agents.ErrInvalidWebsite) {
			t.Errorf("website %q: %v", website, err)
		}
	}
	for _, value := range []string{"", "1234567", "       1       ", "a  b  c  d  e", "first line\nsecond line", "a\x00bcdefgh", "abcdefgh\u2028ijk", strings.Repeat("a", 4001)} {
		if err := add("A", "example.com", value); !errors.Is(err, agents.ErrInvalidSecret) {
			t.Errorf("value %.20q: %v", value, err)
		}
	}
	for i := range 20 {
		if err := add(fmt.Sprint("A", i), "example.com", strings.Repeat("é", 4000)); err != nil {
			t.Fatal(err)
		}
	}
	if err := add("ONE_MORE", "example.com", aValue); !errors.Is(err, agents.ErrTooManySecrets) {
		t.Errorf("the 21st: %v", err)
	}
}

// The most important test, together with the next one: only the agent's owner.
func TestOnlyTheOwnerHasToDoWithSecrets(t *testing.T) {
	t.Parallel()
	w, agent := newSecretWorld(t)
	w.addSecret(t, agent.ID)
	if _, err := w.agents.Share(t.Context(), w.acme, w.bo, agent.ID, w.ana); err != nil {
		t.Fatal(err) // Ana owns the workspace, and may even use the agent
	}
	stored := func() (all string) {
		if err := w.pool.QueryRow(t.Context(), "SELECT string_agg(s::text, '') FROM agent_secrets AS s").Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	before := stored()
	for name, try := range map[string]func(workspace, person, agent string) ([]agents.Secret, error){
		"list": func(workspace, person, agent string) ([]agents.Secret, error) {
			return w.agents.Secrets(t.Context(), workspace, person, agent)
		},
		"add": func(workspace, person, agent string) ([]agents.Secret, error) {
			return w.agents.AddSecret(t.Context(), workspace, person, agent, agents.NewSecret{Name: "NEW", Website: "example.com", Value: secrets.NewText(aValue)})
		},
		"replace": func(workspace, person, agent string) ([]agents.Secret, error) {
			return w.agents.ReplaceSecret(t.Context(), workspace, person, agent, "NPM_TOKEN", secrets.NewText("another-value"))
		},
		"delete": func(workspace, person, agent string) ([]agents.Secret, error) {
			return w.agents.DeleteSecret(t.Context(), workspace, person, agent, "NPM_TOKEN")
		},
	} {
		for who, wrong := range map[string]struct {
			workspace, person, agent string
			want                     error
		}{
			"a workspace owner":         {w.acme, w.ana, agent.ID, agents.ErrNotYours},
			"the agent itself":          {w.acme, agent.ID, agent.ID, members.ErrNotFound},
			"through another workspace": {w.other, w.ana, agent.ID, agents.ErrNotFound},
			"not a member there":        {w.other, w.bo, agent.ID, members.ErrNotFound},
			"of no agent":               {w.acme, w.bo, "x", agents.ErrNotFound},
		} {
			if list, err := try(wrong.workspace, wrong.person, wrong.agent); !errors.Is(err, wrong.want) || list != nil {
				t.Errorf("%s, %s: %+v %v", name, who, list, err)
			}
		}
	}
	if stored() != before {
		t.Error("something changed")
	}
}

// The most important test: whatever takes the agent away from its owner or its computer deletes the
// secrets in the same step.
func TestSecretsGoInTheSameStep(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(w *world, agent agents.Agent, next string) error{
		"archived": func(w *world, agent agents.Agent, _ string) error {
			_, err := w.agents.Archive(t.Context(), w.acme, w.bo, agent.ID)
			return err
		},
		"moved": func(w *world, agent agents.Agent, next string) error {
			_, err := w.agents.Change(t.Context(), w.acme, w.bo, agent.ID, agents.Change{ComputerID: &agents.Edit{From: agent.ComputerID, To: next}})
			return err
		},
		"disconnected by its owner": func(w *world, agent agents.Agent, _ string) error {
			return w.computers.Disconnect(t.Context(), w.acme, w.bo, agent.ComputerID)
		},
		"disconnected by a workspace owner": func(w *world, agent agents.Agent, _ string) error {
			return w.computers.Disconnect(t.Context(), w.acme, w.ana, agent.ComputerID)
		},
		"removed": func(w *world, _ agents.Agent, _ string) error {
			return w.workspaces.Remove(t.Context(), workspaces.Workspace{ID: w.acme}, w.ana, w.bo)
		},
		"password reset": func(w *world, _ agents.Agent, _ string) error { return w.reset(t.Context()) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, agent := newSecretWorld(t)
			next := w.computer(t, w.acme, w.bo)
			w.addSecret(t, agent.ID)
			// Another person's agent keeps its own.
			anas := w.create(t, w.ana, "Ana's", w.computer(t, w.acme, w.ana))
			if _, err := w.agents.AddSecret(t.Context(), w.acme, w.ana, anas.ID, npm(aValue)); err != nil {
				t.Fatal(err)
			}
			if err := lose(w, agent, next); err != nil {
				t.Fatal(err)
			}
			var left string
			if err := w.pool.QueryRow(t.Context(), "SELECT string_agg(agent_id::text, ' ') FROM agent_secrets").Scan(&left); err != nil || left != anas.ID {
				t.Errorf("left: %q %v, want only Ana's", left, err)
			}
		})
	}
}

// What doesn't take the agent away leaves the secrets alone. And there is no way to add one to an
// agent that is put away or has no computer.
func TestSecretsStayAndWhereNoneCanBe(t *testing.T) {
	t.Parallel()
	w, agent := newSecretWorld(t)
	w.addSecret(t, agent.ID)
	on := true
	for name, change := range map[string]func() (agents.Agent, error){
		"other changes": func() (agents.Agent, error) {
			return w.agents.Change(t.Context(), w.acme, w.bo, agent.ID, agents.Change{Name: &agents.Edit{From: "Claude", To: "Rex"},
				ComputerID: &agents.Edit{From: agent.ComputerID, To: agent.ComputerID}, WorkspaceTools: &on})
		},
		"restoring what isn't archived": func() (agents.Agent, error) { return w.agents.Restore(t.Context(), w.acme, w.bo, agent.ID) },
	} {
		if _, err := change(); err != nil || w.countSecrets(t) != 1 {
			t.Errorf("%s: %v, %d secrets", name, err, w.countSecrets(t))
		}
	}
	if err := w.computers.Disconnect(t.Context(), w.acme, w.bo, agent.ComputerID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agent.ID, npm(aValue)); !errors.Is(err, computers.ErrDisconnected) {
		t.Errorf("without a computer: %v", err)
	}
	if _, err := w.agents.Archive(t.Context(), w.acme, w.bo, agent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agent.ID, npm(aValue)); !errors.Is(err, agents.ErrArchived) {
		t.Errorf("archived: %v", err)
	}
}

// Someone who can only change the database can't use a secret in another place.
func TestASecretOpensOnlyInItsPlace(t *testing.T) {
	t.Parallel()
	w, agent := newSecretWorld(t)
	second := w.create(t, w.bo, "Second", agent.ComputerID)
	w.addSecret(t, agent.ID)
	readable := func(agentID string) bool {
		t.Helper()
		list, err := w.agents.Secrets(t.Context(), w.acme, w.bo, agentID)
		if err != nil || len(list) != 1 {
			t.Fatalf("%+v %v", list, err)
		}
		return list[0].Readable
	}
	for name, sql := range map[string][2]string{
		"name":    {"UPDATE agent_secrets SET name = 'OTHER'", "UPDATE agent_secrets SET name = 'NPM_TOKEN'"},
		"website": {"UPDATE agent_secrets SET website = 'example.com'", "UPDATE agent_secrets SET website = 'registry.npmjs.org'"},
	} {
		w.exec(t, sql[0])
		if readable(agent.ID) {
			t.Errorf("it opens with another %s", name)
		}
		w.exec(t, sql[1])
		if !readable(agent.ID) {
			t.Errorf("it doesn't open with its own %s", name)
		}
	}
	w.exec(t, "UPDATE agent_secrets SET agent_id = $1", second.ID)
	if readable(second.ID) {
		t.Error("it opens for another agent")
	}
	w.exec(t, "UPDATE agent_secrets SET agent_id = $1", agent.ID)
	// Even code that forgets to delete them can't move the agent. And if someone takes the secret
	// along by hand, it doesn't open on the other computer.
	next := w.computer(t, w.acme, w.bo)
	_, err := w.pool.Exec(t.Context(), "UPDATE agents SET computer_id = $1 WHERE id = $2", next, agent.ID)
	var problem *pgconn.PgError
	if !errors.As(err, &problem) || problem.Code != "23503" {
		t.Errorf("moved with its secrets: %v", err)
	}
	var sealed []byte
	if err := w.pool.QueryRow(t.Context(), "SELECT sealed FROM agent_secrets").Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if _, err := w.agents.Change(t.Context(), w.acme, w.bo, agent.ID, agents.Change{ComputerID: &agents.Edit{From: agent.ComputerID, To: next}}); err != nil {
		t.Fatal(err)
	}
	w.exec(t, "INSERT INTO agent_secrets (workspace_id, agent_id, computer_id, name, website, sealed) VALUES ($1, $2, $3, 'NPM_TOKEN', 'registry.npmjs.org', $4)", w.acme, agent.ID, next, sealed)
	if readable(agent.ID) {
		t.Error("it opens on another computer")
	}
	w.agents.KeepSecrets(secrets.NewBox(secrets.Text{}))
	if _, err := w.agents.ReplaceSecret(t.Context(), w.acme, w.bo, agent.ID, "NPM_TOKEN", secrets.NewText(aValue)); !errors.Is(err, secrets.ErrNoKey) {
		t.Errorf("without SECRETS_KEY: %v", err)
	}
}

func TestSecretsAreOffUnlessTheServerKeepsThem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	agent := w.create(t, w.bo, "Claude", w.computer(t, w.acme, w.bo))
	if w.agents.KeepsSecrets() {
		t.Error("it says that it keeps secrets")
	}
	if _, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agent.ID, npm(aValue)); !errors.Is(err, agents.ErrNoSecrets) || w.countSecrets(t) != 0 {
		t.Errorf("%v", err)
	}
	if _, err := w.agents.Secrets(t.Context(), w.acme, w.bo, agent.ID); !errors.Is(err, agents.ErrNoSecrets) {
		t.Errorf("%v", err)
	}
}

// Without luck: the computer is just being disconnected by a workspace owner, who doesn't lock Bo.
func TestASecretWaitsForADisconnection(t *testing.T) {
	t.Parallel()
	w, agent := newSecretWorld(t)
	leaving, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer leaving.Rollback(context.Background())
	if _, err := leaving.Exec(t.Context(), "UPDATE computers SET disconnected_at = now() WHERE id = $1", agent.ComputerID); err != nil {
		t.Fatal(err)
	}
	added := make(chan error, 1)
	go func() {
		_, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, agent.ID, npm(aValue))
		added <- err
	}()
	w.waitForLock(t)
	if err := leaving.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-added; !errors.Is(err, computers.ErrDisconnected) || w.countSecrets(t) != 0 {
		t.Errorf("%v, %d secrets", err, w.countSecrets(t))
	}
}

// Bo enters secrets while everything takes his agents away. Nothing may wait forever, and no secret
// may stay where its agent isn't.
func TestNoSecretStaysBehind(t *testing.T) {
	t.Parallel()
	w, first := newSecretWorld(t)
	bos := [2]agents.Agent{first, w.create(t, w.bo, "Second", first.ComputerID)}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	move := func(n int) error {
		now := w.stored(t, bos[n%2].ID)
		_, err := w.agents.Change(t.Context(), w.acme, w.bo, now.ID, agents.Change{ComputerID: &agents.Edit{From: now.ComputerID, To: w.newestComputer(t)}})
		return err
	}
	add := func(n int) error {
		_, err := w.agents.AddSecret(t.Context(), w.acme, w.bo, bos[n%2].ID, agents.NewSecret{Name: fmt.Sprint("A", n%7), Website: "example.com", Value: secrets.NewText(aValue)})
		return err
	}
	jobs := []func(n int) error{
		add, add, move,
		func(n int) error {
			_, err := w.agents.ReplaceSecret(t.Context(), w.acme, w.bo, bos[n%2].ID, fmt.Sprint("A", n%7), secrets.NewText(aValue))
			return err
		},
		func(n int) error { _, err := w.agents.Archive(t.Context(), w.acme, w.bo, bos[n%2].ID); return err },
		func(n int) error { _, err := w.agents.Restore(t.Context(), w.acme, w.bo, bos[n%2].ID); return err },
		func(int) error { w.computer(t, w.acme, w.bo); time.Sleep(20 * time.Millisecond); return nil },
		func(int) error { return w.computers.Disconnect(t.Context(), w.acme, w.ana, w.newestComputer(t)) },
		func(int) error { // what a password reset does, without the slow password
			return pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error { return computers.DisconnectPerson(t.Context(), tx, w.bo) })
		},
	}
	fine := []error{members.ErrNotFound, computers.ErrDisconnected, agents.ErrArchived, agents.ErrChangedMeanwhile, agents.ErrSecretTaken, agents.ErrNoSuchSecret}
	var all sync.WaitGroup
	for i, job := range jobs {
		all.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				err := job(n)
				expected := err == nil
				for _, one := range fine {
					expected = expected || errors.Is(err, one)
				}
				if !expected {
					t.Errorf("job %d: %v", i, err)
					return
				}
			}
		})
	}
	all.Wait()
	var wrong int
	err := w.pool.QueryRow(t.Context(), `SELECT count(*) FROM agent_secrets AS s JOIN agents AS a ON a.id = s.agent_id JOIN computers AS c ON c.id = s.computer_id
		WHERE a.archived_at IS NOT NULL OR c.disconnected_at IS NOT NULL`).Scan(&wrong)
	if err != nil || wrong != 0 {
		t.Errorf("%d secrets stayed behind: %v", wrong, err)
	}
}
