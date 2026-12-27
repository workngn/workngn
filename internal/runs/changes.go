package runs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/members"
	"workbench/internal/visible"
)

// ErrNotYours means that only the owner of the run's computer and owners of the workspace can do this.
var ErrNotYours = errors.New("this isn't this person's computer or workspace")

// ChangedFile is a file that a run changed.
type ChangedFile struct {
	Number         int // from 1
	Name, OldName  string
	Kind           string // added, changed, deleted or renamed
	Added, Removed int
	Hidden         int // lines with a hidden place
	Executable     bool
	Prepared       bool   // the runner saw the preparation command change this file
	Missing        string // why its lines aren't here, or empty
}

// noBreak says that the line before has no line break at its end.
const noBreak = `\ No newline at end of file`

// Place is one changed place of a file. Each line begins with a space, - or +, or is noBreak.
type Place struct {
	OldStart, NewStart int
	Lines              []string
	Hidden             []int // which lines have a hidden place, from 0
}

// Change is a file with its lines.
type Change struct {
	ChangedFile
	Parts []Place
}

// Piece is what a computer sends at once.
type Piece struct {
	Branch, Commit string
	Work           Work
	Shown          bool // the computer's owner allows that people see the lines
	Files          []Change
	More           int
	Last           bool
	Lost           bool // the computer can't send them any more. Then there are no files
}

const (
	mostFiles   = 500
	mostOfFile  = 256 << 10 // bytes of lines. The runner sends less
	mostChanges = 6 << 20   // bytes of one run, as the database keeps them
)

// clean refuses what no runner of ours would send. It also writes out what nobody could see, although the
// runner has done that: the text comes from a computer that we don't control.
func (c *Change) clean(shown bool) bool {
	number := func(n int) bool { return n >= 0 && n <= 1e9 }
	if c.Number < 1 || c.Number > mostFiles || !number(c.Added) || !number(c.Removed) || c.Name == "" ||
		!slices.Contains([]string{"added", "changed", "deleted", "renamed"}, c.Kind) ||
		!slices.Contains([]string{"", "off", "binary", "large", "secret", "full"}, c.Missing) ||
		len(c.Parts) > 0 && (c.Missing != "" || !shown) || !shown && c.Missing != "off" {
		return false
	}
	for _, name := range []*string{&c.Name, &c.OldName} {
		if !utf8.ValidString(*name) || utf8.RuneCountInString(*name) > 500 {
			return false
		}
		*name = visible.Written(*name)
	}
	size := 0
	c.Hidden = 0
	for _, part := range c.Parts {
		if !number(part.OldStart) || !number(part.NewStart) || !slices.IsSorted(part.Hidden) || len(part.Hidden) > len(part.Lines) {
			return false
		}
		for i, line := range part.Lines {
			if line == "" || line[0] != ' ' && line[0] != '-' && line[0] != '+' && (line != noBreak || i == 0) || !utf8.ValidString(line) {
				return false
			}
			part.Lines[i] = visible.Written(line)
			size += len(line) + 3
		}
		for _, i := range part.Hidden {
			if i < 0 || i >= len(part.Lines) {
				return false
			}
		}
		c.Hidden += len(part.Hidden)
	}
	return size <= mostOfFile
}

