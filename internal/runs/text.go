package runs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/messages"
	"workbench/internal/tickets"
)

// Part is one piece of the text that an agent gets.
type Part struct {
	Kind      string // "instructions", "project", "title", "description", "linked", "message", "answer", "comment" or "sent"
	MessageID string
	CommentID string
	Place     *CommentPlace // of a comment on a line
	Author    string        // of a message
	SentAt    *time.Time    // of a message
	Text      string
	Original  string     // the MD5 of the original. It only notices changes, so MD5 is good enough
	ChosenBy  string     // who used someone else's reply as an answer
	Question  int        // which one it answers, or 0
	LinkedID  string     // of a linked ticket, with the next one
	Ticket    string     // its name, such as APP-12
	About     string     // what the linked ticket is to this one, or the name of the project's file
	Gone      string     // "changed" or "deleted" if that happened to the original since, or "taken_out". Then the text isn't here any more
	GoneBy    string     // who took it out, by their name at that time
	GoneAt    *time.Time // and when
}

// Text is everything that an agent gets from us. The rules that the runner adds are the same for all.
type Text struct {
	Parts   []Part
	LeftOut int      // older replies that were too much
	Skills  []Skill  `json:",omitempty"`
	Secrets []Secret `json:",omitempty"` // only names, never a value
	Tools   []Tool   `json:",omitempty"` // the connected ones
	// The agent has tools, but not for this ticket, because not everyone can see it. Only for the question before a start.
	ToolsLeftOut bool `json:"-"`
}

// threadLimit is how many characters of the thread an agent gets.
const threadLimit = 40_000

// textFor returns what an agent would get now, if this person starts it. So it never contains what they
// can't see.
func textFor(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, personID string) (Text, error) {
	var instructions, title, description, channelID, threadID string
	err := tx.QueryRow(ctx, `
		SELECT a.instructions, t.title, t.description, m.channel_id::text, t.thread_id::text
		FROM tickets AS t JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id
		JOIN agents AS a ON a.workspace_id = t.workspace_id AND a.id = $3
		WHERE t.workspace_id = $1 AND t.id = $2`, workspaceID, ticketID, agentID).Scan(&instructions, &title, &description, &channelID, &threadID)
	if err != nil {
		return Text{}, err
	}
	room := threadLimit
	thread, err := messages.ReadThread(ctx, tx, workspaceID, channelID, personID, threadID, func(line messages.ThreadLine) bool {
		room -= utf8.RuneCountInString(line.Text)
		return room >= 0
	})
	if err != nil {
		return Text{}, err
	}
	text := Text{LeftOut: thread.Replies, Parts: []Part{{Kind: "instructions", Text: instructions}, {Kind: "title", Text: title}, {Kind: "description", Text: description}}}
	for _, line := range thread.Messages {
		if line.Reply {
			text.LeftOut--
		}
		text.Parts = append(text.Parts, Part{Kind: "message", MessageID: line.ID, Author: line.AuthorName, SentAt: &line.SentAt, Text: line.Text})
	}
	for i := range text.Parts {
		text.Parts[i].Original = sum(text.Parts[i].Text)
	}
	linked, err := linkedParts(ctx, tx, workspaceID, ticketID)
	if err != nil {
		return Text{}, err
	}
	text.Parts = append(text.Parts, linked...)
	if text.Skills, err = skillsFor(ctx, tx, agentID); err != nil {
		return Text{}, err
	}
	if text.Secrets, err = secretsFor(ctx, tx, agentID, personID); err != nil {
		return Text{}, err
	}
	if text.Tools, text.ToolsLeftOut, err = toolsFor(ctx, tx, workspaceID, ticketID, agentID, personID); err != nil {
		return Text{}, err
	}
	return text, nameMentions(ctx, tx, workspaceID, text.Parts)
}

var mention = regexp.MustCompile(`<@(?:person|agent):([0-9a-f-]{36})>|<@channel>`)

// nameMentions writes names where the stored text has the IDs of people and agents. It
// knows only those of this workspace, also people who left it.
func nameMentions(ctx context.Context, tx pgx.Tx, workspaceID string, parts []Part) error {
	ids := []string{}
	for _, part := range parts {
		for _, found := range mention.FindAllStringSubmatch(part.Text, -1) {
			if _, ok := uuid(found[1]); ok {
				ids = append(ids, found[1])
			}
		}
	}
	names := map[string]string{}
	rows, _ := tx.Query(ctx, `
		SELECT u.id::text, u.name FROM users AS u JOIN members AS m ON m.user_id = u.id WHERE m.workspace_id = $1 AND u.id = ANY ($2::uuid[])
		UNION ALL SELECT id::text, name FROM agents WHERE workspace_id = $1 AND id = ANY ($2::uuid[])`, workspaceID, ids) // ForEachRow reports the error
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return err
	}
	for i := range parts {
		parts[i].Text = mention.ReplaceAllStringFunc(parts[i].Text, func(found string) string {
			if found == "<@channel>" {
				return "@channel"
			}
			if name := names[mention.FindStringSubmatch(found)[1]]; name != "" {
				return "@" + name
			}
			return "@someone"
		})
	}
	return nil
}

