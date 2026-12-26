// Package runs keeps the queue of agent runs. A run starts to wait when its ticket reaches Todo with an
// agent. The agent's computer takes it, says every 30 seconds that it still works on it, and tells how
// it ended. A run never happens twice, and one that has ended never changes its state again.
//
// An agent can also ask a person something. Then nothing of the run works any more, and it is paused. After
// the answer, the same computer takes it again. Each start is a stretch of the run, see pause.go.
//
// Locks, in this order: member, channel, message, project, computer, agent, run, and the workspace's
// counter last. What belongs to a run comes with it. Five changes don't lock a member: Hear, Confirm, Pause, End and Check. They lock only one run
// and the counter, because the person may be gone. So nobody can wait for them in a circle.
//
// After a run was taken or has ended, its ticket follows in a step of its own, see follow.
package runs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
	"workbench/internal/models"
	"workbench/internal/tickets"
)

// Changed is the kind of event after every change to a run. For a page, the ticket has changed. The event
// belongs to the project's home channel, so nobody hears about the runs of a ticket that they can't see.
const Changed = events.TicketsChanged

var (
	// ErrNotFound also covers runs that the person or the computer may not know about.
	ErrNotFound   = errors.New("no such run")
	ErrNotAllowed = errors.New("this person can't use the agent on this ticket")
	// ErrNeedsYes means that the person must be asked, or asked again: see Preview.
	ErrNeedsYes = errors.New("nobody said yes to this run")
	// ErrStopNeedsYes means that an agent has begun, and nobody agreed to stop that run.
	ErrStopNeedsYes  = errors.New("nobody said yes to stopping this run")
	ErrAgentArchived = errors.New("this agent is archived")
	ErrOpen          = errors.New("this ticket already has a run")
	ErrStillStopping = errors.New("the agent is still stopping")
	ErrOver          = errors.New("this run must not go on")
	ErrInvalidClaim  = errors.New("the claim is not a UUID")
	ErrInvalidResult = errors.New("this can't be how a run ended")
	ErrNoQuestion    = errors.New("the question has no number")
	// ErrTooLate is a mistake in our own code: see Start.
	ErrTooLate = errors.New("a run must change before the ticket's change records its event")
)

// State says how far a run is.
type State string

const (
	Waiting     State = "waiting"
	Working     State = "working"
	Paused      State = "paused" // the agent asked something. Nothing of it works
	Finished    State = "finished"
	Failed      State = "failed"
	Stopped     State = "stopped"
	Interrupted State = "interrupted" // the computer was gone for too long, or crashed
)

// Reasons that the server gives. The computer has others, such as "no-copy".
const (
	ByPerson         = "person"
	NoRight          = "no-right" // the starter may no longer use the agent, or can't see the ticket
	AgentArchived    = "agent-archived"
	ComputerGone     = "computer-gone" // disconnected for good
	ProjectArchived  = "project-archived"
	FolderRemoved    = "folder-removed" // agents may no longer work on this project on the computer. The computer says it too
	ConnectionLost   = "connection-lost"
	ComputerForgotIt = "computer-forgot-it" // it connected again, and doesn't know the run
	NobodyAnswered   = "nobody-answered"
	AgentMoved       = "agent-moved" // to another computer, while it was paused
	TimeLimit        = "time-limit"  // nothing is left for going on. The computer says both too
	CostLimit        = "cost-limit"
)

// Rights are questions about people that other packages answer, inside our step. The answers may read,
// but never lock. For someone who left the workspace, both are no.
type Rights interface {
	MayUse(ctx context.Context, tx pgx.Tx, workspaceID, personID, agentID string) (bool, error)
	MaySee(ctx context.Context, tx pgx.Tx, workspaceID, personID, ticketID string) (bool, error)
}

