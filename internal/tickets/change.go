package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/projects"
)

var (
	ErrInvalidStatus   = errors.New("no such status")
	ErrInvalidPriority = errors.New("no such priority")
	// ErrInvalidAssignee also covers people who can't see the ticket.
	ErrInvalidAssignee = errors.New("a ticket can only be assigned to someone who can see it")
	// ErrChangedMeanwhile protects a title that the person hasn't seen yet.
	ErrChangedMeanwhile = errors.New("someone else changed the title in the meantime")
	// ErrNoStart means that somebody said yes to a start, but the ticket has another status, agent or run now.
	ErrNoStart = errors.New("the ticket was moved in the meantime, so no agent can start on it")
	// ErrDescriptionChanged protects a description that the person hasn't seen yet.
	ErrDescriptionChanged = errors.New("someone else changed the description in the meantime")
	errTwoAssignees       = fmt.Errorf("%w, and only to one", ErrInvalidAssignee)
)

// Changes says what to change. A field that is nil stays as it is.
type Changes struct {
	Title       *string
	TitleFrom   *string // the title that the new one started from
	Description *string
	// DescriptionVersion is the version that the new description started from.
	DescriptionVersion int
	Status             *Status
	Priority           *Priority
	AssigneeID         *string // empty for nobody
	AgentID            *string // instead of a person. Empty for nobody
	// Labels by their IDs. One that the ticket already has, or doesn't have, changes nothing.
	AddLabels, RemoveLabels []string
	Place                   *Place // without one, a ticket with a new status goes to the top of that column
	Yes                     *Yes   // needed if this starts an agent
	Seen                    Seen   // what the yes was based on
	Stop                    string // the run that the person agreed to stop, or empty
	suggestedBy             string // the agent whose suggestion the person accepts, or empty
}

// clean checks everything that can be checked without the database.
func (c *Changes) clean() error {
	if c.Title != nil {
		title, ok := projects.CleanLine(*c.Title, titleLimit)
		if !ok {
			return ErrInvalidTitle
		}
		c.Title = &title
	}
	if c.Description != nil {
		description, err := cleanDescription(*c.Description)
		if err != nil {
			return err
		}
		c.Description = &description
	}
	if c.Status != nil && !slices.Contains(statuses, *c.Status) {
		return ErrInvalidStatus
	}
	if c.Priority != nil && !c.Priority.Known() {
		return ErrInvalidPriority
	}
	if c.AssigneeID != nil && c.AgentID != nil {
		return errTwoAssignees
	}
	for _, assignee := range []**string{&c.AssigneeID, &c.AgentID} {
		if *assignee != nil && **assignee != "" {
			var id pgtype.UUID
			if id.Scan(**assignee) != nil {
				return ErrInvalidAssignee
			}
			text := id.String()
			*assignee = &text
		}
	}
	var ok, alsoOK bool
	c.AddLabels, ok = cleanLabels(c.AddLabels)
	c.RemoveLabels, alsoOK = cleanLabels(c.RemoveLabels)
	if !ok || !alsoOK {
		return ErrInvalidLabel
	}
	return nil
}

// Change changes fields of a ticket and writes its history. Everyone who can see a ticket may change it.
// Of two people who change the same field, the last one wins, except for a description.
func (s *Service) Change(ctx context.Context, workspaceID, ticketID, userID string, changes Changes) (Ticket, error) {
	if err := changes.clean(); err != nil {
		return Ticket{}, err
	}
	var id pgtype.UUID
	if id.Scan(ticketID) != nil {
		return Ticket{}, ErrNotFound // it isn't even an ID
	}
	var changed Ticket
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) (err error) {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		changed, err = s.change(ctx, tx, workspaceID, userID, id, changes)
		return err
	})
	if err != nil {
		return Ticket{}, fmt.Errorf("change ticket: %w", err)
	}
	return changed, nil
}