// mark is different for every different text. A yes contains it, so it's a yes to exactly this text.
func (t Text) mark() (string, error) {
	all, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(all)
	return hex.EncodeToString(sum[:]), nil
}

func (t Text) save(ctx context.Context, tx pgx.Tx, workspaceID, runID string) error {
	for i, part := range t.Parts {
		_, err := tx.Exec(ctx, `
			INSERT INTO run_parts (workspace_id, run_id, number, kind, message_id, author, sent_at, text, original, comment_id, place, linked_id, about)
			VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8, $9, NULLIF($10, '')::uuid, $11, NULLIF($12, '')::uuid, $13)`,
			workspaceID, runID, i+1, part.Kind, part.MessageID, part.Author, part.SentAt, part.Text, part.Original, part.CommentID, part.Place, part.LinkedID, part.About)
		if err != nil {
			return fmt.Errorf("save the agent's text: %w", err)
		}
	}
	if err := saveSecrets(ctx, tx, workspaceID, runID, t.Secrets); err != nil {
		return err
	}
	if err := saveTools(ctx, tx, workspaceID, runID, t.Tools); err != nil {
		return err
	}
	return saveSkills(ctx, tx, workspaceID, runID, t.Skills)
}

// changed is true for a part of a run whose original isn't the same any more. The agent's instructions
// belong to its owner, and changing them later is no reason to hide or to wait. See TakeInstructionsOut for that. A linked ticket also counts
// as changed once somebody here can't see it any more.
const changed = `(p.gone OR ` + originalChanged + `)`

const originalChanged = `CASE p.kind
	WHEN 'title' THEN (SELECT md5(t.title) FROM tickets AS t WHERE t.id = runs.ticket_id) <> p.original
	WHEN 'description' THEN (SELECT md5(t.description) FROM tickets AS t WHERE t.id = runs.ticket_id) <> p.original
	WHEN 'answer' THEN p.message_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM messages AS m
		WHERE m.workspace_id = runs.workspace_id AND m.id = p.message_id AND m.deleted_at IS NULL AND md5(m.text) = p.original)
	WHEN 'message' THEN NOT EXISTS (SELECT 1 FROM messages AS m
		WHERE m.workspace_id = runs.workspace_id AND m.id = p.message_id AND m.deleted_at IS NULL AND md5(m.text) = p.original)
	WHEN 'comment' THEN NOT EXISTS (SELECT 1 FROM run_comments AS c WHERE c.id = p.comment_id AND md5(c.text) = p.original)
	WHEN 'sent' THEN NOT EXISTS (SELECT 1 FROM messages AS m
		WHERE m.workspace_id = runs.workspace_id AND m.id = p.message_id AND m.deleted_at IS NULL AND md5(m.text) = p.original)
	WHEN 'linked' THEN NOT EXISTS (SELECT 1 FROM tickets AS t JOIN tickets AS o ON o.workspace_id = t.workspace_id AND o.id = p.linked_id
		WHERE t.id = runs.ticket_id AND md5(` + linkedText + `) = p.original AND ` + tickets.SeenByAll + `)
	ELSE false END`

// textChanged is true if the ticket isn't the one that the starter saw. A run that waits must not start then,
// also if forget has emptied its copy. One that has begun knows the earlier text, so it's right again once
// the ticket has that text back. A changed message is only left out.
const textChanged = `EXISTS (SELECT 1 FROM run_parts AS p WHERE p.run_id = runs.id AND p.kind IN ('title', 'description')
	AND ((runs.state = 'waiting' AND p.gone) OR ` + originalChanged + `))`

// goneHow says what happened to the original of such a part.
const goneHow = `CASE WHEN NOT ` + changed + ` THEN '' WHEN p.taken_out_at IS NOT NULL THEN 'taken_out' WHEN p.message_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM messages AS m
	WHERE m.workspace_id = runs.workspace_id AND m.id = p.message_id AND m.deleted_at IS NULL)
	OR p.kind = 'comment' AND NOT EXISTS (SELECT 1 FROM run_comments AS c WHERE c.id = p.comment_id) THEN 'deleted' ELSE 'changed' END`

