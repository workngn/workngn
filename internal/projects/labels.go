package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/events"
	"workbench/internal/members"
)

const labelLimit = 30 // Labels are shorter because several fit beside one ticket.

var (
	ErrInvalidLabelName = errors.New("a label's name must have 1 to 30 characters, and one that can be seen")
	ErrInvalidColor     = errors.New("no such color for a label")
	ErrLabelTaken       = errors.New("the project has a label with this name")
	ErrNoLabel          = errors.New("no such label in this project")
)

var colors = []string{"gray", "blue", "teal", "olive", "brown", "pink", "purple"}

// Label marks tickets of one project.
type Label struct {
	ID, Name, Color string
}

// LabelChanges says what to change. A field that is nil stays as it is.
type LabelChanges struct {
	Name, Color *string
}

func (c *LabelChanges) clean() error {
	if c.Name != nil {
		name, ok := CleanLine(*c.Name, labelLimit)
		if !ok {
			return ErrInvalidLabelName
		}
		c.Name = &name
	}
	if c.Color != nil && !slices.Contains(colors, *c.Color) {
		return ErrInvalidColor
	}
	return nil
}

const selectLabel = "SELECT id::text, name, color FROM labels WHERE workspace_id = $1 AND project_id = $2"

// Labels returns the labels of a project that the person can see, sorted by name.
func (s *Service) Labels(ctx context.Context, workspaceID, projectID, userID string) ([]Label, error) {
	project, err := Find(ctx, s.db, workspaceID, projectID, userID)
	if err != nil {
		return nil, fmt.Errorf("list labels: %w", err)
	}
	list, err := LabelsOf(ctx, s.db, workspaceID, project.ID)
	if err != nil {
		return nil, fmt.Errorf("list labels: %w", err)
	}
	return list, nil
}

// LabelsOf returns the labels of a project, sorted by name. The caller has already found the project for
// the person.
func LabelsOf(ctx context.Context, db querier, workspaceID, projectID string) ([]Label, error) {
	rows, _ := db.Query(ctx, selectLabel+" ORDER BY lower(name)", workspaceID, projectID) // CollectRows reports the error
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Label])
}

// CreateLabel adds a label to a project. Everyone who can see the project may do it, as with its tickets.
// With the ID of a label that is already there, because the first answer got lost, it returns that one.
func (s *Service) CreateLabel(ctx context.Context, workspaceID, projectID, userID, labelID, name, color string) (Label, error) {
	wanted := LabelChanges{Name: &name, Color: &color}
	if err := wanted.clean(); err != nil {
		return Label{}, err
	}
	var id pgtype.UUID
	if id.Scan(labelID) != nil {
		return Label{}, ErrInvalidID
	}
	created := Label{ID: id.String(), Name: *wanted.Name, Color: color}
	err := s.changeLabels(ctx, workspaceID, projectID, userID, func(tx pgx.Tx, project Project) (bool, error) {
		saved, err := findLabel(ctx, tx, workspaceID, project.ID, labelID)
		if err == nil {
			created = saved
			return false, nil
		}
		if !errors.Is(err, ErrNoLabel) {
			return false, err
		}
		_, err = tx.Exec(ctx, "INSERT INTO labels (workspace_id, id, project_id, name, color) VALUES ($1, $2, $3, $4, $5)",
			workspaceID, id, project.ID, created.Name, created.Color)
		return true, err
	})
	if err != nil {
		return Label{}, fmt.Errorf("create label: %w", err)
	}
	return created, nil
}

// ChangeLabel gives a label another name or color, on all of its tickets.
func (s *Service) ChangeLabel(ctx context.Context, workspaceID, projectID, userID, labelID string, changes LabelChanges) (Label, error) {
	if err := changes.clean(); err != nil {
		return Label{}, err
	}
	var label Label
	err := s.changeLabels(ctx, workspaceID, projectID, userID, func(tx pgx.Tx, project Project) (changed bool, err error) {
		if label, err = findLabel(ctx, tx, workspaceID, project.ID, labelID); err != nil {
			return false, err
		}
		before := label
		if changes.Name != nil {
			label.Name = *changes.Name
		}
		if changes.Color != nil {
			label.Color = *changes.Color
		}
		if label == before {
			return false, nil
		}
		_, err = tx.Exec(ctx, "UPDATE labels SET name = $3, color = $4 WHERE workspace_id = $1 AND id = $2", workspaceID, label.ID, label.Name, label.Color)
		return true, err
	})
	if err != nil {
		return Label{}, fmt.Errorf("change label: %w", err)
	}
	return label, nil
}

// DeleteLabel removes a label, also from its tickets. Each of them gets a line in its history.
func (s *Service) DeleteLabel(ctx context.Context, workspaceID, projectID, userID, labelID string) error {
	err := s.changeLabels(ctx, workspaceID, projectID, userID, func(tx pgx.Tx, project Project) (bool, error) {
		label, err := findLabel(ctx, tx, workspaceID, project.ID, labelID)
		if err != nil {
			return false, err
		}
		// The project's lock keeps every other change to these tickets away.
		history, err := tx.Exec(ctx, `
			WITH had AS (
				UPDATE tickets AS t SET version = version + 1 FROM ticket_labels AS l
				WHERE l.workspace_id = $1 AND l.label_id = $2 AND t.workspace_id = l.workspace_id AND t.id = l.ticket_id
				RETURNING t.id
			)
			INSERT INTO ticket_changes (workspace_id, ticket_id, number, person_id, field, old_value)
			SELECT $1, had.id, 1 + coalesce((SELECT max(c.number) FROM ticket_changes AS c
				WHERE c.workspace_id = $1 AND c.ticket_id = had.id), 0), $3, 'labels', $4 FROM had`, workspaceID, label.ID, userID, label.Name)
		if err != nil {
			return false, fmt.Errorf("write history: %w", err)
		}
		_, err = tx.Exec(ctx, "DELETE FROM labels WHERE workspace_id = $1 AND id = $2", workspaceID, label.ID)
		if err == nil && history.RowsAffected() > 0 {
			_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.TicketsChanged, ChannelID: project.HomeChannelID})
		}
		return true, err
	})
	if err != nil {
		return fmt.Errorf("delete label: %w", err)
	}
	return nil
}

// changeLabels holds the project's lock during a change, so no ticket gets a label that is being deleted.
// "change" says whether anything is different now.
func (s *Service) changeLabels(ctx context.Context, workspaceID, projectID, userID string, change func(pgx.Tx, Project) (bool, error)) error {
	return s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		project, _, err := lock(ctx, tx, workspaceID, projectID, userID, "")
		if err != nil {
			return err
		}
		changed, err := change(tx, project)
		if err != nil {
			return taken(err)
		}
		if !changed {
			return nil
		}
		return record(ctx, tx, workspaceID, project)
	})
}

func findLabel(ctx context.Context, tx pgx.Tx, workspaceID, projectID, labelID string) (Label, error) {
	var id pgtype.UUID
	if id.Scan(labelID) != nil {
		return Label{}, ErrNoLabel // it isn't even an ID
	}
	rows, _ := tx.Query(ctx, selectLabel+" AND id = $3", workspaceID, projectID, id) // CollectExactlyOneRow reports the error
	label, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Label])
	if errors.Is(err, pgx.ErrNoRows) {
		return Label{}, ErrNoLabel
	}
	return label, err
}
