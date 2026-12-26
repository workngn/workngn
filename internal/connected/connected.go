// Package connected keeps the tools that owners add for their whole workspace, such as Sentry (F6.7). Our
// server keeps the key and is the only one that calls a tool. It speaks MCP, a common standard for that.
//
// An owner sees what a tool can do, and sets the most that agents may ever do with each action. What a run
// may call right now is in package runs.
package connected

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"workbench/internal/mcp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/addresses"
	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/known"
	"workbench/internal/members"
	"workbench/internal/names"
	"workbench/internal/places"
	"workbench/internal/secrets"
	"workbench/internal/visible"
	"workbench/internal/workspaces"
)

var (
	ErrInvalidName   = errors.New("this can't be the name of a tool")
	ErrInvalidKey    = errors.New("this can't be the key of a tool")
	ErrInvalidHeader = errors.New("a key can't go into this header")
	ErrInvalidLevel  = errors.New("this isn't a level")
	ErrKeyShown      = errors.New("the key is also in a field that people see")
	ErrNameTaken     = errors.New("this workspace already has a tool with that name")
	ErrTooMany       = errors.New("this workspace has 20 tools")
	ErrNotFound      = errors.New("this tool isn't connected")
	ErrNoAction      = errors.New("the tool doesn't have this action now")
	ErrActionChanged = errors.New("the tool changed this action in the meantime")
	ErrKeyChanged    = errors.New("someone replaced the key during the check")
	ErrStopping      = errors.New("the server is stopping")
	ErrOneAtATime    = errors.New("this person already checks a tool")
	ErrChecksHere    = errors.New("too many checks are running in this workspace")
	ErrTooManyChecks = errors.New("too many checks are running")
)

const mostTools = 20 // in one workspace

// Tool is one that owners added, without its key.
type Tool struct {
	ID, Name, Address string
	Header            string // the header that the key goes into. Empty is the usual one
	HasKey            bool
	SignedIn          bool     // the key is the access from a sign-in in the browser
	Program           *Program // how its service knows us, if somebody registered us there
	Readable          bool     // whether SECRETS_KEY opens the key
	AddedBy           string   // the name of who entered the key
	AddedAt           time.Time
	CheckedAt         *time.Time // nil until this key was tried
	Problem           Problem    // of that check. The actions are from the last good one
	LeftOut           int        // so many actions can't be used here
	Actions           []Action
	UsedBy            []Use // the runs at work that use it
}

// Use is a run at work that uses a tool.
type Use struct {
	Agent  string
	Ticket string // its name, such as APP-12. Empty if not everyone can see it any more
}

// NewTool is what an owner enters.
type NewTool struct {
	Name, Address string
	Key           Key
}

// Key is a key and where it goes. The text is empty if the tool needs none.
type Key struct {
	Header string
	Text   secrets.Text
}

// Service keeps the tools of all workspaces. Create it with New.
type Service struct {
	db      *pgxpool.Pool
	log     *events.Log
	box     *secrets.Box
	client  client
	checks  places.Places
	running context.Context // ends when the server stops
	stop    context.CancelFunc
	home    home
}

// New needs the addresses in a private network that the administrator allows.
func New(db *pgxpool.Pool, log *events.Log, box *secrets.Box, local []netip.AddrPort) *Service {
	running, stop := context.WithCancel(context.Background())
	return &Service{
		db: db, log: log, box: box, client: client{local: local, limit: askLimit, pause: failPause}, running: running, stop: stop,
		checks: places.Places{Most: 8, Each: 2, Alone: ErrOneAtATime, Crowded: ErrChecksHere, Full: ErrTooManyChecks},
	}
}

// Stop ends every check, because the server is stopping.
func (s *Service) Stop() { s.stop() }

// SecretsProblem returns secrets.ErrNoKey, secrets.ErrBrokenKey, or nil if keys can be stored.
func (s *Service) SecretsProblem() error { return s.box.Problem() }

