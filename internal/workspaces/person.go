package workspaces

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"workbench/internal/accounts"
	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/tickets"
)

// ErrOthersNow protects a workspace that somebody didn't know they would delete together with their account.
var ErrOthersNow = errors.New("other workspaces would be deleted with the account than the person saw")

// OnlyOwnerError names the workspaces that would be left without an owner.
type OnlyOwnerError struct{ Names []string }

func (e OnlyOwnerError) Error() string {
	return "the person is the only owner of workspaces with others"
}

// Named is a workspace for somebody who reads about it.
type Named struct{ ID, Name string }

// Leaving says what stands in the way of deleting an account, and what would go with it.
type Leaving struct {
	OnlyOwner []Named // others are in them, so somebody else has to be an owner first
	Alone     []Named // nobody else is in them, so they are deleted too
}

// Leaving looks at the workspaces of somebody who thinks about deleting their account.
func (s *Service) Leaving(ctx context.Context, userID string) (all Leaving, err error) {
	rows, _ := s.db.Query(ctx, `
		SELECT w.id::text, w.name, count(o.user_id) = 0
		FROM members AS m JOIN workspaces AS w ON w.id = m.workspace_id
		LEFT JOIN members AS o ON o.workspace_id = w.id AND o.user_id <> m.user_id AND o.removed_at IS NULL
		WHERE m.user_id = $1 AND m.removed_at IS NULL AND m.role = 'owner'
		GROUP BY w.id HAVING count(*) FILTER (WHERE o.role = 'owner') = 0
		ORDER BY lower(w.name), w.id`, userID) // ForEachRow reports the error
	var one Named
	var alone bool
	_, err = pgx.ForEachRow(rows, []any{&one.ID, &one.Name, &alone}, func() error {
		if alone {
			all.Alone = append(all.Alone, one)
		} else {
			all.OnlyOwner = append(all.OnlyOwner, one)
		}
		return nil
	})
	if err != nil {
		return Leaving{}, fmt.Errorf("look at what goes with an account: %w", err)
	}
	return all, nil
}

// place is one workspace that somebody is in, or was in, while their account is being deleted.
type place struct {
	id, name string
	roles    map[string]Role // everybody's. In a deleted workspace, of those who were in it until the end
	closed   bool            // it was deleted, and can still come back
}

func (p place) alone() bool { return !p.closed && len(p.roles) == 1 }

// DeletePerson deletes an account and takes the person out of all workspaces, or changes nothing. start is
// accounts.StartDeleting, and says who it is. alone has the IDs of the workspaces that the person
// saw in Leaving: they are deleted at once and for good, because nobody is left who could bring them back.
//
// Everything is locked in all workspaces before the counter of the first one is taken. And several workspaces
// always go in the order of their IDs, so two people who do this at the same moment don't wait for each other.
func (s *Service) DeletePerson(ctx context.Context, alone []string, start func(tx pgx.Tx) (accounts.Leaver, error)) error {
	err := s.log.Save(ctx, "", func(tx pgx.Tx) error {
		person, err := start(tx)
		if err != nil {
			return err
		}
		places, err := lockPlaces(ctx, tx, person.ID)
		if err != nil {
			return err
		}
		if err := mayGo(places, person.ID, alone); err != nil {
			return err
		}
		for _, p := range places {
			_, belongs := p.roles[person.ID]
			switch {
			case belongs && p.alone():
				err = disconnectAll(ctx, tx, p.id, p.roles)
			case belongs:
				err = leave(ctx, tx, p.id, person.ID)
			}
			if err != nil {
				return err
			}
			if err := forget(ctx, tx, p.id, person); err != nil {
				return err
			}
		}
		// From here on, only counters and inboxes are locked.
		for _, p := range places {
			if err := p.finish(ctx, tx, person); err != nil {
				return err
			}
		}
		return accounts.FinishDeleting(ctx, tx, person.ID)
	})
	if err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	s.log.CheckAll() // the person's own pages, and those of everybody in these workspaces
	return nil
}

