// Package tickets handles the tickets of a project. Each one has a thread, where people talk about it.
// The access check has already made sure that the person belongs to the workspace.
package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/projects"
)

const (
	titleLimit       = 200 // characters
	descriptionLimit = 10_000
)

var (
	ErrInvalidID          = errors.New("the ticket ID is not a UUID")
	ErrIDTaken            = errors.New("another ticket has this ID")
	ErrInvalidTitle       = errors.New("a title must have 1 to 200 characters, and one that can be seen")
	ErrInvalidDescription = errors.New("a description must have at most 10,000 characters")
	// ErrNotFound also covers tickets that the person can't see, so nobody can find out which exist.
	ErrNotFound = errors.New("no such ticket for this person")
)

// Status says how far a ticket is.
type Status string

const (
	Backlog    Status = "backlog"
	Todo       Status = "todo"
	InProgress Status = "in_progress"
	InReview   Status = "in_review"
	Done       Status = "done"
	Cancelled  Status = "cancelled"
)

var statuses = []Status{Backlog, Todo, InProgress, InReview, Done, Cancelled}

func (s Status) finished() bool { return s == Done || s == Cancelled }

// Priority says how much a ticket matters.
type Priority string

const (
	None   Priority = "none"
	Low    Priority = "low"
	Medium Priority = "medium"
	High   Priority = "high"
	Urgent Priority = "urgent"
)

var priorities = []Priority{None, Low, Medium, High, Urgent}

// Known reports whether there is such a priority.
func (p Priority) Known() bool { return slices.Contains(priorities, p) }

// Ticket is one piece of work in a project.
type Ticket struct {
	ID, ProjectID          string
	Number                 int // together with the project's prefix, this is its name, such as APP-12
	Title                  string
	Description            string // always empty in a list
	Status                 Status
	CreatorID, CreatorName string
	ChannelID, ThreadID    string // where people talk about it
	CreatedAt              time.Time

	Priority                 Priority
	AssigneeID, AssigneeName string // empty if it's no person's
	AssigneeLeft             bool   // this person can't see the ticket any more, after leaving the workspace or its private channel, or the agent is archived
	AgentID, AgentName       string // empty if it's no agent's. Never together with a person
	Version                  int    // goes up with every change
	DescriptionVersion       int    // goes up when the description changes
	Place                    string // sorts the tickets of one column, from the top
	Blocked                  bool   // an open ticket blocks it, maybe one that the person can't see
	AwaitingDecision         bool   // the assigned agent has a saved result waiting for review
	NeedsAttention           bool   // its agent has ended without finishing, and nobody has done anything about it yet
	LabelIDs                 string // with a comma between them, so that two tickets can be compared

	MakerID, MakerName string // the agent that made it, or empty. The creator started its run
	MadeInNumber       int    // that run's number. Zero if this person can't see its ticket
	MadeInID, MadeIn   string // the ticket of that run, which is in the same project, and its name
}

// Yes is what a person agreed to when they started an agent, because it costs money. If any of it isn't
// so any more, they are asked again.
type Yes struct {
	AgentID    string
	ComputerID string  // empty if the agent has none at the moment
	Text       string  // stands for everything that the agent gets to read
	Minutes    int     // the longest time
	Cost       float64 // the most it may cost in US$, as the coding tool estimates it
	Tool       string  // the coding tool, and so the company that gets the text
	Model      string  // empty for the coding tool's own choice, also the next one
	Level      string  // how much it thinks
	Continues  string  // the run that the agent goes on from, or empty
	Comments   string  // the IDs of the comments that it gets then, with commas between them
	Workspace  bool    // it may look things up in the workspace
}

// Seen is a ticket as a person saw it when they were asked whether an agent should start.
type Seen struct {
	Status  Status
	AgentID string // empty for none
	Run     int    // the number of its newest run, or 0. A whole run can pass and leave the other two as they were
}