const selectTools = `
	SELECT t.id::text, t.name, t.address, t.header, t.has_key, u.name, t.added_at, t.checked_at, t.problem, t.left_out, t.sealed_key, t.key_id::text, t.signs_in, t.sealed_program
	FROM connected_tools AS t JOIN users AS u ON u.id = t.added_by
	WHERE t.workspace_id = $1`

const isThere = " AND t.removed_at IS NULL"

// inUse are the runs at work that use a tool. They keep it until they end, also if it was removed.
const inUse = `
	FROM run_tools AS k JOIN runs AS r ON r.id = k.run_id
	WHERE k.tool_id = t.id AND k.opened_at IS NOT NULL AND NOT k.taken_away AND r.state IN ('working', 'paused')`

// stored is one line of the table.
type stored struct {
	Tool
	sealed []byte
	keyID  string
}

func (s *Service) scan(workspaceID string) pgx.RowToFunc[stored] {
	return func(row pgx.CollectableRow) (one stored, err error) {
		var program []byte
		err = row.Scan(&one.ID, &one.Name, &one.Address, &one.Header, &one.HasKey, &one.AddedBy, &one.AddedAt, &one.CheckedAt, &one.Problem, &one.LeftOut, &one.sealed, &one.keyID, &one.SignedIn, &program)
		one.Program = s.openProgram(workspaceID, one.Tool, program)
		_, opening := s.box.Open(placeOf(workspaceID, one.Tool), one.sealed)
		one.Readable = opening == nil
		return one, err
	}
}

// placeOf ties a key to its line, and also to where it is sent. So nobody who can only change the
// database can move it to another workspace, or have it sent to another address.
func placeOf(workspaceID string, tool Tool) secrets.Place {
	if tool.SignedIn {
		return secrets.At("connected tool sign-in", workspaceID, tool.ID, tool.Address)
	}
	return secrets.At("connected tool key", workspaceID, tool.ID, tool.Address, tool.Header)
}

// List returns the tools of a workspace, sorted by name. Only owners can see them.
func (s *Service) List(ctx context.Context, workspace workspaces.Workspace) (list []Tool, err error) {
	if workspace.Role != workspaces.Owner {
		return nil, workspaces.ErrOwnersOnly
	}
	// One look at both tables, so that no tool comes with the actions of another moment.
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, selectTools+isThere+" ORDER BY lower(t.name)", workspace.ID) // CollectRows reports the error
		all, err := pgx.CollectRows(rows, s.scan(workspace.ID))
		if err != nil {
			return err
		}
		for _, one := range all {
			if one.Actions, err = actionsOf(ctx, tx, one.ID); err != nil {
				return err
			}
			if one.UsedBy, err = usedBy(ctx, tx, one.ID); err != nil {
				return err
			}
			list = append(list, one.Tool)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list connected tools: %w", err)
	}
	return list, nil
}

func usedBy(ctx context.Context, tx pgx.Tx, toolID string) ([]Use, error) {
	rows, _ := tx.Query(ctx, `
		SELECT a.name, coalesce((SELECT p.prefix || '-' || i.number FROM tickets AS i JOIN projects AS p ON p.id = i.project_id
			JOIN channels AS h ON h.id = p.home_channel_id JOIN messages AS m ON m.workspace_id = i.workspace_id AND m.id = i.thread_id
			JOIN channels AS c ON c.id = m.channel_id WHERE i.id = u.ticket_id AND NOT h.private AND NOT c.private), '')
		FROM (SELECT r.agent_id, r.ticket_id, r.created_at FROM connected_tools AS t, LATERAL (SELECT r.*`+inUse+`) AS r WHERE t.id = $1) AS u
		JOIN agents AS a ON a.id = u.agent_id ORDER BY u.created_at`, toolID) // CollectRows reports the error
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Use])
}

