package tickets

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CantContinue says why an agent can't go on with earlier work, in a sentence for people.
type CantContinue string

func (c CantContinue) Error() string { return "an agent can't go on with this: " + string(c) }

// mayContinue refuses a yes to go on with earlier work if this change wouldn't start the agent, or no longer
// should. Otherwise a person who came second would think that their comments were sent.
func (s *Service) mayContinue(ctx context.Context, tx pgx.Tx, workspaceID string, before, after Ticket, runID string) error {
	if s.runs == nil || after.AgentID == "" || after.Status != Todo {
		return CantContinue("This starts no agent.")
	}
	if err := s.runs.MayContinue(ctx, tx, workspaceID, before.ID, after.AgentID, runID); err != nil {
		return err
	}
	if before.Status != Todo && !before.Status.finished() {
		return nil
	}
	var id pgtype.UUID
	if err := id.Scan(before.ID); err != nil {
		return err
	}
	mover, err := lastMover(ctx, tx, workspaceID, id)
	if err != nil {
		return err
	}
	if mover == "" {
		return CantContinue("This ticket was moved in the meantime. Look at it again.")
	}
	return CantContinue(mover + " has moved this ticket in the meantime. Look at it again.")
}
