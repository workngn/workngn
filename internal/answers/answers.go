// Package answers lets people ask an agent in a channel. A new message starts it, if its sender saw before
// who answers, where and for how much. The agent's computer takes the question, the agent reads the thread
// and one project's files there, and its answer becomes a reply.
//
// Everyone in the channel reads the answer. So the agent gets only what everyone there may know, and three
// times we ask whether that is still true: when the question is sent, when the computer takes it, and right
// before the answer is posted. If not, the answer is thrown away.
//
// Locks, in this order: members, channel, messages, project, computer, agent, answer, and the workspace's
// counter last.
package answers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/agents"
	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/messages"
)

const (
	// MostMinutes and MostCost (in US$) are what one answer may take. The page shows the cost before sending.
	// The computer has the same limits of its own, and only those count there.
	MostMinutes = 5
	MostCost    = 1.0

	threadLimit = 40_000 // characters that an agent gets
	textLimit   = 4_000  // characters of an answer
	mostWaiting = "interval '1 hour'"
	mostWorking = "interval '10 minutes'" // the computer gives up earlier
)

var (
	ErrNotFound      = errors.New("no such question to an agent")
	ErrInvalidResult = errors.New("this can't be an answer")
	ErrNotNamed      = errors.New("the message doesn't name the agent that it asks")
)

// Problem is why an agent can't answer in a channel.
type Problem string

func (p Problem) Error() string { return "the agent can't answer here: " + string(p) }

const (
	Gone         Problem = "gone" // the question, or the asker's place in the channel
	NotAllowed   Problem = "not-allowed"
	NoComputer   Problem = "no-computer" // disconnected, or the agent has another one now
	NoProject    Problem = "no-project"  // the channel isn't the home of this project
	OwnerOutside Problem = "owner-outside"
	NoFolder     Problem = "no-folder"
	Off          Problem = "off" // the computer's owner didn't switch answers on

	tooLate   Problem = "too-late"        // no computer took it for an hour
	silent    Problem = "connection-lost" // a computer took it, and never answered
	agentFail Problem = "failed"
)

// Service does the work. Create it with New.
type Service struct {
	db  *pgxpool.Pool
	log *events.Log
}

func New(db *pgxpool.Pool, log *events.Log) *Service { return &Service{db: db, log: log} }

// Ask says whom a message asks. The computer is the one that the sender saw.
type Ask struct{ AgentID, ProjectID, ComputerID string }

// asked is a question that is already saved, or about to be.
type asked struct {
	ID, WorkspaceID, QuestionID, ChannelID, AskerID string
	AgentID, ProjectID, ComputerID                  string
	State                                           string
}

const selectAsked = `SELECT id::text, workspace_id::text, question_id::text, channel_id::text, asker_id::text,
	agent_id::text, project_id::text, computer_id::text, state FROM agent_answers `

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// one returns ErrNotFound if nothing fits.
func one(ctx context.Context, db querier, where string, args ...any) (asked, error) {
	rows, _ := db.Query(ctx, selectAsked+where, args...) // CollectExactlyOneRow reports the error
	found, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[asked])
	if errors.Is(err, pgx.ErrNoRows) {
		return asked{}, ErrNotFound
	}
	return found, err
}

func uuid(text string) (id pgtype.UUID, ok bool) { return id, id.Scan(text) == nil }

