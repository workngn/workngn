// Package agents keeps the agents of a workspace. The runner starts each agent on its owner's computer.
//
// An agent has no rights. It isn't a member and has no account, so it passes no access check.
//
// Every change locks in this order: member, computer, agent, and the workspace's counter last. Only
// an agent's owner changes it, and removing the owner archives it. Both lock the owner's line in
// members first. So what a change reads about an agent stays true until it is saved. Sharing also
// locks the other person's line.
package agents

import (
	"cmp"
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

	"workbench/internal/computers"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/models"
	"workbench/internal/names"
	"workbench/internal/secrets"
)

var (
	ErrInvalidID           = errors.New("the agent ID is not a UUID")
	ErrIDTaken             = errors.New("another agent has this ID")
	ErrChangedMeanwhile    = errors.New("the text was changed meanwhile")
	ErrInvalidName         = errors.New("an agent's name has 1 to 80 characters, and one that people can see")
	ErrInvalidInstructions = errors.New("instructions have up to 10,000 characters")
	ErrNameTaken           = errors.New("this person already has an agent with that name")
	ErrNotFound            = errors.New("no such agent in this workspace")
	ErrNotYours            = errors.New("this is someone else's agent")
	ErrNotYourComputer     = errors.New("an agent only runs on its owner's computer")
	ErrArchived            = errors.New("this agent is archived")
	ErrToolNotYet          = errors.New("agents can't use this coding tool on this computer")
	ErrNotConnected        = errors.New("the owner of this computer hasn't connected this coding tool")
	ErrInvalidModel        = errors.New("this isn't the name of a model for this coding tool")
	ErrInvalidLevel        = errors.New("there is no such thinking level")
)

const instructionsLimit = 10_000 // characters, as for a message

// Service does the work. Create it with New.
type Service struct {
	db        *pgxpool.Pool
	log       *events.Log
	computers *computers.Service
	box       *secrets.Box // for the agents' secrets. Without one, agents can't have any
}

func New(db *pgxpool.Pool, log *events.Log, computers *computers.Service) *Service {
	return &Service{db: db, log: log, computers: computers}
}

// State says whether an agent's computer is there. It is worked out each time, and never stored.
type State string

const (
	Online        State = "online"
	Offline       State = "offline"
	NeedsComputer State = "needs_computer" // its computer was disconnected for good
)

// Agent is an agent as everyone in its workspace sees it.
type Agent struct {
	ID, Name, Instructions   string
	Tool                     string // its coding tool
	Model, Level             string // the AI model and how much it thinks. Empty for the tool's own choice
	OwnerID, OwnerName       string
	ComputerID, ComputerName string
	LastSeenAt               time.Time // its computer
	Archived                 bool
	State                    State
	Users                    []Person // who may use it besides its owner, sorted by name
	WorkspaceTools           bool     // it may look things up in the workspace while it works
}

// Details is what a person says about a new agent. The page makes the ID.
type Details struct{ ID, Name, Instructions, ComputerID, Tool, Model, Level string }

// Change holds what should be different. The rest stays as it is.
type Change struct {
	Name, Instructions, ComputerID, Tool, Model, Level *Edit
	WorkspaceTools                                     *bool
}

// Edit replaces one text. From is what the person saw when they began. If it's something else by now,
// the edit is refused, so an old page can't silently undo what a newer one saved.
type Edit struct{ From, To string }

// on returns the text after the edit, if there is one.
func (e *Edit) on(now string) (string, error) {
	if e == nil || e.To == now {
		return now, nil
	}
	if e.From != now {
		return "", ErrChangedMeanwhile
	}
	return e.To, nil
}

const selectAgents = `
	SELECT a.id::text, a.name, a.instructions, a.tool, a.model, a.level, u.id::text, u.name, c.id::text, c.name, c.last_seen_at,
		a.archived_at IS NOT NULL, CASE WHEN c.disconnected_at IS NULL THEN 'offline' ELSE 'needs_computer' END,
		coalesce((SELECT jsonb_agg(jsonb_build_object('ID', p.id, 'Name', p.name) ORDER BY lower(p.name), p.id)
			FROM agent_users AS au JOIN users AS p ON p.id = au.user_id WHERE au.agent_id = a.id), '[]'), a.workspace_tools
	FROM agents AS a JOIN users AS u ON u.id = a.owner_id JOIN computers AS c ON c.id = a.computer_id
	WHERE a.workspace_id = $1`