// Runs is the queue of agent runs. All of these are steps of a change to a ticket. That change has locked
// the person and the project, and records its event only afterwards.
type Runs interface {
	// MayWork locks the agent, and returns an error if this person can't give it this ticket.
	MayWork(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, personID string) error
	// MayContinue returns CantContinue if nobody can go on from this run now.
	MayContinue(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, runID string) error
	// StartTicket starts nothing without a yes to exactly what would happen.
	StartTicket(ctx context.Context, tx pgx.Tx, workspaceID, projectID, ticketID, agentID, personID string, yes *Yes) error
	// StopTicket stops an agent that has begun only if agreed is its run.
	StopTicket(ctx context.Context, tx pgx.Tx, workspaceID, personID, ticketID string, onlyWaiting bool, agreed string) error
	// MayStop returns the ticket of a run that this person may stop or accept. It locks nothing.
	MayStop(ctx context.Context, tx pgx.Tx, workspaceID, personID, runID string) (ticketID string, err error)
	// StopRun says whether the run was still waiting, and whether this changed anything.
	StopRun(ctx context.Context, tx pgx.Tx, workspaceID, personID, runID string) (waited, changed bool, err error)
	// AcceptRun returns NotAcceptable if the run isn't what the person thinks. The caller checks the ticket.
	AcceptRun(ctx context.Context, tx pgx.Tx, workspaceID, personID, runID, commit string) (Accepted, error)
}

// Service does the work. Create it with New.
type Service struct {
	db   *pgxpool.Pool
	log  *events.Log
	runs Runs
}

// New returns the service. Without runs, no ticket can be given to an agent.
func New(db *pgxpool.Pool, log *events.Log, runs Runs) *Service {
	return &Service{db: db, log: log, runs: runs}
}

const latestOpenOrFinished = `SELECT * FROM runs WHERE workspace_id = t.workspace_id AND ticket_id = t.id AND (ended_at IS NULL OR state = 'finished')
		ORDER BY number DESC LIMIT 1`

const homeIsOpen = `NOT EXISTS (SELECT FROM channels AS c WHERE c.workspace_id = $1 AND c.id = p.home_channel_id AND c.archived_at IS NOT NULL)`

const resultAwaitsDecision = `r.state = 'finished' AND r.accepted_at IS NULL AND coalesce((r.work->>'Saved')::boolean, false)`

// Every query for tickets contains this, after the choice of the description. A ticket is only there for
// people who can see both its project's home channel and the channel of its thread.
const fromTickets = `, t.status, t.creator_id::text, u.name, m.channel_id::text, t.thread_id::text, t.created_at,
		t.priority, coalesce(t.assignee_id::text, ''), coalesce(a.name, ''), w.user_id IS NOT NULL AND (w.removed_at IS NOT NULL OR EXISTS (
			SELECT FROM channels AS c WHERE c.workspace_id = t.workspace_id AND c.id IN (p.home_channel_id, m.channel_id) AND c.private
				AND NOT EXISTS (SELECT FROM channel_members AS i WHERE i.channel_id = c.id AND i.user_id = w.user_id)))
			OR g.archived_at IS NOT NULL,
		coalesce(t.agent_id::text, ''), coalesce(g.name, ''), t.version, t.description_version, t.place, ` + IsBlocked + `,
		t.status = 'in_review' AND g.archived_at IS NULL AND ` + homeIsOpen + ` AND EXISTS (
			SELECT FROM LATERAL (` + latestOpenOrFinished + `) AS r WHERE r.agent_id = t.agent_id AND ` + resultAwaitsDecision + `),
		t.status = 'in_progress' AND coalesce((SELECT r.agent_id = t.agent_id AND r.state IN ('failed', 'stopped', 'interrupted')
			FROM runs AS r WHERE r.workspace_id = t.workspace_id AND r.ticket_id = t.id ORDER BY r.number DESC LIMIT 1), false),
		coalesce((SELECT string_agg(l.label_id::text, ',' ORDER BY l.label_id) FROM ticket_labels AS l WHERE l.workspace_id = t.workspace_id AND l.ticket_id = t.id), ''),
		coalesce(k.id::text, ''), coalesce(k.name, ''), coalesce(o.run, 0), coalesce(o.id::text, ''), coalesce(p.prefix || '-' || o.number, '')` + ticketTables + `
	JOIN users AS u ON u.id = t.creator_id
	LEFT JOIN users AS a ON a.id = t.assignee_id
	LEFT JOIN members AS w ON w.workspace_id = t.workspace_id AND w.user_id = t.assignee_id
	LEFT JOIN agents AS g ON g.id = t.agent_id
	LEFT JOIN agents AS k ON k.id = t.made_by
	LEFT JOIN LATERAL (
		SELECT r.number AS run, f.id, f.number FROM runs AS r JOIN tickets AS f ON f.id = r.ticket_id
		JOIN messages AS s ON s.workspace_id = f.workspace_id AND s.id = f.thread_id
		WHERE r.id = t.made_in AND s.channel_id IN (SELECT channel_id FROM visible_channels($1, $2))
	) AS o ON true` + visibleTicket

