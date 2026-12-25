package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/projects"
)

// An agent can suggest a change to another ticket. It changes nothing by itself: a person who may change
// the ticket accepts it, and then it is that person's change, with their rights.

var (
	// ErrNoSuggestion also covers one that the run's ticket no longer allows, see fits.
	ErrNoSuggestion = errors.New("no such suggestion for this ticket")
	ErrDecided      = errors.New("someone has already decided about this suggestion")
	// ErrOutdated protects a change that someone made after the agent suggested its own.
	ErrOutdated = errors.New("the ticket has changed since the agent suggested this")
	// ErrNothingNew says that the ticket is already as the agent wants it.
	ErrNothingNew        = errors.New("the suggestion would change nothing")
	errInvalidSuggestion = errors.New("an agent can't suggest this")
)

// Suggested is what an agent wants to change. An empty field stays as it is. There is no field for the
// assignee, so an agent can't give work to anyone.
type Suggested struct {
	Title, Description    string
	Status                Status
	Priority              Priority
	AddLabel, RemoveLabel string // their names
}

// CleanSuggested checks everything that can be checked without the database.
func CleanSuggested(s Suggested) (Suggested, error) {
	var ok bool
	if s.Title != "" {
		if s.Title, ok = projects.CleanLine(s.Title, titleLimit); !ok {
			return s, ErrInvalidTitle
		}
	}
	var err error
	if s.Description, err = cleanDescription(s.Description); err != nil {
		return s, err
	}
	if s.Status != "" && !slices.Contains(statuses, s.Status) {
		return s, ErrInvalidStatus
	}
	if s.Priority != "" && !slices.Contains(priorities, s.Priority) {
		return s, ErrInvalidPriority
	}
	if s == (Suggested{}) || s.AddLabel != "" && s.AddLabel == s.RemoveLabel {
		return s, errInvalidSuggestion
	}
	return s, nil
}

// fits says whether the run "r" may suggest something for the ticket "t". Its starter must see both. And
// the same people must see both: either everything is public, or all of it is in one private channel. So
// nobody reads in a suggestion what they couldn't read before. It's asked when the agent suggests
// something, whenever someone looks, and when a person accepts.
const fits = `
	EXISTS (SELECT FROM members AS w WHERE w.workspace_id = r.workspace_id AND w.user_id = r.starter_id AND w.removed_at IS NULL)
	AND EXISTS (
		SELECT FROM tickets AS own
		JOIN projects AS own_project ON own_project.workspace_id = own.workspace_id AND own_project.id = own.project_id
		JOIN messages AS own_thread ON own_thread.workspace_id = own.workspace_id AND own_thread.id = own.thread_id
		JOIN projects AS its_project ON its_project.workspace_id = t.workspace_id AND its_project.id = t.project_id
		JOIN messages AS its_thread ON its_thread.workspace_id = t.workspace_id AND its_thread.id = t.thread_id
		JOIN channels AS a ON a.id = own_project.home_channel_id JOIN channels AS b ON b.id = own_thread.channel_id
		JOIN channels AS c ON c.id = its_project.home_channel_id JOIN channels AS d ON d.id = its_thread.channel_id
		WHERE own.workspace_id = r.workspace_id AND own.id = r.ticket_id AND own.id <> t.id AND t.workspace_id = r.workspace_id
			AND (NOT (a.private OR b.private OR c.private OR d.private) OR a.id = b.id AND a.id = c.id AND a.id = d.id)
			AND a.id IN (SELECT channel_id FROM visible_channels(r.workspace_id, r.starter_id))
	)`

