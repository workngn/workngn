package workspaces

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/members"
)

// ErrWrongName protects a workspace from an owner who means another one.
var ErrWrongName = errors.New("the workspace has another name")

// restoreDays is how long the owners can bring a workspace back.
const restoreDays = 30

// canComeBack is true for a deleted workspace w until its days are over.
var canComeBack = fmt.Sprintf("w.deleted_at > now() - make_interval(days => %d) AND w.erasing_at IS NULL", restoreDays)

// Delete closes a workspace for everybody at once. It removes all members at one moment, so everything that
// refuses someone who was removed refuses them, also a change that is on its way and waits for its turn.
// Invite links, keys and secrets go for good, and all computers are disconnected. The rest stays until Erase.
// userID is the owner who asks for it, and name is what they typed.
func (s *Service) Delete(ctx context.Context, workspace Workspace, userID, name string) error {
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		// The links come before the people, like in Remove.
		if err := deleteInvitations(ctx, tx, workspace.ID); err != nil {
			return err
		}
		// Nobody can rename the workspace, make a link or add a key from here on, because all of that locks its member first.
		roles, err := lockMembers(ctx, tx, workspace.ID)
		if err != nil {
			return err
		}
		if err := mustOwn(roles, userID); err != nil {
			return err
		}
		var now string
		if err := tx.QueryRow(ctx, "SELECT name FROM workspaces WHERE id = $1", workspace.ID).Scan(&now); err != nil {
			return err
		}
		if strings.TrimSpace(name) != now {
			return ErrWrongName
		}
		if err := disconnectAll(ctx, tx, workspace.ID, roles); err != nil {
			return err
		}
		return closeNow(ctx, tx, workspace.ID, userID)
	})
	if err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}
	return nil
}

// disconnectAll ends the connections to everybody's computers, and deletes the keys. The caller has locked the members.
func disconnectAll(ctx context.Context, tx pgx.Tx, workspaceID string, roles map[string]Role) error {
	for _, personID := range slices.Sorted(maps.Keys(roles)) {
		if err := computers.DisconnectMember(ctx, tx, workspaceID, personID); err != nil {
			return err
		}
	}
	// The packages that keep these come after this one. No notice is written about them, because that
	// would take the workspace's counter before the tools are locked.
	for _, change := range []string{
		"SELECT FROM ai_services WHERE workspace_id = $1 ORDER BY id FOR UPDATE",
		"DELETE FROM ai_channels WHERE workspace_id = $1",
		"DELETE FROM ai_services WHERE workspace_id = $1",
		"SELECT FROM connected_tools WHERE workspace_id = $1 ORDER BY id FOR UPDATE",
		"DELETE FROM connected_tools WHERE workspace_id = $1",
	} {
		if _, err := tx.Exec(ctx, change, workspaceID); err != nil {
			return fmt.Errorf("delete keys: %w", err)
		}
	}
	return nil
}

// closeNow removes everybody at one moment. It's the last step of deleting a workspace.
func closeNow(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	// This takes the workspace's counter, so nothing else may be locked from here on. The members come after
	// it: someone who is joining with a link made a moment ago has either saved by now, or is refused by joinIn.
	var moment time.Time
	err := tx.QueryRow(ctx, "UPDATE workspaces SET deleted_at = clock_timestamp(), deleted_by = $2 WHERE id = $1 RETURNING deleted_at", workspaceID, userID).Scan(&moment)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE members SET removed_at = $2 WHERE workspace_id = $1 AND removed_at IS NULL", workspaceID, moment); err != nil {
		return err
	}
	return recordMembers(ctx, tx, workspaceID) // open pages and computers look, and are refused
}

// Deleted is a workspace that can still come back, as one of its people sees it.
type Deleted struct {
	ID, Name, DeletedBy string
	Until               time.Time
	MayRestore          bool // they were an owner
}