// AddChanges saves what a run changed, from the computer that has the run. The piece with the first file
// begins again. People see the files once the last piece is here.
func (s *Service) AddChanges(ctx context.Context, computer computers.Known, runID string, piece Piece) error {
	id, ok := uuid(runID)
	if !ok {
		return ErrNotFound
	}
	if len(piece.Files) > mostFiles || piece.More < 0 || piece.More > 1e9 || piece.Lost && (!piece.Last || len(piece.Files) > 0 || piece.More > 0) {
		return ErrInvalidResult
	}
	for i := range piece.Files {
		if !piece.Files[i].clean(piece.Shown) {
			return ErrInvalidResult
		}
	}
	result, err := Result{State: Finished, Branch: piece.Branch, Commit: piece.Commit, Work: &piece.Work}.clean()
	if err != nil {
		return err
	}
	err = s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		var open, old bool
		var changes string
		err := tx.QueryRow(ctx, `
			SELECT reported_at IS NULL AND state IN ('waiting', 'working'), changes, coalesce(ended_at < now() - interval '90 days', false)
			FROM runs WHERE id = $1 AND computer_id = $2 FOR UPDATE`, id, computer.ID).Scan(&open, &changes, &old)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if open {
			return ErrInvalidResult // our runner first tells how the run ended
		}
		if changes == "deleted" || old {
			return nil
		}
		if len(piece.Files) == 0 || piece.Files[0].Number == 1 {
			if _, err := tx.Exec(ctx, "DELETE FROM run_changes WHERE run_id = $1", id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE runs SET changes = '' WHERE id = $1", id); err != nil {
				return err
			}
		}
		for _, one := range piece.Files {
			parts := append([]Place{}, one.Parts...)
			_, err := tx.Exec(ctx, `
				INSERT INTO run_changes (workspace_id, run_id, number, name, old_name, kind, added, removed, hidden, executable, prepared, missing, parts)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) ON CONFLICT DO NOTHING`,
				computer.WorkspaceID, id, one.Number, one.Name, one.OldName, one.Kind, one.Added, one.Removed, one.Hidden, one.Executable, one.Prepared, one.Missing, parts)
			if err != nil {
				return err
			}
		}
		var size int
		if err := tx.QueryRow(ctx, "SELECT coalesce(sum(octet_length(parts::text)), 0) FROM run_changes WHERE run_id = $1", id).Scan(&size); err != nil {
			return err
		}
		if size > mostChanges {
			return ErrInvalidResult
		}
		if !piece.Last {
			return nil
		}
		state := "off"
		if piece.Shown {
			state = "here"
		}
		if piece.Lost {
			state = "lost"
		}
		// Work that was only saved at a later start of the runner has its branch from now on.
		_, err = tx.Exec(ctx, `
			UPDATE runs SET changes = $2, more_changes = $3,
				work = CASE WHEN `+unsaved+` THEN $4 ELSE work END,
				branch = CASE WHEN `+unsaved+` THEN $5 ELSE branch END,
				commit_id = CASE WHEN `+unsaved+` THEN coalesce(NULLIF($6, ''), commit_id) ELSE commit_id END
			WHERE id = $1`, id, state, piece.More, result.Work, result.Branch, result.Commit)
		if err != nil {
			return err
		}
		return record(ctx, tx, computer.WorkspaceID, id.String())
	})
	if err != nil {
		return fmt.Errorf("save what a run changed: %w", err)
	}
	return nil
}

const unsaved = "work IS NULL OR NOT (work->>'Saved')::boolean"

// Changes is what people see of a run's changes.
type Changes struct {
	State     string // see RunChanges in the description of the API
	Files     []ChangedFile
	More      int
	MayDelete bool
}

const changedFile = "number, name, old_name, kind, added, removed, hidden, executable, prepared, missing"