// forAgents returns the tools of a workspace with what they can do, for someone who owns an agent. Nothing
// about their keys is in there, and of a problem they hear only NeedsOwner. The caller checks the person.
func forAgents(ctx context.Context, tx pgx.Tx, workspaceID string) ([]Tool, error) {
	rows, _ := tx.Query(ctx, "SELECT t.id::text, t.name, t.address, t.problem FROM connected_tools AS t WHERE t.workspace_id = $1"+isThere+" ORDER BY lower(t.name)", workspaceID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (one Tool, err error) {
		return one, row.Scan(&one.ID, &one.Name, &one.Address, &one.Problem)
	})
	for i := range list {
		if err == nil {
			list[i].Actions, err = actionsOf(ctx, tx, list[i].ID)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("list connected tools: %w", err)
	}
	return list, nil
}

func actionsOf(ctx context.Context, tx pgx.Tx, toolID string) ([]Action, error) {
	rows, _ := tx.Query(ctx, `
		SELECT name, description, fields, print, level, changed FROM connected_tool_actions
		WHERE tool_id = $1 AND offered ORDER BY name COLLATE "C"`, toolID)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (one Action, err error) {
		err = row.Scan(&one.Name, &one.Description, &one.Definition, &one.Print, &one.Level, &one.Changed)
		one.Fields = mcp.FieldsOf(one.Definition)
		return one, err
	})
}

// Add stores a new tool. userID is the owner who asks for it.
func (s *Service) Add(ctx context.Context, workspace workspaces.Workspace, userID string, entered NewTool) (Tool, error) {
	if workspace.Role != workspaces.Owner {
		return Tool{}, workspaces.ErrOwnersOnly
	}
	if err := s.SecretsProblem(); err != nil {
		return Tool{}, err
	}
	tool := Tool{Name: visible.Text(entered.Name)}
	if !names.Visible(tool.Name) || utf8.RuneCountInString(tool.Name) > 40 {
		return Tool{}, ErrInvalidName
	}
	var err error
	if tool.Address, err = addresses.Clean(entered.Address, s.client.local); err != nil {
		return Tool{}, err
	}
	key, err := cleanKey(entered.Key, tool.Name, tool.Address)
	if err != nil {
		return Tool{}, err
	}
	saved, err := s.change(ctx, workspace.ID, userID, func(tx pgx.Tx) (string, error) {
		var has int
		// First the tools, as everywhere else. Otherwise this and a removal could wait for each other.
		if _, err := tx.Exec(ctx, "SELECT FROM connected_tools WHERE workspace_id = $1 ORDER BY id FOR UPDATE", workspace.ID); err != nil {
			return "", err
		}
		// Everyone who adds one waits here for the others, so two at once can't pass the limit.
		if _, err := tx.Exec(ctx, "SELECT FROM workspaces WHERE id = $1 FOR NO KEY UPDATE", workspace.ID); err != nil {
			return "", err
		}
		if err := tx.QueryRow(ctx, "SELECT count(*), uuidv7()::text FROM connected_tools WHERE workspace_id = $1 AND removed_at IS NULL", workspace.ID).Scan(&has, &tool.ID); err != nil {
			return "", err
		}
		if has >= mostTools {
			return "", ErrTooMany
		}
		tool.Header = key.Header
		sealed, err := s.box.Seal(placeOf(workspace.ID, tool), key.Text)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO connected_tools (id, workspace_id, name, address, header, has_key, sealed_key, added_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			tool.ID, workspace.ID, tool.Name, tool.Address, tool.Header, key.Text.Reveal() != "", sealed, userID)
		return tool.ID, err
	})
	if err != nil {
		return Tool{}, fmt.Errorf("add connected tool: %w", err)
	}
	return saved, nil
}

