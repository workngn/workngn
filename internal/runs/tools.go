package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/connected"
	"workbench/internal/mcp"
)

// An agent can use the tools that its owner turned on for it, see package connected. This file decides what
// a run may call right now, and writes every call down. Only package connected talks to a tool.

// Tool is a connected tool that a run's agent may use. The starter said yes to it.
type Tool struct {
	ID, Name  string
	TakenAway bool `json:",omitempty"` // before the run's computer asked for it, so the agent never had it
	Program   bool `json:",omitempty"` // on the computer. That one makes the calls, and only in runs that its owner starts
	// NeedsOwner says that it didn't work, and won't until an owner of the workspace does something. Only before a
	// start. A yes doesn't depend on it, because the server asks the tool again at the start.
	NeedsOwner bool `json:"-"`
}

const (
	mostCalls = 200             // in one run, also refused ones
	mostShown = 2000            // characters of the fields that a person has to read before a yes
	callOver  = 2 * time.Minute // a call that is still open after that was lost in a crash
	callHolds = 24 * time.Hour  // a yes, until the computer goes on
)

var ErrInvalidCall = errors.New("an agent can't call this")

// toolsFor returns what an agent has now. On a ticket that not everyone can see, that is nothing, because a
// tool sends what it gets to someone else. Then leftOut says whether it has any elsewhere.
func toolsFor(ctx context.Context, tx pgx.Tx, workspaceID, ticketID, agentID, personID string) (list []Tool, leftOut bool, err error) {
	open, err := isPublic(ctx, tx, workspaceID, ticketID)
	if err != nil {
		return nil, false, err
	}
	list, err = readTools(ctx, tx, `SELECT id, name, false, program, problem = ANY ($3) FROM (
			SELECT t.id::text, t.name, false, t.problem FROM agent_tools AS g JOIN connected_tools AS t ON t.id = g.tool_id WHERE g.agent_id = $1 AND t.removed_at IS NULL
			UNION ALL SELECT p.id::text, p.name, true, '' FROM agent_programs AS g JOIN computer_programs AS p ON p.computer_id = g.computer_id AND p.id = g.program_id
			JOIN agents AS a ON a.id = g.agent_id AND a.computer_id = g.computer_id WHERE a.id = $1 AND a.owner_id = $2
		) AS t (id, name, program, problem) ORDER BY lower(name), id`, agentID, personID, connected.NeedOwner)
	if !open {
		return nil, len(list) > 0, err
	}
	return list, false, err
}

// isPublic says if everyone in the workspace can see a ticket and its thread.
func isPublic(ctx context.Context, tx pgx.Tx, workspaceID, ticketID string) (bool, error) {
	scope, err := scopeOf(ctx, tx, workspaceID, ticketID)
	return scope != nil && scope.PrivateID == "", err
}

// toolsOf returns what a run's yes was about.
func toolsOf(ctx context.Context, db querier, runID string) ([]Tool, error) {
	return readTools(ctx, db, "SELECT tool_id::text, name, taken_away, program, false FROM run_tools WHERE run_id = $1 ORDER BY lower(name)", runID)
}

func readTools(ctx context.Context, db querier, sql string, args ...any) ([]Tool, error) {
	rows, _ := db.Query(ctx, sql, args...) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Tool])
	if err != nil {
		return nil, fmt.Errorf("read the connected tools of an agent: %w", err)
	}
	return list, nil
}

func saveTools(ctx context.Context, tx pgx.Tx, workspaceID, runID string, list []Tool) error {
	for _, one := range list {
		if _, err := tx.Exec(ctx, "INSERT INTO run_tools (workspace_id, run_id, tool_id, name, program) VALUES ($1, $2, $3, $4, $5)", workspaceID, runID, one.ID, one.Name, one.Program); err != nil {
			return fmt.Errorf("save the connected tools of a run: %w", err)
		}
	}
	return nil
}