// change is the only way to change a ticket. So no change can miss the history or the live update.
func (s *Service) change(ctx context.Context, tx pgx.Tx, workspaceID, userID string, id pgtype.UUID, changes Changes) (Ticket, error) {
	before, home, err := lockForChange(ctx, tx, workspaceID, userID, id, changes.AssigneeID != nil && *changes.AssigneeID != "")
	if err != nil {
		return Ticket{}, err
	}
	after, lines, err := apply(before, changes)
	if err != nil {
		return Ticket{}, err
	}
	if changes.Yes != nil && changes.Yes.Continues != "" {
		if err := s.mayContinue(ctx, tx, workspaceID, before, after, changes.Yes.Continues); err != nil {
			return Ticket{}, err
		}
	}
	labels, err := changeLabels(ctx, tx, workspaceID, before, changes)
	if err != nil {
		return Ticket{}, err
	}
	lines = append(lines, labels...)
	if changes.Place != nil || after.Status != before.Status {
		var wanted Place
		if changes.Place != nil {
			wanted = *changes.Place
		}
		if after.Place, err = findPlace(ctx, tx, workspaceID, userID, before, after.Status, wanted); err != nil {
			return Ticket{}, err
		}
	}
	// A new place in the same column isn't in the history. So many moves would hide what matters.
	if len(lines) == 0 && after.Place == before.Place {
		return before, nil
	}
	// The yes was for the ticket that the person saw. Now it could stop an agent that someone else has just
	// started, or pay for the same work twice.
	if changes.Yes != nil {
		now := Seen{Status: before.Status, AgentID: before.AgentID}
		// The project is locked, so no run can begin until this is saved.
		if err := tx.QueryRow(ctx, "SELECT coalesce(max(number), 0) FROM runs WHERE workspace_id = $1 AND ticket_id = $2", workspaceID, id).Scan(&now.Run); err != nil {
			return Ticket{}, fmt.Errorf("find the newest run: %w", err)
		}
		if changes.Seen != now || !starts(before, after) {
			return Ticket{}, ErrNoStart
		}
	}
	if after.AssigneeID != before.AssigneeID && after.AssigneeID != "" {
		if err := checkAssignee(ctx, tx, workspaceID, after.AssigneeID, home, before.ChannelID); err != nil {
			return Ticket{}, err
		}
		if err := messages.FollowTicket(ctx, tx, workspaceID, before.ChannelID, before.ThreadID, after.AssigneeID); err != nil {
			return Ticket{}, err
		}
	}
	if after.AgentID != before.AgentID && after.AgentID != "" {
		if s.runs == nil {
			return Ticket{}, ErrInvalidAssignee
		}
		if err := s.runs.MayWork(ctx, tx, workspaceID, before.ID, after.AgentID, userID); err != nil {
			return Ticket{}, err
		}
	}
	if err := write(ctx, tx, workspaceID, id, after, lines, author{person: userID, suggester: changes.suggestedBy}); err != nil {
		return Ticket{}, err
	}
	if err := s.moveRun(ctx, tx, workspaceID, userID, before, after, changes); err != nil {
		return Ticket{}, err
	}
	if _, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: home}); err != nil {
		return Ticket{}, err
	}
	if err := tellBlocked(ctx, tx, workspaceID, home, before, after); err != nil {
		return Ticket{}, err
	}
	about := after.ProjectID + "/" + after.ID + "/"
	if after.AssigneeID != "" && (before.AwaitingDecision || before.NeedsAttention) {
		err = inbox.SettleForAll(ctx, tx, workspaceID, RunEnded, about)
	} else if after.Status != before.Status {
		err = inbox.Settle(ctx, tx, workspaceID, RunEnded, about, userID)
	}
	if err != nil {
		return Ticket{}, err
	}
	if after.Status != before.Status {
		if err := tellCreator(ctx, tx, workspaceID, userID, home, before, after); err != nil {
			return Ticket{}, err
		}
	}
	if err := tellAssignees(ctx, tx, workspaceID, userID, home, before, after); err != nil { // the last step, because of its locks
		return Ticket{}, err
	}
	return look(ctx, tx, workspaceID, userID, id)
}

// author is who made a change: a person, or an agent. The suggester is the agent whose idea it was, if a
// person accepted one.
type author struct{ person, agent, suggester string }