const ticketProjects = `
	FROM tickets AS t
	JOIN projects AS p ON p.workspace_id = t.workspace_id AND p.id = t.project_id`

const ticketTables = ticketProjects + `
	JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id`

const visibleTicket = `
	WHERE t.workspace_id = $1
		AND p.home_channel_id IN (SELECT channel_id FROM visible_channels($1, $2))
		AND m.channel_id IN (SELECT channel_id FROM visible_channels($1, $2))`

const (
	selectTicket   = "SELECT t.id::text, t.project_id::text, t.number, t.title, t.description" + fromTickets
	selectForLists = "SELECT t.id::text, t.project_id::text, t.number, t.title, ''" + fromTickets
)

// List returns the tickets of a project, newest first and without their descriptions.
func (s *Service) List(ctx context.Context, workspaceID, projectID, userID string) ([]Ticket, error) {
	project, err := projects.Find(ctx, s.db, workspaceID, projectID, userID)
	if err != nil {
		return nil, fmt.Errorf("list tickets: %w", err)
	}
	rows, _ := s.db.Query(ctx, selectForLists+" AND t.project_id = $3 ORDER BY t.number DESC", workspaceID, userID, project.ID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
	if err != nil {
		return nil, fmt.Errorf("list tickets: %w", err)
	}
	return list, nil
}

// Finished tickets stay on the board and in the list for this long, in Postgres' words.
const recent = "14 days"

// Recent is List without the tickets that were finished more than 14 days ago, and how many of those have each status.
func (s *Service) Recent(ctx context.Context, workspaceID, projectID, userID string) (list []Ticket, older map[Status]int, err error) {
	project, err := projects.Find(ctx, s.db, workspaceID, projectID, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list recent tickets: %w", err)
	}
	const cutoff = "now() - interval '" + recent + "'"
	const inProject = " AND t.project_id = $3"
	rows, _ := s.db.Query(ctx, selectForLists+inProject+" AND (t.finished_at IS NULL OR t.finished_at >= "+cutoff+") ORDER BY t.number DESC", workspaceID, userID, project.ID) // CollectRows reports the error
	if list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket]); err != nil {
		return nil, nil, fmt.Errorf("list recent tickets: %w", err)
	}
	older = map[Status]int{}
	// Only the thread's channel matters for the count. Look it up by ID instead of joining all messages.
	const counts = "SELECT t.status, count(*)" + ticketProjects + `
		JOIN LATERAL (SELECT channel_id FROM messages WHERE workspace_id = t.workspace_id AND id = t.thread_id LIMIT 1) AS m ON true` +
		visibleTicket + inProject + " AND t.finished_at < " + cutoff + " GROUP BY t.status"
	rows, _ = s.db.Query(ctx, counts, workspaceID, userID, project.ID) // ForEachRow reports the error
	var status Status
	var count int
	if _, err = pgx.ForEachRow(rows, []any{&status, &count}, func() error { older[status] = count; return nil }); err != nil {
		return nil, nil, fmt.Errorf("count older tickets: %w", err)
	}
	return list, older, nil
}