// Service does the work. Create it with New.
type Service struct {
	db      *pgxpool.Pool
	log     *events.Log
	rights  Rights
	started time.Time // or when it woke up, see wake
	checked time.Time // the last time that Check began, by the clock on the wall
	// silence is how long a computer can be quiet before its run counts as interrupted. The runner
	// gives up a minute earlier, so the old agent has ended before anyone can start a new one.
	silence time.Duration
}

func New(db *pgxpool.Pool, log *events.Log, rights Rights) *Service {
	return &Service{db: db, log: log, rights: rights, started: time.Now(), silence: 6 * time.Minute}
}

// Run is one try of an agent to do a ticket.
type Run struct {
	ID, WorkspaceID, TicketID, ProjectID string
	Number                               int
	AgentID, StarterID                   string
	ComputerID                           string // empty until one takes it
	State                                State
	Reason, Detail                       string
	Stopping                             bool // it works, and was asked to stop
	CreatedAt                            time.Time
	TakenAt, EndedAt                     *time.Time
	Late                                 bool // the result arrived after the run was interrupted
	Branch, Commit, Version, Model       string
	Work                                 *Work // nil if there was no copy
	Summary                              *Summary
	Cost                                 float64
	CostKnown                            bool
	MostMinutes                          int // the limits that the starter said yes to
	MostCost                             float64
	Stretch                              int    // the newest one, from 1
	HoldReason                           string // why the computer couldn't go on after the answer
	ContinuesID                          string // the earlier run whose work this one goes on with, or empty
	WorkspaceTools                       bool   // the starter said yes to an agent that looks things up, see workspace.go
	Tool                                 string // the coding tool that the starter said yes to
	AskedModel, AskedLevel               string // what the starter said yes to, or empty for the coding tool's own choice. Model is what it used
}

const selectRuns = `
	SELECT id::text, workspace_id::text, ticket_id::text, project_id::text, number, agent_id::text, starter_id::text,
		coalesce(computer_id::text, ''), state, reason, detail, state = 'working' AND stop_asked_at IS NOT NULL, created_at,
		taken_at, ended_at, coalesce(state = 'interrupted' AND reported_at <> ended_at, false), branch, commit_id, version, model, work, summary, cost, cost_known, most_minutes, most_cost,
		stretch, hold_reason, coalesce(continues_id::text, ''), workspace_tools, tool, asked_model, asked_level
	FROM runs `

// querier is the database, or a transaction in it.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func one(ctx context.Context, db querier, where string, args ...any) (Run, error) {
	rows, _ := db.Query(ctx, selectRuns+where, args...) // CollectExactlyOneRow reports the error
	run, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Run])
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return run, err
}

func uuid(text string) (id pgtype.UUID, ok bool) { return id, id.Scan(text) == nil }

func record(ctx context.Context, tx pgx.Tx, workspaceID, runID string) error {
	var home string
	err := tx.QueryRow(ctx, "SELECT p.home_channel_id::text FROM runs AS r JOIN projects AS p ON p.id = r.project_id WHERE r.id = $1", runID).Scan(&home)
	if err != nil {
		return err
	}
	_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: Changed, ChannelID: home})
	return err
}

// Shown is a run with the names that people read.
type Shown struct {
	Run
	AgentName, StarterName string
	ComputerName           string     // empty until one takes it
	NeedsFolder            bool       // it waits, because nobody approved a folder on the agent's computer
	ComputerChanged        bool       // it waits, because the agent moved to another computer than the one in the starter's yes
	TextChanged            bool       // the ticket has another text than the starter saw. A run that waits doesn't start then
	PausedUntil            *time.Time // it waits, because the agents on that computer have reached its limit for today
	OwnerID, OwnerName     string     // of the computer that has it. Only they can merge its work
	Accepted               *Acceptance
	Blocked                *Blocked   `db:"-"` // it waits, because open tickets block this one
	Worked                 int        // seconds in all stretches that are over
	WorkingSince           *time.Time // when the open stretch began
	Asked                  *Asked     `db:"-"` // the newest question of its agent
	Continues              int        // the number of the run that it goes on from, or 0
	CommentsGone           bool       // it waits, because all comments that it was to get were deleted
	Tools                  bool       // its agent had connected tools
	StoppedBy              string     // the name of the person who stopped it, or empty
	Sent                   []Sending  `db:"-"` // what people sent to its agent while it was open
}