func lockPlaces(ctx context.Context, tx pgx.Tx, userID string) ([]place, error) {
	rows, _ := tx.Query(ctx, `
		SELECT w.id::text FROM members AS m JOIN workspaces AS w ON w.id = m.workspace_id
		WHERE m.user_id = $1 AND w.erasing_at IS NULL ORDER BY w.id`, userID) // CollectRows reports the error
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find workspaces: %w", err)
	}
	places := make([]place, 0, len(ids))
	for _, id := range ids {
		if err := endInvitations(ctx, tx, id, userID); err != nil {
			return nil, err
		}
		// Everybody who was ever in it. Someone may be deleting or restoring the workspace just now, and that
		// changes who belongs to it. So this waits first, and then the next step looks.
		if _, err := tx.Exec(ctx, "SELECT FROM members WHERE workspace_id = $1 ORDER BY user_id FOR NO KEY UPDATE", id); err != nil {
			return nil, err
		}
		p := place{id: id}
		if err := tx.QueryRow(ctx, "SELECT name, deleted_at IS NOT NULL FROM workspaces WHERE id = $1", id).Scan(&p.name, &p.closed); err != nil {
			return nil, err
		}
		rows, _ := tx.Query(ctx, `
			SELECT m.user_id::text, m.role FROM members AS m JOIN workspaces AS w ON w.id = m.workspace_id
			WHERE w.id = $1 AND m.removed_at IS NOT DISTINCT FROM w.deleted_at`, id) // rolesFrom reports the error
		if p.roles, err = rolesFrom(rows); err != nil {
			return nil, err
		}
		places = append(places, p)
	}
	return places, nil
}

// mayGo compares what the person saw with how it is now that nobody can change it.
func mayGo(places []place, userID string, saw []string) error {
	var left []string
	alone := map[string]bool{}
	for _, p := range places {
		if p.closed || p.roles[userID] == "" {
			continue
		}
		if p.alone() {
			alone[p.id] = true
		} else if p.roles[userID] == Owner && isLastOwner(p.roles) {
			left = append(left, p.name)
		}
	}
	if left != nil {
		return OnlyOwnerError{left}
	}
	seen := map[string]bool{}
	for _, id := range saw {
		seen[members.CleanID(id)] = true
	}
	if !maps.Equal(alone, seen) {
		return ErrOthersNow
	}
	return nil
}

func (p place) finish(ctx context.Context, tx pgx.Tx, person accounts.Leaver) error {
	_, belongs := p.roles[person.ID]
	if belongs && p.alone() {
		if err := closeNow(ctx, tx, p.id, person.ID); err != nil {
			return err
		}
		return eraseSoon(ctx, tx, p.id)
	}
	if err := channels.EndAccess(ctx, tx, p.id, person.ID); err != nil {
		return err
	}
	// What others have in their inbox begins with the name of who did it, and doesn't say whose it is. If it can be
	// somebody else's, such as "Ana Maria assigned APP-2 to you" when Ana goes, it stays as it is.
	for _, name := range person.Names {
		_, err := tx.Exec(ctx, `
			WITH others AS (
				SELECT unnest(u.name || u.former_names) AS name FROM members AS m JOIN users AS u ON u.id = m.user_id WHERE m.workspace_id = $1 AND u.id <> $4
				UNION SELECT name FROM agents WHERE workspace_id = $1
			)
			UPDATE inbox_items SET text = $3 || substr(text, length($2) + 1)
			WHERE workspace_id = $1 AND starts_with(text, $2 || ' ')
				AND NOT EXISTS (SELECT 1 FROM others AS o WHERE starts_with(o.name || ' ', $2 || ' ') AND starts_with(text, o.name || ' '))`,
			p.id, name, accounts.DeletedName, person.ID)
		if err != nil {
			return fmt.Errorf("take the name out of inboxes: %w", err)
		}
	}
	delete(p.roles, person.ID)
	if p.closed && !slices.Contains(slices.Collect(maps.Values(p.roles)), Owner) { // nobody could bring it back any more
		if err := eraseSoon(ctx, tx, p.id); err != nil {
			return err
		}
	}
	if err := recordMembers(ctx, tx, p.id); err != nil || !belongs || p.closed {
		return err
	}
	// Their name is gone everywhere, so the owners don't read it here either.
	return tickets.TellOwners(ctx, tx, p.id, person.ID, accounts.DeletedName, otherOwners(p.roles, person.ID))
}

