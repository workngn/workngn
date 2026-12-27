package workspaces

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/accounts"
	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/names"
	"workbench/internal/unread"
)

// invitationLength is how long an invite link works.
const invitationLength = 7 * 24 * time.Hour

// ErrInvitationEnded covers expired, cancelled and made-up links. It doesn't say which.
var ErrInvitationEnded = errors.New("the invite link doesn't work any more")

// Invitation is a link that lets anyone who has it join a workspace.
type Invitation struct {
	ID        string
	CreatedBy string // a person's name
	ExpiresAt time.Time
}

// ErrInvalidWelcome is for a sentence that is too long or can't be shown.
var ErrInvalidWelcome = errors.New("the sentence for invited people isn't valid")

// Invite creates a link. The second result is its secret code, which can't be shown again.
// welcome is what the person wrote for everybody who opens it, or "".
func (s *Service) Invite(ctx context.Context, workspace Workspace, userID, welcome string) (Invitation, string, error) {
	welcome = strings.TrimSpace(welcome)
	if welcome != "" && (utf8.RuneCountInString(welcome) > 200 || strings.ContainsFunc(welcome, unicode.IsControl) || !names.Visible(welcome)) {
		return Invitation{}, "", ErrInvalidWelcome
	}
	code := rand.Text() // 26 random characters, far too many to guess
	var created Invitation
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		// Not now(), which is before any waiting. A link made after a removal must also look newer.
		err := tx.QueryRow(ctx, `
			WITH new AS (
				INSERT INTO invitations (workspace_id, code_hash, created_by, created_at, expires_at, welcome)
				VALUES ($1, $2, $3, clock_timestamp(), $4, $5) RETURNING id, created_by, expires_at
			)
			SELECT new.id::text, u.name, new.expires_at FROM new JOIN users AS u ON u.id = new.created_by`,
			workspace.ID, hashCode(code), userID, time.Now().Add(invitationLength), welcome).
			Scan(&created.ID, &created.CreatedBy, &created.ExpiresAt)
		if err != nil {
			return err
		}
		return recordMembers(ctx, tx, workspace.ID)
	})
	if err != nil {
		return Invitation{}, "", fmt.Errorf("create invitation: %w", err)
	}
	return created, code, nil
}

// Invitations returns the links that still work, newest first.
func (s *Service) Invitations(ctx context.Context, workspace Workspace) ([]Invitation, error) {
	if workspace.Role != Owner {
		return nil, ErrOwnersOnly
	}
	rows, _ := s.db.Query(ctx, `
		SELECT i.id::text, u.name, i.expires_at
		FROM invitations AS i JOIN users AS u ON u.id = i.created_by
		WHERE i.workspace_id = $1 AND i.expires_at > now()
		ORDER BY i.id DESC`, workspace.ID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Invitation])
	if err != nil {
		return nil, fmt.Errorf("list invitations: %w", err)
	}
	return list, nil
}

// CancelInvitation makes a link useless. It also succeeds if this workspace has no such link.
// userID is the owner who asks for it.
func (s *Service) CancelInvitation(ctx context.Context, workspace Workspace, userID, invitationID string) error {
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		// The link comes before the person here, because joining also locks them in that order.
		// If the person may not do this, nothing is saved.
		var cancelled bool
		if id := members.CleanID(invitationID); id != "" {
			result, err := tx.Exec(ctx, "DELETE FROM invitations WHERE id = $1 AND workspace_id = $2", id, workspace.ID)
			if err != nil {
				return err
			}
			cancelled = result.RowsAffected() != 0
		}
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil || !cancelled {
			return err
		}
		return recordMembers(ctx, tx, workspace.ID)
	})
	if err != nil {
		return fmt.Errorf("cancel invitation: %w", err)
	}
	return nil
}

// InvitedTo is what everyone who has a link may know before they join.
type InvitedTo struct {
	WorkspaceName string
	InvitedBy     string // a person's name, or "" once they have left the workspace
	Welcome       string // what this person wrote, or "" as above
}

// LookUp says which workspace a link is for, who made it, and what they wrote.
func (s *Service) LookUp(ctx context.Context, code string) (InvitedTo, error) {
	var to InvitedTo
	err := s.db.QueryRow(ctx, `
		SELECT w.name, coalesce(u.name, ''), CASE WHEN u.id IS NULL THEN '' ELSE i.welcome END
		FROM invitations AS i JOIN workspaces AS w ON w.id = i.workspace_id
		LEFT JOIN members AS m ON m.workspace_id = i.workspace_id AND m.user_id = i.created_by AND m.removed_at IS NULL
		LEFT JOIN users AS u ON u.id = m.user_id
		WHERE i.code_hash = $1 AND i.expires_at > now()`, hashCode(code)).Scan(&to.WorkspaceName, &to.InvitedBy, &to.Welcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return InvitedTo{}, ErrInvitationEnded
	}
	if err != nil {
		return InvitedTo{}, fmt.Errorf("look up invitation: %w", err)
	}
	return to, nil
}