// ReplaceKey stores a new key. The address never changes: a tool at another one must be added anew.
func (s *Service) ReplaceKey(ctx context.Context, workspace workspaces.Workspace, userID, toolID string, entered Key) (Tool, error) {
	if err := s.SecretsProblem(); err != nil {
		return Tool{}, err
	}
	var before stored
	saved, err := s.change(ctx, workspace.ID, userID, func(tx pgx.Tx) (string, error) {
		old, err := s.find(ctx, tx, workspace.ID, toolID)
		if err != nil {
			return "", err
		}
		before = old
		old.SignedIn = false
		key, err := cleanKey(entered, old.Name, old.Address)
		if err != nil {
			return "", err
		}
		old.Header = key.Header
		sealed, err := s.box.Seal(placeOf(workspace.ID, old.Tool), key.Text)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, `
			UPDATE connected_tools SET header = $1, has_key = $2, sealed_key = $3, key_id = uuidv7(), added_by = $4, added_at = now(), checked_at = NULL, problem = '',
				signs_in = false, sealed_program = NULL, renewing = NULL, renewing_until = NULL
			WHERE id = $5`, key.Header, key.Text.Reveal() != "", sealed, userID, old.ID)
		return old.ID, err
	})
	if err != nil {
		return Tool{}, fmt.Errorf("replace key of connected tool: %w", err)
	}
	s.giveBack(workspace.ID, before)
	return saved, nil
}

// Remove takes a tool away from all agents. Runs at work keep it, unless now is true, and its key is deleted
// after the last one. It also succeeds if the tool was already gone.
func (s *Service) Remove(ctx context.Context, workspace workspaces.Workspace, userID, toolID string, now bool) error {
	var gone *stored
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		id, ok := uuid(toolID)
		if !ok {
			return nil
		}
		// Also one that was removed already, because its owner may want the key gone at once.
		tool, err := s.lock(ctx, tx, workspace.ID, id, "")
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		// What agents may do less with it stays, because a run at work keeps the tool. It goes with the tool's row.
		for _, change := range []string{
			"UPDATE connected_tools SET removed_at = coalesce(removed_at, now()) WHERE id = $1",
			"DELETE FROM agent_tools WHERE tool_id = $1",
		} {
			if _, err := tx.Exec(ctx, change, tool.ID); err != nil {
				return err
			}
		}
		deleted, err := tx.Exec(ctx, "DELETE FROM connected_tools AS t WHERE t.id = $1 AND ($2 OR NOT EXISTS (SELECT 1 "+inUse+"))", tool.ID, now)
		if err != nil {
			return err
		}
		if deleted.RowsAffected() > 0 {
			gone = &tool
		}
		if err := record(ctx, tx, workspace.ID); err != nil {
			return err
		}
		return inbox.EndForAll(ctx, tx, workspace.ID, inbox.ToolNeedsOwner, tool.ID)
	})
	if err != nil {
		return fmt.Errorf("remove connected tool: %w", err)
	}
	if gone != nil {
		s.giveBack(workspace.ID, *gone)
	}
	return nil
}

// Sweep deletes removed tools with their keys, as soon as no run at work uses them, and sign-ins that nobody
// finished.
func (s *Service) Sweep(ctx context.Context) error {
	if _, err := s.db.Exec(ctx, "DELETE FROM tool_sign_ins WHERE expires_at < now()"); err != nil {
		return fmt.Errorf("delete old sign-ins: %w", err)
	}
	rows, _ := s.db.Query(ctx, `DELETE FROM connected_tools AS t WHERE t.removed_at IS NOT NULL AND NOT EXISTS (SELECT 1 `+inUse+`)
		RETURNING t.workspace_id::text, t.id::text, t.address, t.signs_in, t.sealed_key`) // ForEachRow reports the error
	var workspaceID string
	var one stored
	if _, err := pgx.ForEachRow(rows, []any{&workspaceID, &one.ID, &one.Address, &one.SignedIn, &one.sealed}, func() error {
		s.giveBack(workspaceID, one)
		return nil
	}); err != nil {
		return fmt.Errorf("delete removed tools: %w", err)
	}
	return nil
}

