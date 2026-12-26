package workspaces

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/members"
)

// ErrNoExample means that this person has no example here. Whether someone else has one stays unsaid.
var ErrNoExample = errors.New("this person has no example in this workspace")

// Example says what a person decided about the example in their new workspace. It's empty for someone
// who has none: everybody but the person who made the workspace, and that person once it's removed.
type Example string

const (
	ExampleOpen     Example = "open" // nothing decided yet
	ExampleAccepted Example = "accepted"
	ExampleSentBack Example = "sent_back"
)

// DecideExample keeps what the person decided. It can be changed as often as they like, and starts nothing.
func (s *Service) DecideExample(ctx context.Context, workspaceID, userID string, decision Example) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, "UPDATE examples SET state = $3 WHERE workspace_id = $1 AND user_id = $2", workspaceID, userID, decision)
		if err == nil && done.RowsAffected() == 0 {
			return ErrNoExample
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("decide about the example: %w", err)
	}
	return nil
}

// RemoveExample takes the person's own example away for good. It also succeeds if they have none.
func (s *Service) RemoveExample(ctx context.Context, workspaceID, userID string) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "DELETE FROM examples WHERE workspace_id = $1 AND user_id = $2", workspaceID, userID)
		return err
	})
	if err != nil {
		return fmt.Errorf("remove the example: %w", err)
	}
	return nil
}