var selectShown = strings.Replace(selectRuns, "FROM runs", `, (SELECT name FROM agents WHERE id = runs.agent_id),
		(SELECT name FROM users WHERE id = runs.starter_id), coalesce((SELECT name FROM computers WHERE id = runs.computer_id), ''),
		state = 'waiting' AND EXISTS (SELECT 1 FROM agents AS a JOIN computers AS c ON c.id = a.computer_id
			WHERE a.id = runs.agent_id AND c.disconnected_at IS NULL AND NOT `+fmt.Sprintf(approved, "a.computer_id", "runs.project_id")+`),
		state = 'waiting' AND `+computerChanged+`,
		state IN ('waiting', 'working', 'paused') AND `+textChanged+`,
		CASE WHEN state = 'waiting' OR state = 'paused' AND `+answered+` THEN (SELECT c.paused_until FROM agents AS a JOIN computers AS c ON c.id = a.computer_id
			WHERE a.id = runs.agent_id AND c.disconnected_at IS NULL AND c.paused_until > now()) END,
		coalesce((SELECT user_id::text FROM computers WHERE id = runs.computer_id), ''),
		coalesce((SELECT u.name FROM computers AS c JOIN users AS u ON u.id = c.user_id WHERE c.id = runs.computer_id), ''),
		(SELECT jsonb_build_object('PersonID', u.id, 'PersonName', u.name, 'Commit', runs.accepted_commit, 'At', runs.accepted_at) FROM users AS u WHERE u.id = runs.accepted_by),
		(SELECT coalesce(sum(greatest(0, extract(epoch FROM least(s.ended_at, runs.ended_at) - s.taken_at))), 0)::integer FROM run_stretches AS s WHERE s.run_id = runs.id),
		CASE WHEN state = 'working' THEN (SELECT s.taken_at FROM run_stretches AS s WHERE s.run_id = runs.id AND s.number = runs.stretch) END,
		coalesce((SELECT e.number FROM runs AS e WHERE e.id = runs.continues_id), 0), state = 'waiting' AND `+commentsGone+`,
		EXISTS (SELECT 1 FROM run_tools AS k WHERE k.run_id = runs.id),
		coalesce((SELECT name FROM users WHERE id = runs.stop_asked_by), '')
	FROM runs`, 1)

// OfTicket returns all runs of a ticket, newest first, for someone who can see it.
func (s *Service) OfTicket(ctx context.Context, workspaceID, userID, ticketID string) (list []Shown, err error) {
	id, ok := uuid(ticketID)
	if !ok {
		return nil, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if sees, err := s.rights.MaySee(ctx, tx, workspaceID, userID, id.String()); err != nil {
			return err
		} else if !sees {
			return ErrNotFound
		}
		rows, _ := tx.Query(ctx, selectShown+"WHERE workspace_id = $1 AND ticket_id = $2 ORDER BY number DESC", workspaceID, id) // CollectRows reports the error
		if list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Shown]); err != nil {
			return err
		}
		for i := range list {
			if list[i].State != Waiting {
				continue
			}
			if list[i].Blocked, err = blockedFor(ctx, tx, workspaceID, id.String(), userID); err != nil {
				return err
			}
		}
		return addQuestions(ctx, tx, list)
	})
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	return list, nil
}

// The limits of a run on a computer that hasn't named its own, such as one with an older runner.
const (
	mostMinutes = 60
	mostCost    = 10
)

// Order says what should be done, by which agent, who wants it, and what they said yes to.
type Order struct {
	WorkspaceID, TicketID, ProjectID, AgentID, StarterID string
	Yes                                                  *tickets.Yes
}

