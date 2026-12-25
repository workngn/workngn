package tickets

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/agents"
)

// Rights answers what the queue of runs asks about people. It locks nothing.
type Rights struct{}

// MayUse says whether a person may use an agent.
func (Rights) MayUse(ctx context.Context, tx pgx.Tx, workspaceID, personID, agentID string) (bool, error) {
	return agents.MayUse(ctx, tx, workspaceID, personID, agentID)
}

// MaySee says whether a person belongs to the workspace and can see a ticket.
func (Rights) MaySee(ctx context.Context, tx pgx.Tx, workspaceID, personID, ticketID string) (sees bool, err error) {
	var person, ticket pgtype.UUID
	if person.Scan(personID) != nil || ticket.Scan(ticketID) != nil {
		return false, nil // one of them isn't even an ID
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = $2 AND removed_at IS NULL)
		AND EXISTS (`+selectTicket+" AND t.id = $3)", workspaceID, person, ticket).Scan(&sees)
	return sees, err
}
