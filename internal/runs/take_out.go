package runs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/events"
	"workbench/internal/members"
)

// ErrAgentHasRun means that a run of this agent isn't over, so it still needs its instructions.
var ErrAgentHasRun = errors.New("this agent has a run that isn't over")

// TakeInstructionsOut deletes an agent's instructions from all its earlier runs, for example because of a
// password. Only the agent's owner can do it, also for an archived agent. While a run waits, works or needs
// someone, it's refused: the agent would lose its text in the middle, or go on with a text that the page
// says is gone. The agent keeps its instructions of today.
func (s *Service) TakeInstructionsOut(ctx context.Context, workspaceID, userID, agentID string) error {
	id, ok := uuid(agentID)
	if !ok {
		return fmt.Errorf("take out instructions: %w", ErrNotFound)
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// Start locks the agent too, so no run begins until this is saved.
		var mine bool
		err := tx.QueryRow(ctx, "SELECT owner_id = $3 FROM agents WHERE workspace_id = $1 AND id = $2 FOR NO KEY UPDATE", workspaceID, id, userID).Scan(&mine)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case !mine:
			return ErrNotYours
		}
		var open bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM runs WHERE workspace_id = $1 AND agent_id = $2 AND ended_at IS NULL)", workspaceID, id).Scan(&open); err != nil {
			return err
		} else if open {
			return ErrAgentHasRun
		}
		// The sum goes too, because a short text could be guessed from it.
		taken, err := tx.Exec(ctx, `
			UPDATE run_parts AS p SET gone = true, text = '', original = '', taken_out_at = clock_timestamp(), taken_out_by = (SELECT name FROM users WHERE id = $3)
			FROM runs WHERE runs.id = p.run_id AND runs.workspace_id = $1 AND runs.agent_id = $2 AND p.kind = 'instructions' AND p.text <> ''`, workspaceID, id, userID)
		if err != nil || taken.RowsAffected() == 0 {
			return err
		}
		_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.AgentsChanged})
		return err
	})
	if err != nil {
		return fmt.Errorf("take out instructions: %w", err)
	}
	return nil
}