// Offer is what a person sees before they say yes.
type Offer struct {
	tickets.Yes
	AgentName      string
	OwnerName      string // of the agent and its computer
	ComputerName   string // empty if the agent has none
	RunnerVersion  string // on that computer
	NeedsFolder    bool   // nobody approved a folder for this project on that computer, so it would wait
	Gets           Text
	PrivateChannel string   // the one that it may read besides the public ones, if it may look things up
	Blocked        *Blocked // the ticket is blocked, so it would wait
	Seen           tickets.Seen
	Leaves         *Left // work on this ticket that it doesn't go on with, and that nobody has accepted
	from           Run   // whose work it goes on with, if any
}

// Left names saved work that a fresh start would leave behind.
type Left struct {
	AgentName, Branch string
	Number            int // of its run
}

func leftBy(ctx context.Context, tx pgx.Tx, workspaceID, ticketID string) (*Left, error) {
	rows, _ := tx.Query(ctx, `
		SELECT agent, branch, number FROM (
			SELECT a.name AS agent, r.branch, r.number, r.accepted_at IS NULL AND (r.work->>'Saved')::boolean AND (r.work->>'Files')::integer > 0 AS counts
			FROM runs AS r JOIN agents AS a ON a.id = r.agent_id
			WHERE r.workspace_id = $1 AND r.ticket_id = $2 AND (r.state = 'finished'
				OR r.state IN ('stopped', 'failed', 'interrupted') AND (r.work->>'Saved')::boolean AND (r.work->>'Files')::integer > 0)
			ORDER BY r.number DESC LIMIT 1) AS newest
		WHERE counts`, workspaceID, ticketID) // CollectExactlyOneRow reports the error
	left, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[Left])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return left, err
}

// Blocked says which open tickets block a run's ticket, as far as the person who asks can see them.
type Blocked struct {
	By     []string // their names, such as APP-12
	Unseen bool     // there is one that they can't see
}

func blockedFor(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, userID string) (*Blocked, error) {
	seen, unseen, err := tickets.Blockers(ctx, tx, workspaceID, ticketID, userID)
	if err != nil || len(seen) == 0 && !unseen {
		return nil, err
	}
	return &Blocked{seen, unseen}, nil
}

// approved is true if agents may work on a project on a computer. Someone may have taken the approval back
// on the page while the computer was offline. That counts at once, not when the computer confirms it.
// A disconnected computer keeps its lines, so look at that too.
const approved = `EXISTS (SELECT 1 FROM approved_folders AS f WHERE f.computer_id = %s AND f.project_id = %s AND f.removed_at IS NULL)`

// computerChanged is true if the agent has another computer now than the starter said yes to.
const computerChanged = `EXISTS (SELECT 1 FROM agents AS a WHERE a.id = runs.agent_id AND a.computer_id <> runs.yes_computer_id)`

// blocked is true while an open ticket blocks the run's ticket. Then it waits. Once it works, nobody
// asks any more.
const blocked = `EXISTS (SELECT 1 FROM tickets AS t WHERE t.workspace_id = runs.workspace_id AND t.id = runs.ticket_id AND ` + tickets.IsBlocked + `)`

// archived is true if the project of a run can only be read. That is so when its home channel is archived.
const archived = `EXISTS (SELECT 1 FROM projects AS p JOIN channels AS c ON c.id = p.home_channel_id WHERE p.id = runs.project_id AND c.archived_at IS NOT NULL)`