// Mine returns the open tickets that are assigned to the person, in every project and without their
// descriptions. What is in progress or in review comes first, and the backlog last. Within each of these
// groups the most important ones come first, and of equal ones the oldest. Projects in an archived channel
// are left out, because nobody can work on their tickets.
func (s *Service) Mine(ctx context.Context, workspaceID, userID string) ([]Ticket, error) {
	rows, _ := s.db.Query(ctx, selectForLists+` AND t.assignee_id = $2 AND t.status NOT IN ('done', 'cancelled')
		AND NOT EXISTS (SELECT FROM channels AS c WHERE c.workspace_id = $1 AND c.id = p.home_channel_id AND c.archived_at IS NOT NULL)
		ORDER BY CASE t.status WHEN 'backlog' THEN 3 WHEN 'todo' THEN 2 ELSE 1 END,
			array_position(ARRAY['urgent', 'high', 'medium', 'low'], t.priority), t.created_at, t.id`, workspaceID, userID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
	if err != nil {
		return nil, fmt.Errorf("list my tickets: %w", err)
	}
	return list, nil
}

// Awaiting is a run waiting to start or waiting for a person.
type Awaiting struct {
	Ticket
	Waiting, ComputerID string
	Reason, Detail      string
	Worked              *int
	Run                 int // its number
	Since               time.Time
	Question            string // what its agent asks. Empty if it has finished, and nobody has decided about the result
	Command             bool   // the question is a command or an action that needs a yes
	Ended               string // how it ended without a result, such as "failed". Otherwise empty
}

// The newest run of each ticket, next to the ticket, and what its agent asked last. One that ended without a
// result counts only while the ticket is in progress. Otherwise an earlier result can still be accepted.
var selectAwaiting = strings.Replace(selectForLists, "\n\tFROM tickets AS t\n", `,
		CASE WHEN r.state = 'waiting' THEN CASE
			WHEN c.id IS NULL THEN 'computer'
			WHEN c.id <> r.yes_computer_id THEN 'moved'
			WHEN NOT EXISTS (SELECT FROM approved_folders AS f WHERE f.computer_id = c.id AND f.project_id = t.project_id AND f.removed_at IS NULL) THEN 'folder'
			WHEN EXISTS (SELECT FROM computer_coding_tools AS tool WHERE tool.computer_id = c.id AND tool.tool = r.tool AND tool.state = 'missing') THEN 'missing-' || r.tool
			WHEN c.paused_until > now() THEN 'day-limit'
			ELSE 'turn' END ELSE '' END,
		coalesce(c.id::text, ''), r.reason, r.detail,
		CASE WHEN r.taken_at IS NOT NULL THEN (SELECT coalesce(sum(greatest(0, extract(epoch FROM least(s.ended_at, r.ended_at) - s.taken_at))), 0)::integer
			FROM run_stretches AS s WHERE s.run_id = r.id) END,
		r.number, coalesce(r.ended_at, q.asked_at, r.created_at), CASE r.state WHEN 'paused' THEN q.text ELSE '' END, r.state = 'paused' AND q.kind <> 'question',
		CASE WHEN r.state IN ('failed', 'stopped', 'interrupted') THEN r.state ELSE '' END
	FROM tickets AS t
	JOIN LATERAL (SELECT * FROM runs WHERE workspace_id = t.workspace_id AND ticket_id = t.id AND (ended_at IS NULL OR state = 'finished' OR t.status = 'in_progress')
		ORDER BY number DESC LIMIT 1) AS r ON true
	LEFT JOIN agents AS owner ON owner.id = r.agent_id
	LEFT JOIN computers AS c ON c.id = owner.computer_id AND c.disconnected_at IS NULL
	LEFT JOIN LATERAL (SELECT * FROM run_questions WHERE run_id = r.id ORDER BY number DESC LIMIT 1) AS q ON true
`, 1)

// Awaiting returns the runs that wait for this person: they started the run, may still use its agent, and
// the ticket is still the agent's. A command or an action waits for the owner of the computer instead, whoever started the run. Once somebody gave the ticket to a person, it's among that person's own.
// Questions come first, because their agents can't go on. Then come the runs that ended without a result, also if
// the person may no longer use the agent. Queued Todo runs follow. The results that
// AcceptRun would take are last. Within each, the order is as in Mine, but the one that waits longest comes first.
func (s *Service) Awaiting(ctx context.Context, workspaceID, userID string) ([]Awaiting, error) {
	rows, _ := s.db.Query(ctx, selectAwaiting+` AND t.agent_id IS NOT NULL AND t.agent_id = r.agent_id AND CASE WHEN r.state = 'paused' AND q.kind <> 'question'
			THEN EXISTS (SELECT FROM computers AS c WHERE c.id = r.computer_id AND c.user_id = $2) ELSE r.starter_id = $2 END AND (
			r.state = 'paused' AND NOT r.goes_on AND q.number IS NOT NULL AND q.decision IS NULL AND (q.until IS NULL OR q.until > now()) AND NOT EXISTS (SELECT FROM run_parts AS a WHERE a.run_id = r.id AND a.kind = 'answer' AND a.question = q.number)
			OR r.state = 'waiting' AND t.status = 'todo'
			OR r.state IN ('failed', 'stopped', 'interrupted') AND t.status = 'in_progress'
			OR t.status = 'in_review' AND `+resultAwaitsDecision+`)
		AND (r.state IN ('failed', 'stopped', 'interrupted') OR g.archived_at IS NULL AND (g.owner_id = $2 OR EXISTS (SELECT FROM agent_users AS may WHERE may.agent_id = g.id AND may.user_id = $2)))
		AND `+homeIsOpen+`
		ORDER BY CASE r.state WHEN 'paused' THEN 1 WHEN 'waiting' THEN 3 WHEN 'finished' THEN 4 ELSE 2 END,
			array_position(ARRAY['urgent', 'high', 'medium', 'low'], t.priority), coalesce(r.ended_at, q.asked_at, r.created_at), t.id`, workspaceID, userID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Awaiting])
	if err != nil {
		return nil, fmt.Errorf("list the runs that wait for me: %w", err)
	}
	return list, nil
}