// eraseSoon lets the next Erase delete a workspace, without the 30 days.
func eraseSoon(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := tx.Exec(ctx, "UPDATE workspaces SET erasing_at = now() WHERE id = $1", workspaceID)
	return err
}

// forget deletes what only this person had in a workspace, and puts the other name where theirs was copied. Their
// messages, tickets, runs and agents stay. Their computers stay as lines, because runs point at them.
func forget(ctx context.Context, tx pgx.Tx, workspaceID string, person accounts.Leaver) error {
	for _, change := range []string{
		"DELETE FROM read_marks WHERE workspace_id = $1 AND user_id = $2",
		"DELETE FROM thread_followers WHERE workspace_id = $1 AND user_id = $2",
		"DELETE FROM notification_choices WHERE workspace_id = $1 AND user_id = $2",
		"DELETE FROM ai_notices WHERE workspace_id = $1 AND user_id = $2",
		"DELETE FROM default_agents WHERE workspace_id = $1 AND user_id = $2",
		"DELETE FROM examples WHERE workspace_id = $1 AND user_id = $2",
		"DELETE FROM pairings WHERE workspace_id = $1 AND user_id = $2", // with their email address
		"DELETE FROM approved_folders WHERE computer_id IN (SELECT id FROM computers WHERE workspace_id = $1 AND user_id = $2)",
		"DELETE FROM computer_programs WHERE computer_id IN (SELECT id FROM computers WHERE workspace_id = $1 AND user_id = $2)",
		"DELETE FROM computer_tools WHERE computer_id IN (SELECT id FROM computers WHERE workspace_id = $1 AND user_id = $2)",
		"UPDATE computers SET name = 'Deleted computer' WHERE workspace_id = $1 AND user_id = $2", // it often has the person's name
	} {
		if _, err := tx.Exec(ctx, change, workspaceID, person.ID); err != nil {
			return fmt.Errorf("delete what was personal: %w", err)
		}
	}
	for _, name := range person.Names {
		if err := replaceName(ctx, tx, workspaceID, person.ID, name); err != nil {
			return err
		}
	}
	return nil
}

// replaceName puts the other name where one of the person's was copied.
func replaceName(ctx context.Context, tx pgx.Tx, workspaceID, personID, name string) error {
	_, err := tx.Exec(ctx, `
		UPDATE messages SET text = $3 || substr(text, length($2) + 1)
		WHERE workspace_id = $1 AND notice AND answer_id IS NULL AND run_id IS NULL AND starts_with(text, $2 || ' ') AND author_id = $4`,
		workspaceID, name, accounts.DeletedName, personID)
	if err != nil {
		return fmt.Errorf("take the name out of notices: %w", err)
	}
	// The other lines have a name and not whose it is. If somebody else here has the same one, or had it, they stay as they are.
	var shared bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM members AS m JOIN users AS u ON u.id = m.user_id WHERE m.workspace_id = $1 AND $2 = ANY(u.name || u.former_names) AND u.id <> $3)
			OR EXISTS (SELECT 1 FROM agents WHERE workspace_id = $1 AND name = $2)`, workspaceID, name, personID).Scan(&shared)
	if err != nil {
		return fmt.Errorf("look for the same name: %w", err)
	}
	if shared {
		return nil
	}
	for _, change := range []string{
		`UPDATE messages SET text = replace(text, ' added ' || $2, ' added ' || $3)
			WHERE workspace_id = $1 AND notice AND answer_id IS NULL AND run_id IS NULL
				AND (right(text, length($2) + 8) = ' added ' || $2 || '.' OR strpos(text, ' added ' || $2 || ', who can now read ') > 0)`,
		`UPDATE run_parts SET author = CASE author WHEN $2 THEN $3 ELSE author END, chosen_by = CASE chosen_by WHEN $2 THEN $3 ELSE chosen_by END,
			taken_out_by = CASE taken_out_by WHEN $2 THEN $3 ELSE taken_out_by END
			WHERE workspace_id = $1 AND $2 IN (author, chosen_by, taken_out_by)`,
		"UPDATE run_questions SET decided_by = $3 WHERE workspace_id = $1 AND decided_by = $2",
	} {
		if _, err := tx.Exec(ctx, change, workspaceID, name, accounts.DeletedName); err != nil {
			return fmt.Errorf("take the name out of copies: %w", err)
		}
	}
	return nil
}
