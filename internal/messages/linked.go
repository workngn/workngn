package messages

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/database"
)

// Linked says where a message is, for somebody who reads its address. It has neither the text nor who wrote it.
type Linked struct {
	ID        string
	ChannelID string
	ThreadID  string // the first message of its thread. Empty if it isn't a reply
	Deleted   bool
}

// Linked finds the messages with these IDs. It leaves out what the person can't see and what doesn't exist,
// and nobody can tell the two apart.
func (s *Service) Linked(ctx context.Context, workspaceID, userID string, ids []string) ([]Linked, error) {
	rows, _ := s.db.Query(ctx, `SELECT m.id::text, m.channel_id::text, coalesce(m.thread_id::text, ''), m.deleted_at IS NOT NULL
		FROM messages AS m
		WHERE m.workspace_id = $1 AND m.id = ANY($3) AND m.channel_id IN (SELECT channel_id FROM visible_channels($1, $2))`,
		workspaceID, userID, database.OnlyIDs(ids)) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Linked])
	if err != nil {
		return nil, fmt.Errorf("find linked messages: %w", err)
	}
	return list, nil
}