// List returns every agent of a workspace, also the archived ones, sorted by name.
func (s *Service) List(ctx context.Context, workspaceID string) ([]Agent, error) {
	rows, _ := s.db.Query(ctx, selectAgents+" ORDER BY lower(a.name), lower(u.name), a.id", workspaceID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Agent])
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	for i := range list {
		list[i].State = s.stateOf(list[i])
	}
	return list, nil
}

// stateOf adds what only the server's memory knows: whether the computer is connected right now.
func (s *Service) stateOf(agent Agent) State {
	if agent.State == Offline && s.computers.IsOpen(agent.ComputerID) {
		return Online
	}
	return agent.State
}

// Create adds an agent on one of the person's own computers. With the ID of an agent that they
// already have, because the first answer got lost, it returns that one as it is now.
func (s *Service) Create(ctx context.Context, workspaceID, userID string, details Details) (Agent, error) {
	name, err := cleanName(details.Name)
	if err != nil {
		return Agent{}, err
	}
	instructions, err := cleanInstructions(details.Instructions)
	if err != nil {
		return Agent{}, err
	}
	tool := cmp.Or(details.Tool, "claude")
	if !slices.Contains(tools, tool) {
		return Agent{}, ErrToolNotYet
	}
	details.Model = strings.TrimSpace(details.Model)
	if err := checkModel(tool, details.Model, details.Level); err != nil {
		return Agent{}, err
	}
	var id pgtype.UUID
	if id.Scan(details.ID) != nil {
		return Agent{}, ErrInvalidID
	}
	created, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		// A second try of the same person waits in save until the first is done.
		if _, err := findMine(ctx, tx, workspaceID, userID, id.String()); err == nil {
			return id.String(), false, nil
		} else if errors.Is(err, ErrNotYours) {
			return "", false, ErrIDTaken
		} else if !errors.Is(err, ErrNotFound) {
			return "", false, err
		}
		computerID, err := lockComputer(ctx, tx, workspaceID, userID, details.ComputerID)
		if err != nil {
			return "", false, err
		}
		if err := canUse(ctx, tx, computerID, tool); err != nil {
			return "", false, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO agents (id, workspace_id, owner_id, computer_id, name, instructions, tool, model, level)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, id, workspaceID, userID, computerID, name, instructions, tool, details.Model, details.Level)
		return id.String(), true, taken(err)
	})
	if err != nil {
		return Agent{}, fmt.Errorf("create agent: %w", err)
	}
	return created, nil
}

// Change gives an agent another name, other instructions or another of the owner's computers. It saves
// all of it or nothing. On another computer, the agent has no secrets any more.
func (s *Service) Change(ctx context.Context, workspaceID, userID, agentID string, change Change) (Agent, error) {
	if change.Name != nil {
		name, err := cleanName(change.Name.To)
		if err != nil {
			return Agent{}, err
		}
		change.Name = &Edit{change.Name.From, name}
	}
	if change.Instructions != nil {
		instructions, err := cleanInstructions(change.Instructions.To)
		if err != nil {
			return Agent{}, err
		}
		change.Instructions = &Edit{change.Instructions.From, instructions}
	}
	if change.Tool != nil && !slices.Contains(tools, change.Tool.To) {
		return Agent{}, ErrToolNotYet
	}
	if change.Model != nil {
		change.Model = &Edit{change.Model.From, strings.TrimSpace(change.Model.To)}
	}
	changed, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		agent, err := findMine(ctx, tx, workspaceID, userID, agentID)
		if err != nil {
			return "", false, err
		}
		if agent.Archived {
			return "", false, ErrArchived
		}
		if change.ComputerID != nil {
			computerID, err := lockComputer(ctx, tx, workspaceID, userID, change.ComputerID.To)
			if err != nil {
				return "", false, err
			}
			change.ComputerID = &Edit{change.ComputerID.From, computerID}
		}
		name, err := change.Name.on(agent.Name)
		if err != nil {
			return "", false, err
		}
		instructions, err := change.Instructions.on(agent.Instructions)
		if err != nil {
			return "", false, err
		}
		computerID, err := change.ComputerID.on(agent.ComputerID)
		if err != nil {
			return "", false, err
		}
		tool, err := change.Tool.on(agent.Tool)
		if err != nil {
			return "", false, err
		}
		model, err := change.Model.on(agent.Model)
		if err != nil {
			return "", false, err
		}
		level, err := change.Level.on(agent.Level)
		if err != nil {
			return "", false, err
		}
		if change.Tool != nil || change.Model != nil || change.Level != nil { // each tool has its own ones
			if err := checkModel(tool, model, level); err != nil {
				return "", false, err
			}
		}
		if tool != agent.Tool || computerID != agent.ComputerID {
			if err := canUse(ctx, tx, computerID, tool); err != nil {
				return "", false, err
			}
		}
		workspace := agent.WorkspaceTools
		if change.WorkspaceTools != nil {
			workspace = *change.WorkspaceTools
		}
		if computerID != agent.ComputerID {
			if err := forgetSecrets(ctx, tx, agent.ID); err != nil {
				return "", false, err
			}
		}
		result, err := tx.Exec(ctx, `
			UPDATE agents SET name = $2, instructions = $3, computer_id = $4, tool = $5, workspace_tools = $6, model = $7, level = $8
			WHERE id = $1 AND (name, instructions, computer_id, tool, workspace_tools, model, level) IS DISTINCT FROM ($2, $3, $4, $5, $6, $7, $8)`,
			agent.ID, name, instructions, computerID, tool, workspace, model, level)
		return agent.ID, result.RowsAffected() > 0, taken(err)
	})
	if err != nil {
		return Agent{}, fmt.Errorf("change agent: %w", err)
	}
	return changed, nil
}