// Check tries the key, and asks the tool what it can do. If that fails, the old actions stay.
func (s *Service) Check(ctx context.Context, workspace workspaces.Workspace, userID, toolID string) (Tool, error) {
	done, err := s.checks.Take(workspace.ID, userID)
	if err != nil {
		return Tool{}, err
	}
	defer done()
	var before stored
	// The database waits for nobody. So the person may have been removed or the key replaced in the
	// meantime, and both are looked at again before anything is saved.
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		before, err = s.find(ctx, tx, workspace.ID, toolID)
		return err
	})
	if err != nil {
		return Tool{}, fmt.Errorf("check connected tool: %w", err)
	}
	seen, err := s.look(ctx, workspace.ID, before)
	if err != nil {
		return Tool{}, err
	}
	saved, err := s.change(ctx, workspace.ID, userID, func(tx pgx.Tx) (string, error) {
		now, err := s.find(ctx, tx, workspace.ID, before.ID)
		if err != nil {
			return "", err
		}
		return now.ID, seen.save(ctx, tx, before, now)
	})
	if err != nil {
		return Tool{}, fmt.Errorf("save the actions of a connected tool: %w", err)
	}
	return saved, nil
}

// Refresh does the same right before an agent starts, and when the tool refuses a call. Nobody asked for it, so it
// checks no person, and tells the owners if one of them has to do something. The run must have this tool.
func (s *Service) Refresh(ctx context.Context, workspaceID, toolID string) (older bool, problem Problem, err error) {
	id, ok := uuid(toolID)
	if !ok {
		return false, "", ErrNotFound
	}
	var before stored
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		before, err = s.lock(ctx, tx, workspaceID, id, "")
		return err
	})
	if err != nil {
		return false, "", fmt.Errorf("find a run's tool: %w", err)
	}
	seen, err := s.look(ctx, workspaceID, before)
	if err != nil {
		return false, "", err
	}
	err = s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		now, err := s.lock(ctx, tx, workspaceID, id, "")
		if err != nil {
			return err
		}
		if err := seen.save(ctx, tx, before, now); err != nil {
			return err
		}
		if err := record(ctx, tx, workspaceID); err != nil {
			return err
		}
		return tellOwners(ctx, tx, workspaceID, now, seen.problem)
	})
	if err != nil {
		return false, "", fmt.Errorf("save the actions of a run's tool: %w", err)
	}
	return seen.older, seen.problem, nil
}

// tellOwners puts a message into the inbox of each owner if only one of them can help, and takes it out again when
// the tool works. A problem that can pass by itself changes nothing. before is the tool as it was, and still held.
// It's the last step, because of the inbox.
func tellOwners(ctx context.Context, tx pgx.Tx, workspaceID string, before stored, problem Problem) error {
	if problem == Works && before.Problem != Works {
		return inbox.EndForAll(ctx, tx, workspaceID, inbox.ToolNeedsOwner, before.ID)
	}
	if !problem.NeedsOwner() {
		return nil
	}
	// A run at work can still use a removed tool, but nobody can put that one right any more.
	var there bool
	if err := tx.QueryRow(ctx, "SELECT removed_at IS NULL FROM connected_tools WHERE id = $1", before.ID).Scan(&there); err != nil || !there {
		return err
	}
	return inbox.AddForOwners(ctx, tx, workspaceID, inbox.ToolNeedsOwner, before.ID, needsOwner(before.Name))
}

// seen is what a tool said about itself.
type seen struct {
	actions []Action
	leftOut int
	older   bool
	problem Problem
}

func (s *Service) look(ctx context.Context, workspaceID string, tool stored) (now seen, err error) {
	asking, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.running, cancel)()
	to := target{address: tool.Address, header: tool.Header}
	var raw []mcp.RawAction
	for tries := 1; ; tries++ {
		if to.key, now.problem, err = s.keyOf(asking, workspaceID, tool, to.key.Reveal()); err != nil || now.problem != Works {
			break
		}
		talk := s.client.talkTo(to)
		if raw, now.older, now.problem = talk.list(asking); now.problem != KeyRefused {
			break
		}
		if !tool.SignedIn {
			if to.key.Reveal() == "" && talk.offersSignIn(asking) {
				now.problem = SignInNeeded
			}
			break
		}
		if tries == 2 { // also with a new access
			now.problem = SignInEnded
			break
		}
	}
	if s.running.Err() != nil {
		return seen{}, ErrStopping
	}
	if err := ctx.Err(); err != nil {
		return seen{}, err // whoever asked is gone, so the tool isn't to blame
	}
	if err != nil {
		return seen{}, fmt.Errorf("open the key of a connected tool: %w", err)
	}
	if now.problem == Works && (repeats(raw, to.key) || tool.Program != nil && repeats(raw, tool.Program.Secret)) {
		now.problem = RepeatsKey
	}
	if now.problem == Works {
		if now.actions, now.leftOut = mcp.Clean(raw); len(now.actions) == 0 {
			now.problem = Unclear
		}
	}
	return now, nil
}

