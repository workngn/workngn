package runs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/members"
)

var (
	// ErrInvalidComment means that a comment has no text, or too much.
	ErrInvalidComment = errors.New("this isn't a text for a comment")
	// ErrNoLine means that a comment is about a line that isn't among the changes, or isn't any more.
	ErrNoLine = errors.New("this line isn't among the changes")
	// ErrNotEnded means that the agent may still change what the comment is about.
	ErrNotEnded = errors.New("this run hasn't ended")
	// ErrFullComments means that a run has as many comments as an agent can get at once.
	ErrFullComments = errors.New("this run has too many comments")
	// ErrSent means that an agent got the comment already, or is about to.
	ErrSent = errors.New("this comment was sent")
	// ErrNotWriter means that someone else wrote the comment.
	ErrNotWriter = errors.New("someone else wrote this comment")
	// ErrIDTaken means that another comment has this ID.
	ErrIDTaken = errors.New("another comment has this ID")
)

const (
	mostComment  = 10_000 // characters
	mostComments = 200    // of one run
	mostWords    = 40_000 // characters of all comments of a run together
	mostQuote    = 500    // characters
)

// CommentPlace is the line that a comment is about.
type CommentPlace struct {
	File  string
	Side  string // "old" or "new"
	Line  int
	Quote string // the line itself. Empty once the changes are deleted
}

// Comment is what a person says about the result of a run.
type Comment struct {
	ID, AuthorID, AuthorName string
	Place                    *CommentPlace // nil if it's about the whole result
	Text                     string
	CreatedAt                time.Time
	Changed                  bool
	SentWith                 int // the number of the run that got it, or 0
}

// NewComment is what a person writes. File is the number of a changed file, or 0 for the whole result.
type NewComment struct {
	ID, Text string
	File     int
	Side     string
	Line     int
}

// sent is true for a comment that an agent got, or is about to get. A run that ended before its agent worked
// got nothing, so its comments can be sent again. Such a run can still have work: that of the run before, whose
// copy it had already. Then it says for certain that it cost nothing, and names no version of a coding tool.
const sent = `EXISTS (SELECT 1 FROM runs AS s WHERE s.id = c.sent_with AND (s.ended_at IS NULL OR
	s.work IS NOT NULL AND (s.state = 'finished' OR s.version <> '' OR s.cost_known IS NOT TRUE OR s.cost <> 0)))`

const selectComments = `
	SELECT c.id::text, c.author_id::text, (SELECT name FROM users WHERE id = c.author_id),
		CASE WHEN c.file <> '' THEN jsonb_build_object('File', c.file, 'Side', c.side, 'Line', c.line, 'Quote', c.quote) END,
		c.text, c.created_at, c.changed, CASE WHEN ` + sent + ` THEN (SELECT number FROM runs WHERE id = c.sent_with) ELSE 0 END
	FROM run_comments AS c `

func comments(ctx context.Context, db querier, where string, args ...any) ([]Comment, error) {
	rows, _ := db.Query(ctx, selectComments+where+" ORDER BY c.created_at, c.id", args...) // CollectRows reports the error
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Comment])
}

// Comments returns what people said about a run, oldest first, for someone who can see its ticket.
func (s *Service) Comments(ctx context.Context, workspaceID, userID, runID string) (list []Comment, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, err := s.seen(ctx, tx, workspaceID, userID, runID)
		if err != nil {
			return err
		}
		list, err = comments(ctx, tx, "WHERE c.run_id = $1", run.ID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the comments on a run: %w", err)
	}
	return list, nil
}

func validComment(text string) bool {
	return strings.TrimSpace(text) != "" && utf8.ValidString(text) && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= mostComment
}