// Archive puts an agent away. It keeps its name, so old work still says who did it. It also
// succeeds if the agent was already archived. Its secrets are deleted.
func (s *Service) Archive(ctx context.Context, workspaceID, userID, agentID string) (Agent, error) {
	return s.setArchived(ctx, workspaceID, userID, agentID, "UPDATE agents SET archived_at = clock_timestamp() WHERE id = $1 AND archived_at IS NULL", forgetSecrets)
}

// Restore brings an archived agent back. If its computer was disconnected, it needs another one.
func (s *Service) Restore(ctx context.Context, workspaceID, userID, agentID string) (Agent, error) {
	keepAll := func(context.Context, pgx.Tx, string) error { return nil } // of an agent that wasn't archived
	return s.setArchived(ctx, workspaceID, userID, agentID, "UPDATE agents SET archived_at = NULL WHERE id = $1 AND archived_at IS NOT NULL", keepAll)
}

func (s *Service) setArchived(ctx context.Context, workspaceID, userID, agentID, update string, also func(ctx context.Context, tx pgx.Tx, agentID string) error) (Agent, error) {
	changed, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		agent, err := findMine(ctx, tx, workspaceID, userID, agentID)
		if err != nil {
			return "", false, err
		}
		if err := also(ctx, tx, agent.ID); err != nil {
			return "", false, err
		}
		result, err := tx.Exec(ctx, update, agent.ID)
		return agent.ID, result.RowsAffected() > 0, err
	})
	if err != nil {
		return Agent{}, fmt.Errorf("archive or restore agent: %w", err)
	}
	return changed, nil
}

// ArchiveMember archives all agents of a person in one workspace, and takes away what others shared
// with them. It is a step of removing them, after their computers were disconnected and the secrets
// of their agents deleted with those. The caller has
// locked the member, and records an event afterwards. If the person comes back, the agents stay
// archived until they restore them, and nothing is shared with them.
func ArchiveMember(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	_, err := tx.Exec(ctx, `
		WITH theirs AS (
			SELECT id FROM agents WHERE workspace_id = $1 AND owner_id = $2 AND archived_at IS NULL
			ORDER BY id FOR UPDATE
		)
		UPDATE agents AS a SET archived_at = clock_timestamp() FROM theirs WHERE a.id = theirs.id`, workspaceID, userID)
	if err != nil {
		return fmt.Errorf("archive agents: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM agent_users WHERE workspace_id = $1 AND user_id = $2", workspaceID, userID); err != nil {
		return fmt.Errorf("take shared agents away: %w", err)
	}
	return nil
}

// save runs one change of a person who still belongs to the workspace, and returns the agent as it is
// afterwards. The change says which agent it was, and whether anything is different. It names the
// other people whom the change is about, so that nobody removes them meanwhile.
func (s *Service) save(ctx context.Context, workspaceID, userID string, change func(tx pgx.Tx) (id string, changed bool, err error), others ...string) (Agent, error) {
	var saved Agent
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.LockWith(ctx, tx, workspaceID, userID, others...); err != nil {
			return err
		}
		id, changed, err := change(tx)
		if err != nil {
			return err
		}
		if saved, err = find(ctx, tx, workspaceID, id); err != nil || !changed {
			return err
		}
		_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.AgentsChanged})
		return err
	})
	if err != nil {
		return Agent{}, err
	}
	saved.State = s.stateOf(saved)
	return saved, nil
}