// readText returns what the agent got. A message that it doesn't have yet isn't in there, see readSent.
func readText(ctx context.Context, db querier, runID string) (text Text, err error) {
	rows, _ := db.Query(ctx, `
		SELECT p.kind, coalesce(p.message_id::text, ''), p.author, p.sent_at, CASE WHEN `+changed+` THEN '' ELSE p.text END, p.original, `+goneHow+`, p.chosen_by, coalesce(p.question, 0), runs.left_out,
			coalesce(p.comment_id::text, ''), CASE WHEN NOT `+changed+` THEN p.place END,
			CASE WHEN `+changed+` THEN '' ELSE p.about END, CASE WHEN p.kind <> 'linked' OR `+changed+` THEN '' ELSE coalesce((SELECT pr.prefix || '-' || o.number
				FROM tickets AS o JOIN projects AS pr ON pr.id = o.project_id WHERE o.id = p.linked_id), '') END, p.taken_out_by, p.taken_out_at
		FROM run_parts AS p JOIN runs ON runs.id = p.run_id WHERE p.run_id = $1 AND (p.kind <> 'sent' OR p.heard_at IS NOT NULL) ORDER BY p.kind <> 'instructions', p.kind <> 'project', p.number`, runID) // CollectRows reports the error
	text.Parts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (p Part, err error) {
		err = row.Scan(&p.Kind, &p.MessageID, &p.Author, &p.SentAt, &p.Text, &p.Original, &p.Gone, &p.ChosenBy, &p.Question, &text.LeftOut, &p.CommentID, &p.Place, &p.About, &p.Ticket, &p.GoneBy, &p.GoneAt)
		return p, err
	})
	if err != nil {
		return Text{}, fmt.Errorf("read the agent's text: %w", err)
	}
	if text.Secrets, err = secretsOf(ctx, db, runID); err != nil {
		return Text{}, err
	}
	if text.Tools, err = toolsOf(ctx, db, runID); err != nil {
		return Text{}, err
	}
	text.Skills, err = skillsOf(ctx, db, runID)
	return text, err
}

// ForAgent returns the text for the computer that took the run. Call it only then. What was changed since
// the yes comes without its words.
func (s *Service) ForAgent(ctx context.Context, run Run) (Text, error) {
	return readText(ctx, s.db, run.ID)
}

// Sent returns what a run's agent got, for everyone who can see its ticket.
func (s *Service) Sent(ctx context.Context, workspaceID, userID, runID string) (text Text, err error) {
	id, ok := uuid(runID)
	if !ok {
		return Text{}, ErrNotFound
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
		text, err = readText(ctx, tx, run.ID)
		if run.StarterID != userID {
			text.Secrets = nil // only the agent's owner sees their names, and only they start it with secrets
		}
		return err
	})
	if err != nil {
		return Text{}, fmt.Errorf("read what an agent got: %w", err)
	}
	return text, nil
}

// forget empties the parts whose original has changed. Until then, readText already hides them.
func (s *Service) forget(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `
		UPDATE run_parts AS p SET gone = true, text = '', place = NULL FROM runs WHERE runs.id = p.run_id AND NOT p.gone AND `+changed)
	if err != nil {
		return fmt.Errorf("empty changed texts of agents: %w", err)
	}
	return nil
}

// CleanUp empties changed texts, and deletes the texts, questions, logs, requests, calls and changed lines of runs that ended 90 days ago.
func (s *Service) CleanUp(ctx context.Context) error {
	if err := s.forget(ctx); err != nil {
		return err
	}
	for _, table := range []string{"run_parts", "run_log", "run_questions", "run_changes", "run_requests", "run_calls"} {
		_, err := s.db.Exec(ctx, "DELETE FROM "+table+" AS p USING runs WHERE runs.id = p.run_id AND runs.ended_at < now() - interval '90 days'")
		if err != nil {
			return fmt.Errorf("delete old texts of agents: %w", err)
		}
	}
	// What a tool could do then only counts while the run is open.
	if _, err := s.db.Exec(ctx, "DELETE FROM run_tool_actions AS a USING runs WHERE runs.id = a.run_id AND runs.ended_at IS NOT NULL"); err != nil {
		return fmt.Errorf("delete the actions of old runs: %w", err)
	}
	// The comments stay, but not the lines that they quote.
	_, err := s.db.Exec(ctx, "UPDATE run_comments AS c SET quote = '' FROM runs WHERE runs.id = c.run_id AND c.quote <> '' AND runs.ended_at < now() - interval '90 days'")
	if err == nil { // and the copies in the texts of later runs
		_, err = s.db.Exec(ctx, `
			UPDATE run_parts AS p SET place = p.place - 'Quote' FROM run_comments AS c JOIN runs ON runs.id = c.run_id
			WHERE c.id = p.comment_id AND p.place ? 'Quote' AND runs.ended_at < now() - interval '90 days'`)
	}
	if err != nil {
		return fmt.Errorf("delete old lines in comments: %w", err)
	}
	return nil
}
