package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrNoSuchPerson also covers someone who was removed a moment ago.
var ErrNoSuchPerson = errors.New("this person doesn't belong to the workspace")

// Person is someone who may use an agent.
type Person struct{ ID, Name string }

// MayUse says whether a person may use an agent right now. Its owner may, and everyone they added.
// Nobody may use an archived agent, and someone who left the workspace may use none. It doesn't look
// at the computer, or at what the agent should work on.
//
// It is for other packages, inside their own step. It locks nothing. So first lock the person with
// members.Lock, then the agent FOR SHARE, and only then ask. The answer then stays true until the
// step ends. Whoever asks first could still start work on an agent that is being archived.
func MayUse(ctx context.Context, tx pgx.Tx, workspaceID, personID, agentID string) (may bool, err error) {
	var person, agent pgtype.UUID
	if person.Scan(personID) != nil || agent.Scan(agentID) != nil {
		return false, nil // one of them isn't even an ID
	}
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agents AS a JOIN members AS m ON m.workspace_id = a.workspace_id AND m.user_id = $2
			WHERE a.workspace_id = $1 AND a.id = $3 AND a.archived_at IS NULL AND m.removed_at IS NULL
				AND (a.owner_id = m.user_id OR EXISTS (SELECT 1 FROM agent_users AS u WHERE u.agent_id = a.id AND u.user_id = m.user_id))
		)`, workspaceID, person, agent).Scan(&may)
	if err != nil {
		return false, fmt.Errorf("check who may use the agent: %w", err)
	}
	return may, nil
}

// Share lets another member use the person's agent. They can't change it or share it further. It
// also succeeds if they could use it already.
func (s *Service) Share(ctx context.Context, workspaceID, userID, agentID, personID string) (Agent, error) {
	shared, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		agent, err := findMine(ctx, tx, workspaceID, userID, agentID)
		if err != nil {
			return "", false, err
		}
		if agent.Archived {
			return "", false, ErrArchived
		}
		var person pgtype.UUID
		if person.Scan(personID) != nil {
			return "", false, ErrNoSuchPerson
		}
		var belongs bool
		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = $2 AND removed_at IS NULL)", workspaceID, person).Scan(&belongs)
		if err != nil {
			return "", false, err
		}
		if !belongs {
			return "", false, ErrNoSuchPerson
		}
		if person.String() == agent.OwnerID {
			return agent.ID, false, nil // they may use it anyway
		}
		result, err := tx.Exec(ctx, "INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING", workspaceID, agent.ID, person)
		return agent.ID, result.RowsAffected() > 0, err
	}, personID)
	if err != nil {
		return Agent{}, fmt.Errorf("share agent: %w", err)
	}
	return shared, nil
}

// Unshare takes the permission back, also from an archived agent. It also succeeds if the person
// didn't have it.
func (s *Service) Unshare(ctx context.Context, workspaceID, userID, agentID, personID string) (Agent, error) {
	taken, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		agent, err := findMine(ctx, tx, workspaceID, userID, agentID)
		if err != nil {
			return "", false, err
		}
		var person pgtype.UUID
		if person.Scan(personID) != nil {
			return agent.ID, false, nil
		}
		result, err := tx.Exec(ctx, "DELETE FROM agent_users WHERE agent_id = $1 AND user_id = $2", agent.ID, person)
		return agent.ID, result.RowsAffected() > 0, err
	}, personID)
	if err != nil {
		return Agent{}, fmt.Errorf("take agent back: %w", err)
	}
	return taken, nil
}
