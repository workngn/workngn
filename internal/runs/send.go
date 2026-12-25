package runs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/members"
)

// People can send a message of the ticket's thread to an agent that works or waits for an answer. The
// computer passes it on, and tells us when the agent has it. What the agent never had when its run ended
// came too late. It's only text, and allows the agent nothing.

const mostSent = 20 // messages in one run

var (
	ErrInvalidMessage = errors.New("a message to an agent needs between 1 and 10,000 characters")
	ErrTooManySent    = errors.New("this run already got 20 messages")
)

// Sending is a message for an agent, and how far it got.
type Sending struct {
	Part
	Number int
	State  string // "waiting", "heard" or "late"
}

// unheard is true for a message that a computer still has to pass on. Without its words, it stays here.
const unheard = `p.kind = 'sent' AND p.heard_at IS NULL AND NOT ` + changed

// Send saves a message of the ticket's thread for the run's agent. Whoever may stop a run may do this. The
// same message twice counts once.
func (s *Service) Send(ctx context.Context, workspaceID, personID, runID, messageID, text string) error {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > mostAnswer {
		return ErrInvalidMessage
	}
	if _, ok := uuid(messageID); !ok {
		return ErrMessageChanged
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		run, err := s.lockFor(ctx, tx, workspaceID, personID, runID)
		if err != nil {
			return err
		}
		part, err := partOf(ctx, tx, run, personID, Reply{Text: text, MessageID: messageID})
		if err != nil {
			return err
		}
		var before int
		var again, closed bool
		err = tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM run_parts AS p WHERE p.run_id = runs.id AND p.kind = 'sent'),
				EXISTS (SELECT 1 FROM run_parts AS p WHERE p.run_id = runs.id AND p.kind = 'sent' AND p.message_id = $2 AND p.original = $3), `+archived+`
			FROM runs WHERE id = $1`, run.ID, part.MessageID, part.Original).Scan(&before, &again, &closed)
		switch {
		case err != nil || again:
			return err
		case run.State != Working && run.State != Paused || run.Stopping || closed:
			return ErrOver
		case before >= mostSent:
			return ErrTooManySent
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO run_parts (workspace_id, run_id, number, kind, message_id, author, sent_at, text, original, chosen_by)
			SELECT $1, $2, coalesce(max(number), 0) + 1, 'sent', $3::uuid, $4, clock_timestamp(), $5, $6, $7 FROM run_parts WHERE run_id = $2`,
			workspaceID, run.ID, part.MessageID, part.Author, part.Text, part.Original, part.ChosenBy)
		if err != nil {
			return err
		}
		return record(ctx, tx, workspaceID, run.ID)
	})
	if err != nil {
		return fmt.Errorf("send to an agent: %w", err)
	}
	return nil
}

// lockFor locks a run for someone who may stop it, in the order that all others use. Nobody can take the
// right away until the end of the transaction.
func (s *Service) lockFor(ctx context.Context, tx pgx.Tx, workspaceID, personID, runID string) (Run, error) {
	id, ok := uuid(runID)
	if !ok {
		return Run{}, ErrNotFound
	}
	if _, err := members.Lock(ctx, tx, workspaceID, personID); err != nil {
		return Run{}, err
	}
	// First without a lock, as in MayStop. Then the agent is locked, and we ask again.
	if _, err := s.MayStop(ctx, tx, workspaceID, personID, runID); err != nil {
		return Run{}, err
	}
	run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2", workspaceID, id)
	if err != nil {
		return Run{}, err
	}
	if err := lockAgent(ctx, tx, workspaceID, run.AgentID); errors.Is(err, ErrAgentArchived) {
		return Run{}, ErrOver
	} else if err != nil {
		return Run{}, err
	}
	if run, err = one(ctx, tx, "WHERE id = $1 FOR UPDATE", id); err != nil {
		return Run{}, err
	}
	_, err = s.MayStop(ctx, tx, workspaceID, personID, runID)
	return run, err
}

// ToPass returns the messages that a computer must pass on to the agent of a run that works there. It
// returns them again until Heard is called.
func (s *Service) ToPass(ctx context.Context, computer computers.Known, runID string) ([]Sending, error) {
	id, ok := uuid(runID)
	if !ok {
		return nil, nil
	}
	return readSent(ctx, s.db, "runs.id = $1 AND runs.computer_id = $2 AND runs.state = 'working' AND runs.stop_asked_at IS NULL AND "+unheard, id, computer.ID)
}

func readSent(ctx context.Context, db querier, where string, args ...any) ([]Sending, error) {
	rows, _ := db.Query(ctx, `
		SELECT p.number, p.message_id::text, p.author, p.chosen_by, p.sent_at, CASE WHEN `+changed+` THEN '' ELSE p.text END, `+goneHow+`,
			CASE WHEN p.heard_at IS NOT NULL THEN 'heard' WHEN runs.ended_at IS NULL THEN 'waiting' ELSE 'late' END
		FROM run_parts AS p JOIN runs ON runs.id = p.run_id WHERE p.kind = 'sent' AND `+where+` ORDER BY p.number`, args...) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (one Sending, err error) {
		one.Kind = "sent"
		err = row.Scan(&one.Number, &one.MessageID, &one.Author, &one.ChosenBy, &one.SentAt, &one.Text, &one.Gone, &one.State)
		return one, err
	})
	if err != nil {
		return nil, fmt.Errorf("read messages to an agent: %w", err)
	}
	return list, nil
}

// Heard saves that the agent of a run has these messages, as its computer saw it. That can arrive after
// the run's end, and then it still counts.
func (s *Service) Heard(ctx context.Context, computer computers.Known, runID string, numbers []int) error {
	id, ok := uuid(runID)
	if !ok {
		return ErrNotFound
	}
	numbers = slices.DeleteFunc(slices.Clone(numbers), func(n int) bool { return n < 1 || n > 1e6 })
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		if _, err := one(ctx, tx, "WHERE id = $1 AND computer_id = $2 FOR UPDATE", id, computer.ID); err != nil {
			return err
		}
		heard, err := tx.Exec(ctx, "UPDATE run_parts SET heard_at = clock_timestamp() WHERE run_id = $1 AND kind = 'sent' AND heard_at IS NULL AND number = ANY ($2::integer[])", id, numbers)
		if err != nil || heard.RowsAffected() == 0 {
			return err
		}
		return record(ctx, tx, computer.WorkspaceID, id.String())
	})
	if err != nil {
		return fmt.Errorf("save what an agent heard: %w", err)
	}
	return nil
}