// mayCall says why a run may not use its tools right now, or nothing. It locks the run until the end of the
// step. Everything is asked again each time, so losing a right counts at once.
func (s *Service) mayCall(ctx context.Context, tx pgx.Tx, computer computers.Known, runID string) (run Run, why Refusal, err error) {
	id, ok := uuid(runID)
	if !ok {
		return Run{}, "", ErrNotFound
	}
	if run, err = one(ctx, tx, "WHERE id = $1 AND computer_id = $2 FOR UPDATE", id, computer.ID); err != nil {
		return Run{}, "", err
	}
	if run.State != Working || run.Stopping {
		return Run{}, "", ErrOver
	}
	var moved bool
	if err := tx.QueryRow(ctx, "SELECT archived_at IS NOT NULL OR computer_id <> $2 FROM agents WHERE id = $1", run.AgentID, computer.ID).Scan(&moved); err != nil {
		return Run{}, "", err
	}
	if allowed, err := s.allowed(ctx, tx, run.WorkspaceID, run.TicketID, run.AgentID, run.StarterID); err != nil {
		return Run{}, "", err
	} else if !allowed || moved {
		return run, RefusedNoRight, nil
	}
	if open, err := isPublic(ctx, tx, run.WorkspaceID, run.TicketID); err != nil {
		return Run{}, "", err
	} else if !open {
		return run, RefusedPrivate, nil
	}
	return run, "", nil
}

// OpenTool is the question of a computer that is about to start a run's agent. It says if the agent may have
// the tool, and notes it if that was taken away since the yes. Once a run has a tool, it keeps it. program says
// that it is one on the computer.
func (s *Service) OpenTool(ctx context.Context, computer computers.Known, runID, toolID string) (has, program bool, err error) {
	id, ok := uuid(toolID)
	if !ok {
		return false, false, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, why, err := s.mayCall(ctx, tx, computer, runID)
		if err != nil {
			return err
		}
		var opened, there, on bool
		err = tx.QueryRow(ctx, `
			SELECT k.program, k.opened_at IS NOT NULL, CASE WHEN k.program THEN p.id IS NOT NULL ELSE t.id IS NOT NULL END,
				CASE WHEN k.program THEN EXISTS (SELECT 1 FROM agent_programs AS g JOIN agents AS a ON a.id = g.agent_id
					WHERE g.agent_id = $3 AND g.computer_id = $4 AND g.program_id = k.tool_id AND a.owner_id = $5)
				ELSE t.removed_at IS NULL AND EXISTS (SELECT 1 FROM agent_tools AS g WHERE g.agent_id = $3 AND g.tool_id = k.tool_id) END
			FROM run_tools AS k LEFT JOIN connected_tools AS t ON t.id = k.tool_id AND t.workspace_id = k.workspace_id
			LEFT JOIN computer_programs AS p ON p.computer_id = $4 AND p.id = k.tool_id
			WHERE k.run_id = $1 AND k.tool_id = $2 FOR UPDATE OF k`, run.ID, id, run.AgentID, computer.ID, run.StarterID).Scan(&program, &opened, &there, &on)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil || why != "" {
			return err // without a right, it doesn't get the tool now
		}
		if has = there && (opened || on); opened {
			return nil
		}
		_, err = tx.Exec(ctx, "UPDATE run_tools SET taken_away = NOT $3, opened_at = CASE WHEN $3 THEN clock_timestamp() END WHERE run_id = $1 AND tool_id = $2", run.ID, id, has)
		return err
	})
	if err != nil {
		return false, false, fmt.Errorf("open a connected tool of a run: %w", err)
	}
	return has, program, nil
}

// stricter is the level that counts, if there are two.
const stricter = `CASE WHEN 'blocked' IN (%[1]s, %[2]s) THEN 'blocked' WHEN 'approval' IN (%[1]s, %[2]s) THEN 'approval' ELSE 'allowed' END`

// ToolAction is what an agent can call, with the tool's own words.
type ToolAction struct {
	Name, Description string
	Fields            json.RawMessage
}

