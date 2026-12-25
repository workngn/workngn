package computers

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/visible"
)

// ErrBadPrograms is for a list that no runner of ours sends.
var ErrBadPrograms = errors.New("this isn't a list of programs")

// Program is one that the owner of a computer lets their agents use as a tool. Only the computer knows more.
type Program struct{ ID, Name string }

const (
	mostPrograms    = 20
	mostProgramName = 40 // characters
)

// SavePrograms replaces the server's copy with the computer's list. What is missing in it is turned off for
// every agent. A new one belongs to no agent, until its owner turns it on.
func (s *Service) SavePrograms(ctx context.Context, computer Known, list []Program) error {
	ids := []string{}
	for i, one := range list {
		var id pgtype.UUID
		if id.Scan(one.ID) != nil || one.Name == "" || utf8.RuneCountInString(one.Name) > mostProgramName || visible.Text(one.Name) != one.Name {
			return ErrBadPrograms
		}
		list[i].ID = id.String()
		ids = append(ids, id.String())
	}
	if len(list) > mostPrograms {
		return ErrBadPrograms
	}
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		_, err := members.Lock(ctx, tx, computer.WorkspaceID, computer.userID)
		if errors.Is(err, members.ErrNotFound) {
			return ErrDisconnected
		}
		if err != nil {
			return err
		}
		if err := lockConnected(ctx, tx, computer.ID); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, "DELETE FROM computer_programs WHERE computer_id = $1 AND id <> ALL ($2)", computer.ID, ids)
		if err != nil {
			return err
		}
		changed := done.RowsAffected()
		for _, one := range list {
			done, err := tx.Exec(ctx, `
				INSERT INTO computer_programs AS old (computer_id, id, workspace_id, name) VALUES ($1, $2, $3, $4)
				ON CONFLICT (computer_id, id) DO UPDATE SET name = excluded.name WHERE old.name <> excluded.name`, computer.ID, one.ID, computer.WorkspaceID, one.Name)
			if err != nil {
				return err
			}
			changed += done.RowsAffected()
		}
		if changed == 0 {
			return nil
		}
		_, err = events.Record(ctx, tx, computer.WorkspaceID, events.Event{Kind: events.ToolsChanged})
		return err
	})
	if err != nil {
		return fmt.Errorf("save the programs of a computer: %w", err)
	}
	return nil
}
