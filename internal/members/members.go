// Package members makes sure that a change in a workspace is made by someone who still belongs to it.
package members

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrNotFound also covers workspaces that exist but aren't yours, so nobody can find out which do.
var ErrNotFound = errors.New("no such workspace for this person")

// Role is what a person may do in a workspace.
type Role string

const (
	Owner  Role = "owner"
	Member Role = "member"
)

// Lock returns the person's role as it is now, or ErrNotFound if they were removed. Every change
// inside a workspace calls it before it locks anything else there. The access check ran when the
// request began, and a slow request can be much older than a removal.
//
// If a removal is under way, Lock waits for it. And a removal waits until this change is saved.
// It doesn't use FOR SHARE. Those locks may overtake a removal that waits, so someone who sends
// messages all the time could never be removed. With this one, everybody waits in line.
func Lock(ctx context.Context, tx pgx.Tx, workspaceID, userID string) (role Role, err error) {
	err = tx.QueryRow(ctx, `
		SELECT role FROM members
		WHERE workspace_id = $1 AND user_id = $2 AND removed_at IS NULL
		FOR NO KEY UPDATE`, workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("check membership: %w", err)
	}
	return role, nil
}

// LockWith is Lock for a change that also gives something to other people, such as a place in a
// channel. Nobody can remove them until it is saved. It says nothing about them: check afterwards
// whether they still belong to the workspace. IDs that aren't one are left out.
//
// The person's own lock isn't enough for that. A removal locks everyone who is there when it starts,
// so it can't have locked someone who joined after that.
//
// It takes all locks in the order of the IDs, like a removal. So two people who add each other don't
// wait for each other forever. Call it instead of Lock, before anything else is locked.
func LockWith(ctx context.Context, tx pgx.Tx, workspaceID, userID string, others ...string) (Role, error) {
	var ids []pgtype.UUID
	for _, text := range append([]string{userID}, others...) {
		var id pgtype.UUID
		if id.Scan(text) == nil {
			ids = append(ids, id)
		}
	}
	_, err := tx.Exec(ctx, `
		SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = ANY($2)
		ORDER BY user_id FOR NO KEY UPDATE`, workspaceID, ids)
	if err != nil {
		return "", fmt.Errorf("lock members: %w", err)
	}
	return Lock(ctx, tx, workspaceID, userID)
}

// CleanID writes an ID the way the database does, because "A1" and "a1" are the same one.
// The result is empty if it isn't an ID.
func CleanID(text string) string {
	var id pgtype.UUID
	if id.Scan(text) != nil {
		return ""
	}
	return id.String()
}
