package answers

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/messages"
	"workbench/internal/visible"
)

// Question is what the agent's computer gets.
type Question struct {
	ID, ProjectID string
	Instructions  string          // from the agent's owner
	Thread        []messages.Said // the last one is the question
	LeftOut       int             // older messages that were too much
}

// Hint returns a text that is different whenever another question waits for this computer. It is empty if none does.
func (s *Service) Hint(ctx context.Context, computer computers.Known) (hint string, err error) {
	err = s.db.QueryRow(ctx, "SELECT coalesce(string_agg(id::text, ',' ORDER BY id), '') FROM agent_answers WHERE computer_id = $1 AND state = 'waiting'", computer.ID).Scan(&hint)
	if err != nil {
		return "", fmt.Errorf("look for questions to agents: %w", err)
	}
	return hint, nil
}

// Take gives the computer the question that it has taken and not ended, or else the oldest that waits for it,
// or nil. So it never has two at a time, and can ask again if it didn't hear the reply.
func (s *Service) Take(ctx context.Context, computer computers.Known, projects []string) (*Question, error) {
	projects = slices.DeleteFunc(slices.Clone(projects), func(id string) bool { _, ok := uuid(id); return !ok })
	for {
		// We look without a lock, because locking a question comes last. take checks everything again.
		next, err := one(ctx, s.db, `WHERE computer_id = $1 AND (state = 'working' OR state = 'waiting' AND project_id = ANY ($2::uuid[])
			AND created_at > clock_timestamp() - `+mostWaiting+`) ORDER BY state = 'working' DESC, created_at, id LIMIT 1`, computer.ID, projects)
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("look for a question: %w", err)
		}
		question, err := s.take(ctx, next)
		if why := Problem(""); errors.As(err, &why) {
			if err := s.giveUp(ctx, next, why); err != nil {
				return nil, fmt.Errorf("give up a question: %w", err)
			}
			continue // it isn't open any more, so this comes to an end
		}
		if err != nil {
			return nil, fmt.Errorf("take question: %w", err)
		}
		return question, nil
	}
}

// take returns nil if the computer still has another question, or someone was faster.
func (s *Service) take(ctx context.Context, next asked) (question *Question, err error) {
	err = s.log.Save(ctx, next.WorkspaceID, func(tx pgx.Tx) error {
		question = nil
		if _, err := hold(ctx, tx, next); err != nil {
			return err
		}
		// The computer is locked, so all its tries wait for each other here.
		var busy bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM agent_answers WHERE computer_id = $1 AND state = 'working' AND id <> $2)", next.ComputerID, next.ID).Scan(&busy)
		if err != nil || busy {
			return err
		}
		changed, err := tx.Exec(ctx, `
			UPDATE agent_answers SET state = 'working', taken_at = coalesce(taken_at, clock_timestamp())
			WHERE id = $1 AND state IN ('waiting', 'working')`, next.ID)
		if err != nil || changed.RowsAffected() == 0 {
			return err
		}
		got := Question{ID: next.ID, ProjectID: next.ProjectID}
		err = tx.QueryRow(ctx, "SELECT a.instructions FROM agent_answers AS q JOIN agents AS a ON a.id = q.agent_id WHERE q.id = $1", next.ID).
			Scan(&got.Instructions)
		if err != nil {
			return err
		}
		if got.Thread, got.LeftOut, err = messages.ReadForAnswer(ctx, tx, next.WorkspaceID, next.ChannelID, next.QuestionID, threadLimit); err != nil {
			return err
		}
		question = &got
		if next.State == "working" {
			return nil // the pages know
		}
		return tellPages(ctx, tx, next)
	})
	if err != nil {
		return nil, err
	}
	return question, nil
}

// Result is what a computer says at the end.
type Result struct {
	Answered       bool
	Text           string // plain text
	Cut            bool   // the end is missing
	Branch, Commit string // what the agent has read
	Reason         string // if there is no answer
	Cost           float64
	CostKnown      bool
}

// reasons are what a computer may give. Everything else becomes agentFail, so that nobody can put words into
// the channel this way.
var reasons = []string{string(Off), string(NoFolder), "no-branch", "day-limit", "time", "cost", "looked-outside", "no-start", "runner-stopped", string(agentFail)}

var commitID = regexp.MustCompile(`^[0-9a-f]{0,64}$`)

