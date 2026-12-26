package runs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/inbox"
	"workbench/internal/tickets"
)

// follow is the second step after a run was taken, was paused or has ended: its ticket gets the status that fits, and
// its thread gets a line. If it fails, Check repeats it. So a problem with the ticket can't keep a run open, or make it end twice.
func (s *Service) follow(ctx context.Context, run Run) error {
	err := s.log.Save(ctx, run.WorkspaceID, func(tx pgx.Tx) error {
		held, err := tickets.Hold(ctx, tx, run.WorkspaceID, run.TicketID)
		if err != nil {
			return err
		}
		now, err := one(ctx, tx, "WHERE id = $1 AND told <> state FOR UPDATE", run.ID)
		if errors.Is(err, ErrNotFound) {
			return nil // someone else was faster
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE runs SET told = state WHERE id = $1", now.ID); err != nil {
			return err
		}
		if now.TakenAt == nil && now.State == Stopped && now.Reason == ByPerson {
			// A withdrawal goes straight to Done items. Nothing ran or needs a thread post.
			held.Thread = nil
			return s.say(ctx, tx, held, now)
		}
		if now.TakenAt == nil || now.State == Working && now.Stretch > 1 {
			return nil // the second time, it only goes on
		}
		var newest bool
		err = tx.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 FROM runs WHERE workspace_id = $1 AND ticket_id = $2 AND number > $3)", now.WorkspaceID, now.TicketID, now.Number).Scan(&newest)
		if err != nil {
			return err
		}
		if newest {
			if err := s.move(ctx, tx, held, now); err != nil {
				return err
			}
		}
		return s.say(ctx, tx, held, now)
	})
	if err != nil {
		return fmt.Errorf("move the ticket of run %s: %w", run.ID, err)
	}
	return nil
}

func (s *Service) move(ctx context.Context, tx pgx.Tx, held tickets.Held, run Run) error {
	status := tickets.InProgress // also after an error, because someone must look at it
	if run.State == Finished {
		status = tickets.InReview
	}
	if moved, err := held.Follow(ctx, run.AgentID, status); err != nil || !moved {
		return err
	}
	return record(ctx, tx, run.WorkspaceID, run.ID)
}

// say writes a line about the run into its ticket's thread. We write it, never the agent, so a tricked
// agent can't talk to people there. It has nothing that the agent or its computer wrote, only a number.
// The person who started the run finds the end in their inbox, and before that each question, if they can
// still see the ticket and didn't stop the run themselves. Only the owner of the computer finds a request
// for a command or a tool there, because nobody else can decide about it. It's the last step, because of the inbox.
func (s *Service) say(ctx context.Context, tx pgx.Tx, held tickets.Held, run Run) error {
	var agent, stopper string
	err := tx.QueryRow(ctx, "SELECT a.name, coalesce(r.stop_asked_by::text, '') FROM runs AS r JOIN agents AS a ON a.id = r.agent_id WHERE r.id = $1", run.ID).Scan(&agent, &stopper)
	if err != nil {
		return err
	}
	if run.State == Paused {
		// Nobody is needed if somebody has just answered, or if only the computer couldn't go on.
		var has bool
		if err := tx.QueryRow(ctx, "SELECT "+answered+" FROM runs WHERE id = $1", run.ID).Scan(&has); err != nil || has {
			return err
		}
	}
	line := agent + " " + lines[run.State] + " " + held.Name
	if held.Thread != nil {
		forAll := line
		if run.State == Paused { // most of those who read the thread can't answer
			forAll = agent + " has a question on " + held.Name
		}
		if err := held.Thread.PostRun(ctx, run.ID, run.StarterID, forAll+changedFiles(run), run.State == Working); err != nil {
			return err
		}
	}
	if run.State == Working {
		return nil
	}
	// NoRight can also mean that someone lost sight of the ticket.
	if run.State == Stopped && run.Reason == NoRight {
		may, err := s.rights.MayUse(ctx, tx, run.WorkspaceID, run.StarterID, run.AgentID)
		if err != nil {
			return err
		}
		if !may {
			line = agent + " isn't shared with you any more, so it was stopped on " + held.Name // the title comes behind it
		}
	}
	kind, people := tickets.RunEnded, []string{run.StarterID}
	if run.State == Paused {
		kind = tickets.RunAsks
		if people, err = askedPeople(ctx, tx, run); err != nil {
			return err
		}
	}
	if err := endAsks(ctx, tx, run); err != nil {
		return err
	}
	if run.State != Stopped {
		stopper = "" // it ended in another way before the stop arrived
	}
	news := inbox.News{
		Kind: kind, People: people, By: stopper, ChannelID: held.Home, Done: run.TakenAt == nil,
		About: aboutRun(run), Text: line, // without the title, see WithTitles
	}
	if held.Channel != held.Home {
		news.OtherID = held.Channel
	}
	return inbox.Add(ctx, tx, run.WorkspaceID, news)
}