// KeepActions saves what a tool can do now, right after someone asked it. From here on, the run can call
// exactly that. It returns what the agent gets to see, which is everything that isn't blocked.
func (s *Service) KeepActions(ctx context.Context, computer computers.Known, runID, toolID string, older bool) (list []ToolAction, err error) {
	id, ok := uuid(toolID)
	if !ok {
		return nil, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, why, err := s.mayCall(ctx, tx, computer, runID)
		if err != nil || why != "" {
			return err
		}
		has, err := tx.Exec(ctx, "UPDATE run_tools SET older = $3 WHERE run_id = $1 AND tool_id = $2 AND opened_at IS NOT NULL", run.ID, id, older)
		if err != nil {
			return err
		}
		if has.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, "DELETE FROM run_tool_actions WHERE run_id = $1 AND tool_id = $2", run.ID, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO run_tool_actions (run_id, tool_id, name, fields, level)
			SELECT $1, a.tool_id, a.name, a.fields, `+fmt.Sprintf(stricter, "a.level", "coalesce(l.level, 'allowed')")+`
			FROM connected_tool_actions AS a LEFT JOIN agent_tool_limits AS l ON l.agent_id = $3 AND l.tool_id = a.tool_id AND l.action = a.name
			WHERE a.tool_id = $2 AND a.offered`, run.ID, id, run.AgentID)
		if err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, `
			SELECT k.name, a.description, k.fields FROM run_tool_actions AS k JOIN connected_tool_actions AS a ON a.tool_id = k.tool_id AND a.name = k.name
			WHERE k.run_id = $1 AND k.tool_id = $2 AND k.level <> 'blocked' ORDER BY k.level, k.name COLLATE "C"`, run.ID, id) // CollectRows reports the error
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ToolAction])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("save what a run's tool can do: %w", err)
	}
	return list, nil
}

// Call is what an agent wants from a tool.
type Call struct {
	Number         int // counted by the computer. With the same one, it asks again after a lost answer
	ToolID, Action string
	Fields         string       // as JSON, see mcp.CleanFields
	HeldKey        bool         // the computer found a known key in the fields, and hid it
	Program        ProgramLevel // empty for a tool that our server calls
}

// CallState says how a call ended.
type CallState string

const (
	CallRefused CallState = "refused"
	CallAsked   CallState = "asked" // it waits for a person's yes
	CallSending CallState = "sending"
	CallDone    CallState = "done"
	CallFailed  CallState = "failed"
	CallUnknown CallState = "unknown" // it may have happened
	CallLimit   CallState = "limit"   // the run has used up its calls. This isn't written down
)

// Refusal says why a call was refused.
type Refusal string

const (
	RefusedNoRight  Refusal = "no-right" // the starter or the computer's owner lost a right
	RefusedPrivate  Refusal = "private"  // not everyone can see the ticket any more
	RefusedRemoved  Refusal = "removed"  // the tool is gone, or never was there
	RefusedBlocked  Refusal = "blocked"
	RefusedApproval Refusal = "approval"    // a person must say yes, and the run has asked as often as it may
	RefusedKey      Refusal = "key"         // there was a known key in the fields
	RefusedLong     Refusal = "too-long"    // a person must say yes, and nobody could read all of it
	RefusedSecond   Refusal = "second"      // a person must say yes, and another call waits for one already
	RefusedPerson   Refusal = "person"      // the owner of the computer said no
	RefusedLate     Refusal = "late"        // nobody said yes in time, or the yes is too old
	RefusedChanged  Refusal = "changed"     // the tool changed the action after a person was asked
	RefusedOver     Refusal = "over"        // the run ended before
	RefusedOwner    Refusal = "needs-owner" // by the tool itself, until an owner of the workspace does something
	RefusedOff      Refusal = "off"         // a person must say yes, and the computer doesn't let anyone do that on the page
)

// ProgramLevel is what a computer says about an action of one of its programs. Its owner chose that there, and
// the computer decides about it again after a yes.
type ProgramLevel string

const (
	ProgramAllowed  ProgramLevel = "allowed"
	ProgramApproval ProgramLevel = "approval"
	ProgramBlocked  ProgramLevel = "blocked"
	ProgramOff      ProgramLevel = "off" // it needs approval, and nobody may give that on the page
)

// Noted is a call that is written down.
type Noted struct {
	State  CallState
	Reason Refusal
	Again  bool // it was there before, so it must not be sent
	// Program says that the computer makes the call itself, and not our server.
	Program bool
	// For sending it:
	WorkspaceID string
	Schema      json.RawMessage
	Older       bool
}

// NoteCall writes a call down, and decides about it. Only if the state is CallSending and it isn't there
// again, the caller sends it, once, and then calls EndCall. If it is CallAsked, a person has to say yes first,
// see Pause, Decide and TakeAllowed.
func (s *Service) NoteCall(ctx context.Context, computer computers.Known, runID string, call Call) (noted Noted, err error) {
	tool, ok := uuid(call.ToolID)
	if !ok || call.Number <= 0 || call.Number >= 1e9 || !utf8.ValidString(call.Fields) {
		return Noted{}, ErrInvalidCall
	}
	noted.Program = call.Program != ""
	if noted.Program && (!mcp.GoodName(call.Action) || !slices.Contains([]ProgramLevel{ProgramAllowed, ProgramApproval, ProgramBlocked, ProgramOff}, call.Program)) {
		return Noted{}, ErrInvalidCall
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, why, err := s.mayCall(ctx, tx, computer, runID)
		if err != nil {
			return err
		}
		noted.WorkspaceID = run.WorkspaceID
		var same bool
		var state string
		err = tx.QueryRow(ctx, "SELECT tool_id = $3 AND action = $4 AND fields = $5 AND program = $6, state, reason FROM run_calls WHERE run_id = $1 AND number = $2",
			run.ID, call.Number, tool, call.Action, call.Fields, noted.Program).Scan(&same, &state, &noted.Reason)
		switch {
		case err == nil && !same:
			return ErrInvalidCall // otherwise the list would show something else than what was sent
		case err == nil:
			noted.State, noted.Again = CallState(state), true
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		var name, print string
		var level *string
		var program, there bool
		// The level from the start counts, and also today's. So making it stricter counts at once, and making
		// it less strict only for the next start.
		err = tx.QueryRow(ctx, `
			SELECT k.name, k.program, k.older, k.opened_at IS NOT NULL AND CASE WHEN k.program THEN EXISTS (SELECT 1 FROM computer_programs AS p WHERE p.computer_id = $5 AND p.id = k.tool_id)
					ELSE EXISTS (SELECT 1 FROM connected_tools AS t WHERE t.id = k.tool_id) END, a.fields, coalesce(w.print, ''),
				`+fmt.Sprintf(stricter, "a.level", fmt.Sprintf(stricter, "coalesce(w.level, 'blocked')", "coalesce(l.level, 'allowed')"))+`
			FROM run_tools AS k LEFT JOIN run_tool_actions AS a ON a.run_id = k.run_id AND a.tool_id = k.tool_id AND a.name = $3
			LEFT JOIN connected_tool_actions AS w ON w.tool_id = k.tool_id AND w.name = $3
			LEFT JOIN agent_tool_limits AS l ON l.agent_id = $4 AND l.tool_id = k.tool_id AND l.action = $3
			WHERE k.run_id = $1 AND k.tool_id = $2`, run.ID, tool, call.Action, run.AgentID, computer.ID).Scan(&name, &program, &noted.Older, &there, &noted.Schema, &print, &level)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (program != noted.Program || !program && noted.Schema == nil) {
			return ErrInvalidCall // the computer only passes on what we gave it
		}
		if err != nil {
			return err
		}
		if program {
			level = new(string(call.Program))
		}
		noted.State = CallSending
		switch {
		case why != "":
		case !there:
			why = RefusedRemoved
		case *level == "blocked":
			why = RefusedBlocked
		case call.HeldKey:
			why = RefusedKey
		case *level == string(ProgramOff):
			why = RefusedOff
		case *level != "allowed":
			noted.State = CallAsked
			if why, err = whyNotAsk(ctx, tx, run.ID, call.Fields); err != nil {
				return err
			}
		}
		if noted.Reason = why; why != "" {
			noted.State = CallRefused
		}
		added, err := tx.Exec(ctx, `
			INSERT INTO run_calls (workspace_id, run_id, number, tool_id, tool, action, fields, state, reason, ended_at, print, program)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, CASE WHEN $8 = 'refused' THEN clock_timestamp() END, $11, $12
			WHERE (SELECT count(*) FROM run_calls WHERE run_id = $2) < $10`,
			run.WorkspaceID, run.ID, call.Number, tool, name, call.Action, call.Fields, noted.State, noted.Reason, mostCalls, print, program)
		if err == nil && added.RowsAffected() == 0 {
			noted.State, noted.Reason = CallLimit, ""
		}
		return err
	})
	if err != nil {
		return Noted{}, fmt.Errorf("write a call down: %w", err)
	}
	return noted, nil
}

// whyNotAsk says why no person can be asked about a call, or nothing.
func whyNotAsk(ctx context.Context, tx pgx.Tx, runID, fields string) (Refusal, error) {
	var asked int
	var waits bool
	err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM run_questions WHERE run_id = $1),
		EXISTS (SELECT 1 FROM run_calls AS c WHERE c.run_id = $1 AND c.state = 'asked' AND NOT EXISTS (SELECT 1 FROM run_questions AS q WHERE q.run_id = $1 AND q.call = c.number))`,
		runID).Scan(&asked, &waits)
	switch {
	case err != nil:
		return "", err
	case waits:
		return RefusedSecond, nil
	case asked >= mostQuestions:
		return RefusedApproval, nil
	case utf8.RuneCountInString(fields) > mostShown:
		return RefusedLong, nil
	}
	return "", nil
}