// write saves a changed ticket and its history.
func write(ctx context.Context, tx pgx.Tx, workspaceID string, id pgtype.UUID, after Ticket, lines []Line, by author) error {
	// All lines of one save have the same time. The page joins them by it.
	var changedAt time.Time
	// It counts as finished from the moment it was done or cancelled, whichever came first.
	err := tx.QueryRow(ctx, `
		UPDATE tickets SET title = $3, description = $4, status = $5, priority = $6, assignee_id = NULLIF($7, '')::uuid,
			version = version + 1, description_version = $8, place = $10,
			finished_at = CASE WHEN $9 THEN coalesce(finished_at, clock_timestamp()) END, agent_id = NULLIF($11, '')::uuid
		WHERE workspace_id = $1 AND id = $2 RETURNING clock_timestamp()`,
		workspaceID, id, after.Title, after.Description, after.Status, after.Priority, after.AssigneeID, after.DescriptionVersion, after.Status.finished(), after.Place, after.AgentID).Scan(&changedAt)
	if err != nil {
		return err
	}
	for _, line := range lines {
		_, err := tx.Exec(ctx, `
			INSERT INTO ticket_changes (workspace_id, ticket_id, number, person_id, agent_id, field, old_value, new_value, suggested_by, changed_at)
			SELECT $1, $2, coalesce(max(number), 0) + 1, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5, NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, '')::uuid, $9
			FROM ticket_changes WHERE workspace_id = $1 AND ticket_id = $2`, workspaceID, id, by.person, by.agent, line.Field, line.From, line.To, by.suggester, changedAt)
		if err != nil {
			return fmt.Errorf("write history: %w", err)
		}
	}
	return nil
}

// moveRun starts a run when a ticket reaches Todo with an agent, whichever came last. It stops the run
// when somebody takes the agent off, or when the ticket leaves Todo. Only a run that works may go on in
// In progress. An agent that has begun stops only if the person agreed to stop that very run.
func (s *Service) moveRun(ctx context.Context, tx pgx.Tx, workspaceID, userID string, before, after Ticket, changes Changes) error {
	if s.runs == nil {
		return nil
	}
	other := before.AgentID != after.AgentID
	if before.AgentID != "" && (other || after.Status != Todo) {
		onlyWaiting := !other && after.Status == InProgress // one that works belongs there
		if err := s.runs.StopTicket(ctx, tx, workspaceID, userID, before.ID, onlyWaiting, changes.Stop); err != nil {
			return err
		}
	}
	if starts(before, after) {
		return s.runs.StartTicket(ctx, tx, workspaceID, before.ProjectID, before.ID, after.AgentID, userID, changes.Yes)
	}
	return nil
}

// starts says whether an agent begins to work because of a change.
func starts(before, after Ticket) bool {
	return after.AgentID != "" && after.Status == Todo && (before.AgentID != after.AgentID || before.Status != Todo)
}

// StopRun is for a person who presses Stop. If the run was still waiting, its ticket goes to Backlog.
// Otherwise it would be in Todo with nothing coming.
func (s *Service) StopRun(ctx context.Context, workspaceID, userID, runID string) error {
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
		// Nobody can change the tickets of an archived project, but its runs still cost money.
		archived := errors.Is(err, channels.ErrArchived)
		if err != nil && !archived {
			return err
		}
		waited, changed, err := s.runs.StopRun(ctx, tx, workspaceID, userID, runID)
		if err != nil || !changed {
			return err
		}
		if waited && !archived && ticket.Status == Todo {
			backlog := Backlog
			_, err := s.change(ctx, tx, workspaceID, userID, id, Changes{Status: &backlog})
			return err
		}
		_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: home})
		return err
	})
	if err != nil {
		return fmt.Errorf("stop run: %w", err)
	}
	return nil
}

// lock finds a ticket and locks its channels and then its project. The project's lock covers all of its
// tickets. Until the change is saved, nobody else can change the ticket, and its channels can't be archived.
// Today the home channel's lock alone would do. But whoever holds only the project must be safe too.
func lock(ctx context.Context, tx pgx.Tx, workspaceID, userID string, id pgtype.UUID) (ticket Ticket, home string, err error) {
	return lockForChange(ctx, tx, workspaceID, userID, id, false)
}