// Join makes a person a member. Someone who already belongs to the workspace keeps their role.
func (s *Service) Join(ctx context.Context, code, userID string) (joined Workspace, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		joined, err = joinIn(ctx, tx, code, userID)
		return err
	})
	if err != nil {
		return Workspace{}, err
	}
	s.log.Announce(joined.ID)
	return joined, nil
}

// JoinFunc makes a person a member inside a larger change.
type JoinFunc = func(ctx context.Context, tx pgx.Tx, userID string) error

// JoinDuring is for joining as part of a larger change, such as creating an account. change must
// call join, and return once everything is saved. Only then do open pages hear about it.
func (s *Service) JoinDuring(code string, change func(join JoinFunc) error) error {
	var workspaceID string
	err := change(func(ctx context.Context, tx pgx.Tx, userID string) error {
		joined, err := joinIn(ctx, tx, code, userID)
		workspaceID = joined.ID
		return err
	})
	if err != nil {
		return err
	}
	s.log.Announce(workspaceID)
	return nil
}

// joinIn doesn't tell the open pages, because its change isn't saved yet.
func joinIn(ctx context.Context, tx pgx.Tx, code, userID string) (Workspace, error) {
	if err := accounts.LockPerson(ctx, tx, userID); err != nil {
		return Workspace{}, err
	}
	var joined Workspace
	var invitedAt time.Time
	// A link from before the latest removal works for nobody, because whoever was removed may have it.
	// Remove deletes those links. Only one that was made during the removal can still be there.
	// FOR SHARE makes cancelling the link wait until this person has joined, or hasn't.
	err := tx.QueryRow(ctx, `
		SELECT w.id::text, w.name, i.created_at
		FROM invitations AS i JOIN workspaces AS w ON w.id = i.workspace_id
		WHERE i.code_hash = $1 AND i.expires_at > now()
			AND NOT EXISTS (SELECT 1 FROM members AS m WHERE m.workspace_id = i.workspace_id AND m.removed_at >= i.created_at)
		FOR SHARE OF i`, hashCode(code)).Scan(&joined.ID, &joined.Name, &invitedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, ErrInvitationEnded
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("find invitation: %w", err)
	}
	// Someone who was removed can come back, but only with a link created after that.
	added, err := tx.Exec(ctx, `
		INSERT INTO members AS m (workspace_id, user_id, role) VALUES ($1, $2, 'member')
		ON CONFLICT (workspace_id, user_id) DO UPDATE
			SET role = 'member', joined_at = now(), removed_at = NULL
			WHERE m.removed_at < $3`, joined.ID, userID, invitedAt)
	if err != nil {
		return Workspace{}, fmt.Errorf("add member: %w", err)
	}
	err = tx.QueryRow(ctx, "SELECT role FROM members WHERE workspace_id = $1 AND user_id = $2 AND removed_at IS NULL",
		joined.ID, userID).Scan(&joined.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, ErrInvitationEnded
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("read role: %w", err)
	}
	if err := channels.JoinGeneral(ctx, tx, joined.ID, userID); err != nil {
		return Workspace{}, err
	}
	if added.RowsAffected() == 0 {
		return joined, nil // they were already a member
	}
	general, err := channels.General(ctx, tx, joined.ID)
	if err != nil {
		return Workspace{}, err
	}
	place, err := messages.LockPlace(ctx, tx, joined.ID, general, userID, "")
	if err != nil {
		return Workspace{}, err
	}
	var name string
	if err := tx.QueryRow(ctx, "SELECT name FROM users WHERE id = $1", userID).Scan(&name); err != nil {
		return Workspace{}, fmt.Errorf("read name: %w", err)
	}
	if err := unread.StartAgain(ctx, tx, joined.ID, userID); err != nil {
		return Workspace{}, err
	}
	if err := recordMembers(ctx, tx, joined.ID); err != nil {
		return Workspace{}, err
	}
	// Recording waits for a deletion that is under way. It couldn't remove this person, who isn't saved yet.
	var deleted bool
	if err := tx.QueryRow(ctx, "SELECT deleted_at IS NOT NULL FROM workspaces WHERE id = $1", joined.ID).Scan(&deleted); err != nil {
		return Workspace{}, fmt.Errorf("look at the workspace: %w", err)
	}
	if deleted {
		return Workspace{}, ErrInvitationEnded
	}
	if err := place.PostQuietNotice(ctx, name+" joined"); err != nil {
		return Workspace{}, err
	}
	return joined, nil
}

// CleanUp deletes links that have expired.
func (s *Service) CleanUp(ctx context.Context) error {
	if _, err := s.db.Exec(ctx, "DELETE FROM invitations WHERE expires_at <= now()"); err != nil {
		return fmt.Errorf("delete old invitations: %w", err)
	}
	return nil
}

// hashCode can be fast, because nobody can guess a random code.
func hashCode(code string) []byte {
	hash := sha256.Sum256([]byte(code))
	return hash[:]
}
