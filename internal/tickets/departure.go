package tickets

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/inbox"
)

const memberLeft = "member_left"

// A returning member can work again. Their agents have to be restored separately. As in Mine, projects in an archived
// channel are left out, because nobody can give their tickets to somebody else.
const leftOpen = ` AND t.status NOT IN ('done', 'cancelled')
 AND ((t.assignee_id = $3 AND w.removed_at IS NOT NULL)
   OR (g.owner_id = $3 AND g.archived_at IS NOT NULL))
 AND NOT EXISTS (SELECT FROM channels AS c WHERE c.workspace_id = $1 AND c.id = p.home_channel_id AND c.archived_at IS NOT NULL)
 AND EXISTS (SELECT FROM members WHERE workspace_id = $1 AND user_id = $2
   AND role = 'owner' AND removed_at IS NULL)`

func (s *Service) LeftOpen(ctx context.Context, workspaceID, viewer, person string) ([]Ticket, error) {
	var id pgtype.UUID
	if id.Scan(person) != nil {
		return nil, ErrNotFound
	}
	rows, _ := s.db.Query(ctx, selectForLists+leftOpen+`
 ORDER BY (t.status = 'in_review') DESC, t.created_at, t.id`, workspaceID, viewer, id)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
}

type counter interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func countLeft(ctx context.Context, db counter, workspaceID, viewer, person string) (int, error) {
	var count int
	err := db.QueryRow(ctx, "SELECT count(*)"+ticketTables+`
 LEFT JOIN members AS w ON w.workspace_id = t.workspace_id AND w.user_id = t.assignee_id
 LEFT JOIN agents AS g ON g.id = t.agent_id`+visibleTicket+leftOpen, workspaceID, viewer, person).Scan(&count)
	return count, err
}

// TellOwners runs after the departure, while the workspace counter is locked.
// Store no count. The reader might lose access to a private channel later. name is what the owners read.
func TellOwners(ctx context.Context, tx pgx.Tx, workspaceID, person, name string, owners []string) error {
	var recipients []string
	for _, owner := range owners {
		n, err := countLeft(ctx, tx, workspaceID, owner, person)
		if err != nil {
			return err
		}
		if n > 0 {
			recipients = append(recipients, owner)
		}
	}
	if len(recipients) == 0 {
		return nil
	}
	return inbox.Add(ctx, tx, workspaceID, inbox.News{Kind: memberLeft, People: recipients, About: person, Text: name + " left."})
}

func (s *Service) addCount(ctx context.Context, workspaceID, viewer string, item *inbox.Item) error {
	n, err := countLeft(ctx, s.db, workspaceID, viewer, item.About)
	if err != nil {
		return err
	}
	if n == 1 {
		item.Text += " 1 open ticket needs somebody else"
	} else if n > 1 {
		item.Text += fmt.Sprintf(" %d open tickets need somebody else", n)
	}
	return nil
}
