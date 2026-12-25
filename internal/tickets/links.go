package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/projects"
)

// LinkKind says what another ticket is to this one.
type LinkKind string

const (
	Parent    LinkKind = "parent"     // the other one is the parent of this one
	SubTicket LinkKind = "sub_ticket" // and the other way around
	BlockedBy LinkKind = "blocked_by"
	Blocks    LinkKind = "blocks"
	RelatesTo LinkKind = "relates_to"
)

// linkKinds has the order in which people read them.
var linkKinds = []LinkKind{Parent, SubTicket, BlockedBy, Blocks, RelatesTo}

// opposite is how the other ticket sees the same link.
var opposite = map[LinkKind]LinkKind{Parent: SubTicket, SubTicket: Parent, BlockedBy: Blocks, Blocks: BlockedBy, RelatesTo: RelatesTo}

var (
	ErrInvalidLink  = errors.New("no such kind of link")
	ErrSameTicket   = errors.New("a ticket can't be linked to itself")
	ErrOtherProject = errors.New("a sub-ticket belongs to the project of its parent")
	// ErrOtherReaders keeps the name of a private ticket away from people who can't see it.
	ErrOtherReaders = errors.New("other people see the one ticket than the other")
	// ErrOneLevel and ErrLoop don't say which ticket is in the way, because the person may not be able to see it.
	ErrOneLevel = errors.New("one of the tickets already has a parent or sub-tickets")
	ErrLoop     = errors.New("the tickets would wait for each other")
)

// Link is another ticket, and what it is to this one.
type Link struct {
	Kind   LinkKind
	Ticket Ticket // without its description
}

// Links are the links of a ticket that one person may know about.
type Links struct {
	List []Link
	// UnseenBlocks says that an open ticket blocks this one, and that the person can't see it. They learn
	// nothing else about it. Without this, nobody would understand why the ticket is blocked.
	UnseenBlocks bool
}

// IsBlocked is SQL. It is true for an open ticket "t" while another open one blocks it.
const IsBlocked = `(t.status NOT IN ('done', 'cancelled') AND EXISTS (
		SELECT FROM ticket_links AS l JOIN tickets AS b ON b.workspace_id = l.workspace_id AND b.id = l.ticket_id
		WHERE l.workspace_id = t.workspace_id AND l.other_id = t.id AND l.kind = 'blocks' AND b.status NOT IN ('done', 'cancelled')))`

// LinkKindOf is SQL. For a link "l" of the ticket "t", it is what the other ticket is to that one, as a LinkKind.
const LinkKindOf = `(CASE l.kind WHEN 'relates' THEN 'relates_to'
	WHEN 'parent' THEN CASE WHEN l.ticket_id = t.id THEN 'sub_ticket' ELSE 'parent' END
	ELSE CASE WHEN l.ticket_id = t.id THEN 'blocks' ELSE 'blocked_by' END END)`

// SeenByAll is SQL. It is true if everyone who can see the ticket "t" can see the ticket "o" too, today and
// after new people come: every private channel of "o" is also one of "t". See selectTicket for who sees a ticket.
const SeenByAll = `(NOT EXISTS (SELECT FROM channels AS c WHERE c.workspace_id = o.workspace_id AND c.private
		AND c.id IN (SELECT home_channel_id FROM projects WHERE workspace_id = o.workspace_id AND id = o.project_id
			UNION ALL SELECT channel_id FROM messages WHERE workspace_id = o.workspace_id AND id = o.thread_id)
		AND c.id NOT IN (SELECT home_channel_id FROM projects WHERE workspace_id = t.workspace_id AND id = t.project_id
			UNION ALL SELECT channel_id FROM messages WHERE workspace_id = t.workspace_id AND id = t.thread_id)))`

// Blocked says whether an open ticket blocks this one, also one that nobody here can see. It's for the
// server itself: no agent starts on a blocked ticket. "db" can be a transaction.
func Blocked(ctx context.Context, db querier, workspaceID, ticketID string) (bool, error) {
	rows, _ := db.Query(ctx, "SELECT "+IsBlocked+" FROM tickets AS t WHERE t.workspace_id = $1 AND t.id = $2", workspaceID, ticketID) // CollectExactlyOneRow reports the error
	blocked, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool])
	if err != nil {
		return false, fmt.Errorf("is the ticket blocked: %w", err)
	}
	return blocked, nil
}

