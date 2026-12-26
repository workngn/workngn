// Package workspaces handles workspaces and who may enter them.
package workspaces

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/names"
)

var (
	ErrInvalidName = errors.New("a workspace name needs a visible character, and at most 80 in all")
	ErrNotFound    = members.ErrNotFound
	ErrOwnersOnly  = errors.New("only an owner can do this")
	// ErrChangedMeanwhile protects a name that the person hasn't seen yet.
	ErrChangedMeanwhile = errors.New("someone else renamed the workspace in the meantime")
)

// Role is what a person may do in a workspace.
type Role = members.Role

const (
	Owner  = members.Owner
	Member = members.Member
)

// Workspace is a workspace as one of its members sees it, with that member's own role.
type Workspace struct {
	ID, Name string
	Role     Role
	Example  Example // this member's own, see DecideExample
}

// Service does the work. Create it with New.
type Service struct {
	db  *pgxpool.Pool
	log *events.Log
}

func New(db *pgxpool.Pool, log *events.Log) *Service { return &Service{db: db, log: log} }

// Access is the one check in front of everything inside a workspace.
// It returns the workspace and the person's role, or ErrNotFound if they don't belong to it.
func (s *Service) Access(ctx context.Context, workspaceID, userID string) (Workspace, error) {
	var id pgtype.UUID
	if id.Scan(workspaceID) != nil {
		return Workspace{}, ErrNotFound // it isn't even an ID
	}
	var found Workspace
	err := s.db.QueryRow(ctx, `
		SELECT w.id::text, w.name, m.role, coalesce(e.state, '')
		FROM workspaces AS w JOIN members AS m ON m.workspace_id = w.id
		LEFT JOIN examples AS e ON e.workspace_id = w.id AND e.user_id = m.user_id
		WHERE w.id = $1 AND m.user_id = $2 AND m.removed_at IS NULL`, id, userID).
		Scan(&found.ID, &found.Name, &found.Role, &found.Example)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("check access: %w", err)
	}
	return found, nil
}

// List returns the workspaces a person belongs to, sorted by name.
func (s *Service) List(ctx context.Context, userID string) ([]Workspace, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT w.id::text, w.name, m.role, coalesce(e.state, '')
		FROM workspaces AS w JOIN members AS m ON m.workspace_id = w.id
		LEFT JOIN examples AS e ON e.workspace_id = w.id AND e.user_id = m.user_id
		WHERE m.user_id = $1 AND m.removed_at IS NULL
		ORDER BY lower(w.name), w.id`, userID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Workspace])
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	return list, nil
}

// Create makes a workspace with #general, and this person as its owner with an example. Everything is saved, or nothing is.
func (s *Service) Create(ctx context.Context, userID, name string) (Workspace, error) {
	name, err := cleanName(name)
	if err != nil {
		return Workspace{}, err
	}
	created := Workspace{Name: name, Role: Owner, Example: ExampleOpen}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := accounts.LockPerson(ctx, tx, userID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "INSERT INTO workspaces (name) VALUES ($1) RETURNING id::text", name).Scan(&created.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, $3)", created.ID, userID, Owner); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO examples (workspace_id, user_id) VALUES ($1, $2)", created.ID, userID); err != nil {
			return err
		}
		if err := channels.CreateGeneral(ctx, tx, created.ID); err != nil {
			return err
		}
		return channels.JoinGeneral(ctx, tx, created.ID, userID)
	})
	if err != nil {
		return Workspace{}, fmt.Errorf("create workspace: %w", err)
	}
	return created, nil
}

// Rename gives a workspace another name, whatever name it has now. userID is the owner who asks for it.
func (s *Service) Rename(ctx context.Context, workspace Workspace, userID, name string) (Workspace, error) {
	return s.RenameFrom(ctx, workspace, userID, name, nil)
}

// RenameFrom is Rename for someone who saw the name "from". If the workspace has another one by now, it
// returns ErrChangedMeanwhile.
func (s *Service) RenameFrom(ctx context.Context, workspace Workspace, userID, name string, from *string) (Workspace, error) {
	name, err := cleanName(name)
	if err != nil {
		return Workspace{}, err
	}
	err = s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		var now string
		if err := tx.QueryRow(ctx, "SELECT name FROM workspaces WHERE id = $1 FOR NO KEY UPDATE", workspace.ID).Scan(&now); err != nil || name == now {
			return err
		}
		if from != nil && *from != now {
			return ErrChangedMeanwhile
		}
		if _, err := tx.Exec(ctx, "UPDATE workspaces SET name = $1 WHERE id = $2", name, workspace.ID); err != nil {
			return err
		}
		_, err := events.Record(ctx, tx, workspace.ID, events.Event{Kind: events.WorkspaceChanged})
		return err
	})
	if err != nil {
		return Workspace{}, fmt.Errorf("rename workspace: %w", err)
	}
	workspace.Name, workspace.Role = name, Owner // the role may have changed since the request began
	return workspace, nil
}

// lockOwner makes sure that a person is an owner right now, and stays one until the change is saved.
func lockOwner(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	role, err := members.Lock(ctx, tx, workspaceID, userID)
	if err != nil {
		return err
	}
	if role != Owner {
		return ErrOwnersOnly
	}
	return nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) || !names.Visible(name) {
		return "", ErrInvalidName
	}
	return name, nil
}
