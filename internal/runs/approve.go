package runs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/visible"
)

// An agent can ask for one command that its computer doesn't permit. Only the owner of that computer
// decides, with a button, and never by a text. We pass on only their yes or no. The computer has written
// down itself what the agent asked for, and runs nothing else, whatever we send.
//
// In the same way, it can ask for one call of a connected tool. That one we have written down, and we make it,
// see TakeAllowed.

const (
	decideWithin = 30 * time.Minute // after that, it's a no
	mostCommand  = 200              // bytes. The computer allows no more either
)

// Decision is what the owner of a computer said about a command.
type Decision string

const (
	RefuseIt    Decision = "refused"
	AllowOnce   Decision = "once"
	AllowForRun Decision = "run" // until the run is over, and not for one that follows it
)

var (
	ErrNotTheOwner     = errors.New("only the owner of the computer decides about a command")
	ErrNeedsDecision   = errors.New("this asks for a command, so it needs a yes or a no, and not an answer")
	ErrTimeIsOver      = errors.New("nobody decided in time, so the command was refused")
	ErrInvalidDecision = errors.New("a decision is to refuse, to allow once, or to allow for the run")
)

// decided is true if the owner of the computer has decided about the newest question of a run, or if the
// time for that is over. Nothing has to be written down for it, so nothing can fail or come late.
const decided = `EXISTS (SELECT 1 FROM run_questions AS q WHERE q.run_id = runs.id AND (q.decision IS NOT NULL OR q.until <= clock_timestamp())
	AND q.number = (SELECT max(n.number) FROM run_questions AS n WHERE n.run_id = runs.id))`

// goodCommand says if people can read all of a command, as it is.
func goodCommand(command string) bool {
	return command != "" && len(command) <= mostCommand && utf8.ValidString(command) && visible.Text(command) == command
}

// Decide saves what the owner of a run's computer says about the command that its agent asked for. The
// first decision wins, and the run can go on.
func (s *Service) Decide(ctx context.Context, workspaceID, personID, runID string, question int, decision Decision) error {
	if decision != RefuseIt && decision != AllowOnce && decision != AllowForRun {
		return ErrInvalidDecision
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		run, err := s.lockFor(ctx, tx, workspaceID, personID, runID)
		if err != nil {
			return err
		}
		var owns, closed bool
		var name string
		err = tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM computers AS c WHERE c.id = runs.computer_id AND c.user_id = $2), `+archived+`, (SELECT name FROM users WHERE id = $2)
			FROM runs WHERE id = $1`, run.ID, personID).Scan(&owns, &closed, &name)
		if err != nil {
			return err
		}
		if !owns {
			return ErrNotTheOwner
		}
		asked, err := newest(ctx, tx, run.ID)
		switch {
		case err != nil:
			return err
		case asked == nil:
			return ErrOver
		case asked.Number != question || asked.Until == nil:
			return ErrAnswered
		case asked.Kind == KindAction && decision == AllowForRun:
			return ErrInvalidDecision // it would cover fields that nobody has seen
		case asked.Decision == decision && asked.Answer.Author != "":
			return nil // the reply to the first time got lost. Only the computer's owner decides, so it was the same person
		case asked.Decision != "" && asked.Answer.Author == "":
			return ErrTimeIsOver
		case asked.Decision != "":
			return &AnsweredError{asked.Answer.Author}
		case run.State != Paused || closed:
			return ErrOver
		}
		// The time can run out right now, so the database compares it with the very time that it saves.
		saved, err := tx.Exec(ctx, `
			UPDATE run_questions AS q SET decision = $3, decided_by = $4, decided_at = now.at
			FROM (SELECT clock_timestamp() AS at) AS now WHERE q.run_id = $1 AND q.number = $2 AND q.decision IS NULL AND now.at < q.until`,
			run.ID, question, decision, name)
		if err != nil {
			return err
		}
		if saved.RowsAffected() == 0 {
			return ErrTimeIsOver
		}
		if err := record(ctx, tx, workspaceID, run.ID); err != nil {
			return err
		}
		return endAsks(ctx, tx, run)
	})
	if err != nil {
		return fmt.Errorf("decide about a command: %w", err)
	}
	return nil
}

// GoOn saves that a stretch is over and that the run goes on by itself, without a person. If nothing is
// left of its limit, or somebody asked for a stop meanwhile, the run is over instead.
func (s *Service) GoOn(ctx context.Context, computer computers.Known, runID string, result Result) (Run, error) {
	run, err := s.report(ctx, computer, runID, result, func(ctx context.Context, tx pgx.Tx, run Run) (State, string, error) {
		if over, state, reason, err := spent(ctx, tx, run, result); err != nil || over {
			return state, reason, err
		}
		_, err := tx.Exec(ctx, "UPDATE runs SET goes_on = true WHERE id = $1 AND state = 'working'", run.ID)
		return Paused, "", err
	})
	if err != nil {
		return Run{}, fmt.Errorf("let a run go on: %w", err)
	}
	return run, nil
}

// usedBefore returns how many seconds the stretches before a number took, and what they cost in US$. A second that has
// begun counts.
func usedBefore(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, runID string, before int) (seconds int, cost float64, err error) {
	err = db.QueryRow(ctx, `
		SELECT ceil(coalesce(sum(greatest(0, extract(epoch FROM ended_at - taken_at))), 0))::integer, coalesce(sum(cost), 0)
		FROM run_stretches WHERE run_id = $1 AND number < $2`, runID, before).Scan(&seconds, &cost)
	return seconds, cost, err
}

// spent says if a run can't go on after this stretch, because nothing is left of what the starter said yes to. Then
// it ends with this state, and with the reason that people read. The stretch is saved already.
func spent(ctx context.Context, tx pgx.Tx, run Run, result Result) (over bool, state State, reason string, err error) {
	seconds, cost, err := usedBefore(ctx, tx, run.ID, result.Stretch+1)
	switch {
	case err != nil:
		return true, "", "", err
	case !result.CostKnown:
		return true, result.State, "", nil // nobody can say what is left
	case run.MostCost-cost < 0.01:
		return true, Stopped, CostLimit, nil
	case seconds >= run.MostMinutes*60:
		return true, Stopped, TimeLimit, nil
	}
	return false, "", "", nil
}

// cleanCommand is the request of an agent as we keep it. If people couldn't read the whole command, there is none.
func (a Asked) cleanCommand() Asked {
	command := strings.TrimSpace(a.Text)
	if !goodCommand(command) {
		return Asked{}
	}
	words := Asked{Text: a.Reason}.clean()
	return Asked{Kind: KindCommand, Text: command, Choices: []string{}, Reason: words.Text}
}