// ListDeleted returns the deleted workspaces that a person belonged to until the end, the newest first.
func (s *Service) ListDeleted(ctx context.Context, userID string) ([]Deleted, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT w.id::text, w.name, u.name, w.deleted_at + make_interval(days => $2), m.role = 'owner'
		FROM workspaces AS w JOIN members AS m ON m.workspace_id = w.id AND m.removed_at = w.deleted_at
		JOIN users AS u ON u.id = w.deleted_by
		WHERE m.user_id = $1 AND `+canComeBack+`
		ORDER BY w.deleted_at DESC, w.id`, userID, restoreDays) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deleted])
	if err != nil {
		return nil, fmt.Errorf("list deleted workspaces: %w", err)
	}
	return list, nil
}

// Restore brings a workspace back, with everybody who was in it until the end. Only its owners can.
func (s *Service) Restore(ctx context.Context, workspaceID, userID string) (Workspace, error) {
	id := members.CleanID(workspaceID)
	if id == "" {
		return Workspace{}, ErrNotFound
	}
	err := s.log.Save(ctx, id, func(tx pgx.Tx) error {
		// A link that was made while Delete waited is still there. Without this it would work again.
		if err := deleteInvitations(ctx, tx, id); err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, `
			SELECT m.user_id::text, m.role FROM members AS m JOIN workspaces AS w ON w.id = m.workspace_id
			WHERE w.id = $1 AND m.removed_at = w.deleted_at
			ORDER BY m.user_id FOR NO KEY UPDATE OF m`, id) // rolesFrom reports the error
		roles, err := rolesFrom(rows)
		if err != nil {
			return err
		}
		if err := mustOwn(roles, userID); err != nil {
			return err
		}
		// Erase takes the same line. So either it comes back now, or it is being erased.
		var moment time.Time
		err = tx.QueryRow(ctx, "SELECT w.deleted_at FROM workspaces AS w WHERE w.id = $1 AND "+canComeBack+" FOR NO KEY UPDATE", id).Scan(&moment)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE members SET removed_at = NULL WHERE workspace_id = $1 AND removed_at = $2", id, moment); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE workspaces SET deleted_at = NULL, deleted_by = NULL WHERE id = $1", id); err != nil {
			return err
		}
		return recordMembers(ctx, tx, id)
	})
	if err != nil {
		return Workspace{}, fmt.Errorf("restore workspace: %w", err)
	}
	return s.Access(ctx, id, userID)
}

// Erase deletes workspaces for good once their days are over. sweep deletes the contents of removed files, and
// then their lines. Each step can be repeated, so after a stop the next call goes on where this one ended.
func (s *Service) Erase(ctx context.Context, sweep func(context.Context) error) error {
	if _, err := s.db.Exec(ctx, "UPDATE workspaces SET erasing_at = now() WHERE erasing_at IS NULL AND deleted_at <= now() - make_interval(days => $1)", restoreDays); err != nil {
		return fmt.Errorf("find workspaces to erase: %w", err)
	}
	rows, _ := s.db.Query(ctx, "SELECT id::text FROM workspaces WHERE erasing_at IS NOT NULL ORDER BY erasing_at, id") // CollectRows reports the error
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find workspaces to erase: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	if _, err := s.db.Exec(ctx, "UPDATE files SET removed_at = now() WHERE workspace_id = ANY($1::uuid[]) AND removed_at IS NULL", ids); err != nil {
		return fmt.Errorf("remove the files of erased workspaces: %w", err)
	}
	problems := []error{sweep(ctx)} // one that can't be erased doesn't hold up the others
	for _, id := range ids {
		if err := s.erase(ctx, id); err != nil {
			problems = append(problems, fmt.Errorf("erase workspace %s: %w", id, err))
		}
	}
	return errors.Join(problems...)
}

func (s *Service) erase(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var left int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM files WHERE workspace_id = $1", id).Scan(&left); err != nil {
			return err
		}
		if left > 0 { // without its line, nobody would ever find the content again
			return fmt.Errorf("%d of its files are still there", left)
		}
		if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL DEFERRED"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "DELETE FROM workspaces WHERE id = $1 AND erasing_at IS NOT NULL", id)
		return err
	})
}

func deleteInvitations(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := tx.Exec(ctx, "DELETE FROM invitations WHERE id IN (SELECT id FROM invitations WHERE workspace_id = $1 ORDER BY id FOR UPDATE)", workspaceID)
	if err != nil {
		return fmt.Errorf("delete invite links: %w", err)
	}
	return nil
}
