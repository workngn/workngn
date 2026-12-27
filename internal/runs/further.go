package runs

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"workbench/internal/tickets"
)

// wish says which run a person sends back or continues, and with which comments. Without a run, the agent
// starts from the beginning.
type wish struct {
	run      string
	comments []string // exactly these, as in a yes
	all      bool     // or all that weren't sent yet, as in a question
	leaveOut []string // but without these
}

// MayContinue says why nobody can go on from this run now, in a sentence for people. It locks nothing. The
// caller has locked the project, so nobody accepts the run or sends it back meanwhile.
func (s *Service) MayContinue(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, runID string) error {
	_, _, err := basis(ctx, tx, workspaceID, ticketID, agentID, runID)
	return err
}

// basis finds the run that a person chose, and the one with the work to go on from. That is the same one,
// unless its agent never worked: then it's the one that it wanted to go on from itself.
func basis(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, runID string) (chosen, from Run, err error) {
	no := func(text string) (Run, Run, error) { return Run{}, Run{}, tickets.CantContinue(text) }
	id, ok := uuid(runID)
	if !ok {
		return Run{}, Run{}, ErrNotFound
	}
	if chosen, err = one(ctx, tx, "WHERE workspace_id = $1 AND ticket_id = $2 AND id = $3", workspaceID, ticketID, id); err != nil {
		return Run{}, Run{}, err
	}
	if reason, err := overtaken(ctx, tx, chosen, false); err != nil {
		return Run{}, Run{}, err
	} else if reason != "" {
		return no(reason)
	}
	if chosen.EndedAt == nil {
		return Run{}, Run{}, ErrOpen
	}
	var agent, computer, has string
	err = tx.QueryRow(ctx, "SELECT name, coalesce((SELECT c.id::text FROM computers AS c WHERE c.id = computer_id AND c.disconnected_at IS NULL), '') FROM agents WHERE id = $1", chosen.AgentID).Scan(&agent, &has)
	if err != nil {
		return Run{}, Run{}, err
	}
	if chosen.AgentID != agentID {
		return no("Only " + agent + " can go on with this work, and the ticket has another agent now.")
	}
	from = chosen
	if from.Work == nil && from.ContinuesID != "" {
		if from, err = one(ctx, tx, "WHERE id = $1", from.ContinuesID); err != nil {
			return Run{}, Run{}, err
		}
		if name, err := accepter(ctx, tx, from.ID); err != nil {
			return Run{}, Run{}, err
		} else if name != "" {
			return no(name + " has already accepted this.")
		}
	}
	if from.Work == nil || from.Work.Folder == "" {
		return no("This run left no work to go on with. Retry starts from the beginning.")
	}
	if !from.Work.Saved && from.Work.SecretsLost {
		return no("The work of this run is only in its folder on its computer, and can't get onto a branch any more. The computer's owner can take from there what is needed. Retry starts from the beginning.")
	}
	if !from.Work.Saved {
		return no("The work of this run isn't saved on a branch yet. Its computer tries that again when it starts.")
	}
	if has != from.ComputerID {
		if err := tx.QueryRow(ctx, "SELECT name FROM computers WHERE id = $1", from.ComputerID).Scan(&computer); err != nil {
			return Run{}, Run{}, err
		}
		return no("The work is on " + computer + ", and " + agent + " doesn't work there any more. Retry starts from the beginning.")
	}
	return chosen, from, nil
}

// accepter is the name of the person who accepted this run, or empty.
func accepter(ctx context.Context, tx pgx.Tx, runID string) (name string, err error) {
	err = tx.QueryRow(ctx, "SELECT coalesce((SELECT name FROM users WHERE id = accepted_by), '') FROM runs WHERE id = $1", runID).Scan(&name)
	return name, err
}

// overtaken says why a person who still looks at this run is too late, or nothing. A newer run that ended
// before any computer took it doesn't count, because it changed nothing. For a person who accepts, one that
// ended without a result doesn't count either: its agent failed, or somebody stopped it.
func overtaken(ctx context.Context, tx pgx.Tx, run Run, accepts bool) (reason string, err error) {
	name, err := accepter(ctx, tx, run.ID)
	if err != nil {
		return "", err
	}
	if name != "" {
		return name + " has already accepted this.", nil
	}
	var further bool
	err = tx.QueryRow(ctx, `
		SELECT u.name, r.continues_id IS NOT NULL FROM runs AS r JOIN users AS u ON u.id = r.starter_id
		WHERE r.workspace_id = $1 AND r.ticket_id = $2 AND r.number > $3 AND (r.ended_at IS NULL OR r.state = 'finished' OR r.taken_at IS NOT NULL AND NOT $4) ORDER BY r.number LIMIT 1`, run.WorkspaceID, run.TicketID, run.Number, accepts).Scan(&name, &further)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", err
	case further && run.State == Finished:
		return name + " has already sent this back.", nil
	}
	return "There is a newer run.", nil
}

// addComments adds to an offer what a follow-up run gets besides the ticket.
func (o *Offer) addComments(ctx context.Context, tx pgx.Tx, workspaceID, ticketID string, wish wish) (from Run, err error) {
	chosen, from, err := basis(ctx, tx, workspaceID, ticketID, o.AgentID, wish.run)
	if err != nil {
		return Run{}, err
	}
	list, err := comments(ctx, tx, "WHERE (c.run_id = ANY ($1::uuid[]) OR c.sent_with = ANY ($1::uuid[])) AND NOT "+sent, []string{from.ID, chosen.ID})
	if err != nil {
		return Run{}, err
	}
	ids := []string{}
	for _, one := range list {
		if !wish.all && !slices.Contains(wish.comments, one.ID) || slices.Contains(wish.leaveOut, one.ID) {
			continue
		}
		ids = append(ids, one.ID)
		sum := md5.Sum([]byte(one.Text))
		o.Gets.Parts = append(o.Gets.Parts, Part{Kind: "comment", CommentID: one.ID, Author: one.AuthorName, SentAt: &one.CreatedAt, Place: one.Place, Text: one.Text, Original: hex.EncodeToString(sum[:])})
	}
	if len(ids) == 0 && chosen.State == Finished {
		return Run{}, tickets.CantContinue("Write a comment first, so that " + o.AgentName + " knows what to change.")
	}
	o.Continues, o.Comments = chosen.ID, strings.Join(ids, ",")
	return from, nil
}

// commentsGone is true if a run must wait, because people deleted or changed all comments that it was to get.
const commentsGone = `(EXISTS (SELECT 1 FROM run_parts AS p WHERE p.run_id = runs.id AND p.kind = 'comment')
	AND NOT EXISTS (SELECT 1 FROM run_parts AS p WHERE p.run_id = runs.id AND p.kind = 'comment' AND NOT ` + changed + `))`
