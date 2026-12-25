package tickets

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/inbox"
	"workbench/internal/members"
)

// NotAcceptable says why a result can't be accepted, in a sentence for people.
type NotAcceptable string

func (n NotAcceptable) Error() string { return "this can't be accepted: " + string(n) }

// Accepted is what the queue of runs says after someone accepted one.
type Accepted struct {
	Again    bool   // the same person had accepted the same before, so nothing changed
	Number   int    // of the run
	MergerID string // the owner of its computer, where the branch is. Empty if there is nothing to merge
}

// AcceptRun is for a person who has read the result of a run and says that it's good. The ticket goes to Done.
// It merges nothing. Only the computer's owner can do that, so they find it in their inbox.
func (s *Service) AcceptRun(ctx context.Context, workspaceID, userID, runID, commit string) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		ticketID, err := s.runs.MayStop(ctx, tx, workspaceID, userID, runID)
		if err != nil {
			return err
		}
		var id pgtype.UUID
		if err := id.Scan(ticketID); err != nil {
			return err
		}
		ticket, home, err := lock(ctx, tx, workspaceID, userID, id)
		if err != nil {
			return err
		}
		is, err := s.runs.AcceptRun(ctx, tx, workspaceID, userID, runID, commit)
		if err != nil || is.Again {
			return err
		}
		var name, person string
		err = tx.QueryRow(ctx, "SELECT p.prefix || '-' || $3::int, (SELECT name FROM users WHERE id = $4) FROM projects AS p WHERE p.workspace_id = $1 AND p.id = $2",
			workspaceID, ticket.ProjectID, ticket.Number, userID).Scan(&name, &person)
		if err != nil {
			return err
		}
		if ticket.Status != InReview {
			return notInReview(ctx, tx, workspaceID, id, name)
		}
		done := Done
		if _, err := s.change(ctx, tx, workspaceID, userID, id, Changes{Status: &done}); err != nil {
			return err
		}
		if is.MergerID == "" {
			return nil
		}
		news := inbox.News{
			Kind: RunAccepted, People: []string{is.MergerID}, By: userID, ChannelID: home,
			About: fmt.Sprintf("%s/%s/%d", ticket.ProjectID, ticket.ID, is.Number), Text: person + " accepted " + name + toMerge, // without the title, see WithTitles
		}
		if ticket.ChannelID != home {
			news.OtherID = ticket.ChannelID
		}
		return inbox.Add(ctx, tx, workspaceID, news) // the last step, because of its locks
	})
	if err != nil {
		return fmt.Errorf("accept run: %w", err)
	}
	return nil
}

// notInReview names whoever moved the ticket meanwhile.
func notInReview(ctx context.Context, tx pgx.Tx, workspaceID string, id pgtype.UUID, name string) error {
	mover, err := lastMover(ctx, tx, workspaceID, id)
	if err != nil {
		return err
	}
	if mover == "" {
		return NotAcceptable(name + " isn't in review any more.")
	}
	return NotAcceptable(name + " isn't in review any more, because " + mover + " moved it.")
}

// lastMover is the name of the person who last changed the ticket's status, or empty if it was an agent.
func lastMover(ctx context.Context, tx pgx.Tx, workspaceID string, id pgtype.UUID) (name string, err error) {
	err = tx.QueryRow(ctx, `
		SELECT coalesce(u.name, '') FROM ticket_changes AS c LEFT JOIN users AS u ON u.id = c.person_id
		WHERE c.workspace_id = $1 AND c.ticket_id = $2 AND c.field = 'status' ORDER BY c.number DESC LIMIT 1`, workspaceID, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return name, err
}
