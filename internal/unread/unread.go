// Package unread remembers how far each person has read in every channel and thread, and finds
// what is new for them. Only the person themselves sees it, so it's part of their own state.
package unread

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
)

// Place is a channel or a followed thread with something new in it.
type Place struct {
	ChannelID string
	ThreadID  string // the first message of the thread, empty for the channel itself
	ReadTo    int64  // the person has read everything up to this number
	First     int64  // the oldest message that is new
	Newest    int64
	Mention   int64 // the newest one among them that mentions the person and isn't done in their inbox, or 0
}

// Move moves a person's mark forward to a number, and tells their open pages. A lower number
// changes nothing, and neither does more than the newest one. The person must be locked, see
// members.Lock. So two of their devices take turns. It has to run inside events.Log.Save.
func Move(ctx context.Context, tx pgx.Tx, workspaceID, userID, channelID, threadID string, upTo int64) error {
	moved, err := tx.Exec(ctx, `
		INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
		SELECT id, $2, $3, NULLIF($4, '')::uuid, least($5, last_number) FROM workspaces WHERE id = $1
		ON CONFLICT (workspace_id, user_id, channel_id, thread_id) DO UPDATE SET read_to = excluded.read_to
		WHERE read_marks.read_to < excluded.read_to`, workspaceID, userID, channelID, threadID, upTo)
	if err != nil {
		return fmt.Errorf("move read mark: %w", err)
	}
	if moved.RowsAffected() == 0 {
		return nil
	}
	return events.StateChanged(tx, userID)
}

// Start is for someone who joins a channel or starts to follow a thread. What is already there
// doesn't count as new. Like Move, but nobody is told: call events.StateChanged if it matters.
func Start(ctx context.Context, tx pgx.Tx, workspaceID, userID, channelID, threadID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
		SELECT id, $2, $3, NULLIF($4, '')::uuid, last_number FROM workspaces WHERE id = $1
		ON CONFLICT (workspace_id, user_id, channel_id, thread_id) DO UPDATE SET read_to = excluded.read_to`,
		workspaceID, userID, channelID, threadID)
	if err != nil {
		return fmt.Errorf("start read mark: %w", err)
	}
	return nil
}

// StartAt is for someone who follows a thread because of a message: the author of the first one,
// after a reply, or someone who is mentioned. That message is new for them, and everything before it
// isn't. They may have been away and have an old mark.
func StartAt(ctx context.Context, tx pgx.Tx, workspaceID, userID, channelID, threadID string, number int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (workspace_id, user_id, channel_id, thread_id) DO UPDATE SET read_to = excluded.read_to`,
		workspaceID, userID, channelID, threadID, number-1)
	if err != nil {
		return fmt.Errorf("start read mark at a reply: %w", err)
	}
	return nil
}

