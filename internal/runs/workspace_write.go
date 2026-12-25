package runs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/tickets"
)

// An agent can write in two places: the thread of its ticket, and the project of its ticket. It can also
// suggest a change to another ticket, where a person decides. Everyone who can read what it writes sees
// its ticket too, see scopeOf and tickets.Suggest. What it writes starts nothing and calls nobody.

// These two end a change without saving anything.
var (
	errMayNot  = errors.New("the agent may not write this now")
	errWritten = errors.New("the agent has written this already")
)

// write does what the agent asked for, once. It was counted before. Everything is checked after the
// person, the channel, the thread or the project, and the run are locked. So when someone takes a right
// away, the agent has either written before that, or it can't any more.
func (s *Service) write(ctx context.Context, computer computers.Known, runID string, lookup Lookup) (Answer, error) {
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		run, err := one(ctx, tx, "WHERE id = $1 AND computer_id = $2", runID, computer.ID)
		if err != nil {
			return err
		}
		check := func() error {
			_, scope, err := s.ready(ctx, tx, computer, runID, "FOR UPDATE")
			if err != nil {
				return err
			}
			if scope == nil {
				return errMayNot
			}
			var done bool // by the same request, whose answer got lost
			if err := tx.QueryRow(ctx, "SELECT done FROM run_requests WHERE run_id = $1 AND number = $2", runID, lookup.Number).Scan(&done); err != nil {
				return err
			}
			if done {
				return errWritten
			}
			return nil
		}
		var messageID string
		ticketID := run.TicketID
		switch lookup.Kind {
		case comment:
			messageID, err = postComment(ctx, tx, run, lookup.Text, check)
		case suggestChange:
			ticketID, err = s.suggest(ctx, tx, computer, run, lookup, check)
		default:
			var name string
			if err := tx.QueryRow(ctx, "SELECT name FROM agents WHERE id = $1", run.AgentID).Scan(&name); err != nil {
				return err
			}
			maker := tickets.Maker{AgentID: run.AgentID, Name: name, RunID: run.ID, Check: check}
			ticketID, err = tickets.Make(ctx, tx, run.WorkspaceID, run.StarterID, run.ProjectID, lookup.About, lookup.Text, maker)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE run_requests SET done = true, found = 1, message_id = NULLIF($3, '')::uuid, ticket_id = $4 WHERE run_id = $1 AND number = $2",
			runID, lookup.Number, messageID, ticketID)
		return err
	})
	for _, no := range []error{errMayNot, members.ErrNotFound, channels.ErrNotFound, channels.ErrArchived, messages.ErrNotFound, projects.ErrNotFound,
		tickets.ErrNotFound, tickets.ErrInvalidLabel, tickets.ErrNothingNew} {
		if errors.Is(err, no) {
			return Answer{State: Unavailable}, nil
		}
	}
	if err != nil && !errors.Is(err, errWritten) {
		return Answer{}, fmt.Errorf("write for an agent: %w", err)
	}
	answer := Answer{State: Done}
	if lookup.Kind == createTicket {
		var made FoundTicket
		err = s.db.QueryRow(ctx, `
			SELECT p.prefix || '-' || t.number, t.title, t.status, t.priority, t.thread_id::text
			FROM run_requests AS q JOIN tickets AS t ON t.id = q.ticket_id JOIN projects AS p ON p.id = t.project_id
			WHERE q.run_id = $1 AND q.number = $2`, runID, lookup.Number).Scan(&made.Name, &made.Title, &made.Status, &made.Priority, &made.ThreadID)
		if err != nil {
			return Answer{}, fmt.Errorf("find the ticket of an agent: %w", err)
		}
		answer.Tickets = []FoundTicket{made}
	}
	return answer, nil
}

// suggest writes down a change to another ticket, which the agent names like APP-12.
func (s *Service) suggest(ctx context.Context, tx pgx.Tx, computer computers.Known, run Run, lookup Lookup, check func() error) (ticketID string, err error) {
	// First only to find the ticket. Everything is checked again once it's locked.
	_, scope, err := s.ready(ctx, tx, computer, run.ID, "")
	if err != nil {
		return "", err
	}
	if scope == nil {
		return "", errMayNot
	}
	_, ticketID, err = ticket(ctx, tx, run, scope, lookup.About)
	if errors.Is(err, ErrNotFound) {
		return "", errMayNot
	}
	if err != nil {
		return "", err
	}
	wanted := lookup.Change
	if wanted.Description, err = messages.NamesIn(ctx, tx, run.WorkspaceID, wanted.Description); err != nil {
		return "", err
	}
	return ticketID, tickets.Suggest(ctx, tx, run.WorkspaceID, run.StarterID, ticketID, wanted, tickets.Maker{RunID: run.ID, Check: check})
}

// postComment writes in the thread of the run's ticket. check locks the run, so it comes after the thread.
func postComment(ctx context.Context, tx pgx.Tx, run Run, text string, check func() error) (messageID string, err error) {
	if _, err := members.Lock(ctx, tx, run.WorkspaceID, run.StarterID); err != nil {
		return "", err
	}
	var channelID, firstID string
	err = tx.QueryRow(ctx, "SELECT m.channel_id::text, m.id::text FROM tickets AS t JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id WHERE t.id = $1",
		run.TicketID).Scan(&channelID, &firstID)
	if err != nil {
		return "", err
	}
	place, err := messages.LockPlace(ctx, tx, run.WorkspaceID, channelID, run.StarterID, firstID)
	if err != nil {
		return "", err
	}
	if err := check(); err != nil {
		return "", err
	}
	return place.PostComment(ctx, run.ID, run.StarterID, run.AgentID, text)
}
