package computers

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/events"
	"workbench/internal/members"
)

var (
	ErrNoComputer = errors.New("no such computer in this workspace")
	ErrNotYours   = errors.New("this is someone else's computer")
)

// Every way to disconnect deletes the secrets of the agents on the computer, and records an event. The
// computer's open connection waits for those events, sees that its key no longer works, and ends.

// Disconnect ends a computer's connection for good. Only its owner and the workspace's owners may
// do this. It also succeeds if the computer was already disconnected.
func (s *Service) Disconnect(ctx context.Context, workspaceID, userID, computerID string) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		role, err := members.Lock(ctx, tx, workspaceID, userID)
		if err != nil {
			return err
		}
		var id pgtype.UUID
		if id.Scan(computerID) != nil {
			return ErrNoComputer // it isn't even an ID
		}
		var mine bool
		err = tx.QueryRow(ctx, "SELECT user_id = $3 FROM computers WHERE id = $1 AND workspace_id = $2 FOR UPDATE", id, workspaceID, userID).Scan(&mine)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoComputer
		}
		if err != nil {
			return err
		}
		if !mine && role != members.Owner {
			return ErrNotYours
		}
		return disconnectOne(ctx, tx, workspaceID, id.String())
	})
	if err != nil {
		return fmt.Errorf("disconnect computer: %w", err)
	}
	return nil
}

// DisconnectItself is for a computer that ends its own connection for good.
func (s *Service) DisconnectItself(ctx context.Context, computer Known) error {
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		_, err := members.Lock(ctx, tx, computer.WorkspaceID, computer.userID)
		if errors.Is(err, members.ErrNotFound) {
			return nil // the removal has already disconnected it
		}
		if err != nil {
			return err
		}
		return disconnectOne(ctx, tx, computer.WorkspaceID, computer.ID)
	})
	if err != nil {
		return fmt.Errorf("disconnect itself: %w", err)
	}
	return nil
}

func disconnectOne(ctx context.Context, tx pgx.Tx, workspaceID, computerID string) error {
	changed, err := tx.Exec(ctx, "UPDATE computers SET disconnected_at = clock_timestamp() WHERE id = $1 AND disconnected_at IS NULL", computerID)
	if err != nil || changed.RowsAffected() == 0 {
		return err
	}
	if err := forgetSecrets(ctx, tx, []string{computerID}); err != nil {
		return err
	}
	return recordComputers(ctx, tx, workspaceID)
}

// DisconnectMember disconnects all computers of a person in one workspace, and ends the codes they
// entered there. It is a step of removing them. The caller has locked the member, and records an
// event afterwards.
func DisconnectMember(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	_, err := disconnectAll(ctx, tx, userID, &workspaceID)
	return err
}

// DisconnectPerson disconnects all computers of a person in every workspace, and ends the codes
// they entered. It is a step of a password reset, after the sessions were deleted: whoever knew
// the old password may have connected a computer. It records the events itself. After saving, the
// caller must tell every connection to look, with CheckAll.
//
// Connect locks the session and the yes locks the code. So each of them is either saved before
// this step, and undone by it, or refused after it.
func DisconnectPerson(ctx context.Context, tx pgx.Tx, userID string) error {
	workspaces, err := disconnectAll(ctx, tx, userID, nil)
	if err != nil {
		return err
	}
	for _, workspaceID := range workspaces { // in the order of their IDs, like every change to several
		if err := recordComputers(ctx, tx, workspaceID); err != nil {
			return err
		}
	}
	return nil
}

// disconnectAll returns the workspaces where something changed, sorted. No workspace means all.
func disconnectAll(ctx context.Context, tx pgx.Tx, userID string, workspaceID *string) ([]string, error) {
	// Codes first. A yes that is being saved holds its code, and its computer is there afterwards.
	_, err := tx.Exec(ctx, `
		UPDATE pairings SET expires_at = clock_timestamp()
		WHERE user_id = $1 AND ($2::uuid IS NULL OR workspace_id = $2) AND answer IS NULL AND expires_at > clock_timestamp()`, userID, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("end codes: %w", err)
	}
	rows, _ := tx.Query(ctx, `
		WITH theirs AS (
			SELECT id FROM computers
			WHERE user_id = $1 AND ($2::uuid IS NULL OR workspace_id = $2) AND disconnected_at IS NULL
			ORDER BY id FOR UPDATE
		)
		UPDATE computers AS c SET disconnected_at = clock_timestamp() FROM theirs WHERE c.id = theirs.id
		RETURNING c.id::text, c.workspace_id::text`, userID, workspaceID) // ForEachRow reports the error
	var computerIDs, workspaces []string
	var computerID, itsWorkspace string
	_, err = pgx.ForEachRow(rows, []any{&computerID, &itsWorkspace}, func() error {
		computerIDs, workspaces = append(computerIDs, computerID), append(workspaces, itsWorkspace)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("disconnect computers: %w", err)
	}
	if err := forgetSecrets(ctx, tx, computerIDs); err != nil {
		return nil, err
	}
	slices.Sort(workspaces)
	return slices.Compact(workspaces), nil
}

// forgetSecrets deletes the secrets of all agents on these computers. Nobody can add one meanwhile,
// because that locks the computer first. Package agents locks the lines in the same order.
func forgetSecrets(ctx context.Context, tx pgx.Tx, computerIDs []string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM agent_secrets WHERE (agent_id, name) IN (
			SELECT agent_id, name FROM agent_secrets WHERE computer_id = ANY($1::uuid[]) ORDER BY agent_id, name FOR UPDATE)`, computerIDs)
	if err != nil {
		return fmt.Errorf("delete the secrets of its agents: %w", err)
	}
	return nil
}

func recordComputers(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.ComputersChanged})
	return err
}
