package tickets

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrInvalidLabel also covers a label that someone deleted in the meantime.
var ErrInvalidLabel = errors.New("the ticket's project has no such label")

// changeLabels adds and removes labels, and returns a line of history for each. People say which ones to
// add and remove, and not which ones the ticket should have. So two people at once don't undo each other.
func changeLabels(ctx context.Context, tx pgx.Tx, workspaceID string, ticket Ticket, changes Changes) (lines []Line, err error) {
	if len(changes.RemoveLabels) > 0 {
		names, err := names(ctx, tx, `
			DELETE FROM ticket_labels AS t USING labels AS l
			WHERE t.workspace_id = $1 AND t.ticket_id = $2 AND t.label_id = ANY($3::uuid[])
				AND l.workspace_id = t.workspace_id AND l.id = t.label_id
			RETURNING l.name`, workspaceID, ticket.ID, changes.RemoveLabels)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			lines = append(lines, Line{Field: "labels", From: name})
		}
	}
	if len(changes.AddLabels) > 0 {
		var known int
		err := tx.QueryRow(ctx, "SELECT count(*) FROM labels WHERE workspace_id = $1 AND project_id = $2 AND id = ANY($3::uuid[])",
			workspaceID, ticket.ProjectID, changes.AddLabels).Scan(&known)
		if err != nil {
			return nil, err
		}
		if known != len(changes.AddLabels) {
			return nil, ErrInvalidLabel
		}
		names, err := names(ctx, tx, `
			WITH added AS (
				INSERT INTO ticket_labels (workspace_id, ticket_id, label_id) SELECT $1, $2, unnest($3::uuid[])
				ON CONFLICT DO NOTHING RETURNING label_id
			)
			SELECT l.name FROM added JOIN labels AS l ON l.workspace_id = $1 AND l.id = added.label_id`, workspaceID, ticket.ID, changes.AddLabels)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			lines = append(lines, Line{Field: "labels", To: name})
		}
	}
	return lines, nil
}

// names returns the names of labels in a fixed order, so the history reads the same every time.
func names(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	rows, _ := tx.Query(ctx, sql, args...) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	slices.Sort(list)
	return list, err
}

// cleanLabels leaves out repeated IDs. It reports false if one isn't an ID.
func cleanLabels(ids []string) ([]string, bool) {
	var clean []string
	for _, one := range ids {
		var id pgtype.UUID
		if id.Scan(one) != nil {
			return nil, false
		}
		clean = append(clean, id.String())
	}
	slices.Sort(clean)
	return slices.Compact(clean), true
}
