package runs

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
)

// LogLine is one thing that an agent did. Which fields it uses depends on the kind.
type LogLine struct {
	Number         int // from 1, counted by the computer
	HappenedAt     time.Time
	Kind           string
	Text, File     string
	Added, Removed int
	Failed         bool // the command ended with an error
	Cut            bool // the beginning of the text is missing
}

const (
	logLimit   = 10 << 20  // bytes for one run
	lineLimit  = 128 << 10 // bytes. The runner sends up to 32 KB of a text
	logPage    = 100       // lines in one answer
	mostAtOnce = 200       // lines in one question of a computer
)

var logKinds = []string{"said", "ran", "output", "read", "changed", "refused", "note"}

// clean refuses what no runner of ours would send, and removes what could mislead a reader: control
// characters, and those that turn the reading direction around.
func (l LogLine) clean() (LogLine, bool) {
	if l.Number < 1 || l.Number > 1e9 || l.Added < 0 || l.Added > 1e9 || l.Removed < 0 || l.Removed > 1e9 || !slices.Contains(logKinds, l.Kind) ||
		len(l.Text)+len(l.File) > lineLimit || !utf8.ValidString(l.Text) || !utf8.ValidString(l.File) {
		return LogLine{}, false
	}
	for _, text := range []*string{&l.Text, &l.File} {
		*text = plain(*text)
	}
	return l, true
}

// plain keeps the lines of a text, but nothing that could mislead a reader.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, text)
}

// AddLog saves lines from the computer that has the run, also after the run has ended: they can arrive late.
// Sending a line twice changes nothing. What doesn't fit into the log any more is left out.
func (s *Service) AddLog(ctx context.Context, computer computers.Known, runID string, lines []LogLine) error {
	id, ok := uuid(runID)
	if !ok {
		return ErrNotFound
	}
	if len(lines) > mostAtOnce {
		return ErrInvalidResult
	}
	for i := range lines {
		if lines[i], ok = lines[i].clean(); !ok {
			return ErrInvalidResult
		}
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var size int
		var old bool
		err := tx.QueryRow(ctx, "SELECT log_size, coalesce(ended_at < now() - interval '90 days', false) FROM runs WHERE id = $1 AND computer_id = $2 FOR UPDATE", id, computer.ID).Scan(&size, &old)
		if err == pgx.ErrNoRows {
			return ErrNotFound
		}
		if err != nil || old {
			return err
		}
		for _, line := range lines {
			bytes := len(line.Text) + len(line.File) + 50 // a little for the line itself, so that empty ones count
			if size+bytes > logLimit {
				break
			}
			added, err := tx.Exec(ctx, `
				INSERT INTO run_log (workspace_id, run_id, number, happened_at, kind, text, file, added, removed, failed, cut)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT DO NOTHING`,
				computer.WorkspaceID, id, line.Number, line.HappenedAt, line.Kind, line.Text, line.File, line.Added, line.Removed, line.Failed, line.Cut)
			if err != nil {
				return err
			}
			if added.RowsAffected() > 0 {
				size += bytes
			}
		}
		_, err = tx.Exec(ctx, "UPDATE runs SET log_size = $2 WHERE id = $1", id, size)
		return err
	})
	if err != nil {
		return fmt.Errorf("save log: %w", err)
	}
	return nil
}

// Log returns the next lines after a number, for someone who can see the ticket. more says that there are
// others already.
func (s *Service) Log(ctx context.Context, workspaceID, userID, runID string, after int64) (lines []LogLine, more bool, err error) {
	id, ok := uuid(runID)
	if !ok {
		return nil, false, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2", workspaceID, id)
		if err != nil {
			return err
		}
		if sees, err := s.rights.MaySee(ctx, tx, workspaceID, userID, run.TicketID); err != nil {
			return err
		} else if !sees {
			return ErrNotFound
		}
		rows, _ := tx.Query(ctx, `
			SELECT number, happened_at, kind, text, file, added, removed, failed, cut FROM run_log
			WHERE run_id = $1 AND number > $2 ORDER BY number LIMIT $3`, id, after, logPage+1) // CollectRows reports the error
		lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LogLine])
		return err
	})
	if err != nil {
		return nil, false, fmt.Errorf("read log: %w", err)
	}
	if len(lines) > logPage {
		return lines[:logPage], true, nil
	}
	return lines, false, nil
}