func find(ctx context.Context, tx pgx.Tx, workspaceID, agentID string) (Agent, error) {
	var id pgtype.UUID
	if id.Scan(agentID) != nil {
		return Agent{}, ErrNotFound // it isn't even an ID
	}
	rows, _ := tx.Query(ctx, selectAgents+" AND a.id = $2", workspaceID, id) // CollectExactlyOneRow reports the error
	agent, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Agent])
	if errors.Is(err, pgx.ErrNoRows) {
		return Agent{}, ErrNotFound
	}
	return agent, err
}

// findMine returns an agent if this person owns it. The workspace's owners get no exception.
func findMine(ctx context.Context, tx pgx.Tx, workspaceID, userID, agentID string) (Agent, error) {
	agent, err := find(ctx, tx, workspaceID, agentID)
	if err == nil && agent.OwnerID != userID {
		return Agent{}, ErrNotYours
	}
	return agent, err
}

// lockComputer makes sure that a computer is the person's own and still connected. Nobody can
// disconnect it until the change is saved.
func lockComputer(ctx context.Context, tx pgx.Tx, workspaceID, userID, computerID string) (string, error) {
	var id pgtype.UUID
	if id.Scan(computerID) != nil {
		return "", computers.ErrNoComputer
	}
	var mine, disconnected bool
	err := tx.QueryRow(ctx, "SELECT user_id = $3, disconnected_at IS NOT NULL FROM computers WHERE workspace_id = $1 AND id = $2 FOR SHARE",
		workspaceID, id, userID).Scan(&mine, &disconnected)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", computers.ErrNoComputer
	case err != nil:
		return "", err
	case !mine:
		return "", ErrNotYourComputer
	case disconnected:
		return "", computers.ErrDisconnected
	}
	return id.String(), nil
}

// tools are the coding tools that an agent can have, where the computer can work with them.
var tools = []string{"claude", "codex", "opencode", "kimi"}

// canUse returns an error if an agent on this computer can't have the coding tool. Claude Code always can, also before
// it's installed or connected, so that people can prepare an agent. The others need a computer that says they work
// there, and so far no released runner says that: for it, they are only "found". They can't be chosen where the
// computer says that its owner hasn't connected them. The runner decides again before each start.
func canUse(ctx context.Context, tx pgx.Tx, computerID, tool string) error {
	if tool == "claude" {
		return nil
	}
	var ready, refused bool
	err := tx.QueryRow(ctx, `
		SELECT coalesce(bool_or(state = 'ready'), false), coalesce(bool_or(NOT connected), false)
		FROM computer_coding_tools WHERE computer_id = $1 AND tool = $2`, computerID, tool).Scan(&ready, &refused)
	switch {
	case err != nil:
		return err
	case !ready:
		return ErrToolNotYet
	case refused:
		return ErrNotConnected
	}
	return nil
}

func checkModel(tool, model, level string) error {
	if !models.Good(tool, model) {
		return ErrInvalidModel
	}
	if !models.GoodLevel(tool, level) {
		return ErrInvalidLevel
	}
	return nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !names.Visible(name) || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrInvalidName
	}
	return name, nil
}

func cleanInstructions(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if strings.Contains(text, "\x00") || utf8.RuneCountInString(text) > instructionsLimit {
		return "", ErrInvalidInstructions
	}
	return text, nil
}

func taken(err error) error {
	var problem *pgconn.PgError
	if errors.As(err, &problem) {
		switch problem.ConstraintName {
		case "agents_name":
			return ErrNameTaken
		case "agents_pkey":
			return ErrIDTaken
		}
	}
	return err
}

// FindMine is for steps of other packages that change what a person's own agent may do. It locks the agent.
func FindMine(ctx context.Context, tx pgx.Tx, workspaceID, userID, agentID string) (Agent, error) {
	return findMine(ctx, tx, workspaceID, userID, agentID)
}
