package channels

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/members"
)

// A conversation is what the page calls a direct message: a private channel without a name, for 2 to
// 8 people. The same people always have the same one, and nobody can be added or leave. While one of
// them is removed from the workspace, it is closed: the others can read it, but nobody can write. So
// whoever comes back finds nothing that was said without them.

const maxGroup = 8

var (
	ErrDirect    = errors.New("this is a conversation, not a channel")
	ErrClosed    = errors.New("someone in this conversation was removed from the workspace")
	ErrGroupSize = errors.New("a conversation has 2 to 8 people")
)

// Conversation is a conversation as one of its people sees it.
type Conversation struct {
	ID     string
	People []Person   // the others, sorted by name, also those who were removed from the workspace
	Closed bool       // one of them was removed, so nobody can write
	LastAt *time.Time // when the newest message was sent, or nil if there is none yet
}

// Every query for conversations starts with this. Replies that are only in a thread don't count as
// the newest message. The condition about thread_id is the one of the index messages_in_channel.
const selectConversation = `
	SELECT c.id::text, people.list, people.closed, newest.sent_at
	FROM channels AS c
	CROSS JOIN LATERAL (
		SELECT json_agg(json_build_object('ID', u.id, 'Name', u.name) ORDER BY lower(u.name), u.id) FILTER (WHERE u.id <> $2) AS list,
			bool_or(m.removed_at IS NOT NULL) AS closed
		FROM channel_members AS p JOIN users AS u ON u.id = p.user_id
		JOIN members AS m ON m.workspace_id = p.workspace_id AND m.user_id = p.user_id
		WHERE p.channel_id = c.id
	) AS people
	LEFT JOIN LATERAL (
		SELECT number, sent_at FROM messages
		WHERE channel_id = c.id AND (thread_id IS NULL OR also_in_channel) ORDER BY number DESC LIMIT 1
	) AS newest ON true
	WHERE c.workspace_id = $1 AND c.direct_key IS NOT NULL AND c.id IN (SELECT channel_id FROM visible_channels($1, $2))`

// ListDirect returns the person's conversations, the one with the newest message first. One without
// a message isn't in it, so nobody learns that somebody opened it and then wrote nothing.
func (s *Service) ListDirect(ctx context.Context, workspaceID, userID string) ([]Conversation, error) {
	rows, _ := s.db.Query(ctx, selectConversation+" AND newest.number IS NOT NULL ORDER BY newest.number DESC", workspaceID, userID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Conversation])
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	return list, nil
}

// StartDirect returns the conversation of the person with these others, and makes it if it's the
// first time. Repeated people and the person themselves don't matter. Nobody else hears about it.
func (s *Service) StartDirect(ctx context.Context, workspaceID, userID string, others []string) (Conversation, error) {
	group := []string{userID}
	for _, other := range others {
		id := members.CleanID(other)
		if id == "" {
			return Conversation{}, ErrNoSuchPerson
		}
		group = append(group, id)
	}
	slices.Sort(group)
	group = slices.Compact(group)
	if len(group) < 2 || len(group) > maxGroup {
		return Conversation{}, ErrGroupSize
	}
	var started Conversation
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.LockWith(ctx, tx, workspaceID, userID, group...); err != nil {
			return err
		}
		// They are all locked, so nobody can remove them from the workspace between this and the end.
		var there int
		err := tx.QueryRow(ctx, "SELECT count(*) FROM members WHERE workspace_id = $1 AND user_id = ANY($2::uuid[]) AND removed_at IS NULL",
			workspaceID, group).Scan(&there)
		if err != nil {
			return err
		}
		if there != len(group) {
			return ErrNoSuchPerson
		}
		id, err := findOrMake(ctx, tx, workspaceID, group)
		if err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, selectConversation+" AND c.id = $3", workspaceID, userID, id) // CollectExactlyOneRow reports the error
		started, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Conversation])
		return err
	})
	if err != nil {
		return Conversation{}, fmt.Errorf("start conversation: %w", err)
	}
	return started, nil
}

// findOrMake finds the conversation of a group, whose IDs are in order. If two of them make it at the
// same moment, the database lets the second wait for the first and then finds that one.
func findOrMake(ctx context.Context, tx pgx.Tx, workspaceID string, group []string) (id string, err error) {
	key := strings.Join(group, ",")
	err = tx.QueryRow(ctx, `
		INSERT INTO channels (workspace_id, name, private, direct_key) VALUES ($1, '', true, $2)
		ON CONFLICT (workspace_id, direct_key) WHERE direct_key IS NOT NULL DO NOTHING RETURNING id::text`, workspaceID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, "SELECT id::text FROM channels WHERE workspace_id = $1 AND direct_key = $2", workspaceID, key).Scan(&id)
		return id, err
	}
	if err != nil {
		return "", err
	}
	for _, personID := range group {
		if err := join(ctx, tx, workspaceID, id, personID); err != nil {
			return "", err
		}
	}
	return id, nil
}