func lockForChange(ctx context.Context, tx pgx.Tx, workspaceID, userID string, id pgtype.UUID, assigning bool) (ticket Ticket, home string, err error) {
	// First only to learn the project and the channels, which never change.
	if ticket, err = look(ctx, tx, workspaceID, userID, id); err != nil {
		return Ticket{}, "", err
	}
	project, err := projects.Find(ctx, tx, workspaceID, ticket.ProjectID, userID)
	if errors.Is(err, projects.ErrNotFound) {
		return Ticket{}, "", ErrNotFound // the person lost sight of it a moment ago
	}
	if err != nil {
		return Ticket{}, "", err
	}
	home = project.HomeChannelID
	both := []string{home, ticket.ChannelID}
	slices.Sort(both) // the lowest ID first, as everywhere
	archived := false
	for _, channelID := range slices.Compact(both) {
		channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen)
		if errors.Is(err, channels.ErrNotFound) {
			return Ticket{}, "", ErrNotFound
		}
		if err != nil {
			return Ticket{}, "", err
		}
		archived = archived || channelID == home && channel.Archived // that makes the whole project read-only
	}
	if archived {
		return Ticket{}, home, channels.ErrArchived
	}
	if assigning { // As in insert, lock the first message before the project.
		if _, err := messages.LockThread(ctx, tx, workspaceID, ticket.ChannelID, ticket.ThreadID); err != nil {
			return Ticket{}, "", err
		}
	}
	if err := projects.Lock(ctx, tx, workspaceID, project.ID); err != nil {
		return Ticket{}, "", err
	}
	// Again, because someone else may have changed it while this waited.
	ticket, err = look(ctx, tx, workspaceID, userID, id)
	return ticket, home, err
}

// apply works out the ticket after the changes, and a line of history for each field that is different.
func apply(before Ticket, changes Changes) (after Ticket, lines []Line, err error) {
	after = before
	add := func(field, from, to string) { lines = append(lines, Line{Field: field, From: from, To: to}) }
	if changes.Title != nil && *changes.Title != before.Title {
		if changes.TitleFrom != nil && *changes.TitleFrom != before.Title {
			return Ticket{}, nil, ErrChangedMeanwhile
		}
		after.Title = *changes.Title
		add("title", before.Title, after.Title)
	}
	if changes.Description != nil && *changes.Description != before.Description {
		if changes.DescriptionVersion != before.DescriptionVersion {
			return Ticket{}, nil, ErrDescriptionChanged
		}
		after.Description = *changes.Description
		after.DescriptionVersion++
		add("description", "", "") // see the table
	}
	// A person taking over the work ends the review without accepting the result.
	if before.AwaitingDecision && changes.AssigneeID != nil && *changes.AssigneeID != "" && changes.Status == nil {
		status := InProgress
		changes.Status = &status
	}
	if changes.Status != nil && *changes.Status != before.Status {
		after.Status = *changes.Status
		add("status", string(before.Status), string(after.Status))
	}
	if changes.Priority != nil && *changes.Priority != before.Priority {
		after.Priority = *changes.Priority
		add("priority", string(before.Priority), string(after.Priority))
	}
	if changes.AssigneeID != nil {
		after.AssigneeID, after.AgentID = *changes.AssigneeID, ""
	}
	if changes.AgentID != nil {
		after.AssigneeID, after.AgentID = "", *changes.AgentID
	}
	if after.AssigneeID != before.AssigneeID || after.AgentID != before.AgentID {
		add("assignee", before.AssigneeID+before.AgentID, after.AssigneeID+after.AgentID) // one of them is empty
	}
	return after, lines, nil
}

