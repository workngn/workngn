package skills

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/agents"
	"workbench/internal/events"
	"workbench/internal/members"
)

// Only the owner of an agent decides what it gets, because it works on their computer. The owners of
// the workspace get no exception.
//
// These changes lock in this order: member, agent, skill, and the workspace's counter last. A run is
// started with a lock on its agent, so it gets the skills from before a change or from after it.

// mostGiven is how many skills one agent can have.
const mostGiven = 10

// ErrTooManyGiven means that the agent has as many skills as it can have.
var ErrTooManyGiven = errors.New("an agent has up to 10 skills")

// Given is a skill that an agent has.
type Given struct {
	Skill    Skill // as it is now
	Accepted int   // the version that the agent's owner said yes to. The newest may be later
}

// User is an agent that has a skill.
type User struct {
	AgentID, AgentName, OwnerName string
	Accepted                      int
}

// OfAgent returns the skills that an agent has, sorted by name. Everyone in the workspace may see them.
func (s *Service) OfAgent(ctx context.Context, workspaceID, agentID string) ([]Given, error) {
	if _, _, err := findAgent(ctx, s.db, workspaceID, agentID, ""); err != nil {
		return nil, fmt.Errorf("list an agent's skills: %w", err)
	}
	list, err := given(ctx, s.db, workspaceID, agentID)
	if err != nil {
		return nil, fmt.Errorf("list an agent's skills: %w", err)
	}
	return list, nil
}

func given(ctx context.Context, db querier, workspaceID, agentID string) ([]Given, error) {
	rows, _ := db.Query(ctx, `
		SELECT list.*, g.number FROM (`+selectSkills+`) AS list (id, name, archived, description, version, author_id, author_name, changed_at)
		JOIN agent_skills AS g ON g.skill_id = list.id::uuid
		WHERE g.agent_id = $2 ORDER BY list.name`, workspaceID, agentID) // CollectRows reports the error
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (g Given, err error) {
		s := &g.Skill
		err = row.Scan(&s.ID, &s.Name, &s.Archived, &s.Description, &s.Version, &s.AuthorID, &s.AuthorName, &s.ChangedAt, &g.Accepted)
		return g, err
	})
}

// Users returns the agents that have a skill and aren't archived.
func (s *Service) Users(ctx context.Context, workspaceID, skillID string) ([]User, error) {
	var id pgtype.UUID
	if id.Scan(skillID) != nil {
		return nil, ErrNotFound
	}
	rows, _ := s.db.Query(ctx, `
		SELECT a.id::text, a.name, u.name, g.number FROM agent_skills AS g
		JOIN agents AS a ON a.id = g.agent_id JOIN users AS u ON u.id = a.owner_id
		WHERE g.workspace_id = $1 AND g.skill_id = $2 AND a.archived_at IS NULL
		ORDER BY lower(a.name), lower(u.name), a.id`, workspaceID, id) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[User])
	if err != nil {
		return nil, fmt.Errorf("list who uses a skill: %w", err)
	}
	return list, nil
}

// Give lets an agent use one version of a skill, instead of the version that it had before. It's the
// version that its owner has read, so a newer one that somebody saves meanwhile isn't accepted by it.
func (s *Service) Give(ctx context.Context, workspaceID, userID, agentID, skillID string, number int) ([]Given, error) {
	list, err := s.decide(ctx, workspaceID, userID, agentID, func(tx pgx.Tx, agentID string, archived bool) (bool, error) {
		if archived {
			return false, agents.ErrArchived
		}
		skill, err := lock(ctx, tx, workspaceID, skillID)
		if err != nil {
			return false, err
		}
		if skill.Archived {
			return false, ErrArchived
		}
		if number < 1 || number > skill.Version {
			return false, ErrNoVersion
		}
		var others int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM agent_skills WHERE agent_id = $1 AND skill_id <> $2", agentID, skill.ID).Scan(&others); err != nil {
			return false, err
		}
		if others >= mostGiven {
			return false, ErrTooManyGiven
		}
		result, err := tx.Exec(ctx, `
			INSERT INTO agent_skills AS g (workspace_id, agent_id, skill_id, number) VALUES ($1, $2, $3, $4)
			ON CONFLICT (agent_id, skill_id) DO UPDATE SET number = $4, accepted_at = now() WHERE g.number <> $4`,
			workspaceID, agentID, skill.ID, number)
		return result.RowsAffected() > 0, err
	})
	if err != nil {
		return nil, fmt.Errorf("give a skill: %w", err)
	}
	return list, nil
}

// Take takes a skill away from an agent, also from an archived one. It also succeeds if the agent
// didn't have it.
func (s *Service) Take(ctx context.Context, workspaceID, userID, agentID, skillID string) ([]Given, error) {
	list, err := s.decide(ctx, workspaceID, userID, agentID, func(tx pgx.Tx, agentID string, _ bool) (bool, error) {
		var id pgtype.UUID
		if id.Scan(skillID) != nil {
			return false, nil
		}
		result, err := tx.Exec(ctx, "DELETE FROM agent_skills WHERE agent_id = $1 AND skill_id = $2", agentID, id)
		return result.RowsAffected() > 0, err
	})
	if err != nil {
		return nil, fmt.Errorf("take a skill away: %w", err)
	}
	return list, nil
}

// decide runs one change of the agent's owner, and returns the agent's skills afterwards.
func (s *Service) decide(ctx context.Context, workspaceID, userID, agentID string, change func(tx pgx.Tx, agentID string, archived bool) (changed bool, err error)) ([]Given, error) {
	var list []Given
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		owner, archived, err := findAgent(ctx, tx, workspaceID, agentID, " FOR NO KEY UPDATE")
		if err != nil {
			return err
		}
		if owner != userID {
			return agents.ErrNotYours
		}
		changed, err := change(tx, agentID, archived)
		if err != nil {
			return err
		}
		if list, err = given(ctx, tx, workspaceID, agentID); err != nil || !changed {
			return err
		}
		_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.SkillsChanged})
		return err
	})
	return list, err
}

func findAgent(ctx context.Context, db querier, workspaceID, agentID, lock string) (owner string, archived bool, err error) {
	var id pgtype.UUID
	if id.Scan(agentID) != nil {
		return "", false, agents.ErrNotFound
	}
	err = db.QueryRow(ctx, "SELECT owner_id::text, archived_at IS NOT NULL FROM agents WHERE workspace_id = $1 AND id = $2"+lock, workspaceID, id).Scan(&owner, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		err = agents.ErrNotFound
	}
	return owner, archived, err
}

// ForAgent returns what the computer of a run writes down for its agent. With the number 0, it returns only
// the name. The package runs decides who may have which version, so call it only after that.
func (s *Service) ForAgent(ctx context.Context, workspaceID, skillID string, number int) (name string, content Content, err error) {
	skill, err := find(ctx, s.db, workspaceID, skillID)
	if err == nil && number > 0 {
		_, content, err = read(ctx, s.db, skill.ID, number)
	}
	if err != nil {
		return "", Content{}, fmt.Errorf("read a skill for an agent: %w", err)
	}
	return skill.Name, content, nil
}