// StartAgain is for someone who was removed from the workspace and comes back. They still follow
// their threads in public channels, but like someone new, they have no replies to catch up on. In
// private channels, removing them ended that. In a conversation, nobody could write without them, so
// there they read on where they stopped.
func StartAgain(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
		SELECT f.workspace_id, f.user_id, first.channel_id, f.thread_id, w.last_number
		FROM thread_followers AS f
		JOIN messages AS first ON first.workspace_id = f.workspace_id AND first.id = f.thread_id
		JOIN channels AS c ON c.id = first.channel_id AND c.direct_key IS NULL
		JOIN workspaces AS w ON w.id = f.workspace_id
		WHERE f.workspace_id = $1 AND f.user_id = $2 AND f.following
		ON CONFLICT (workspace_id, user_id, channel_id, thread_id) DO UPDATE SET read_to = excluded.read_to`,
		workspaceID, userID)
	if err != nil {
		return fmt.Errorf("start read marks again: %w", err)
	}
	return nil
}

// Message is what matters here about a message that came or went.
type Message struct {
	AuthorID  string
	ChannelID string
	ThreadID  string // empty if it isn't a reply
	InChannel bool   // whether the channel shows it
}

// Changed tells the open pages of everyone for whom a message is new, or was until it was deleted.
// Whoever can't see the channel hears nothing. It has to run inside events.Log.Save.
func Changed(ctx context.Context, tx pgx.Tx, workspaceID string, message Message) error {
	rows, _ := tx.Query(ctx, `
		SELECT user_id::text FROM (
			SELECT user_id FROM channel_members WHERE channel_id = $2 AND $4 AND user_id <> $5
			UNION
			SELECT user_id FROM thread_followers
			WHERE workspace_id = $1 AND thread_id = NULLIF($3, '')::uuid AND following AND user_id <> $5
		) AS people
		WHERE $2 IN (SELECT channel_id FROM visible_channels($1, people.user_id))`,
		workspaceID, message.ChannelID, message.ThreadID, message.InChannel, message.AuthorID) // CollectRows reports the error
	return tell(tx, rows)
}

// ChannelChanged tells the open pages of everyone who is in a channel or follows a thread there,
// because it was archived or came back. Whoever can't see the channel hears nothing.
func ChannelChanged(ctx context.Context, tx pgx.Tx, workspaceID, channelID string) error {
	rows, _ := tx.Query(ctx, `
		SELECT user_id::text FROM (
			SELECT user_id FROM channel_members WHERE channel_id = $2
			UNION
			SELECT f.user_id FROM thread_followers AS f
			JOIN messages AS first ON first.workspace_id = f.workspace_id AND first.id = f.thread_id
			WHERE f.workspace_id = $1 AND f.following AND first.channel_id = $2
		) AS people
		WHERE $2 IN (SELECT channel_id FROM visible_channels($1, people.user_id))`, workspaceID, channelID) // CollectRows reports the error
	return tell(tx, rows)
}

func tell(tx pgx.Tx, rows pgx.Rows) error {
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find whose unread marks change: %w", err)
	}
	for _, personID := range people {
		if err := events.StateChanged(tx, personID); err != nil {
			return err
		}
	}
	return nil
}

// Load returns every place with something new for a person: channels that they are in, and threads
// that they follow. Their own messages, deleted ones and archived channels don't count. An agent's answer
// does, although the person who asked is stored as its author. For each
// place, it looks only at the ends of what the person hasn't read, so a long history costs nothing.
//
// The condition about thread_id is the one of the index messages_in_channel. Keep them the same.
func Load(ctx context.Context, db *pgxpool.Pool, workspaceID, userID string) ([]Place, error) {
	rows, _ := db.Query(ctx, `
		WITH visible AS MATERIALIZED (
			SELECT c.id FROM channels AS c
			WHERE c.workspace_id = $1 AND c.archived_at IS NULL AND c.id IN (SELECT channel_id FROM visible_channels($1, $2))
		), marks AS MATERIALIZED (
			SELECT channel_id, thread_id, read_to FROM read_marks WHERE workspace_id = $1 AND user_id = $2
		), mentions AS MATERIALIZED (
			SELECT m.channel_id, m.thread_id, m.also_in_channel, m.number FROM inbox_items AS i
			JOIN messages AS m ON m.workspace_id = i.workspace_id AND m.id = i.message_id
			WHERE i.workspace_id = $1 AND i.user_id = $2 AND i.kind = 'mention' AND i.done_at IS NULL AND m.deleted_at IS NULL
		)
		SELECT m.channel_id::text, '', coalesce(marks.read_to, 0), first.number, newest.number, coalesce((
			SELECT max(number) FROM mentions
			WHERE channel_id = m.channel_id AND (thread_id IS NULL OR also_in_channel) AND number > coalesce(marks.read_to, 0)), 0)
		FROM channel_members AS m JOIN visible ON visible.id = m.channel_id
		LEFT JOIN marks ON marks.channel_id = m.channel_id AND marks.thread_id IS NULL
		CROSS JOIN LATERAL (
			SELECT number FROM messages
			WHERE channel_id = m.channel_id AND (thread_id IS NULL OR also_in_channel)
				AND number > coalesce(marks.read_to, 0) AND (author_id <> $2 OR answer_id IS NOT NULL OR agent_id IS NOT NULL) AND deleted_at IS NULL AND NOT quiet
			ORDER BY number DESC LIMIT 1
		) AS newest
		CROSS JOIN LATERAL (
			SELECT number FROM messages
			WHERE channel_id = m.channel_id AND (thread_id IS NULL OR also_in_channel)
				AND number > coalesce(marks.read_to, 0) AND (author_id <> $2 OR answer_id IS NOT NULL OR agent_id IS NOT NULL) AND deleted_at IS NULL AND NOT quiet
			ORDER BY number LIMIT 1
		) AS first
		WHERE m.workspace_id = $1 AND m.user_id = $2
		UNION ALL
		SELECT start.channel_id::text, f.thread_id::text, coalesce(marks.read_to, 0), first.number, newest.number, coalesce((
			SELECT max(number) FROM mentions WHERE thread_id = f.thread_id AND number > coalesce(marks.read_to, 0)), 0)
		FROM thread_followers AS f
		JOIN messages AS start ON start.workspace_id = f.workspace_id AND start.id = f.thread_id
		JOIN visible ON visible.id = start.channel_id
		LEFT JOIN marks ON marks.thread_id = f.thread_id
		CROSS JOIN LATERAL (
			SELECT number FROM messages
			WHERE workspace_id = $1 AND thread_id = f.thread_id
				AND number > coalesce(marks.read_to, 0) AND (author_id <> $2 OR answer_id IS NOT NULL OR agent_id IS NOT NULL) AND deleted_at IS NULL AND NOT quiet
			ORDER BY number DESC LIMIT 1
		) AS newest
		CROSS JOIN LATERAL (
			SELECT number FROM messages
			WHERE workspace_id = $1 AND thread_id = f.thread_id
				AND number > coalesce(marks.read_to, 0) AND (author_id <> $2 OR answer_id IS NOT NULL OR agent_id IS NOT NULL) AND deleted_at IS NULL AND NOT quiet
			ORDER BY number LIMIT 1
		) AS first
		WHERE f.workspace_id = $1 AND f.user_id = $2 AND f.following
		ORDER BY 2, 4`, workspaceID, userID) // CollectRows reports the error
	places, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Place])
	if err != nil {
		return nil, fmt.Errorf("load what is unread: %w", err)
	}
	return places, nil
}