// save stores it, unless someone replaced the key in the meantime.
func (n seen) save(ctx context.Context, tx pgx.Tx, before, now stored) error {
	if now.keyID != before.keyID {
		return ErrKeyChanged
	}
	if n.problem != Works {
		_, err := tx.Exec(ctx, "UPDATE connected_tools SET checked_at = now(), problem = $1 WHERE id = $2", n.problem, now.ID)
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE connected_tools SET checked_at = now(), problem = '', left_out = $1 WHERE id = $2", n.leftOut, now.ID); err != nil {
		return err
	}
	return keep(ctx, tx, now.ID, n.actions)
}

// keep stores what a tool can do now. An action that changed needs approval again, and a blocked one stays
// blocked. One that is gone keeps what an owner chose for it. Otherwise a tool could hide a blocked action
// for a moment, and get rid of that.
func keep(ctx context.Context, tx pgx.Tx, toolID string, actions []Action) error {
	offered := make([]string, len(actions))
	batch := &pgx.Batch{}
	for i, one := range actions {
		offered[i] = one.Name
		batch.Queue(`
			INSERT INTO connected_tool_actions AS old (tool_id, name, description, fields, print) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tool_id, name) DO UPDATE SET
				description = excluded.description, fields = excluded.fields, print = excluded.print, offered = true,
				level = CASE WHEN old.level = 'allowed' AND old.print <> excluded.print THEN 'approval' ELSE old.level END,
				changed = old.changed OR old.print <> excluded.print`,
			toolID, one.Name, one.Description, one.Definition, one.Print)
	}
	batch.Queue("DELETE FROM connected_tool_actions WHERE tool_id = $1 AND name <> ALL ($2) AND level = 'approval'", toolID, offered)
	batch.Queue("UPDATE connected_tool_actions SET offered = false WHERE tool_id = $1 AND name <> ALL ($2)", toolID, offered)
	return tx.SendBatch(ctx, batch).Close()
}

// SetLevel sets the most that any agent may do with an action. print is the version that the owner saw. If
// the tool has changed it since, nothing is saved, because the owner must look at it first.
func (s *Service) SetLevel(ctx context.Context, workspace workspaces.Workspace, userID, toolID, action, print string, level Level) (Tool, error) {
	if !slices.Contains([]Level{Allowed, NeedsApproval, Blocked}, level) {
		return Tool{}, ErrInvalidLevel
	}
	if strings.Contains(action, "\x00") { // the database can't even look for it
		return Tool{}, ErrNoAction
	}
	saved, err := s.change(ctx, workspace.ID, userID, func(tx pgx.Tx) (string, error) {
		tool, err := s.find(ctx, tx, workspace.ID, toolID)
		if err != nil {
			return "", err
		}
		var now string
		err = tx.QueryRow(ctx, "SELECT print FROM connected_tool_actions WHERE tool_id = $1 AND name = $2 AND offered", tool.ID, action).Scan(&now)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNoAction
		}
		if err != nil {
			return "", err
		}
		if now != print {
			return "", ErrActionChanged
		}
		_, err = tx.Exec(ctx, "UPDATE connected_tool_actions SET level = $1, changed = false WHERE tool_id = $2 AND name = $3", level, tool.ID, action)
		return tool.ID, err
	})
	if err != nil {
		return Tool{}, fmt.Errorf("set the level of an action: %w", err)
	}
	return saved, nil
}

