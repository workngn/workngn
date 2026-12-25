package runs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/tickets"
)

// AcceptRun remembers that a person read the result of a run, and that it's good. It is a step of the change
// that moves the ticket to Done, which has locked the person and the project. As with Start, that change
// records its event only after this step. The caller has asked MayStop: the same people may accept.
//
// commit is what the person read. If the same person asks again, for example because the answer got lost,
// the reply says so, and nothing changes.
func (s *Service) AcceptRun(ctx context.Context, tx pgx.Tx, workspaceID, personID, runID, commit string) (tickets.Accepted, error) {
	if err := beforeRecord(ctx, tx, workspaceID); err != nil {
		return tickets.Accepted{}, fmt.Errorf("accept run: %w", err)
	}
	id, ok := uuid(runID)
	if !ok {
		return tickets.Accepted{}, ErrNotFound
	}
	run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2 FOR UPDATE", workspaceID, id)
	if err != nil {
		return tickets.Accepted{}, err
	}
	if _, err := s.MayStop(ctx, tx, workspaceID, personID, runID); err != nil {
		return tickets.Accepted{}, err // it may have changed while this waited
	}
	var by, name, accepted string
	err = tx.QueryRow(ctx, "SELECT u.id::text, u.name, r.accepted_commit FROM runs AS r JOIN users AS u ON u.id = r.accepted_by WHERE r.id = $1", run.ID).Scan(&by, &name, &accepted)
	switch {
	case err == nil && by == personID && accepted == commit:
		return tickets.Accepted{Again: true}, nil
	case err == nil && by == personID:
		return tickets.Accepted{}, tickets.NotAcceptable("You have already accepted this.")
	case err == nil:
		return tickets.Accepted{}, tickets.NotAcceptable(name + " has already accepted this.")
	case !errors.Is(err, pgx.ErrNoRows):
		return tickets.Accepted{}, err
	}
	reason, err := overtaken(ctx, tx, run, true)
	switch {
	case err != nil:
		return tickets.Accepted{}, err
	case reason != "":
		return tickets.Accepted{}, tickets.NotAcceptable(reason)
	case run.State != Finished:
		return tickets.Accepted{}, tickets.NotAcceptable("Only a run that has finished can be accepted.")
	case run.Work == nil || !run.Work.Saved:
		return tickets.Accepted{}, tickets.NotAcceptable("The work of this run isn't saved on a branch yet.")
	case run.Commit != commit:
		return tickets.Accepted{}, tickets.NotAcceptable("This isn't the result that you have read. Look at it again.")
	}
	if _, err := tx.Exec(ctx, "UPDATE runs SET accepted_by = $2, accepted_at = clock_timestamp(), accepted_commit = $3 WHERE id = $1", run.ID, personID, commit); err != nil {
		return tickets.Accepted{}, err
	}
	is := tickets.Accepted{Number: run.Number}
	if run.Work.Files > 0 { // otherwise there is nothing to merge
		err = tx.QueryRow(ctx, "SELECT user_id::text FROM computers WHERE id::text = $1", run.ComputerID).Scan(&is.MergerID)
	}
	return is, err
}

// Acceptance says who accepted a run, and what they had read.
type Acceptance struct {
	PersonID, PersonName, Commit string
	At                           time.Time
}
