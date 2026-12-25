package tickets

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/channels"
	"workbench/internal/messages"
	"workbench/internal/projects"
)

// Held is a ticket that nobody else can change until the step is over.
type Held struct {
	tx          pgx.Tx
	workspaceID string
	id          pgtype.UUID
	archived    bool // the project can only be read

	Name    string          // such as APP-12
	Home    string          // the project's channel
	Channel string          // where its thread is
	Thread  *messages.Place // for lines about the run. Nil if the thread can only be read, or if people see it who can't see the project
}

// Hold locks a ticket for its agent's run, in the usual order: channels, the thread, then the project. No person is
// behind this, so it asks for no rights. The run may move its ticket also after its starter has left.
func Hold(ctx context.Context, tx pgx.Tx, workspaceID, ticketID string) (Held, error) {
	held := Held{tx: tx, workspaceID: workspaceID}
	if err := held.id.Scan(ticketID); err != nil {
		return Held{}, err
	}
	var projectID, first string // none of them ever changes
	err := tx.QueryRow(ctx, `
		SELECT p.id::text, p.home_channel_id::text, m.channel_id::text, m.id::text, p.prefix || '-' || t.number FROM tickets AS t
		JOIN projects AS p ON p.workspace_id = t.workspace_id AND p.id = t.project_id
		JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id
		WHERE t.workspace_id = $1 AND t.id = $2`, workspaceID, held.id).Scan(&projectID, &held.Home, &held.Channel, &first, &held.Name)
	if err != nil {
		return Held{}, err
	}
	both := []string{held.Home, held.Channel}
	slices.Sort(both) // the lowest ID first, as everywhere
	silent := false
	for _, channelID := range slices.Compact(both) {
		var private, archived bool
		err := tx.QueryRow(ctx, "SELECT private, archived_at IS NOT NULL FROM channels WHERE workspace_id = $1 AND id = $2"+string(channels.KeepOpen), workspaceID, channelID).Scan(&private, &archived)
		if err != nil {
			return Held{}, err
		}
		held.archived = held.archived || channelID == held.Home && archived
		silent = silent || channelID == held.Channel && archived || channelID != held.Channel && private
	}
	if !silent {
		place, err := messages.LockThread(ctx, tx, workspaceID, held.Channel, first)
		if err != nil {
			return Held{}, err
		}
		held.Thread = &place
	}
	return held, projects.Lock(ctx, tx, workspaceID, projectID)
}

// Follow gives the ticket the status that fits its agent's run. Where a person moved it meanwhile, or
// gave it to someone else, it stays. The caller records the event.
func (h Held) Follow(ctx context.Context, agentID string, status Status) (moved bool, err error) {
	if h.archived {
		return false, nil
	}
	rows, _ := h.tx.Query(ctx, `
		SELECT title, description, status, priority, coalesce(agent_id::text, ''), description_version, place, project_id::text, id::text
		FROM tickets WHERE workspace_id = $1 AND id = $2`, h.workspaceID, h.id) // CollectExactlyOneRow reports the error
	before, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (t Ticket, err error) {
		err = row.Scan(&t.Title, &t.Description, &t.Status, &t.Priority, &t.AgentID, &t.DescriptionVersion, &t.Place, &t.ProjectID, &t.ID)
		return t, err
	})
	if err != nil || before.AgentID != agentID || before.Status != Todo && before.Status != InProgress {
		return false, err
	}
	after, lines, err := apply(before, Changes{Status: &status})
	if err != nil || len(lines) == 0 {
		return false, err
	}
	if after.Place, err = findPlace(ctx, h.tx, h.workspaceID, "", before, status, Place{}); err != nil {
		return false, err
	}
	return true, write(ctx, h.tx, h.workspaceID, h.id, after, lines, author{agent: agentID})
}