// change runs a change by an owner, tells the open pages about it, and returns the tool as it is now.
func (s *Service) change(ctx context.Context, workspaceID, userID string, do func(tx pgx.Tx) (toolID string, err error)) (Tool, error) {
	var saved stored
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		id, err := do(tx)
		if err != nil {
			return err
		}
		if saved, err = s.find(ctx, tx, workspaceID, id); err != nil {
			return err
		}
		if saved.Actions, err = actionsOf(ctx, tx, saved.ID); err != nil {
			return err
		}
		if saved.UsedBy, err = usedBy(ctx, tx, saved.ID); err != nil {
			return err
		}
		if err := record(ctx, tx, workspaceID); err != nil || saved.Problem != Works {
			return err // whoever checks it reads the problem right there
		}
		return inbox.EndForAll(ctx, tx, workspaceID, inbox.ToolNeedsOwner, saved.ID) // the last step, because of its locks
	})
	var refused *pgconn.PgError
	if errors.As(err, &refused) && refused.ConstraintName == "connected_tools_name" {
		return Tool{}, ErrNameTaken
	}
	return saved.Tool, err
}

// find returns a tool of this workspace, and holds it until the end of the step.
func (s *Service) find(ctx context.Context, tx pgx.Tx, workspaceID, toolID string) (stored, error) {
	id, ok := uuid(toolID)
	if !ok {
		return stored{}, ErrNotFound
	}
	return s.lock(ctx, tx, workspaceID, id, isThere)
}

func (s *Service) lock(ctx context.Context, tx pgx.Tx, workspaceID string, id pgtype.UUID, which string) (stored, error) {
	rows, _ := tx.Query(ctx, selectTools+" AND t.id = $2"+which+" FOR UPDATE OF t", workspaceID, id) // CollectExactlyOneRow reports the error
	one, err := pgx.CollectExactlyOneRow(rows, s.scan(workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return stored{}, ErrNotFound
	}
	return one, err
}

func uuid(text string) (id pgtype.UUID, ok bool) { return id, id.Scan(text) == nil }

// lockOwner makes sure that the person is an owner now, and stays one until the change is saved.
func lockOwner(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	role, err := members.Lock(ctx, tx, workspaceID, userID)
	if err != nil {
		return err
	}
	if role != members.Owner {
		return workspaces.ErrOwnersOnly
	}
	return nil
}

func record(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.ToolsChanged})
	return err
}

var goodHeader = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)

// Headers that say something else. The key in one of them would break the request or change its meaning.
var otherHeaders = []string{
	"Accept", "Accept-Encoding", "Connection", "Content-Encoding", "Content-Length", "Content-Type", "Cookie", "Expect", "Host",
	"Keep-Alive", "Origin", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "User-Agent",
}

// cleanKey checks a key and its header. The key must not be in anything of the tool that people see.
func cleanKey(entered Key, shown ...string) (Key, error) {
	header := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(entered.Header))
	if header == "Authorization" {
		header = ""
	}
	if header != "" && (!goodHeader.MatchString(header) || slices.Contains(otherHeaders, header) || strings.HasPrefix(header, "Mcp-") || strings.HasPrefix(header, "Proxy-")) {
		return Key{}, ErrInvalidHeader
	}
	key := strings.TrimSpace(entered.Text.Reveal())
	if key == "" {
		return Key{}, nil
	}
	// The hider can't find a shorter one.
	if len(key) < 8 || len(key) > 4000 || strings.ContainsFunc(key, func(letter rune) bool { return letter <= ' ' || letter > '~' }) {
		return Key{}, ErrInvalidKey
	}
	for _, text := range append(shown, header) {
		if found, _ := known.New(key).In(strings.NewReader(text)); found {
			return Key{}, ErrKeyShown
		}
	}
	return Key{Header: header, Text: secrets.NewText(key)}, nil
}