// AddComment saves a comment by anyone who can see the run's ticket. The quoted line comes from the changes
// that we have, and not from the page.
func (s *Service) AddComment(ctx context.Context, workspaceID, userID, runID string, comment NewComment) (saved Comment, err error) {
	id, ok := uuid(comment.ID)
	if !ok || !validComment(comment.Text) {
		return Comment{}, ErrInvalidComment
	}
	err = s.aboutRun(ctx, workspaceID, userID, runID, func(tx pgx.Tx, run Run) (bool, error) {
		// The first reply may have got lost, and then the page sends the same again.
		var same bool
		err := tx.QueryRow(ctx, "SELECT run_id = $2 AND author_id = $3 FROM run_comments WHERE id = $1", id, run.ID, userID).Scan(&same)
		if err == nil && same {
			saved, err = oneComment(ctx, tx, id.String())
			return false, err
		}
		if err == nil {
			return false, ErrIDTaken
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
		if run.EndedAt == nil {
			return false, ErrNotEnded
		}
		if err := room(ctx, tx, run.ID, "", comment.Text); err != nil {
			return false, err
		}
		var place CommentPlace
		if comment.File != 0 {
			if place, err = findLine(ctx, tx, run.ID, comment); err != nil {
				return false, err
			}
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO run_comments (id, workspace_id, run_id, author_id, file, side, line, quote, text) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, workspaceID, run.ID, userID, place.File, place.Side, place.Line, place.Quote, comment.Text)
		if err != nil {
			return false, err
		}
		saved, err = oneComment(ctx, tx, id.String())
		return true, err
	})
	if err != nil {
		return Comment{}, fmt.Errorf("comment on a run: %w", err)
	}
	return saved, nil
}

// ChangeComment is for its writer, until it was sent.
func (s *Service) ChangeComment(ctx context.Context, workspaceID, userID, runID, commentID, text string) (saved Comment, err error) {
	if !validComment(text) {
		return Comment{}, ErrInvalidComment
	}
	err = s.aboutRun(ctx, workspaceID, userID, runID, func(tx pgx.Tx, run Run) (bool, error) {
		id, isSent, err := mine(ctx, tx, run.ID, userID, commentID)
		switch {
		case err != nil:
			return false, err
		case isSent:
			return false, ErrSent
		}
		if err := room(ctx, tx, run.ID, id, text); err != nil {
			return false, err
		}
		result, err := tx.Exec(ctx, "UPDATE run_comments SET text = $2, changed = true WHERE id = $1 AND text <> $2", id, text)
		if err != nil {
			return false, err
		}
		saved, err = oneComment(ctx, tx, id)
		return result.RowsAffected() > 0, err
	})
	if err != nil {
		return Comment{}, fmt.Errorf("change a comment on a run: %w", err)
	}
	return saved, nil
}

// DeleteComment is for its writer, also after it was sent. An agent that hasn't started yet doesn't get it.
func (s *Service) DeleteComment(ctx context.Context, workspaceID, userID, runID, commentID string) error {
	err := s.aboutRun(ctx, workspaceID, userID, runID, func(tx pgx.Tx, run Run) (bool, error) {
		id, _, err := mine(ctx, tx, run.ID, userID, commentID)
		if err != nil {
			return false, err
		}
		_, err = tx.Exec(ctx, "DELETE FROM run_comments WHERE id = $1", id)
		return true, err
	})
	if err != nil {
		return fmt.Errorf("delete a comment on a run: %w", err)
	}
	return nil
}

// aboutRun is a step that changes the comments of a run. The run is locked, so nobody sends them back
// or deletes the changes meanwhile.
func (s *Service) aboutRun(ctx context.Context, workspaceID, userID, runID string, step func(tx pgx.Tx, run Run) (changed bool, err error)) error {
	return s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// First without a lock, as in MayStop.
		run, err := s.seen(ctx, tx, workspaceID, userID, runID)
		if err != nil {
			return err
		}
		if run, err = one(ctx, tx, "WHERE id = $1 FOR UPDATE", run.ID); err != nil {
			return err
		}
		if _, err := s.seen(ctx, tx, workspaceID, userID, runID); err != nil {
			return err // it may have changed while this waited
		}
		var closed bool
		if err := tx.QueryRow(ctx, "SELECT "+archived+" FROM runs WHERE id = $1", run.ID).Scan(&closed); err != nil {
			return err
		}
		if closed {
			return channels.ErrArchived
		}
		changed, err := step(tx, run)
		if err != nil || !changed {
			return err
		}
		return record(ctx, tx, workspaceID, run.ID)
	})
}