// Suggest writes down what an agent wants to change, as a step of a change inside events.Log.Save.
// starterID is the person who started its run. wanted must come from CleanSuggested.
func Suggest(ctx context.Context, tx pgx.Tx, workspaceID, starterID, ticketID string, wanted Suggested, maker Maker) error {
	if _, err := members.Lock(ctx, tx, workspaceID, starterID); err != nil {
		return err
	}
	var id pgtype.UUID
	if id.Scan(ticketID) != nil {
		return ErrNotFound
	}
	ticket, home, err := lock(ctx, tx, workspaceID, starterID, id)
	if err != nil {
		return err
	}
	if err := maker.Check(); err != nil {
		return err
	}
	add, err := labelNamed(ctx, tx, ticket, workspaceID, wanted.AddLabel)
	if err != nil {
		return err
	}
	remove, err := labelNamed(ctx, tx, ticket, workspaceID, wanted.RemoveLabel)
	if err != nil {
		return err
	}
	// What is so already isn't worth a question.
	if wanted.Title == ticket.Title {
		wanted.Title = ""
	}
	if wanted.Description == ticket.Description {
		wanted.Description = ""
	}
	if wanted.Status == ticket.Status {
		wanted.Status = ""
	}
	if wanted.Priority == ticket.Priority {
		wanted.Priority = ""
	}
	if add.on {
		add.id = ""
	}
	if !remove.on {
		remove.id = ""
	}
	if wanted.Title == "" && wanted.Description == "" && wanted.Status == "" && wanted.Priority == "" && add.id == "" && remove.id == "" {
		return ErrNothingNew
	}
	made, err := tx.Exec(ctx, `
		INSERT INTO ticket_suggestions (workspace_id, ticket_id, run_id, title, old_title, description, old_description_version, status, old_status, priority, old_priority, add_label, remove_label)
		SELECT t.workspace_id, t.id, r.id, NULLIF($4, ''), CASE WHEN $4 <> '' THEN t.title END, NULLIF($5, ''), CASE WHEN $5 <> '' THEN t.description_version END,
			NULLIF($6, ''), CASE WHEN $6 <> '' THEN t.status END, NULLIF($7, ''), CASE WHEN $7 <> '' THEN t.priority END, NULLIF($8, '')::uuid, NULLIF($9, '')::uuid
		FROM tickets AS t, runs AS r WHERE t.workspace_id = $1 AND t.id = $2 AND r.id = $3 AND `+fits,
		workspaceID, id, maker.RunID, wanted.Title, wanted.Description, string(wanted.Status), string(wanted.Priority), add.id, remove.id)
	if err != nil {
		return fmt.Errorf("save a suggestion: %w", err)
	}
	if made.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: home})
	return err
}

type foundLabel struct {
	id string
	on bool // the ticket has it
}

// labelNamed finds a label of the ticket's project. Without a name, it finds nothing and that is fine.
func labelNamed(ctx context.Context, tx pgx.Tx, ticket Ticket, workspaceID, name string) (found foundLabel, err error) {
	if name == "" {
		return found, nil
	}
	err = tx.QueryRow(ctx, `
		SELECT l.id::text, EXISTS (SELECT FROM ticket_labels AS t WHERE t.workspace_id = l.workspace_id AND t.ticket_id = $3 AND t.label_id = l.id)
		FROM labels AS l WHERE l.workspace_id = $1 AND l.project_id = $2 AND lower(l.name) = lower($4)`, workspaceID, ticket.ProjectID, ticket.ID, name).Scan(&found.id, &found.on)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrInvalidLabel
	}
	return found, err
}

// Suggestion is a change that an agent suggested, and that waits for a person.
type Suggestion struct {
	ID                     string
	AgentID, AgentName     string
	StarterID, StarterName string // who started its run
	Run                    int    // the run's number
	RunTicketID, RunTicket string // the ticket of the run, and its name. Whoever sees the suggestion sees that ticket too
	RunProjectID           string
	MadeAt                 time.Time
	Changes                []SuggestedChange
}

// SuggestedChange is one field. From is what the ticket has now, and To what it would have.
type SuggestedChange struct {
	Field    string // as in the history
	From, To string // a label is its name: in To if it would be added, in From if it would be removed. Both are empty if the label is gone
	Outdated bool   // someone has changed this field since, so nobody can accept the suggestion
}

func (s Suggestion) outdated() bool {
	return slices.ContainsFunc(s.Changes, func(one SuggestedChange) bool { return one.Outdated })
}

// saved is a suggestion as the database has it.
type saved struct {
	ID, AgentID, AgentName, StarterID, StarterName string
	Run                                            int
	RunTicketID, RunTicket, RunProjectID           string
	MadeAt                                         time.Time
	State                                          string
	Title, OldTitle, Description                   string
	OldVersion                                     int
	Status, OldStatus, Priority, OldPriority       string
	AddID, AddName, RemoveID, RemoveName           string
}

const selectSuggestions = `
	SELECT s.id::text, g.id::text, g.name, u.id::text, u.name, r.number, o.id::text, p.prefix || '-' || o.number, o.project_id::text, s.made_at, s.state,
		coalesce(s.title, ''), coalesce(s.old_title, ''), coalesce(s.description, ''), coalesce(s.old_description_version, 0),
		coalesce(s.status, ''), coalesce(s.old_status, ''), coalesce(s.priority, ''), coalesce(s.old_priority, ''),
		coalesce(s.add_label::text, ''), coalesce(l.name, ''), coalesce(s.remove_label::text, ''), coalesce(m.name, '')
	FROM ticket_suggestions AS s
	JOIN tickets AS t ON t.workspace_id = s.workspace_id AND t.id = s.ticket_id
	JOIN runs AS r ON r.id = s.run_id
	JOIN agents AS g ON g.id = r.agent_id
	JOIN users AS u ON u.id = r.starter_id
	JOIN tickets AS o ON o.workspace_id = r.workspace_id AND o.id = r.ticket_id
	JOIN projects AS p ON p.workspace_id = o.workspace_id AND p.id = o.project_id
	LEFT JOIN labels AS l ON l.workspace_id = s.workspace_id AND l.id = s.add_label
	LEFT JOIN labels AS m ON m.workspace_id = s.workspace_id AND m.id = s.remove_label
	WHERE s.workspace_id = $1 AND s.ticket_id = $2 AND ` + fits