// clean refuses what no runner of ours would send, and makes the texts safe to show.
func (r Result) clean() (Result, error) {
	if math.IsNaN(r.Cost) || r.Cost < 0 || r.Cost > 1e6 || !commitID.MatchString(r.Commit) {
		return Result{}, ErrInvalidResult
	}
	r.Branch = visible.Text(strings.ToValidUTF8(r.Branch, ""))
	if branch := []rune(r.Branch); len(branch) > 200 {
		r.Branch = string(branch[:200])
	}
	if !r.Answered {
		if !slices.Contains(reasons, r.Reason) {
			r.Reason = string(agentFail)
		}
		return r, nil
	}
	text := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(r.Text, ""))))
	if len(text) == 0 {
		return Result{}, ErrInvalidResult
	}
	if len(text) > textLimit {
		text, r.Cut = text[:textLimit], true
	}
	r.Text = string(text)
	return r, nil
}

// End takes the result from the computer. An answer is posted only if its question may still be answered.
// Otherwise it's thrown away, and the computer doesn't learn about that. Only the first result counts.
func (s *Service) End(ctx context.Context, computer computers.Known, answerID string, result Result) error {
	result, err := result.clean()
	if err != nil {
		return err
	}
	id, ok := uuid(answerID)
	if !ok {
		return ErrNotFound
	}
	a, err := one(ctx, s.db, "WHERE id = $1 AND computer_id = $2 AND taken_at IS NOT NULL", id, computer.ID)
	if err != nil {
		return err
	}
	why := Problem(result.Reason)
	if result.Answered {
		err := s.post(ctx, a, result)
		if !errors.As(err, &why) {
			if err != nil {
				return fmt.Errorf("post an answer: %w", err)
			}
			return nil
		}
	}
	err = s.log.Save(ctx, a.WorkspaceID, func(tx pgx.Tx) error {
		// If it was too late, only the cost is new.
		var changed bool
		err := tx.QueryRow(ctx, `
			UPDATE agent_answers AS a SET reported_at = clock_timestamp(), cost = $3, state = 'failed',
				reason = CASE old.state WHEN 'working' THEN $2 ELSE old.reason END, ended_at = coalesce(a.ended_at, clock_timestamp())
			FROM (SELECT id, state, reason FROM agent_answers WHERE id = $1 FOR UPDATE) AS old
			WHERE a.id = old.id AND a.reported_at IS NULL AND old.state IN ('working', 'failed')
			RETURNING old.state = 'working'`, a.ID, why, result.cost()).Scan(&changed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // sent again
		}
		if err != nil || !changed {
			return err
		}
		return tellPages(ctx, tx, a)
	})
	if err != nil {
		return fmt.Errorf("end a question: %w", err)
	}
	return nil
}

func (r Result) cost() *float64 {
	if !r.CostKnown {
		return nil
	}
	return &r.Cost
}

// post posts the answer, or returns a Problem.
func (s *Service) post(ctx context.Context, a asked, result Result) error {
	return s.log.Save(ctx, a.WorkspaceID, func(tx pgx.Tx) error {
		place, err := hold(ctx, tx, a)
		if err != nil {
			return err
		}
		changed, err := tx.Exec(ctx, `
			UPDATE agent_answers SET state = 'answered', ended_at = clock_timestamp(), reported_at = clock_timestamp(), branch = $2, commit_id = $3, cut = $4, cost = $5
			WHERE id = $1 AND state = 'working'`, a.ID, result.Branch, result.Commit, result.Cut, result.cost())
		if err != nil {
			return err
		}
		if changed.RowsAffected() == 0 {
			return tooLate // or sent again. Neither changes how it ended
		}
		if err := tellPages(ctx, tx, a); err != nil {
			return err
		}
		return place.PostAnswer(ctx, a.ID, a.AskerID, result.Text)
	})
}

// ToStop returns which of the questions that a computer works on nobody wants answered any more. One that may
// not be answered now ends here, so people see why at once, and the computer only tells the cost later.
func (s *Service) ToStop(ctx context.Context, computer computers.Known, ids []string) ([]string, error) {
	stop := slices.Clone(ids) // also what is over, or what we don't know
	valid := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { _, ok := uuid(id); return !ok })
	if len(valid) == 0 {
		return stop, nil
	}
	a, err := one(ctx, s.db, "WHERE computer_id = $1 AND state = 'working' AND id = ANY ($2::uuid[])", computer.ID, valid)
	if errors.Is(err, ErrNotFound) {
		return stop, nil
	}
	if err == nil {
		err = s.look(ctx, a)
	}
	if why := Problem(""); errors.As(err, &why) {
		if err := s.giveUp(ctx, a, why); err != nil {
			return nil, fmt.Errorf("stop an answer: %w", err)
		}
		return stop, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look whether an answer must stop: %w", err)
	}
	return slices.DeleteFunc(stop, func(id string) bool { return id == a.ID }), nil
}
