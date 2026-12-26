package connected

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/agents"
	"workbench/internal/members"
)

// The owner of an agent turns connected tools on for it, one by one. For each action, they can only be
// stricter than the workspace's owners. What a run may call is in package runs.

// ToolChoice is a tool of the workspace, as the owner of an agent sees it.
type ToolChoice struct {
	Tool
	On     bool
	Limits map[string]Level // where this agent may do less, by the action's name
	// Program says that it's one on the agent's computer. Then only the ID, the name and On are set.
	Program bool
}

// Tools returns every tool of the workspace, and what the person's own agent may do with it.
func (s *Service) ForAgent(ctx context.Context, workspaceID, userID, agentID string) ([]ToolChoice, error) {
	return s.withTools(ctx, workspaceID, userID, agentID, func(pgx.Tx, agents.Agent) error { return nil })
}

// SetTool turns a tool on or off. A run at work keeps what it has.
func (s *Service) SetTool(ctx context.Context, workspaceID, userID, agentID, toolID string, on bool) ([]ToolChoice, error) {
	return s.withTools(ctx, workspaceID, userID, agentID, func(tx pgx.Tx, agent agents.Agent) error {
		if found, err := setProgram(ctx, tx, workspaceID, agent, toolID, on); found || err != nil {
			return err
		}
		id, err := lockTool(ctx, tx, workspaceID, toolID)
		if !on && errors.Is(err, ErrNotFound) {
			return nil // it's off anyway
		}
		if err != nil {
			return err
		}
		if !on {
			_, err := tx.Exec(ctx, "DELETE FROM agent_tools WHERE agent_id = $1 AND tool_id = $2", agent.ID, id)
			return err
		}
		if agent.Archived {
			return agents.ErrArchived
		}
		_, err = tx.Exec(ctx, "INSERT INTO agent_tools (workspace_id, agent_id, tool_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING", workspaceID, agent.ID, id)
		return err
	})
}

// LimitAction sets the most that this agent may do with an action. Allowed means whatever the workspace's
// owners say. A stricter limit also counts for a run at work.
func (s *Service) LimitAction(ctx context.Context, workspaceID, userID, agentID, toolID, action string, level Level) ([]ToolChoice, error) {
	if level != Allowed && level != NeedsApproval && level != Blocked {
		return nil, ErrInvalidLevel
	}
	if strings.Contains(action, "\x00") { // the database can't even look for it
		return nil, ErrNoAction
	}
	return s.withTools(ctx, workspaceID, userID, agentID, func(tx pgx.Tx, agent agents.Agent) error {
		id, err := lockTool(ctx, tx, workspaceID, toolID)
		if err != nil {
			return err
		}
		if level == Allowed {
			_, err := tx.Exec(ctx, "DELETE FROM agent_tool_limits WHERE agent_id = $1 AND tool_id = $2 AND action = $3", agent.ID, id, action)
			return err
		}
		saved, err := tx.Exec(ctx, `
			INSERT INTO agent_tool_limits (workspace_id, agent_id, tool_id, action, level)
			SELECT $1, $2, tool_id, name, $5 FROM connected_tool_actions WHERE tool_id = $3 AND name = $4 AND offered
			ON CONFLICT (agent_id, tool_id, action) DO UPDATE SET level = excluded.level`, workspaceID, agent.ID, id, action, level)
		if err == nil && saved.RowsAffected() == 0 {
			err = ErrNoAction
		}
		return err
	})
}

// setProgram turns a program on the agent's own computer on or off. found says if the ID is one of those.
func setProgram(ctx context.Context, tx pgx.Tx, workspaceID string, agent agents.Agent, programID string, on bool) (found bool, err error) {
	var id, computer pgtype.UUID
	if id.Scan(programID) != nil {
		return false, nil
	}
	err = tx.QueryRow(ctx, `SELECT p.computer_id FROM computer_programs AS p JOIN agents AS a ON a.computer_id = p.computer_id JOIN computers AS c ON c.id = p.computer_id
		WHERE a.id = $1 AND p.id = $2 AND c.disconnected_at IS NULL FOR SHARE OF p`, agent.ID, id).Scan(&computer)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	case err != nil:
		return false, err
	case !on:
		_, err = tx.Exec(ctx, "DELETE FROM agent_programs WHERE agent_id = $1 AND computer_id = $2 AND program_id = $3", agent.ID, computer, id)
	case agent.Archived:
		err = agents.ErrArchived
	default:
		_, err = tx.Exec(ctx, "INSERT INTO agent_programs (workspace_id, agent_id, computer_id, program_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING", workspaceID, agent.ID, computer, id)
	}
	return true, err
}

// lockTool makes sure that nobody removes the tool until the change is saved.
func lockTool(ctx context.Context, tx pgx.Tx, workspaceID, toolID string) (id pgtype.UUID, err error) {
	if id.Scan(toolID) != nil {
		return id, ErrNotFound
	}
	err = tx.QueryRow(ctx, "SELECT id FROM connected_tools WHERE workspace_id = $1 AND id = $2 AND removed_at IS NULL FOR SHARE", workspaceID, id).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return id, err
}

// withTools runs one change to the tools of a person's own agent, and returns them afterwards. It records no
// event, because only this person sees them.
func (s *Service) withTools(ctx context.Context, workspaceID, userID, agentID string, change func(tx pgx.Tx, agent agents.Agent) error) (list []ToolChoice, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		agent, err := agents.FindMine(ctx, tx, workspaceID, userID, agentID)
		if err != nil {
			return err
		}
		if err := change(tx, agent); err != nil {
			return err
		}
		tools, err := forAgents(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		for _, tool := range tools {
			one := ToolChoice{Tool: tool, Limits: map[string]Level{}}
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM agent_tools WHERE agent_id = $1 AND tool_id = $2)", agent.ID, tool.ID).Scan(&one.On); err != nil {
				return err
			}
			rows, _ := tx.Query(ctx, "SELECT action, level FROM agent_tool_limits WHERE agent_id = $1 AND tool_id = $2", agent.ID, tool.ID) // ForEachRow reports the error
			var action string
			var level Level
			if _, err := pgx.ForEachRow(rows, []any{&action, &level}, func() error { one.Limits[action] = level; return nil }); err != nil {
				return err
			}
			list = append(list, one)
		}
		rows, _ := tx.Query(ctx, `
			SELECT p.id::text, p.name, EXISTS (SELECT 1 FROM agent_programs AS g WHERE g.agent_id = a.id AND g.computer_id = p.computer_id AND g.program_id = p.id)
			FROM agents AS a JOIN computer_programs AS p ON p.computer_id = a.computer_id JOIN computers AS c ON c.id = a.computer_id
			WHERE a.id = $1 AND c.disconnected_at IS NULL ORDER BY lower(p.name), p.id`, agent.ID) // ForEachRow reports the error
		one := ToolChoice{Program: true}
		_, err = pgx.ForEachRow(rows, []any{&one.ID, &one.Name, &one.On}, func() error { list = append(list, one); return nil })
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("connected tools of an agent: %w", err)
	}
	return list, nil
}
