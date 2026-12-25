package tickets

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"

	"workbench/internal/projects"
)

// ErrTooManyNames is for a request that asks for more tickets than a page shows.
var ErrTooManyNames = errors.New("at most 100 names at once")

const namesLimit = 100

var namePattern = regexp.MustCompile(`^([A-Z]{2,6})-([1-9][0-9]{0,8})$`)

// Named returns the tickets with names such as APP-12, without their descriptions. It leaves out what the
// person can't see and what doesn't exist, and nobody can tell the two apart.
//
// The speed doesn't tell either: it looks only into projects that the person can see. So a prefix of a
// hidden project takes the same way as one that nobody uses.
func (s *Service) Named(ctx context.Context, workspaceID, userID string, names []string) ([]Ticket, error) {
	if len(names) > namesLimit {
		return nil, ErrTooManyNames
	}
	visible, err := projects.New(s.db, s.log).List(ctx, workspaceID, userID)
	if err != nil {
		return nil, fmt.Errorf("find tickets by name: %w", err)
	}
	byPrefix := map[string]projects.Project{}
	for _, project := range visible {
		byPrefix[project.Prefix] = project
	}
	var projectIDs []string
	var numbers []int
	for _, name := range names {
		parts := namePattern.FindStringSubmatch(name)
		if parts == nil {
			continue
		}
		project, ok := byPrefix[parts[1]]
		if !ok {
			continue
		}
		number, err := strconv.Atoi(parts[2])
		if err != nil {
			continue
		}
		projectIDs, numbers = append(projectIDs, project.ID), append(numbers, number)
	}
	// This also runs without any name, so that the time says nothing about the projects.
	rows, _ := s.db.Query(ctx, selectForLists+` AND (t.project_id, t.number) IN (SELECT * FROM unnest($3::uuid[], $4::integer[]))
		ORDER BY p.prefix, t.number`, workspaceID, userID, projectIDs, numbers) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
	if err != nil {
		return nil, fmt.Errorf("find tickets by name: %w", err)
	}
	return list, nil
}