// Allowed is a call that a person was asked about, as it was stored then. Nothing of it comes from the
// computer or the agent a second time.
type Allowed struct {
	Noted
	Number                       int
	ToolID, Tool, Action, Fields string
}

// TakeAllowed is for the start after the decision about a call. If the state is CallSending and it isn't there
// again, there is a yes, and the caller sends the call, once, and then calls EndCall. Every right is asked
// again, because hours can lie in between.
func (s *Service) TakeAllowed(ctx context.Context, computer computers.Known, runID string) (all Allowed, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, why, err := s.mayCall(ctx, tx, computer, runID)
		if err != nil {
			return err
		}
		all.WorkspaceID = run.WorkspaceID
		asked, err := newest(ctx, tx, run.ID)
		if err != nil {
			return err
		}
		if asked == nil || asked.Call == nil {
			return ErrNotFound
		}
		var there, same, fresh bool
		var level string
		err = tx.QueryRow(ctx, `
			SELECT c.number, c.tool_id::text, c.tool, c.action, c.fields, c.state, c.reason, c.program, coalesce(k.older, false), a.fields,
				CASE WHEN c.program THEN EXISTS (SELECT 1 FROM computer_programs AS p WHERE p.computer_id = $5 AND p.id = c.tool_id)
					ELSE EXISTS (SELECT 1 FROM connected_tools AS t WHERE t.id = c.tool_id) END,
				c.program OR coalesce(w.offered AND w.print = c.print, false) AND a.name IS NOT NULL,
				`+fmt.Sprintf(stricter, "coalesce(a.level, 'blocked')", fmt.Sprintf(stricter, "coalesce(w.level, 'blocked')", "coalesce(l.level, 'allowed')"))+`,
				coalesce(q.decided_at > clock_timestamp() - make_interval(secs => $4), false)
			FROM run_calls AS c JOIN run_questions AS q ON q.run_id = c.run_id AND q.call = c.number
			LEFT JOIN run_tools AS k ON k.run_id = c.run_id AND k.tool_id = c.tool_id
			LEFT JOIN run_tool_actions AS a ON a.run_id = c.run_id AND a.tool_id = c.tool_id AND a.name = c.action
			LEFT JOIN connected_tool_actions AS w ON w.tool_id = c.tool_id AND w.name = c.action
			LEFT JOIN agent_tool_limits AS l ON l.agent_id = $3 AND l.tool_id = c.tool_id AND l.action = c.action
			WHERE c.run_id = $1 AND c.number = $2 FOR UPDATE OF c`, run.ID, asked.Call.Number, run.AgentID, callHolds.Seconds(), computer.ID).
			Scan(&all.Number, &all.ToolID, &all.Tool, &all.Action, &all.Fields, &all.State, &all.Reason, &all.Program, &all.Older, &all.Schema, &there, &same, &level, &fresh)
		if err != nil {
			return err
		}
		if all.State != CallAsked {
			all.Again = true
			return nil
		}
		switch {
		case asked.Decision == RefuseIt && asked.Answer.Author != "":
			why = RefusedPerson
		case asked.Decision != AllowOnce || !fresh:
			why = RefusedLate
		case why != "":
		case !there:
			why = RefusedRemoved
		case !same:
			why = RefusedChanged
		case level == "blocked" && !all.Program: // of a program, only its computer knows
			why = RefusedBlocked
		}
		if all.State, all.Reason = CallSending, why; why != "" {
			all.State = CallRefused
		}
		_, err = tx.Exec(ctx, `UPDATE run_calls SET state = $3, reason = $4, sent_at = CASE WHEN $3 = 'sending' THEN clock_timestamp() END,
			ended_at = CASE WHEN $3 = 'refused' THEN clock_timestamp() END WHERE run_id = $1 AND number = $2`, run.ID, all.Number, all.State, all.Reason)
		return err
	})
	if err != nil {
		return Allowed{}, fmt.Errorf("take the call that a person allowed: %w", err)
	}
	return all, nil
}