// on compares a suggestion with the ticket as it is now.
func (s saved) on(ticket Ticket) Suggestion {
	shown := Suggestion{
		ID: s.ID, AgentID: s.AgentID, AgentName: s.AgentName, StarterID: s.StarterID, StarterName: s.StarterName,
		Run: s.Run, RunTicketID: s.RunTicketID, RunTicket: s.RunTicket, RunProjectID: s.RunProjectID, MadeAt: s.MadeAt,
	}
	add := func(field, from, to string, outdated bool) {
		shown.Changes = append(shown.Changes, SuggestedChange{field, from, to, outdated})
	}
	if s.Title != "" {
		add("title", ticket.Title, s.Title, ticket.Title != s.OldTitle)
	}
	if s.Description != "" {
		add("description", ticket.Description, s.Description, ticket.DescriptionVersion != s.OldVersion)
	}
	if s.Status != "" {
		add("status", string(ticket.Status), s.Status, string(ticket.Status) != s.OldStatus)
	}
	if s.Priority != "" {
		add("priority", string(ticket.Priority), s.Priority, string(ticket.Priority) != s.OldPriority)
	}
	// Someone who added or removed the same label in the meantime wanted the same.
	if s.AddID != "" {
		add("labels", "", s.AddName, s.AddName == "")
	}
	if s.RemoveID != "" {
		add("labels", s.RemoveName, "", s.RemoveName == "")
	}
	return shown
}

// Suggestions returns what waits for a decision on a ticket that the person can see, the oldest first.
func (s *Service) Suggestions(ctx context.Context, workspaceID, ticketID, userID string) (list []Suggestion, err error) {
	var id pgtype.UUID
	if id.Scan(ticketID) != nil {
		return nil, ErrNotFound
	}
	// At one moment, so nobody loses sight of the ticket between the check and the reading.
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		ticket, err := look(ctx, tx, workspaceID, userID, id)
		if err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, selectSuggestions+" AND s.state = 'open' ORDER BY s.made_at, s.id", workspaceID, id) // CollectRows reports the error
		all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[saved])
		for _, one := range all {
			list = append(list, one.on(ticket))
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list suggestions: %w", err)
	}
	return list, nil
}

// Decide accepts or declines a suggestion, for a person who may change the ticket. If they accept, it is
// their change in every way. It has no yes for an agent, so it can't start one.
func (s *Service) Decide(ctx context.Context, workspaceID, ticketID, userID, suggestionID string, accept bool, stop string) (Ticket, error) {
	var id, wanted pgtype.UUID
	if id.Scan(ticketID) != nil {
		return Ticket{}, ErrNotFound
	}
	if wanted.Scan(suggestionID) != nil {
		return Ticket{}, ErrNoSuggestion
	}
	var after Ticket
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// The project's lock also lets only one person decide at a time.
		before, home, err := lock(ctx, tx, workspaceID, userID, id)
		if err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, selectSuggestions+" AND s.id = $3", workspaceID, id, wanted) // CollectExactlyOneRow reports the error
		found, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[saved])
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSuggestion
		}
		if err != nil {
			return err
		}
		if found.State != "open" {
			return ErrDecided
		}
		state := "declined"
		if accept {
			state = "accepted"
			if found.on(before).outdated() {
				return ErrOutdated
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE ticket_suggestions SET state = $2, decided_by = $3, decided_at = now() WHERE id = $1", wanted, state, userID); err != nil {
			return err
		}
		after = before
		if accept {
			changes := found.changes()
			changes.Stop = stop
			if err := changes.clean(); err != nil {
				return err
			}
			if after, err = s.change(ctx, tx, workspaceID, userID, id, changes); err != nil {
				return err
			}
		}
		if after.Version != before.Version {
			return nil // that told the open pages
		}
		_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: home})
		return err
	})
	if err != nil {
		return Ticket{}, fmt.Errorf("decide about a suggestion: %w", err)
	}
	return after, nil
}

func (s saved) changes() Changes {
	changes := Changes{suggestedBy: s.AgentID}
	if s.Title != "" {
		changes.Title = &s.Title
	}
	if s.Description != "" {
		changes.Description, changes.DescriptionVersion = &s.Description, s.OldVersion
	}
	if s.Status != "" {
		status := Status(s.Status)
		changes.Status = &status
	}
	if s.Priority != "" {
		priority := Priority(s.Priority)
		changes.Priority = &priority
	}
	if s.AddID != "" {
		changes.AddLabels = []string{s.AddID}
	}
	if s.RemoveID != "" {
		changes.RemoveLabels = []string{s.RemoveID}
	}
	return changes
}
