package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/events"
	"workbench/internal/members"
)

// ErrCantUse is for a default agent that the person may not use.
var ErrCantUse = errors.New("this person may not use the agent")

// Default returns the ID of the agent that a person wants suggested first, or nothing. If they may no longer use it,
// nothing takes its place. If they may again, it's back.
func (s *Service) Default(ctx context.Context, workspaceID, userID string) (string, error) {
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT agent_id::text FROM default_agents WHERE workspace_id = $1 AND user_id = $2", workspaceID, userID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		may, err := MayUse(ctx, tx, workspaceID, userID, id)
		if !may {
			id = ""
		}
		return err
	})
	if err != nil {
		return "", fmt.Errorf("find the default agent: %w", err)
	}
	return id, nil
}

// SetDefault chooses the agent that is suggested first to this person, and to nobody else.
func (s *Service) SetDefault(ctx context.Context, workspaceID, userID, agentID string) error {
	return s.changeDefault(ctx, workspaceID, userID, func(tx pgx.Tx) (bool, error) {
		agent, err := find(ctx, tx, workspaceID, agentID)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, "SELECT 1 FROM agents WHERE id = $1 FOR SHARE", agent.ID); err != nil {
			return false, err
		}
		may, err := MayUse(ctx, tx, workspaceID, userID, agent.ID)
		if err != nil {
			return false, err
		}
		if !may {
			return false, ErrCantUse
		}
		result, err := tx.Exec(ctx, `
			INSERT INTO default_agents AS d (workspace_id, user_id, agent_id) VALUES ($1, $2, $3)
			ON CONFLICT (workspace_id, user_id) DO UPDATE SET agent_id = $3 WHERE d.agent_id <> $3`, workspaceID, userID, agent.ID)
		return result.RowsAffected() > 0, err
	})
}

// ForgetDefault takes the choice back if it's this agent. An old page can't take back a newer choice.
func (s *Service) ForgetDefault(ctx context.Context, workspaceID, userID, agentID string) error {
	return s.changeDefault(ctx, workspaceID, userID, func(tx pgx.Tx) (bool, error) {
		agent, err := find(ctx, tx, workspaceID, agentID)
		if err != nil {
			return false, err
		}
		result, err := tx.Exec(ctx, "DELETE FROM default_agents WHERE workspace_id = $1 AND user_id = $2 AND agent_id = $3", workspaceID, userID, agent.ID)
		return result.RowsAffected() > 0, err
	})
}

// changeDefault tells the pages that agents changed, so that the person's other windows ask again. It doesn't say whose
// choice it was.
func (s *Service) changeDefault(ctx context.Context, workspaceID, userID string, change func(pgx.Tx) (bool, error)) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		changed, err := change(tx)
		if err != nil || !changed {
			return err
		}
		_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.AgentsChanged})
		return err
	})
	if err != nil {
		return fmt.Errorf("change the default agent: %w", err)
	}
	return nil
}
