package workspaces

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/agents"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/inbox"
	"workbench/internal/tickets"
)

var (
	ErrInvalidRole  = errors.New("a role is owner or member")
	ErrNoSuchMember = errors.New("this person doesn't belong to the workspace")
	ErrLastOwner    = errors.New("a workspace needs at least one owner")
)

// Person is someone who belongs to a workspace.
type Person struct {
	ID, Name string
	Role     Role
	JoinedAt time.Time
}

const selectPeople = `
	SELECT u.id::text, u.name, m.role, m.joined_at
	FROM members AS m JOIN users AS u ON u.id = m.user_id
	WHERE m.workspace_id = $1 AND m.removed_at IS NULL`

// Members returns everyone who belongs to a workspace, sorted by name.
func (s *Service) Members(ctx context.Context, workspaceID string) ([]Person, error) {
	rows, _ := s.db.Query(ctx, selectPeople+" ORDER BY lower(u.name), u.id", workspaceID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Person])
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	return list, nil
}

// ChangeRole makes someone an owner or a member. userID is the owner who asks for it.
func (s *Service) ChangeRole(ctx context.Context, workspace Workspace, userID, personID string, role Role) (Person, error) {
	if role != Owner && role != Member {
		return Person{}, ErrInvalidRole
	}
	var changed Person
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		roles, err := lockMembers(ctx, tx, workspace.ID)
		if err != nil {
			return err
		}
		if err := mustOwn(roles, userID); err != nil {
			return err
		}
		personID = cleanID(personID)
		before, found := roles[personID]
		if !found {
			return ErrNoSuchMember
		}
		if before == Owner && role != Owner && isLastOwner(roles) {
			return ErrLastOwner
		}
		if before != role {
			if _, err := tx.Exec(ctx, "UPDATE members SET role = $1 WHERE workspace_id = $2 AND user_id = $3", role, workspace.ID, personID); err != nil {
				return err
			}
		}
		rows, _ := tx.Query(ctx, selectPeople+" AND m.user_id = $2", workspace.ID, personID) // CollectExactlyOneRow reports the error
		if changed, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Person]); err != nil || before == role {
			return err
		}
		if err := recordMembers(ctx, tx, workspace.ID); err != nil {
			return err
		}
		if role == Owner { // the last step, because of its locks
			return inbox.GainOwner(ctx, tx, workspace.ID, personID)
		}
		return inbox.LoseOwner(ctx, tx, workspace.ID, personID)
	})
	if err != nil {
		return Person{}, fmt.Errorf("change role: %w", err)
	}
	return changed, nil
}

// Remove ends someone's access and every invite link of the workspace, because they may still have
// one and could use it for a new account. It also disconnects their computers, archives their agents
// and removes files that they didn't send yet. userID is who asks for it: an owner, or the person,
// who leaves. For an owner it also succeeds if the person was already gone. Their line stays, so
// messages keep their name.
func (s *Service) Remove(ctx context.Context, workspace Workspace, userID, personID string) error {
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		// The links come before the people here, because joining also locks them in that order. If the
		// removal is refused, nothing is saved. joinIn refuses a link that somebody makes from here on.
		if err := endInvitations(ctx, tx, workspace.ID, cleanID(personID)); err != nil {
			return err
		}
		roles, err := lockMembers(ctx, tx, workspace.ID)
		if err != nil {
			return err
		}
		personID = cleanID(personID)
		role, found := roles[personID]
		if leaves := found && personID == userID; !leaves {
			if err := mustOwn(roles, userID); err != nil {
				return err
			}
		}
		if !found {
			return nil
		}
		if role == Owner && isLastOwner(roles) {
			return ErrLastOwner
		}
		if err := leave(ctx, tx, workspace.ID, personID); err != nil {
			return err
		}
		// Nothing may be locked from here on, because this takes the workspace's counter. Nobody hears
		// the first one now. But a page that stayed open gets it if the person comes back.
		if err := channels.EndAccess(ctx, tx, workspace.ID, personID); err != nil {
			return err
		}
		if err := recordMembers(ctx, tx, workspace.ID); err != nil || personID != userID {
			return err
		}
		var name string
		if err := tx.QueryRow(ctx, "SELECT name FROM users WHERE id = $1", personID).Scan(&name); err != nil {
			return err
		}
		return tickets.TellOwners(ctx, tx, workspace.ID, personID, name, otherOwners(roles, personID))
	})
	if err != nil {
		return fmt.Errorf("remove member: %w", err)
	}
	return nil
}

