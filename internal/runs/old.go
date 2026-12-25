package runs

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
)

// Old returns those of a computer's runs whose copies may go: their ticket has been done or cancelled for
// 7 days, and none of its runs is open. A run can still go on later, from its branch.
func (s *Service) Old(ctx context.Context, computer computers.Known, runIDs []string) ([]string, error) {
	ids := []string{}
	for _, text := range runIDs {
		if id, ok := uuid(text); ok {
			ids = append(ids, id.String())
		}
	}
	rows, _ := s.db.Query(ctx, `
		SELECT r.id::text FROM runs AS r JOIN tickets AS t ON t.workspace_id = r.workspace_id AND t.id = r.ticket_id
		WHERE r.workspace_id = $1 AND r.computer_id = $2 AND r.id = ANY ($3::uuid[])
			AND t.status IN ('done', 'cancelled') AND t.finished_at < now() - interval '7 days'
			AND NOT EXISTS (SELECT 1 FROM runs AS o WHERE o.workspace_id = r.workspace_id AND o.ticket_id = r.ticket_id AND o.ended_at IS NULL)`,
		computer.WorkspaceID, computer.ID, ids) // CollectRows reports the error
	old, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("look for old copies: %w", err)
	}
	return old, nil
}