// offer returns what a run of this agent would be right now, if this person starts it.
func offer(ctx context.Context, tx pgx.Tx, workspaceID, projectID, ticketID, agentID, personID string, wish wish) (Offer, error) {
	o := Offer{Yes: tickets.Yes{AgentID: agentID}}
	err := tx.QueryRow(ctx, `
		SELECT a.name, u.name, coalesce(c.id::text, ''), coalesce(c.name, ''), coalesce(c.version, ''), c.id IS NOT NULL AND NOT `+fmt.Sprintf(approved, "c.id", "$2::uuid")+`, a.workspace_tools, a.tool, a.model, a.level,
			coalesce(c.run_minutes, $3), coalesce(c.run_cost, $4)
		FROM agents AS a JOIN users AS u ON u.id = a.owner_id
		LEFT JOIN computers AS c ON c.id = a.computer_id AND c.disconnected_at IS NULL
		WHERE a.id = $1`, agentID, projectID, mostMinutes, mostCost).Scan(&o.AgentName, &o.OwnerName, &o.ComputerID, &o.ComputerName, &o.RunnerVersion, &o.NeedsFolder, &o.Workspace, &o.Tool, &o.Model, &o.Level, &o.Minutes, &o.Cost)
	if err != nil {
		return Offer{}, err
	}
	if o.Workspace { // there may be nothing for it on this ticket
		scope, err := scopeOf(ctx, tx, workspaceID, ticketID)
		if err != nil {
			return Offer{}, err
		}
		o.Workspace = scope != nil
		if scope != nil && scope.PrivateID != "" {
			if err := tx.QueryRow(ctx, "SELECT name FROM channels WHERE id = $1", scope.PrivateID).Scan(&o.PrivateChannel); err != nil {
				return Offer{}, err
			}
		}
	}
	if o.Gets, err = textFor(ctx, tx, workspaceID, ticketID, agentID, personID); err != nil {
		return Offer{}, err
	}
	if wish.run != "" {
		if o.from, err = o.addComments(ctx, tx, workspaceID, ticketID, wish); err != nil {
			return Offer{}, err
		}
	}
	o.Text, err = o.Gets.mark()
	return o, err
}

// Preview returns what to ask a person before an agent starts on a ticket. Without an agent, it's about
// the one that the ticket has. With a run, it's about going on with that one's work and all comments that
// weren't sent yet, except some.
func (s *Service) Preview(ctx context.Context, workspaceID, userID, ticketID, agentID, continues string, leaveOut []string) (asked Offer, err error) {
	id, ok := uuid(ticketID)
	if !ok {
		return Offer{}, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if sees, err := s.rights.MaySee(ctx, tx, workspaceID, userID, id.String()); err != nil {
			return err
		} else if !sees {
			return ErrNotFound
		}
		var projectID string
		var seen tickets.Seen
		err := tx.QueryRow(ctx, `
			SELECT project_id::text, status, coalesce(agent_id::text, ''), (SELECT coalesce(max(number), 0) FROM runs WHERE workspace_id = $1 AND ticket_id = $2)
			FROM tickets WHERE workspace_id = $1 AND id = $2`, workspaceID, id).Scan(&projectID, &seen.Status, &seen.AgentID, &seen.Run)
		if err != nil {
			return err
		}
		if agentID == "" {
			agentID = seen.AgentID
		}
		agent, ok := uuid(agentID)
		if !ok {
			return ErrNotAllowed
		}
		if err := s.MayWork(ctx, tx, workspaceID, id.String(), agent.String(), userID); err != nil {
			return err
		}
		if asked, err = offer(ctx, tx, workspaceID, projectID, id.String(), agent.String(), userID, wish{run: continues, all: true, leaveOut: leaveOut}); err != nil {
			return err
		}
		asked.Seen = seen
		if asked.Continues == "" {
			if asked.Leaves, err = leftBy(ctx, tx, workspaceID, id.String()); err != nil {
				return err
			}
		}
		asked.Blocked, err = blockedFor(ctx, tx, workspaceID, id.String(), userID)
		return err
	})
	if err != nil {
		return Offer{}, fmt.Errorf("preview run: %w", err)
	}
	return asked, nil
}

