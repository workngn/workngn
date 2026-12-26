package runs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// settle saves which computer an agent's owner has chosen, for runs whose yes was given while the agent
// had none. From then on, the yes counts for that computer only.
func (s *Service) settle(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `
		UPDATE runs SET yes_computer_id = c.id FROM agents AS a JOIN computers AS c ON c.id = a.computer_id
		WHERE a.id = runs.agent_id AND c.disconnected_at IS NULL AND runs.state = 'waiting' AND runs.yes_computer_id IS NULL`)
	if err != nil {
		return fmt.Errorf("save the chosen computers: %w", err)
	}
	return nil
}

// asleep is how long Check can be away before we take it for sleep. Usually it comes every few seconds.
const asleep = time.Minute

// wake notices that this server slept, for example on a laptop. Nobody could reach it meanwhile, so its
// computers get the same time as after a start. Often the runner slept on the same laptop, and goes on now.
func (s *Service) wake(now time.Time) {
	wall := now.Round(0) // the other clock stands still during sleep
	if !s.checked.IsZero() && wall.Sub(s.checked) >= asleep {
		s.started = now
	}
	s.checked = wall
}

func (s *Service) check(ctx context.Context, run Run) error {
	// A computer that was disconnected for good also gets this time. If it's offline, its agent may
	// still work until the runner gives up, and nobody may start a second one before that. The same is
	// true if this server was away: the computers need time to reach it again.
	if run.State == Working && time.Since(s.started) >= s.silence {
		changed, err := s.interrupt(ctx, run.WorkspaceID, run.ID, ConnectionLost,
			"heard_at < clock_timestamp() - make_interval(secs => $3)", s.silence.Seconds())
		if err != nil || changed {
			return err
		}
	}
	if run.Stopping {
		return nil
	}
	reason, err := s.wrong(ctx, run)
	if err != nil || reason == "" {
		return err
	}
	return s.log.Save(ctx, run.WorkspaceID, func(tx pgx.Tx) error {
		now, err := one(ctx, tx, "WHERE id = $1 FOR UPDATE", run.ID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if reason == NobodyAnswered { // someone may have answered just now
			if late, err := unanswered(ctx, tx, run.ID); err != nil || !late {
				return err
			}
		}
		if changed, err := askToStop(ctx, tx, now, "", reason); err != nil || !changed {
			return err
		}
		return record(ctx, tx, run.WorkspaceID, run.ID)
	})
}

// wrong says why a run must not go on, or nothing. Nobody holds a lock here, so someone may get a right
// back at this very moment. Then the run is stopped although it could have gone on, and that is safe.
func (s *Service) wrong(ctx context.Context, run Run) (reason string, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var agentGone, gone, removed, closed, moved bool
		err := tx.QueryRow(ctx, `
			SELECT a.archived_at IS NOT NULL, coalesce((SELECT disconnected_at IS NOT NULL FROM computers WHERE id = NULLIF($2, '')::uuid), false),
				NULLIF($2, '') IS NOT NULL AND NOT `+fmt.Sprintf(approved, "NULLIF($2, '')::uuid", "$3")+`,
				(SELECT `+archived+` FROM runs WHERE id = $4), a.computer_id IS DISTINCT FROM NULLIF($2, '')::uuid
			FROM agents AS a WHERE a.id = $1`, run.AgentID, run.ComputerID, run.ProjectID, run.ID).Scan(&agentGone, &gone, &removed, &closed, &moved)
		if err != nil {
			return err
		}
		var late bool
		if run.State == Paused {
			if late, err = unanswered(ctx, tx, run.ID); err != nil {
				return err
			}
		}
		allowed, err := s.allowed(ctx, tx, run.WorkspaceID, run.TicketID, run.AgentID, run.StarterID)
		switch {
		case err != nil:
			return err
		case agentGone:
			reason = AgentArchived
		case gone:
			reason = ComputerGone
		case removed: // a waiting run has no computer yet, and goes on waiting
			reason = FolderRemoved
		case closed:
			reason = ProjectArchived
		case run.State == Paused && moved: // only the old computer has the copy
			reason = AgentMoved
		case !allowed:
			reason = NoRight
		case late:
			reason = NobodyAnswered
		}
		return nil
	})
	return reason, err
}