// Get returns one ticket with its description.
func (s *Service) Get(ctx context.Context, workspaceID, ticketID, userID string) (Ticket, error) {
	var id pgtype.UUID
	if id.Scan(ticketID) != nil {
		return Ticket{}, ErrNotFound // it isn't even an ID
	}
	ticket, err := look(ctx, s.db, workspaceID, userID, id)
	if err != nil {
		return Ticket{}, fmt.Errorf("get ticket: %w", err)
	}
	return ticket, nil
}

// querier is the database, or a transaction in it.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func look(ctx context.Context, db querier, workspaceID, userID string, id pgtype.UUID) (Ticket, error) {
	rows, _ := db.Query(ctx, selectTicket+" AND t.id = $3", workspaceID, userID, id) // CollectExactlyOneRow reports the error
	ticket, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Ticket])
	if errors.Is(err, pgx.ErrNoRows) {
		return Ticket{}, ErrNotFound
	}
	return ticket, err
}

// NewTicket is a ticket to create.
type NewTicket struct {
	ID, Title, Description string
	AssigneeID             string   // a person, or empty for nobody
	Status                 Status   // Todo if it's empty
	Priority               Priority // None if it's empty
	Labels                 []string // by their IDs, from the ticket's project
	// Thread is one that people already talk in, and the line "Sam created APP-12" becomes a reply there. The
	// person must be able to see its channel and the project's home channel, but doesn't have to be in them.
	// Without one, the ticket gets a new thread in the home channel.
	Thread *Thread
}

// Create makes a ticket with the project's next number. A line such as "Sam created APP-12" starts its
// thread in the home channel. The person must be able to see that channel, but doesn't have to be in it.
//
// It goes to the top of the column for its status. Without a status, that is Todo.
//
// With the ID of a ticket that is already there, because the first answer got lost, it returns that one.
func (s *Service) Create(ctx context.Context, workspaceID, userID, projectID, ticketID, title, description string, status Status) (Ticket, error) {
	return s.CreateNew(ctx, workspaceID, userID, projectID, NewTicket{ID: ticketID, Title: title, Description: description, Status: status})
}

// CreateNew is Create with everything that a new ticket can have.
func (s *Service) CreateNew(ctx context.Context, workspaceID, userID, projectID string, wanted NewTicket) (Ticket, error) {
	id, err := wanted.clean()
	if err != nil {
		return Ticket{}, err
	}
	var created Ticket
	err = s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		// This also makes a second try of the same person wait for the first.
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		project, err := projects.Find(ctx, tx, workspaceID, projectID, userID)
		if err != nil {
			return err
		}
		saved, err := look(ctx, tx, workspaceID, userID, id)
		switch {
		case err == nil && (saved.ProjectID != project.ID || wanted.Thread != nil && saved.ThreadID != wanted.Thread.MessageID):
			return ErrIDTaken
		case err == nil:
			created = saved
			return nil
		case !errors.Is(err, ErrNotFound):
			return err
		}
		if err := insert(ctx, tx, workspaceID, userID, project, id, wanted, nil); err != nil {
			return err
		}
		created, err = look(ctx, tx, workspaceID, userID, id)
		if err == nil && created.AssigneeID != "" {
			return tellAssignees(ctx, tx, workspaceID, userID, project.HomeChannelID, Ticket{}, created)
		}
		return err
	})
	if err != nil {
		return Ticket{}, fmt.Errorf("create ticket: %w", err)
	}
	return created, nil
}