// Blockers returns the names of the open tickets that block this one, such as APP-12, as far as the person
// can see them, and whether there are others. The caller has checked that they can see this ticket.
func Blockers(ctx context.Context, db querier, workspaceID, ticketID, userID string) (seen []string, unseen bool, err error) {
	rows, _ := db.Query(ctx, `
		SELECT p.prefix || '-' || b.number, p.home_channel_id IN (SELECT channel_id FROM visible_channels($1, $3))
			AND m.channel_id IN (SELECT channel_id FROM visible_channels($1, $3))
		FROM ticket_links AS l
		JOIN tickets AS b ON b.workspace_id = l.workspace_id AND b.id = l.ticket_id
		JOIN projects AS p ON p.workspace_id = b.workspace_id AND p.id = b.project_id
		JOIN messages AS m ON m.workspace_id = b.workspace_id AND m.id = b.thread_id
		WHERE l.workspace_id = $1 AND l.other_id = $2 AND l.kind = 'blocks' AND b.status NOT IN ('done', 'cancelled')
		ORDER BY b.created_at, b.id`, workspaceID, ticketID, userID) // ForEachRow reports the error
	var one string
	var sees bool
	_, err = pgx.ForEachRow(rows, []any{&one, &sees}, func() error {
		if sees {
			seen = append(seen, one)
		} else {
			unseen = true
		}
		return nil
	})
	if err != nil {
		return nil, false, fmt.Errorf("find blocking tickets: %w", err)
	}
	return seen, unseen, nil
}

// Links returns the tickets that are linked to this one, as far as the person can see them.
func (s *Service) Links(ctx context.Context, workspaceID, ticketID, userID string) (Links, error) {
	ticket, err := s.Get(ctx, workspaceID, ticketID, userID)
	if err != nil {
		return Links{}, err
	}
	type row struct {
		OtherID  string
		Kind     LinkKind
		Finished bool
	}
	rows, _ := s.db.Query(ctx, `
		SELECT o.id::text, CASE WHEN l.kind = 'relates' THEN 'relates_to'
			WHEN l.kind = 'parent' THEN CASE WHEN l.ticket_id = $2 THEN 'sub_ticket' ELSE 'parent' END
			WHEN l.ticket_id = $2 THEN 'blocks' ELSE 'blocked_by' END, o.status IN ('done', 'cancelled')
		FROM ticket_links AS l
		JOIN tickets AS o ON o.workspace_id = l.workspace_id AND o.id IN (l.ticket_id, l.other_id) AND o.id <> $2
		WHERE l.workspace_id = $1 AND (l.ticket_id = $2 OR l.other_id = $2)
		ORDER BY o.created_at, o.id`, workspaceID, ticket.ID) // CollectRows reports the error
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return Links{}, fmt.Errorf("read links: %w", err)
	}
	ids := make([]string, 0, len(all))
	for _, one := range all {
		ids = append(ids, one.OtherID)
	}
	// Only this query decides what the person sees.
	rows, _ = s.db.Query(ctx, selectForLists+" AND t.id = ANY($3::uuid[])", workspaceID, userID, ids) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
	if err != nil {
		return Links{}, fmt.Errorf("read linked tickets: %w", err)
	}
	seen := map[string]Ticket{}
	for _, one := range list {
		seen[one.ID] = one
	}
	var links Links
	for _, kind := range linkKinds {
		for _, one := range all {
			if one.Kind != kind {
				continue
			}
			if other, ok := seen[one.OtherID]; ok {
				links.List = append(links.List, Link{Kind: kind, Ticket: other})
			} else if kind == BlockedBy && !one.Finished {
				links.UnseenBlocks = true
			}
		}
	}
	return links, nil
}

// AddLink links two tickets. Everyone who can see both may do that. If they are linked in this way
// already, it changes nothing.
func (s *Service) AddLink(ctx context.Context, workspaceID, ticketID, userID string, kind LinkKind, otherID string) (Links, error) {
	return s.changeLink(ctx, workspaceID, ticketID, userID, kind, otherID, true)
}

