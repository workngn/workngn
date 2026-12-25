package skills_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"workbench/internal/agents"
	"workbench/internal/members"
	"workbench/internal/skills"
)

func TestGivingASkill(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first := skills.Content{Description: "One", Instructions: "First"}
	skill := w.create(t, w.ana, "tests", first)
	agent := w.agent(t, w.acme, w.bo)
	if list, err := w.skills.Give(t.Context(), w.acme, w.bo, agent, skill.ID, 1); err != nil || len(list) != 1 || list[0].Accepted != 1 || list[0].Skill != skill {
		t.Fatalf("%+v %v", list, err)
	}

	// Somebody edits the skill. The agent keeps what its owner has read, until they say yes.
	second := skills.Content{Description: "One", Instructions: "Second"}
	if _, err := w.skills.Edit(t.Context(), w.acme, w.ana, skill.ID, 1, second, ""); err != nil {
		t.Fatal(err)
	}
	w.expectGiven(t, agent, "tests 1 of 2")
	if _, err := w.skills.Give(t.Context(), w.acme, w.bo, agent, skill.ID, 2); err != nil {
		t.Fatal(err)
	}
	w.expectGiven(t, agent, "tests 2 of 2")
	users, err := w.skills.Users(t.Context(), w.acme, skill.ID)
	if err != nil || len(users) != 1 || users[0].AgentName != "Claude" || users[0].OwnerName != "Bo" || users[0].Accepted != 2 {
		t.Errorf("%+v %v", users, err)
	}

	// Archived, it can't be given any more. Who has it keeps it.
	if _, err := w.skills.Archive(t.Context(), w.acme, w.ana, skill.ID); err != nil {
		t.Fatal(err)
	}
	w.expectGiven(t, agent, "tests 2 of 2")
	if _, err := w.skills.Give(t.Context(), w.acme, w.ana, w.agent(t, w.acme, w.ana), skill.ID, 2); !errors.Is(err, skills.ErrArchived) {
		t.Errorf("an archived skill: %v", err)
	}
	for range 2 { // the second time there is nothing left to take
		if list, err := w.skills.Take(t.Context(), w.acme, w.bo, agent, skill.ID); err != nil || len(list) != 0 {
			t.Errorf("%+v %v", list, err)
		}
	}
}

func TestOnlyTheAgentsOwnerDecides(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	content := skills.Content{Description: "One", Instructions: "Two"}
	skill := w.create(t, w.ana, "tests", content)
	bos := w.agent(t, w.acme, w.bo)
	elsewhere := w.agent(t, w.other, w.ana)
	foreign, err := w.skills.Create(t.Context(), w.other, w.ana, skills.Details{ID: newID(), Name: "tests", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	give := func(workspace, person, agent, skill string, number int) error {
		_, err := w.skills.Give(t.Context(), workspace, person, agent, skill, number)
		return err
	}
	for name, try := range map[string]struct{ got, want error }{
		"the workspace's owner":           {give(w.acme, w.ana, bos, skill.ID, 1), agents.ErrNotYours},
		"a skill of another workspace":    {give(w.acme, w.bo, bos, foreign.ID, 1), skills.ErrNotFound},
		"an agent of another workspace":   {give(w.acme, w.ana, elsewhere, skill.ID, 1), agents.ErrNotFound},
		"someone from outside":            {give(w.other, w.bo, elsewhere, foreign.ID, 1), members.ErrNotFound},
		"a version that nobody wrote yet": {give(w.acme, w.bo, bos, skill.ID, 2), skills.ErrNoVersion},
		"version 0":                       {give(w.acme, w.bo, bos, skill.ID, 0), skills.ErrNoVersion},
		"no agent":                        {give(w.acme, w.bo, "x", skill.ID, 1), agents.ErrNotFound},
	} {
		if !errors.Is(try.got, try.want) {
			t.Errorf("%s: %v", name, try.got)
		}
	}
	w.expectGiven(t, bos)
	if err := give(w.acme, w.bo, bos, skill.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.skills.Take(t.Context(), w.acme, w.ana, bos, skill.ID); !errors.Is(err, agents.ErrNotYours) {
		t.Errorf("the workspace's owner takes it away: %v", err)
	}
	w.expectGiven(t, bos, "tests 1 of 1")
	if _, err := w.skills.OfAgent(t.Context(), w.other, bos); !errors.Is(err, agents.ErrNotFound) {
		t.Errorf("reading through another workspace: %v", err)
	}
	if list, err := w.skills.Users(t.Context(), w.other, skill.ID); err != nil || len(list) != 0 {
		t.Errorf("reading through another workspace: %+v %v", list, err)
	}
	if _, err := w.pool.Exec(t.Context(), "UPDATE agents SET archived_at = now() WHERE id = $1", bos); err != nil {
		t.Fatal(err)
	}
	if err := give(w.acme, w.bo, bos, skill.ID, 1); !errors.Is(err, agents.ErrArchived) {
		t.Errorf("an archived agent: %v", err)
	}
}

// An agent never gets an eleventh skill, also when the owner gives two at the same moment.
func TestTheTenthSkillTwice(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	agent := w.agent(t, w.acme, w.bo)
	var ids []string
	for i := range 11 {
		ids = append(ids, w.create(t, w.bo, fmt.Sprintf("skill-%d", i), skills.Content{Description: "One", Instructions: "Two"}).ID)
	}
	for _, id := range ids[:9] {
		if _, err := w.skills.Give(t.Context(), w.acme, w.bo, agent, id, 1); err != nil {
			t.Fatal(err)
		}
	}
	var wait sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wait.Go(func() { _, errs[i] = w.skills.Give(t.Context(), w.acme, w.bo, agent, ids[9+i], 1) })
	}
	wait.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), skills.ErrTooManyGiven) {
		t.Errorf("%v", errs)
	}
	if _, err := w.skills.Give(t.Context(), w.acme, w.bo, agent, ids[0], 1); err != nil {
		t.Errorf("one that it has already: %v", err)
	}
}

// agent makes one with a computer, without the steps that a person would go through.
func (w *world) agent(t *testing.T, workspaceID, ownerID string) (id string) {
	t.Helper()
	err := w.pool.QueryRow(t.Context(), `
		WITH computer AS (
			INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash)
			VALUES ($1, $2, 'Laptop', 'macOS', '1', uuid_send(gen_random_uuid())) RETURNING id
		)
		INSERT INTO agents (id, workspace_id, owner_id, computer_id, name, instructions)
		SELECT gen_random_uuid(), $1, $2, id, 'Claude', '' FROM computer RETURNING id::text`, workspaceID, ownerID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (w *world) expectGiven(t *testing.T, agentID string, want ...string) {
	t.Helper()
	list, err := w.skills.OfAgent(t.Context(), w.acme, agentID)
	var got []string
	for _, one := range list {
		got = append(got, fmt.Sprintf("%s %d of %d", one.Skill.Name, one.Accepted, one.Skill.Version))
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q %v, want %q", got, err, want)
	}
}
