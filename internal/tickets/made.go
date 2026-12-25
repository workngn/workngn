package tickets

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/projects"
)

// Maker is an agent that creates a ticket in one of its runs.
type Maker struct {
	AgentID, Name, RunID string
	// Check says at the last moment whether it still may. The person, the channel and the project are
	// locked by then, but nothing is recorded, so it can lock the run.
	Check func() error
}

// CleanNew checks the texts of a new ticket, as Create does.
func CleanNew(title, description string) (cleanTitle, cleanText string, err error) {
	title, ok := projects.CleanLine(title, titleLimit)
	if !ok {
		return "", "", ErrInvalidTitle
	}
	description, err = cleanDescription(description)
	return title, description, err
}

// Make creates a ticket for an agent, as a step of a change inside events.Log.Save. starterID is the
// person who started its run. The ticket waits in Backlog and has no agent, so it starts nothing. The
// texts must come from CleanNew. A name in them calls nobody.
func Make(ctx context.Context, tx pgx.Tx, workspaceID, starterID, projectID, title, description string, maker Maker) (id string, err error) {
	if _, err := members.Lock(ctx, tx, workspaceID, starterID); err != nil {
		return "", err
	}
	project, err := projects.Find(ctx, tx, workspaceID, projectID, starterID)
	if err != nil {
		return "", err
	}
	if description, err = messages.NamesIn(ctx, tx, workspaceID, description); err != nil {
		return "", err
	}
	var made pgtype.UUID
	if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&made); err != nil {
		return "", err
	}
	if err := insert(ctx, tx, workspaceID, starterID, project, made, NewTicket{Title: title, Description: description, Status: Backlog, Priority: None}, &maker); err != nil {
		return "", fmt.Errorf("create ticket for an agent: %w", err)
	}
	return made.String(), nil
}