func oneComment(ctx context.Context, tx pgx.Tx, id string) (Comment, error) {
	list, err := comments(ctx, tx, "WHERE c.id = $1", id)
	if err != nil || len(list) != 1 {
		return Comment{}, errors.Join(err, ErrNotFound)
	}
	return list[0], nil
}

// mine finds a comment of this person.
func mine(ctx context.Context, tx pgx.Tx, runID, userID, commentID string) (found string, isSent bool, err error) {
	id, ok := uuid(commentID)
	if !ok {
		return "", false, ErrNotFound
	}
	var own bool
	err = tx.QueryRow(ctx, "SELECT c.author_id = $3, "+sent+" FROM run_comments AS c WHERE c.id = $1 AND c.run_id = $2", id, runID, userID).Scan(&own, &isSent)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", false, ErrNotFound
	case err != nil:
		return "", false, err
	case !own:
		return "", false, ErrNotWriter
	}
	return id.String(), isSent, nil
}

// room checks that all comments together still fit into one text for an agent. except is one that this
// text replaces.
func room(ctx context.Context, tx pgx.Tx, runID, except, text string) error {
	var count, words int
	err := tx.QueryRow(ctx, "SELECT count(*), coalesce(sum(char_length(text)), 0) FROM run_comments WHERE run_id = $1 AND id::text <> $2", runID, except).Scan(&count, &words)
	if err != nil {
		return err
	}
	if count >= mostComments || words+utf8.RuneCountInString(text) > mostWords {
		return ErrFullComments
	}
	return nil
}

// findLine looks for the line in the changes that people can read now.
func findLine(ctx context.Context, tx pgx.Tx, runID string, comment NewComment) (CommentPlace, error) {
	var name, oldName string
	var parts []Place
	err := tx.QueryRow(ctx, `
		SELECT c.name, c.old_name, c.parts FROM run_changes AS c JOIN runs ON runs.id = c.run_id
		WHERE c.run_id = $1 AND c.number = $2 AND runs.changes = 'here'`, runID, comment.File).Scan(&name, &oldName, &parts)
	if errors.Is(err, pgx.ErrNoRows) {
		return CommentPlace{}, ErrNoLine
	}
	if err != nil {
		return CommentPlace{}, err
	}
	found := CommentPlace{File: name, Side: comment.Side, Line: comment.Line}
	if comment.Side == "old" && oldName != "" {
		found.File = oldName
	}
	for _, part := range parts {
		before, after := part.OldStart, part.NewStart
		for _, line := range part.Lines {
			if line == noBreak {
				continue
			}
			isOld, isNew := line[0] != '+', line[0] != '-'
			if comment.Side == "old" && isOld && before == comment.Line || comment.Side == "new" && isNew && after == comment.Line {
				runes := []rune(line[1:])
				if len(runes) > mostQuote {
					runes = append(runes[:mostQuote], '…')
				}
				found.Quote = string(runes)
				return found, nil
			}
			if isOld {
				before++
			}
			if isNew {
				after++
			}
		}
	}
	return CommentPlace{}, ErrNoLine
}

// forgetQuotes deletes the copies of a run's lines, together with its changes. They may hold a key.
func forgetQuotes(ctx context.Context, tx pgx.Tx, runID string) error {
	_, err := tx.Exec(ctx, "UPDATE run_parts SET place = place - 'Quote' WHERE comment_id IN (SELECT id FROM run_comments WHERE run_id = $1)", runID)
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE run_comments SET quote = '' WHERE run_id = $1", runID)
	}
	return err
}