// EndCall saves how a call ended. Only a call that the tool refused, because an owner must do something, has a reason.
func (s *Service) EndCall(ctx context.Context, runID string, number int, state CallState, reason Refusal) error {
	if (state != CallRefused || reason != RefusedOwner) && (reason != "" || !slices.Contains([]CallState{CallDone, CallFailed, CallUnknown}, state)) {
		return ErrInvalidCall
	}
	_, err := s.db.Exec(ctx, "UPDATE run_calls SET state = $3, reason = $4, ended_at = clock_timestamp() WHERE run_id = $1 AND number = $2 AND state = 'sending'", runID, number, state, reason)
	if err != nil {
		return fmt.Errorf("save how a call ended: %w", err)
	}
	return nil
}

// EndProgramCall saves how a call ended that the computer made itself. After a yes, it can also refuse the call,
// because it checks everything again. It counts also when the run is over.
func (s *Service) EndProgramCall(ctx context.Context, computer computers.Known, runID string, number int, state CallState, reason Refusal) error {
	id, ok := uuid(runID)
	if !ok {
		return ErrNotFound
	}
	refused := state == CallRefused && slices.Contains([]Refusal{RefusedChanged, RefusedBlocked, RefusedLate, RefusedOff, RefusedRemoved}, reason)
	if !refused && (reason != "" || !slices.Contains([]CallState{CallDone, CallFailed, CallUnknown}, state)) {
		return ErrInvalidCall
	}
	var before CallState
	err := s.db.QueryRow(ctx, `
		WITH call AS (SELECT c.run_id, c.number, c.state FROM run_calls AS c JOIN runs AS r ON r.id = c.run_id
			WHERE c.run_id = $1 AND c.number = $2 AND r.computer_id = $3 AND c.program FOR UPDATE OF c),
		saved AS (UPDATE run_calls AS c SET state = $4, reason = $5, ended_at = clock_timestamp() FROM call WHERE c.run_id = call.run_id AND c.number = call.number AND call.state = 'sending')
		SELECT state FROM call`, id, number, computer.ID, state, reason).Scan(&before)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return fmt.Errorf("save how a program's call ended: %w", err)
	case before != CallSending && before != state:
		return ErrInvalidCall
	}
	return nil
}