// checkAssignee makes sure that the person is a member and can see both channels, as everyone who sees the
// ticket. Someone who loses access later stays assigned.
func checkAssignee(ctx context.Context, tx pgx.Tx, workspaceID, personID, home, thread string) error {
	var ok bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = $2 AND removed_at IS NULL)
			AND $3 IN (SELECT channel_id FROM visible_channels($1, $2))
			AND $4 IN (SELECT channel_id FROM visible_channels($1, $2))`, workspaceID, personID, home, thread).Scan(&ok)
	if err == nil && !ok {
		err = ErrInvalidAssignee
	}
	return err
}

// Line is one change in the history of a ticket.
type Line struct {
	Number                     int // counts the changes of the ticket that this person may see
	Field                      string
	From, To                   string // empty for nobody, and always for a description. An assignee is a name, of a person, an agent or a label, and a linked ticket one such as "APP-12"
	PersonID, PersonName       string // empty if an agent did it
	AgentID, AgentName         string // empty if a person did it
	SuggesterID, SuggesterName string // the agent whose suggestion the person accepted, or empty
	ChangedAt                  time.Time
}

const historyPage = 50

// History returns the changes of a ticket, newest first. "before" is the number of the oldest line that the
// page already has, or 0 for the newest page.
//
// A line about a linked ticket is only there for people who can see that ticket. The numbers count only the
// lines that are there. A gap would say that something is hidden.
func (s *Service) History(ctx context.Context, workspaceID, ticketID, userID string, before int64) (lines []Line, earlier bool, err error) {
	ticket, err := s.Get(ctx, workspaceID, ticketID, userID)
	if err != nil {
		return nil, false, err
	}
	rows, _ := s.db.Query(ctx, `
		WITH linked AS (`+selectForLists+`
			AND t.id IN (SELECT coalesce(new_value, old_value)::uuid FROM ticket_changes WHERE workspace_id = $1 AND ticket_id = $3 AND field = ANY($6))
		), seen AS (
			SELECT row_number() OVER (ORDER BY c.number) AS place, c.*, p.prefix || '-' || linked.number AS other
			FROM ticket_changes AS c
			LEFT JOIN linked ON c.field = ANY($6) AND linked.id = coalesce(c.new_value, c.old_value)
			LEFT JOIN projects AS p ON p.workspace_id = $1 AND p.id::text = linked.project_id
			WHERE c.workspace_id = $1 AND c.ticket_id = $3 AND (c.field <> ALL($6) OR linked.id IS NOT NULL)
		)
		SELECT c.place, c.field, coalesce(old.name, old_agent.name, CASE WHEN c.old_value IS NOT NULL THEN c.other END, c.old_value, ''),
			coalesce(new.name, new_agent.name, CASE WHEN c.new_value IS NOT NULL THEN c.other END, c.new_value, ''),
			coalesce(c.person_id::text, ''), coalesce(person.name, ''), coalesce(c.agent_id::text, ''), coalesce(agent.name, ''), coalesce(suggester.id::text, ''), coalesce(suggester.name, ''), c.changed_at
		FROM seen AS c
		LEFT JOIN users AS person ON person.id = c.person_id
		LEFT JOIN agents AS agent ON agent.id = c.agent_id
		LEFT JOIN agents AS suggester ON suggester.id = c.suggested_by
		LEFT JOIN users AS old ON old.id = CASE WHEN c.field = 'assignee' THEN c.old_value::uuid END
		LEFT JOIN users AS new ON new.id = CASE WHEN c.field = 'assignee' THEN c.new_value::uuid END
		LEFT JOIN agents AS old_agent ON old_agent.id = CASE WHEN c.field = 'assignee' THEN c.old_value::uuid END
		LEFT JOIN agents AS new_agent ON new_agent.id = CASE WHEN c.field = 'assignee' THEN c.new_value::uuid END
		WHERE $4::bigint = 0 OR c.place < $4::bigint
		ORDER BY c.place DESC LIMIT $5`, workspaceID, userID, ticket.ID, before, historyPage+1, linkKinds) // CollectRows reports the error
	lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Line])
	if err != nil {
		return nil, false, fmt.Errorf("read history: %w", err)
	}
	if len(lines) > historyPage {
		return lines[:historyPage], true, nil
	}
	return lines, false, nil
}