// Changes returns the files that a run changed, for someone who can see its ticket.
func (s *Service) Changes(ctx context.Context, workspaceID, userID, runID string) (all Changes, err error) {
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		run, err := s.seen(ctx, tx, workspaceID, userID, runID)
		if err != nil {
			return err
		}
		var old bool
		err = tx.QueryRow(ctx, `
			SELECT changes, more_changes, coalesce(ended_at < now() - interval '90 days', false),
				EXISTS (SELECT 1 FROM computers AS c WHERE c.id = computer_id AND c.user_id = $2)
					OR EXISTS (SELECT 1 FROM members AS m WHERE m.workspace_id = runs.workspace_id AND m.user_id = $2 AND m.role = 'owner')
			FROM runs WHERE id = $1`, run.ID, userID).Scan(&all.State, &all.More, &old, &all.MayDelete)
		if err != nil {
			return err
		}
		switch {
		case all.State == "deleted" || old && all.State != "" && all.State != "lost":
			all.State, all.More = "deleted", 0
			return nil
		case all.State != "":
		case run.State == Waiting || run.State == Working || run.Work == nil:
			all.State = "nothing"
			return nil
		case !run.Work.Saved:
			all.State = "unsaved"
			return nil
		case run.Work.Files == 0:
			all.State = "nothing"
			return nil
		case old:
			all.State = "deleted"
			return nil
		default:
			all.State = "coming"
			return nil
		}
		rows, _ := tx.Query(ctx, "SELECT "+changedFile+" FROM run_changes WHERE run_id = $1 ORDER BY number", run.ID) // CollectRows reports the error
		if all.Files, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ChangedFile]); err != nil {
			return err
		}
		if len(all.Files) == 0 && run.Work != nil && run.Work.Files == 0 { // also if they were lost
			all.State = "nothing"
		}
		return nil
	})
	if err != nil {
		return Changes{}, fmt.Errorf("read what a run changed: %w", err)
	}
	return all, nil
}

// Change returns the changed lines of one file, for someone who can see the run's ticket.
func (s *Service) Change(ctx context.Context, workspaceID, userID, runID string, number int) (one Change, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, err := s.seen(ctx, tx, workspaceID, userID, runID)
		if err != nil {
			return err
		}
		f := &one.ChangedFile
		err = tx.QueryRow(ctx, "SELECT "+changedFile+`, parts FROM run_changes WHERE run_id = $1 AND number = $2
			AND EXISTS (SELECT 1 FROM runs WHERE id = $1 AND changes IN ('here', 'off') AND coalesce(ended_at >= now() - interval '90 days', true))`, run.ID, number).
			Scan(&f.Number, &f.Name, &f.OldName, &f.Kind, &f.Added, &f.Removed, &f.Hidden, &f.Executable, &f.Prepared, &f.Missing, &one.Parts)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Change{}, fmt.Errorf("read a changed file: %w", err)
	}
	return one, nil
}

// DeleteChanges deletes what a run changed from the server, for example because of a key. If the computer
// hasn't sent it yet, it is never kept. That also holds for what the run changes later, after a pause.
func (s *Service) DeleteChanges(ctx context.Context, workspaceID, userID, runID string) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		role, err := members.Lock(ctx, tx, workspaceID, userID)
		if err != nil {
			return err
		}
		run, err := s.seen(ctx, tx, workspaceID, userID, runID)
		if err != nil {
			return err
		}
		var mine bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM computers WHERE id::text = $1 AND user_id = $2)", run.ComputerID, userID).Scan(&mine); err != nil {
			return err
		}
		if !mine && role != members.Owner {
			return ErrNotYours
		}
		// AddChanges waits here, so nothing arrives in between.
		changed, err := tx.Exec(ctx, "UPDATE runs SET changes = 'deleted', more_changes = 0 WHERE id = $1 AND changes <> 'deleted' AND (ended_at IS NOT NULL OR state = 'paused' OR changes <> '')", run.ID)
		if err != nil || changed.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM run_changes WHERE run_id = $1", run.ID); err != nil {
			return err
		}
		if err := forgetQuotes(ctx, tx, run.ID); err != nil {
			return err
		}
		return record(ctx, tx, workspaceID, run.ID)
	})
	if err != nil {
		return fmt.Errorf("delete what a run changed: %w", err)
	}
	return nil
}

// seen returns the run if the person can see its ticket. Otherwise it doesn't exist for them.
func (s *Service) seen(ctx context.Context, tx pgx.Tx, workspaceID, userID, runID string) (Run, error) {
	id, ok := uuid(runID)
	if !ok {
		return Run{}, ErrNotFound
	}
	run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2", workspaceID, id)
	if err != nil {
		return Run{}, err
	}
	sees, err := s.rights.MaySee(ctx, tx, workspaceID, userID, run.TicketID)
	if err != nil {
		return Run{}, err
	}
	if !sees {
		return Run{}, ErrNotFound
	}
	return run, nil
}