// Called is a line in the list of calls.
type Called struct {
	Number               int
	Tool, Action, Fields string
	AskedAt              time.Time
	State                CallState
	Reason               Refusal
	DecidedBy            string // who allowed or refused it, if somebody did
	Program              bool   // on the run's computer
}

// Calls returns every call of a run, for someone who can see the ticket.
func (s *Service) Calls(ctx context.Context, workspaceID, userID, runID string) (list []Called, err error) {
	id, ok := uuid(runID)
	if !ok {
		return nil, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2", workspaceID, id)
		if err != nil {
			return err
		}
		if sees, err := s.rights.MaySee(ctx, tx, workspaceID, userID, run.TicketID); err != nil {
			return err
		} else if !sees {
			return ErrNotFound
		}
		rows, _ := tx.Query(ctx, `
			SELECT c.number, c.tool, c.action, c.fields, c.asked_at, CASE
					WHEN c.state = 'sending' AND coalesce(c.sent_at, c.asked_at) < clock_timestamp() - make_interval(secs => $2) THEN 'unknown'
					WHEN c.state = 'asked' AND (q.decision = 'refused' OR q.decision IS NULL AND q.until <= clock_timestamp() OR r.ended_at IS NOT NULL) THEN 'refused'
					ELSE c.state END,
				CASE WHEN c.state <> 'asked' THEN c.reason WHEN q.decision = 'refused' THEN 'person' WHEN q.decision IS NULL AND q.until <= clock_timestamp() THEN 'late'
					WHEN r.ended_at IS NOT NULL THEN 'over' ELSE '' END, coalesce(q.decided_by, ''), c.program
			FROM run_calls AS c JOIN runs AS r ON r.id = c.run_id LEFT JOIN run_questions AS q ON q.run_id = c.run_id AND q.call = c.number
			WHERE c.run_id = $1 ORDER BY c.number`, run.ID, callOver.Seconds()) // CollectRows reports the error
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Called])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list the calls of a run: %w", err)
	}
	return list, nil
}