// Asking returns what a new message of this person also does: it asks the agent. If that isn't possible, the
// message isn't sent, and the error is a Problem.
func (s *Service) Asking(workspaceID, personID string, ask Ask) messages.AlsoDo {
	return func(ctx context.Context, tx pgx.Tx, message messages.Unsent) error {
		for _, id := range []string{ask.AgentID, ask.ProjectID, ask.ComputerID} {
			if _, ok := uuid(id); !ok {
				return NoComputer
			}
		}
		if _, err := one(ctx, tx, "WHERE workspace_id = $1 AND question_id = $2", workspaceID, message.ID); !errors.Is(err, ErrNotFound) {
			return err // sent again. If it's someone else's, the message fails
		}
		if !strings.Contains(message.Text, "<@agent:"+ask.AgentID+">") {
			return ErrNotNamed
		}
		now := asked{WorkspaceID: workspaceID, ChannelID: message.ChannelID, AskerID: personID, AgentID: ask.AgentID, ProjectID: ask.ProjectID, ComputerID: ask.ComputerID}
		if err := lockThings(ctx, tx, now); err != nil {
			return err
		}
		if err := problem(ctx, tx, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO agent_answers (workspace_id, question_id, channel_id, agent_id, asker_id, project_id, computer_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			workspaceID, message.ID, message.ChannelID, ask.AgentID, personID, ask.ProjectID, ask.ComputerID)
		return err
	}
}

// lockThings keeps the project, the computer with its approvals, and the agent as they are.
func lockThings(ctx context.Context, tx pgx.Tx, a asked) error {
	for _, step := range []struct{ sql, id string }{
		{"SELECT 1 FROM projects WHERE workspace_id = $1 AND id = $2 FOR SHARE", a.ProjectID},
		{"SELECT 1 FROM computers WHERE workspace_id = $1 AND id = $2 FOR NO KEY UPDATE", a.ComputerID},
		{"SELECT 1 FROM agents WHERE workspace_id = $1 AND id = $2 FOR SHARE", a.AgentID},
	} {
		if _, err := tx.Exec(ctx, step.sql, a.WorkspaceID, step.id); err != nil {
			return err
		}
	}
	return nil
}

// problem says why the agent can't answer, as a Problem, or returns nil. It reads only. The answer stays true
// if the caller holds the locks. It doesn't look at the question itself.
func problem(ctx context.Context, tx pgx.Tx, a asked) error {
	var sees, connected, home, ownerSees, folder, on bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = $3 AND removed_at IS NULL)
				AND EXISTS (SELECT 1 FROM channels WHERE id = $2 AND archived_at IS NULL AND id IN (SELECT channel_id FROM visible_channels($1, $3))),
			c.id IS NOT NULL AND c.disconnected_at IS NULL AND a.computer_id = c.id,
			EXISTS (SELECT 1 FROM projects WHERE workspace_id = $1 AND id = $5 AND home_channel_id = $2),
			EXISTS (SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = a.owner_id AND removed_at IS NULL)
				AND $2 IN (SELECT channel_id FROM visible_channels($1, a.owner_id)),
			f.project_id IS NOT NULL, coalesce(f.answers, false) AND a.tool = 'claude' -- the others can't only read
		FROM agents AS a
		LEFT JOIN computers AS c ON c.workspace_id = $1 AND c.id = $6
		LEFT JOIN approved_folders AS f ON f.computer_id = $6 AND f.project_id = $5 AND f.removed_at IS NULL
		WHERE a.workspace_id = $1 AND a.id = $4`,
		a.WorkspaceID, a.ChannelID, a.AskerID, a.AgentID, a.ProjectID, a.ComputerID).Scan(&sees, &connected, &home, &ownerSees, &folder, &on)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotAllowed // no such agent
	}
	if err != nil {
		return err
	}
	if !sees {
		return Gone
	}
	may, err := agents.MayUse(ctx, tx, a.WorkspaceID, a.AskerID, a.AgentID)
	switch {
	case err != nil:
		return err
	case !may:
		return NotAllowed
	case !connected:
		return NoComputer
	case !home:
		return NoProject
	case !ownerSees:
		return OwnerOutside
	case !folder:
		return NoFolder
	case !on:
		return Off
	}
	return nil
}

// hold locks everything that decides whether a question may be answered, and checks it. The error is a
// Problem if it may not. After this, nobody can leave the channel or delete the question until the step ends.
func hold(ctx context.Context, tx pgx.Tx, a asked) (messages.Place, error) {
	var ownerID string // never changes
	if err := tx.QueryRow(ctx, "SELECT owner_id::text FROM agents WHERE id = $1", a.AgentID).Scan(&ownerID); err != nil {
		return messages.Place{}, err
	}
	_, err := members.LockWith(ctx, tx, a.WorkspaceID, a.AskerID, ownerID)
	if errors.Is(err, members.ErrNotFound) {
		return messages.Place{}, Gone
	}
	if err != nil {
		return messages.Place{}, err
	}
	_, err = channels.Find(ctx, tx, a.WorkspaceID, a.ChannelID, a.AskerID, channels.KeepOpen)
	if errors.Is(err, channels.ErrNotFound) {
		return messages.Place{}, Gone
	}
	if err != nil {
		return messages.Place{}, err
	}
	place, err := messages.LockQuestion(ctx, tx, a.WorkspaceID, a.ChannelID, a.QuestionID)
	if errors.Is(err, messages.ErrNotFound) {
		return messages.Place{}, Gone
	}
	if err != nil {
		return messages.Place{}, err
	}
	if err := lockThings(ctx, tx, a); err != nil {
		return messages.Place{}, err
	}
	return place, problem(ctx, tx, a)
}

// giveUp ends an open question without an answer.
func (s *Service) giveUp(ctx context.Context, a asked, why Problem) error {
	return s.log.Save(ctx, a.WorkspaceID, func(tx pgx.Tx) error {
		changed, err := tx.Exec(ctx, `
			UPDATE agent_answers SET state = 'failed', reason = $2, ended_at = clock_timestamp()
			WHERE id = $1 AND state IN ('waiting', 'working')`, a.ID, why)
		if err != nil || changed.RowsAffected() == 0 {
			return err
		}
		return tellPages(ctx, tx, a)
	})
}

// tellPages lets open pages read the question again, which shows how far its answer is.
func tellPages(ctx context.Context, tx pgx.Tx, a asked) error {
	_, err := events.Record(ctx, tx, a.WorkspaceID, events.Event{Kind: events.MessageChanged, ChannelID: a.ChannelID, MessageID: a.QuestionID})
	return err
}

// Check ends questions that nobody can answer any more, every few seconds.
func (s *Service) Check(ctx context.Context) error {
	rows, _ := s.db.Query(ctx, selectAsked+`WHERE state = 'waiting' OR state = 'working' AND taken_at < clock_timestamp() - `+mostWorking+` ORDER BY created_at`) // CollectRows reports the error
	open, err := pgx.CollectRows(rows, pgx.RowToStructByPos[asked])
	if err != nil {
		return fmt.Errorf("check questions to agents: %w", err)
	}
	var problems []error // one broken question must not protect the others
	for _, a := range open {
		if err := s.check(ctx, a); err != nil {
			problems = append(problems, fmt.Errorf("check question %s: %w", a.ID, err))
		}
	}
	return errors.Join(problems...)
}

func (s *Service) check(ctx context.Context, a asked) error {
	if a.State == "working" {
		return s.giveUp(ctx, a, silent)
	}
	err := s.look(ctx, a)
	if why := Problem(""); errors.As(err, &why) {
		return s.giveUp(ctx, a, why)
	}
	return err
}

// look returns a Problem if an open question can't be answered now. Nobody holds a lock here. If someone gets
// a right back at this very moment, they can ask again.
func (s *Service) look(ctx context.Context, a asked) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var late, there bool
		err := tx.QueryRow(ctx, `SELECT state = 'waiting' AND created_at < clock_timestamp() - `+mostWaiting+`,
				EXISTS (SELECT 1 FROM messages AS m WHERE m.workspace_id = a.workspace_id AND m.id = a.question_id AND m.deleted_at IS NULL)
			FROM agent_answers AS a WHERE id = $1`, a.ID).Scan(&late, &there)
		switch {
		case err != nil:
			return err
		case !there:
			return Gone
		case late:
			return tooLate
		}
		return problem(ctx, tx, a)
	})
}

// Offer is an agent that people in a channel could ask.
type Offer struct {
	ID, Name, OwnerName      string
	ComputerID, ComputerName string
	Projects                 []Project // whose files it can read here. Empty if there is a problem
	Problem                  Problem
}

type Project struct{ ID, Name string }

// Offers returns whom the page can offer in a channel, sorted by name. If nobody has switched answers on for
// a project of this channel, the list is empty, so nothing about them shows anywhere.
func (s *Service) Offers(ctx context.Context, workspaceID, channelID, personID string) (list []Offer, err error) {
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		channel, err := channels.FindAny(ctx, tx, workspaceID, channelID, personID, channels.NoLock)
		if err != nil || channel.Direct || channel.Archived {
			return err
		}
		rows, _ := tx.Query(ctx, `
			SELECT p.id::text, p.name FROM projects AS p
			WHERE p.workspace_id = $1 AND p.home_channel_id = $2 AND EXISTS (
				SELECT 1 FROM approved_folders AS f JOIN computers AS c ON c.id = f.computer_id
				WHERE f.project_id = p.id AND f.answers AND f.removed_at IS NULL AND c.disconnected_at IS NULL)
			ORDER BY lower(p.name), p.id`, workspaceID, channel.ID) // CollectRows reports the error
		projects, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Project])
		if err != nil || len(projects) == 0 {
			return err
		}
		rows, _ = tx.Query(ctx, `
			SELECT a.id::text, a.name, u.name, c.id::text, c.name
			FROM agents AS a JOIN users AS u ON u.id = a.owner_id JOIN computers AS c ON c.id = a.computer_id
			WHERE a.workspace_id = $1 AND a.archived_at IS NULL ORDER BY lower(a.name), lower(u.name), a.id`, workspaceID)
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (o Offer, err error) {
			return o, row.Scan(&o.ID, &o.Name, &o.OwnerName, &o.ComputerID, &o.ComputerName)
		})
		if err != nil {
			return err
		}
		for i := range list {
			one := &list[i]
			for _, project := range projects {
				err := problem(ctx, tx, asked{WorkspaceID: workspaceID, ChannelID: channel.ID, AskerID: personID, AgentID: one.ID, ProjectID: project.ID, ComputerID: one.ComputerID})
				if err == nil {
					one.Projects = append(one.Projects, project)
				} else if !errors.As(err, &one.Problem) {
					return err
				}
			}
			if len(one.Projects) > 0 {
				one.Problem = ""
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list agents to ask: %w", err)
	}
	return list, nil
}