// askedPeople returns who hears about the newest question of a run: only somebody who can answer it. That is
// the starter, and for a command or a tool the owner of the computer.
func askedPeople(ctx context.Context, tx pgx.Tx, run Run) (people []string, err error) {
	err = tx.QueryRow(ctx, `
		SELECT ARRAY[CASE WHEN (SELECT q.kind FROM run_questions AS q WHERE q.run_id = r.id ORDER BY q.number DESC LIMIT 1) <> 'question'
			THEN c.user_id ELSE $2::uuid END]::text[]
		FROM runs AS r JOIN computers AS c ON c.id = r.computer_id WHERE r.id = $1`,
		run.ID, run.StarterID).Scan(&people)
	if err != nil {
		return nil, fmt.Errorf("look for who can answer: %w", err)
	}
	return people, nil
}

// endAsks takes the questions of a run out of the inboxes, because nobody has to do anything any more.
// Like everything about the inbox, it comes last.
func endAsks(ctx context.Context, tx pgx.Tx, run Run) error {
	rows, _ := tx.Query(ctx, "SELECT DISTINCT user_id::text FROM inbox_items WHERE workspace_id = $1 AND kind = $2 AND about = $3 ORDER BY 1",
		run.WorkspaceID, tickets.RunAsks, aboutRun(run)) // CollectRows reports the error
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("look for who was asked: %w", err)
	}
	for _, person := range people {
		if err := inbox.EndAbout(ctx, tx, run.WorkspaceID, tickets.RunAsks, aboutRun(run), person); err != nil {
			return err
		}
	}
	return nil
}

// endLate does that for a request about which nobody decided in time, because nothing else happens then.
func (s *Service) endLate(ctx context.Context, run Run) error {
	const late = "SELECT " + decided + " AND EXISTS (SELECT 1 FROM inbox_items WHERE workspace_id = $2 AND kind = $3 AND about = $4) FROM runs WHERE id = $1"
	var is bool
	err := s.db.QueryRow(ctx, late, run.ID, run.WorkspaceID, tickets.RunAsks, aboutRun(run)).Scan(&is)
	if err != nil || !is {
		return err
	}
	return s.log.Save(ctx, run.WorkspaceID, func(tx pgx.Tx) error {
		if _, err := one(ctx, tx, "WHERE id = $1 FOR UPDATE", run.ID); err != nil {
			return err
		}
		// Its agent may have asked something new just now.
		if err := tx.QueryRow(ctx, late, run.ID, run.WorkspaceID, tickets.RunAsks, aboutRun(run)).Scan(&is); err != nil || !is {
			return err
		}
		return resolveAsk(ctx, tx, run, "")
	})
}

// Keep the outcome where the original question was, without repeating the answer.
func resolveAsk(ctx context.Context, tx pgx.Tx, run Run, by string) error {
	var ticket string
	err := tx.QueryRow(ctx, `SELECT p.prefix || '-' || t.number FROM tickets AS t
		JOIN projects AS p ON p.id = t.project_id WHERE t.workspace_id = $1 AND t.id = $2`,
		run.WorkspaceID, run.TicketID).Scan(&ticket)
	if err != nil {
		return err
	}
	line := by + " answered on " + ticket
	if by == "" {
		line = "Nobody decided in time on " + ticket + ". The request was refused"
	}
	return inbox.Resolve(ctx, tx, run.WorkspaceID, tickets.RunAsks, aboutRun(run), tickets.RunAnswered, line)
}

// aboutRun is what the page needs to open a run from the inbox.
func aboutRun(run Run) string {
	return fmt.Sprintf("%s/%s/%d", run.ProjectID, run.TicketID, run.Number)
}

// lines say what a run did, between the names of the agent and the ticket.
var lines = map[State]string{
	Working:     "started on",
	Paused:      "needs you on",
	Finished:    "finished",
	Failed:      "failed on",
	Stopped:     "was stopped on",
	Interrupted: "was interrupted on",
}

// changedFiles is the end of a line. The number is only what a person's computer says, so the line leaves
// out one that can't be right.
func changedFiles(run Run) string {
	const most = 100_000
	switch {
	case run.State == Working || run.State == Paused || run.Work == nil || run.Work.Files < 1 || run.Work.Files > most:
		return ""
	case run.Work.Files == 1:
		return ". 1 file changed"
	}
	return fmt.Sprintf(". %d files changed", run.Work.Files)
}

// followAll does every second step that is still open.
func (s *Service) followAll(ctx context.Context) error {
	rows, _ := s.db.Query(ctx, selectRuns+"WHERE told <> state ORDER BY id") // CollectRows reports the error
	behind, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Run])
	if err != nil {
		return fmt.Errorf("look for tickets to move: %w", err)
	}
	var problems []error
	for _, run := range behind {
		problems = append(problems, s.follow(ctx, run))
	}
	return errors.Join(problems...)
}