func otherOwners(roles map[string]Role, personID string) (owners []string) {
	for id, role := range roles {
		if role == Owner && id != personID {
			owners = append(owners, id)
		}
	}
	return owners
}

// endInvitations deletes the links of a workspace that this person belongs to.
func endInvitations(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM invitations WHERE id IN (
			SELECT id FROM invitations
			WHERE workspace_id = $1 AND EXISTS (
				SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = NULLIF($2, '')::uuid AND removed_at IS NULL)
			ORDER BY id FOR UPDATE)`, workspaceID, personID)
	return err
}

// leave takes away everything that the workspace gave a person. The caller has locked its members, and
// calls channels.EndAccess afterwards.
func leave(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	// Not now(), which is when this change started. It may have waited since then, and a link
	// made in the meantime must count as older than the removal.
	if _, err := tx.Exec(ctx, "UPDATE members SET removed_at = clock_timestamp() WHERE workspace_id = $1 AND user_id = $2", workspaceID, personID); err != nil {
		return err
	}
	// Sending checks this too, so a message that is on its way right now is refused.
	if err := channels.LeaveAll(ctx, tx, workspaceID, personID); err != nil {
		return err
	}
	if err := computers.DisconnectMember(ctx, tx, workspaceID, personID); err != nil {
		return err
	}
	if err := agents.ArchiveMember(ctx, tx, workspaceID, personID); err != nil {
		return err
	}
	return files.RemoveUnsent(ctx, tx, workspaceID, personID)
}

// lockMembers returns everyone's role by ID. Until the change is saved, nobody else can change a
// role or remove someone. So two owners can't both leave because each of them still sees the other.
// The access check ran earlier, so ask these roles again whether the person may do it.
//
// NO KEY lets messages through: a new one points at its author's line. With a plain FOR UPDATE,
// it would wait for us while we wait for the workspace's counter, which it already holds.
func lockMembers(ctx context.Context, tx pgx.Tx, workspaceID string) (map[string]Role, error) {
	rows, _ := tx.Query(ctx, `
		SELECT user_id::text, role FROM members
		WHERE workspace_id = $1 AND removed_at IS NULL
		ORDER BY user_id FOR NO KEY UPDATE`, workspaceID) // rolesFrom reports the error
	return rolesFrom(rows)
}

func rolesFrom(rows pgx.Rows) (map[string]Role, error) {
	roles := map[string]Role{}
	var id string
	var role Role
	_, err := pgx.ForEachRow(rows, []any{&id, &role}, func() error {
		roles[id] = role
		return nil
	})
	return roles, err
}

func mustOwn(roles map[string]Role, userID string) error {
	switch roles[userID] {
	case Owner:
		return nil
	case Member:
		return ErrOwnersOnly
	default:
		return ErrNotFound // they were removed a moment ago
	}
}

// cleanID writes an ID the way the database does, because "A1" and "a1" are the same one.
// The result is empty if it isn't an ID.
func cleanID(text string) string {
	var id pgtype.UUID
	if id.Scan(text) != nil {
		return ""
	}
	return id.String()
}

func isLastOwner(roles map[string]Role) bool {
	owners := 0
	for _, role := range roles {
		if role == Owner {
			owners++
		}
	}
	return owners == 1
}

func recordMembers(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.MembersChanged})
	return err
}
