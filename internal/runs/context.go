package runs

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/tickets"
	"workbench/internal/visible"
)

const (
	linkedLimit  = 20_000 // characters of all linked tickets together. After that, an agent gets only their titles
	mostLinked   = 50
	projectLimit = 41_000 // characters of the project's file. The runner cuts it at 40,000 and says so in it
)

// linkedText is SQL: the text of the linked ticket "o", as an agent gets it.
const linkedText = `(o.title || CASE o.description WHEN '' THEN '' ELSE E'\n\n' || o.description END)`

const tooLong = "\n\n[The description is left out, because the linked tickets are too much text.]"

// linkedParts returns the linked tickets that everyone can see who can see this one. Everyone here can read
// what an agent got, and its log can quote it. So the starter's own rights aren't enough.
func linkedParts(ctx context.Context, tx pgx.Tx, workspaceID, ticketID string) ([]Part, error) {
	rows, _ := tx.Query(ctx, `
		SELECT * FROM (
			SELECT o.id::text AS id, p.prefix || '-' || o.number AS name, `+tickets.LinkKindOf+` AS kind, `+linkedText+` AS text, o.title AS title
			FROM tickets AS t
			JOIN ticket_links AS l ON l.workspace_id = t.workspace_id AND t.id IN (l.ticket_id, l.other_id)
			JOIN tickets AS o ON o.workspace_id = l.workspace_id AND o.id IN (l.ticket_id, l.other_id) AND o.id <> t.id
			JOIN projects AS p ON p.workspace_id = o.workspace_id AND p.id = o.project_id
			WHERE t.workspace_id = $1 AND t.id = $2 AND `+tickets.SeenByAll+`) AS found
		ORDER BY array_position(ARRAY['parent', 'blocked_by', 'blocks', 'sub_ticket', 'relates_to'], kind), id LIMIT $3`, workspaceID, ticketID, mostLinked) // CollectRows reports the error
	room := linkedLimit
	parts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Part, error) {
		part := Part{Kind: "linked"}
		var title string
		err := row.Scan(&part.LinkedID, &part.Ticket, &part.About, &part.Text, &title)
		part.Original = sum(part.Text)
		if room -= utf8.RuneCountInString(part.Text); room < 0 && part.Text != title {
			part.Text = title + tooLong
		}
		return part, err
	})
	if err != nil {
		return nil, fmt.Errorf("read linked tickets for an agent: %w", err)
	}
	return parts, nil
}

func sum(text string) string {
	all := md5.Sum([]byte(text))
	return hex.EncodeToString(all[:])
}

// SaveProjectFile saves the project's own file with rules, such as CLAUDE.md, for "What the agent received". The
// computer gives it to the agent only after this. Saving the same text twice changes nothing, and another
// one is refused.
func (s *Service) SaveProjectFile(ctx context.Context, computer computers.Known, runID, name, text string) error {
	id, ok := uuid(runID)
	if !ok {
		return ErrNotFound
	}
	if name == "" || utf8.RuneCountInString(name) > 100 || !utf8.ValidString(name) || visible.Text(name) != name ||
		strings.TrimSpace(text) == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > projectLimit {
		return ErrInvalidResult
	}
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		run, err := one(ctx, tx, "WHERE id = $1 AND computer_id = $2 FOR UPDATE", id, computer.ID)
		if err != nil {
			return err
		}
		if run.State != Working || run.Stopping {
			return ErrOver
		}
		var before, same bool
		err = tx.QueryRow(ctx, "SELECT count(*) > 0, coalesce(bool_and(about = $2 AND text = $3), false) FROM run_parts WHERE run_id = $1 AND kind = 'project'", id, name, text).Scan(&before, &same)
		switch {
		case err != nil || same:
			return err
		case before:
			return ErrInvalidResult
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO run_parts (workspace_id, run_id, number, kind, about, author, text, original)
			SELECT $1, $2, coalesce(max(number), 0) + 1, 'project', $3, '', $4, $5 FROM run_parts WHERE run_id = $2`, run.WorkspaceID, id, name, text, sum(text))
		if err != nil {
			return err
		}
		return record(ctx, tx, run.WorkspaceID, run.ID)
	})
	if err != nil {
		return fmt.Errorf("save a project's rules for an agent: %w", err)
	}
	return nil
}