// RemoveLink is the opposite of AddLink. It also works if the other ticket is in an archived project.
// Otherwise a ticket there could block this one for good.
func (s *Service) RemoveLink(ctx context.Context, workspaceID, ticketID, userID string, kind LinkKind, otherID string) (Links, error) {
	return s.changeLink(ctx, workspaceID, ticketID, userID, kind, otherID, false)
}

func (s *Service) changeLink(ctx context.Context, workspaceID, ticketID, userID string, kind LinkKind, otherID string, add bool) (Links, error) {
	if !slices.Contains(linkKinds, kind) {
		return Links{}, ErrInvalidLink
	}
	var id, other pgtype.UUID
	if id.Scan(ticketID) != nil || other.Scan(otherID) != nil {
		return Links{}, ErrNotFound // one of them isn't even an ID
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		pair, err := lockPair(ctx, tx, workspaceID, userID, id, other)
		if err != nil {
			return err
		}
		if pair[0].archived || add && pair[1].archived {
			return channels.ErrArchived
		}
		var changed bool
		if add {
			changed, err = insertLink(ctx, tx, workspaceID, pair, kind)
		} else {
			changed, err = deleteLink(ctx, tx, workspaceID, id, kind, other)
		}
		if err != nil || !changed {
			return err
		}
		for i, line := range []Line{{Field: string(kind)}, {Field: string(opposite[kind])}} {
			if linked := pair[1-i].ID; add {
				line.To = linked
			} else {
				line.From = linked
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO ticket_changes (workspace_id, ticket_id, number, person_id, field, old_value, new_value)
				SELECT $1, $2, coalesce(max(number), 0) + 1, $3, $4, NULLIF($5, ''), NULLIF($6, '')
				FROM ticket_changes WHERE workspace_id = $1 AND ticket_id = $2`, workspaceID, pair[i].ID, userID, line.Field, line.From, line.To)
			if err != nil {
				return fmt.Errorf("write history: %w", err)
			}
		}
		for _, home := range slices.Compact([]string{pair[0].home, pair[1].home}) {
			if _, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: home}); err != nil {
				return err
			}
		}
		if add && (kind == Blocks || kind == BlockedBy) {
			return refuseLoop(ctx, tx, workspaceID, id)
		}
		return nil
	})
	if err != nil {
		return Links{}, fmt.Errorf("change link: %w", err)
	}
	return s.Links(ctx, workspaceID, ticketID, userID)
}

// linked is one of two tickets that get a link or lose one.
type linked struct {
	Ticket
	home     string
	private  []string // which of its channels are private, in the order of their IDs
	archived bool     // whether its project is read-only
}

// lockPair finds two tickets that the person can see, and locks what "lock" does for one: all channels
// first and then the projects, always the lowest ID first.
func lockPair(ctx context.Context, tx pgx.Tx, workspaceID, userID string, ids ...pgtype.UUID) (pair [2]linked, err error) {
	none := [2]linked{}
	var both, places []string // the channels and the projects
	for i, id := range ids {
		ticket, err := look(ctx, tx, workspaceID, userID, id)
		if err != nil {
			return none, err
		}
		project, err := projects.Find(ctx, tx, workspaceID, ticket.ProjectID, userID)
		if errors.Is(err, projects.ErrNotFound) {
			return none, ErrNotFound // the person lost sight of it a moment ago
		}
		if err != nil {
			return none, err
		}
		pair[i] = linked{Ticket: ticket, home: project.HomeChannelID}
		both = append(both, project.HomeChannelID, ticket.ChannelID)
		places = append(places, project.ID)
	}
	if pair[0].ID == pair[1].ID {
		return none, ErrSameTicket
	}
	slices.Sort(both)
	for _, channelID := range slices.Compact(both) {
		channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen)
		if errors.Is(err, channels.ErrNotFound) {
			return none, ErrNotFound
		}
		if err != nil {
			return none, err
		}
		for i := range pair {
			one := &pair[i]
			if channel.Private && (channelID == one.home || channelID == one.ChannelID) {
				one.private = append(one.private, channelID)
			}
			one.archived = one.archived || channel.Archived && channelID == one.home
		}
	}
	slices.Sort(places)
	for _, projectID := range slices.Compact(places) {
		if err := projects.Lock(ctx, tx, workspaceID, projectID); err != nil {
			return none, err
		}
	}
	return pair, nil
}

// asStored returns the link as the table has it: from which ticket, of which kind, and to which.
func asStored(ticketID string, kind LinkKind, otherID string) (from, stored, to string) {
	switch kind {
	case Blocks:
		return ticketID, "blocks", otherID
	case BlockedBy:
		return otherID, "blocks", ticketID
	case SubTicket:
		return ticketID, "parent", otherID
	case Parent:
		return otherID, "parent", ticketID
	}
	return min(ticketID, otherID), "relates", max(ticketID, otherID)
}

func insertLink(ctx context.Context, tx pgx.Tx, workspaceID string, pair [2]linked, kind LinkKind) (changed bool, err error) {
	if !slices.Equal(pair[0].private, pair[1].private) {
		return false, ErrOtherReaders
	}
	from, stored, to := asStored(pair[0].ID, kind, pair[1].ID)
	if stored == "parent" {
		if pair[0].ProjectID != pair[1].ProjectID {
			return false, ErrOtherProject
		}
		// The project's lock covers both tickets, so nobody else can change this at the same moment.
		var taken bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT FROM ticket_links WHERE workspace_id = $1 AND kind = 'parent'
				AND (ticket_id = $3 OR other_id = $2 OR other_id = $3 AND ticket_id <> $2))`, workspaceID, from, to).Scan(&taken)
		if err != nil {
			return false, err
		}
		if taken {
			return false, ErrOneLevel
		}
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO ticket_links (workspace_id, ticket_id, kind, other_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (workspace_id, ticket_id, kind, other_id) DO NOTHING`, workspaceID, from, stored, to)
	return tag.RowsAffected() == 1, err
}

func deleteLink(ctx context.Context, tx pgx.Tx, workspaceID string, id pgtype.UUID, kind LinkKind, other pgtype.UUID) (changed bool, err error) {
	from, stored, to := asStored(id.String(), kind, other.String())
	tag, err := tx.Exec(ctx, "DELETE FROM ticket_links WHERE workspace_id = $1 AND ticket_id = $2 AND kind = $3 AND other_id = $4", workspaceID, from, stored, to)
	return tag.RowsAffected() == 1, err
}

// refuseLoop looks whether a ticket now waits for itself, through any number of others and in any project.
// Two people could each add half of a loop. So it runs after this change has taken the workspace's counter:
// from then on, every earlier link is visible, and nobody else can add one.
// Finished tickets count too, because somebody may open them again.
func refuseLoop(ctx context.Context, tx pgx.Tx, workspaceID string, id pgtype.UUID) error {
	var loop bool
	err := tx.QueryRow(ctx, `
		WITH RECURSIVE later AS (
			SELECT other_id FROM ticket_links WHERE workspace_id = $1 AND ticket_id = $2 AND kind = 'blocks'
			UNION
			SELECT l.other_id FROM later JOIN ticket_links AS l ON l.workspace_id = $1 AND l.ticket_id = later.other_id AND l.kind = 'blocks'
		)
		SELECT EXISTS (SELECT FROM later WHERE other_id = $2)`, workspaceID, id).Scan(&loop)
	if err == nil && loop {
		err = ErrLoop
	}
	return err
}

// tellBlocked tells the open pages of other projects when one of their tickets starts or stops being
// blocked, because this one was finished or opened again.
func tellBlocked(ctx context.Context, tx pgx.Tx, workspaceID, home string, before, after Ticket) error {
	if before.Status.finished() == after.Status.finished() {
		return nil
	}
	rows, _ := tx.Query(ctx, `
		SELECT DISTINCT p.home_channel_id::text FROM ticket_links AS l
		JOIN tickets AS t ON t.workspace_id = l.workspace_id AND t.id = l.other_id
		JOIN projects AS p ON p.workspace_id = t.workspace_id AND p.id = t.project_id
		WHERE l.workspace_id = $1 AND l.ticket_id = $2 AND l.kind = 'blocks' AND p.home_channel_id <> $3`, workspaceID, before.ID, home) // CollectRows reports the error
	homes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find blocked tickets: %w", err)
	}
	for _, other := range homes {
		if _, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: other}); err != nil {
			return err
		}
	}
	return nil
}