// clean checks everything that can be checked without the database.
func (n *NewTicket) clean() (id pgtype.UUID, err error) {
	var ok bool
	if n.Title, ok = projects.CleanLine(n.Title, titleLimit); !ok {
		return id, ErrInvalidTitle
	}
	if n.Description, err = cleanDescription(n.Description); err != nil {
		return id, err
	}
	if n.Status == "" {
		n.Status = Todo
	}
	if !slices.Contains(statuses, n.Status) {
		return id, ErrInvalidStatus
	}
	if n.Priority == "" {
		n.Priority = None
	}
	if !n.Priority.Known() {
		return id, ErrInvalidPriority
	}
	if n.AssigneeID != "" {
		if n.AssigneeID, err = sameSpelling(n.AssigneeID); err != nil {
			return id, ErrInvalidAssignee
		}
	}
	if n.Labels, ok = cleanLabels(n.Labels); !ok {
		return id, ErrInvalidLabel
	}
	if n.Thread != nil {
		thread, err := n.Thread.clean()
		if err != nil {
			return id, fmt.Errorf("create ticket: %w", err)
		}
		n.Thread = &thread
	}
	if id.Scan(n.ID) != nil {
		return id, ErrInvalidID
	}
	return id, nil
}

// insert locks in this order: the channels, the first message of a thread that is already there, the
// project, and then the workspace's counter.
// If a later step fails, the number and the line are undone together with the ticket.
func insert(ctx context.Context, tx pgx.Tx, workspaceID, userID string, project projects.Project, id pgtype.UUID, wanted NewTicket, maker *Maker) error {
	var place messages.Place
	var err error
	if wanted.Thread != nil {
		place, err = lockThread(ctx, tx, workspaceID, userID, project, *wanted.Thread)
	} else {
		place, err = messages.LockPlace(ctx, tx, workspaceID, project.HomeChannelID, userID, "")
		if errors.Is(err, channels.ErrNotFound) {
			return projects.ErrNotFound // the person lost sight of the channel a moment ago
		}
	}
	if err != nil {
		return err
	}
	channel := project.HomeChannelID
	if wanted.Thread != nil {
		channel = wanted.Thread.ChannelID
	}
	if wanted.AssigneeID != "" {
		if err := checkAssignee(ctx, tx, workspaceID, wanted.AssigneeID, project.HomeChannelID, channel); err != nil {
			return err
		}
	}
	number, prefix, err := projects.NextTicket(ctx, tx, workspaceID, project.ID)
	if err != nil {
		return err
	}
	var name string
	if err := tx.QueryRow(ctx, "SELECT name FROM users WHERE id = $1", userID).Scan(&name); err != nil {
		return err
	}
	if maker == nil {
		maker = &Maker{}
	} else {
		name = maker.Name
		if err := maker.Check(); err != nil {
			return err
		}
	}
	noticeID, err := place.PostNews(ctx, fmt.Sprintf("%s created %s-%d", name, prefix, number), maker.RunID)
	if err != nil {
		return err
	}
	threadID := noticeID // the line starts the thread
	if wanted.Thread != nil {
		threadID = wanted.Thread.MessageID
	}
	if maker.AgentID == "" {
		people := []string{userID}
		if wanted.AssigneeID != "" {
			people = append(people, wanted.AssigneeID)
		}
		if err := messages.FollowTicket(ctx, tx, workspaceID, channel, threadID, people...); err != nil {
			return err
		}
	}
	top, err := findPlace(ctx, tx, workspaceID, userID, Ticket{ProjectID: project.ID}, wanted.Status, Place{})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO tickets (workspace_id, id, project_id, number, title, description, creator_id, thread_id, status, priority, place, finished_at, made_by, made_in, assignee_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, CASE WHEN $12 THEN now() END, NULLIF($13, '')::uuid, NULLIF($14, '')::uuid, NULLIF($15, '')::uuid)`,
		workspaceID, id, project.ID, number, wanted.Title, wanted.Description, userID, threadID, wanted.Status, wanted.Priority, top, wanted.Status.finished(), maker.AgentID, maker.RunID, wanted.AssigneeID)
	var problem *pgconn.PgError
	if errors.As(err, &problem) && problem.ConstraintName == "tickets_pkey" {
		return ErrIDTaken // also by a ticket that the person can't see
	}
	if err != nil {
		return err
	}
	// The history starts empty, so nobody needs the lines that this returns.
	if _, err := changeLabels(ctx, tx, workspaceID, Ticket{ID: id.String(), ProjectID: project.ID}, Changes{AddLabels: wanted.Labels}); err != nil {
		return err
	}
	_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: project.HomeChannelID})
	return err
}

// cleanDescription removes empty lines around the text and spaces at its end, as for messages.
func cleanDescription(text string) (string, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimLeft(strings.TrimRightFunc(text, unicode.IsSpace), "\n")
	if strings.Contains(text, "\x00") || utf8.RuneCountInString(text) > descriptionLimit {
		return "", ErrInvalidDescription
	}
	return text, nil
}