// Start lets a new run wait. It is a step of the change that brings a ticket to Todo with an agent.
// That change has locked the starter and the project. So two people can't start two runs, and nobody
// takes the agent off the ticket meanwhile.
//
// It also records its own event, but only after this step. Recording locks the workspace's counter, and
// that comes last. In the other order, this step and End could wait for each other in a circle, so
// Start refuses it with ErrTooLate.
func (s *Service) Start(ctx context.Context, tx pgx.Tx, order Order) (Run, error) {
	if err := beforeRecord(ctx, tx, order.WorkspaceID); err != nil {
		return Run{}, fmt.Errorf("start run: %w", err)
	}
	if err := lockAgent(ctx, tx, order.WorkspaceID, order.AgentID); err != nil {
		return Run{}, fmt.Errorf("start run: %w", err)
	}
	open, err := one(ctx, tx, "WHERE workspace_id = $1 AND ticket_id = $2 AND state IN ('waiting', 'working', 'paused') FOR UPDATE", order.WorkspaceID, order.TicketID)
	switch {
	case err == nil && open.Stopping:
		return Run{}, ErrStillStopping
	case err == nil:
		return Run{}, ErrOpen
	case !errors.Is(err, ErrNotFound):
		return Run{}, fmt.Errorf("start run: %w", err)
	}
	if allowed, err := s.allowed(ctx, tx, order.WorkspaceID, order.TicketID, order.AgentID, order.StarterID); err != nil {
		return Run{}, fmt.Errorf("start run: %w", err)
	} else if !allowed {
		return Run{}, ErrNotAllowed
	}
	var wish wish
	if order.Yes != nil && order.Yes.Continues != "" {
		wish.run, wish.comments = order.Yes.Continues, strings.Split(order.Yes.Comments, ",")
		// With the runs locked, nobody changes a comment or deletes a quoted line until this is saved.
		if _, err := tx.Exec(ctx, "SELECT 1 FROM runs WHERE workspace_id = $1 AND ticket_id = $2 ORDER BY id FOR UPDATE", order.WorkspaceID, order.TicketID); err != nil {
			return Run{}, fmt.Errorf("start run: %w", err)
		}
	}
	now, err := offer(ctx, tx, order.WorkspaceID, order.ProjectID, order.TicketID, order.AgentID, order.StarterID, wish)
	if err != nil {
		return Run{}, fmt.Errorf("start run: %w", err)
	}
	// For this run, the starter can take another model. A full name must be the agent's, because only its owner
	// types one.
	if yes := order.Yes; yes != nil && models.Offered(now.Tool, yes.Model) {
		now.Model = yes.Model
	}
	if yes := order.Yes; yes != nil && models.GoodLevel(now.Tool, yes.Level) {
		now.Level = yes.Level
	}
	if order.Yes == nil || *order.Yes != now.Yes {
		return Run{}, ErrNeedsYes
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO runs (workspace_id, ticket_id, project_id, agent_id, starter_id, most_minutes, most_cost, left_out, yes_computer_id, continues_id, branch, commit_id, workspace_tools, asked_model, asked_level, tool, number)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, '')::uuid, NULLIF($10, '')::uuid, $11, $12, $13, $14, $15, $16, coalesce(max(number), 0) + 1 FROM runs WHERE workspace_id = $1 AND ticket_id = $2
		RETURNING id::text`, order.WorkspaceID, order.TicketID, order.ProjectID, order.AgentID, order.StarterID, now.Minutes, now.Cost, now.Gets.LeftOut, now.ComputerID, now.from.ID, now.from.Branch, now.from.Commit, now.Workspace, now.Model, now.Level, now.Tool).Scan(&id)
	var problem *pgconn.PgError
	if errors.As(err, &problem) && problem.ConstraintName == "runs_one_open" {
		return Run{}, ErrOpen
	}
	if err != nil {
		return Run{}, fmt.Errorf("start run: %w", err)
	}
	if err := now.Gets.save(ctx, tx, order.WorkspaceID, id); err != nil {
		return Run{}, fmt.Errorf("start run: %w", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE run_comments SET sent_with = $1 WHERE id IN (SELECT comment_id FROM run_parts WHERE run_id = $1)", id); err != nil {
		return Run{}, fmt.Errorf("start run: %w", err)
	}
	return one(ctx, tx, "WHERE id = $1", id)
}

// StartTicket is Start, for the package tickets.
func (s *Service) StartTicket(ctx context.Context, tx pgx.Tx, workspaceID, projectID, ticketID, agentID, personID string, yes *tickets.Yes) error {
	_, err := s.Start(ctx, tx, Order{WorkspaceID: workspaceID, TicketID: ticketID, ProjectID: projectID, AgentID: agentID, StarterID: personID, Yes: yes})
	return err
}

// MayWork locks the agent until the end of the step, and returns an error if this person can't give it
// this ticket. The caller has locked the person.
func (s *Service) MayWork(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, personID string) error {
	if err := lockAgent(ctx, tx, workspaceID, agentID); err != nil {
		return err
	}
	allowed, err := s.allowed(ctx, tx, workspaceID, ticketID, agentID, personID)
	if err == nil && !allowed {
		err = ErrNotAllowed
	}
	return err
}

// lockAgent keeps an agent from being archived meanwhile.
func lockAgent(ctx context.Context, tx pgx.Tx, workspaceID, agentID string) error {
	var archived bool
	err := tx.QueryRow(ctx, "SELECT archived_at IS NOT NULL FROM agents WHERE workspace_id = $1 AND id = $2 FOR SHARE", workspaceID, agentID).Scan(&archived)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotAllowed
	case err != nil:
		return err
	case archived:
		return ErrAgentArchived
	}
	return nil
}

// beforeRecord returns ErrTooLate if this change has already recorded an event. Then that is the
// workspace's newest, because nobody else gets a number before this change is saved.
func beforeRecord(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	var ours bool
	err := tx.QueryRow(ctx, "SELECT xmin = pg_current_xact_id()::xid FROM events WHERE workspace_id = $1 ORDER BY number DESC LIMIT 1", workspaceID).Scan(&ours)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil && ours {
		return ErrTooLate
	}
	return err
}

// allowed says whether this person can use this agent on this ticket right now. The agent's owner must
// see the ticket too, because its text goes to their computer.
func (s *Service) allowed(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, starterID string) (bool, error) {
	if uses, err := s.rights.MayUse(ctx, tx, workspaceID, starterID, agentID); err != nil || !uses {
		return false, err
	}
	var ownerID string
	if err := tx.QueryRow(ctx, "SELECT owner_id::text FROM agents WHERE id = $1", agentID).Scan(&ownerID); err != nil {
		return false, err
	}
	for _, personID := range []string{starterID, ownerID} {
		if sees, err := s.rights.MaySee(ctx, tx, workspaceID, personID, ticketID); err != nil || !sees {
			return false, err
		}
	}
	return true, nil
}

// StopTicket ends the open run of a ticket, if there is one. It is a step of a change that takes the
// agent off, or moves the ticket away from Todo or In progress. That change has locked the person and
// the project. As with Start, it records its own event only after this step.
//
// A run that only waits can be taken back without a yes. One that works or has a question ends only if
// agreed is its ID. It may have begun after the person looked, so this decides with the run locked.
func (s *Service) StopTicket(ctx context.Context, tx pgx.Tx, workspaceID, userID, ticketID string, onlyWaiting bool, agreed string) error {
	if err := beforeRecord(ctx, tx, workspaceID); err != nil {
		return fmt.Errorf("stop the ticket's run: %w", err)
	}
	open, err := one(ctx, tx, "WHERE workspace_id = $1 AND ticket_id = $2 AND state IN ('waiting', 'working', 'paused') FOR UPDATE", workspaceID, ticketID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stop the ticket's run: %w", err)
	}
	if onlyWaiting && open.State != Waiting {
		return nil
	}
	if open.State != Waiting && !open.Stopping && agreed != open.ID {
		return ErrStopNeedsYes
	}
	_, err = askToStop(ctx, tx, open, userID, ByPerson)
	return err
}

// MayStop returns the ticket of a run that this person may stop, or accept: someone who may use the agent, or its
// owner, whose computer it is. It locks nothing. Otherwise, someone who can't see the ticket could wait
// for a busy run, and learn from the time that it exists. The caller has locked the person.
func (s *Service) MayStop(ctx context.Context, tx pgx.Tx, workspaceID, personID, runID string) (ticketID string, err error) {
	id, ok := uuid(runID)
	if !ok {
		return "", ErrNotFound
	}
	run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2", workspaceID, id)
	if err != nil {
		return "", err
	}
	if sees, err := s.rights.MaySee(ctx, tx, workspaceID, personID, run.TicketID); err != nil {
		return "", err
	} else if !sees {
		return "", ErrNotFound
	}
	uses, err := s.rights.MayUse(ctx, tx, workspaceID, personID, run.AgentID)
	if err != nil {
		return "", err
	}
	var owns bool
	if err := tx.QueryRow(ctx, "SELECT owner_id = $2 FROM agents WHERE id = $1", run.AgentID, personID).Scan(&owns); err != nil {
		return "", err
	}
	if !uses && !owns {
		return "", ErrNotAllowed
	}
	return run.TicketID, nil
}

// StopRun is for a person who presses Stop. A waiting or paused run ends at once. waited is true for a waiting one. A
// working one ends when its computer says so, or has been gone for too long. As with Start, the caller
// records its event only after this step, and only if something changed.
func (s *Service) StopRun(ctx context.Context, tx pgx.Tx, workspaceID, personID, runID string) (waited, changed bool, err error) {
	if err := beforeRecord(ctx, tx, workspaceID); err != nil {
		return false, false, fmt.Errorf("stop run: %w", err)
	}
	id, ok := uuid(runID)
	if !ok {
		return false, false, ErrNotFound
	}
	run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2 FOR UPDATE", workspaceID, id)
	if err != nil {
		return false, false, err
	}
	if _, err := s.MayStop(ctx, tx, workspaceID, personID, runID); err != nil {
		return false, false, err // it may have changed while this waited
	}
	changed, err = askToStop(ctx, tx, run, personID, ByPerson)
	return changed && run.State == Waiting, changed, err
}

// StopAfterMove runs before the team server starts. The old computer won't
// come back for queued work or for the answer to a paused run.
func StopAfterMove(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, "SELECT id::text FROM runs WHERE state IN ('waiting','paused') FOR UPDATE")
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := askToStop(ctx, tx, Run{ID: id}, "", ComputerGone); err != nil {
				return err
			}
		}
		return nil
	})
}

// askToStop ends a waiting or paused run, or asks for the end of a working one. The first one who asks counts.
// The caller has locked the run. No person means that the server itself wants it.
func askToStop(ctx context.Context, tx pgx.Tx, run Run, personID, reason string) (changed bool, err error) {
	result, err := tx.Exec(ctx, `
		UPDATE runs SET stop_asked_at = clock_timestamp(), stop_asked_by = NULLIF($2, '')::uuid, reason = $3,
			state = CASE WHEN state IN ('waiting', 'paused') THEN 'stopped' ELSE state END,
			ended_at = CASE WHEN state IN ('waiting', 'paused') THEN clock_timestamp() END
		WHERE id = $1 AND state IN ('waiting', 'working', 'paused') AND stop_asked_at IS NULL`, run.ID, personID, reason)
	if err != nil {
		return false, fmt.Errorf("ask to stop: %w", err)
	}
	return result.RowsAffected() > 0, nil
}
