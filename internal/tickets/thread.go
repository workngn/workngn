package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/channels"
	"workbench/internal/messages"
	"workbench/internal/projects"
)

var (
	// ErrOtherPeople keeps a private title out of a project that other people see, and the other way around.
	ErrOtherPeople = errors.New("other people see this project than the thread")
	ErrHasTicket   = errors.New("this thread already has a ticket")
)

// Thread is a thread that is there before its ticket: a first message and the channel it's in. The
// message may have no replies yet.
type Thread struct{ ChannelID, MessageID string }

// clean spells both IDs as the database does, so that they can be compared.
func (t Thread) clean() (Thread, error) {
	var err error
	if t.ChannelID, err = sameSpelling(t.ChannelID); err != nil {
		return Thread{}, channels.ErrNotFound
	}
	if t.MessageID, err = sameSpelling(t.MessageID); err != nil {
		return Thread{}, messages.ErrNotFound
	}
	return t, nil
}

// CanJoin returns the project if this person could create a ticket in it from the thread now, or why they
// can't. Like lockThread, it locks both channels and the first message, so call it after members.Lock and
// before you lock anything of your own.
func CanJoin(ctx context.Context, tx pgx.Tx, workspaceID, userID, projectID string, thread Thread) (projects.Project, error) {
	thread, err := thread.clean()
	if err != nil {
		return projects.Project{}, err
	}
	project, err := projects.Find(ctx, tx, workspaceID, projectID, userID)
	if err != nil {
		return projects.Project{}, err
	}
	_, err = lockThread(ctx, tx, workspaceID, userID, project, thread)
	return project, err
}

// sameSpelling returns an ID as the database spells it, so that two can be compared.
func sameSpelling(text string) (string, error) {
	var id pgtype.UUID
	err := id.Scan(text)
	return id.String(), err
}

// lockThread checks that the ticket may join the thread, and locks both channels and then the first
// message. Until the ticket is saved, no channel can become private or be archived, nobody can delete the
// message, and nobody else can create a ticket from it.
func lockThread(ctx context.Context, tx pgx.Tx, workspaceID, userID string, project projects.Project, thread Thread) (messages.Place, error) {
	none := messages.Place{}
	both := []string{project.HomeChannelID, thread.ChannelID}
	slices.Sort(both) // the lowest ID first, as everywhere
	both = slices.Compact(both)
	private, archived := false, false
	for _, id := range both {
		channel, err := channels.Find(ctx, tx, workspaceID, id, userID, channels.KeepOpen)
		if errors.Is(err, channels.ErrNotFound) && id == project.HomeChannelID {
			return none, projects.ErrNotFound // the person lost sight of the channel a moment ago
		}
		if err != nil {
			return none, err
		}
		private, archived = private || channel.Private, archived || channel.Archived
	}
	if private && len(both) > 1 {
		return none, ErrOtherPeople
	}
	if archived {
		return none, channels.ErrArchived
	}
	place, err := messages.LockPlace(ctx, tx, workspaceID, thread.ChannelID, userID, thread.MessageID)
	if err != nil {
		return none, err
	}
	if place.FirstDeleted {
		return none, messages.ErrNotFound
	}
	var taken bool
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM tickets WHERE workspace_id = $1 AND thread_id = $2)", workspaceID, thread.MessageID).Scan(&taken)
	if err != nil {
		return none, err
	}
	if taken {
		return none, ErrHasTicket // also if the person can't see that ticket
	}
	return place, nil
}

// OfThread returns whether a thread has a ticket, and the ticket if the person can see it. Without it, they
// learn nothing else about it. A thread that the person can't see looks like one that doesn't exist.
func (s *Service) OfThread(ctx context.Context, workspaceID, userID string, thread Thread) (taken bool, ticket *Ticket, err error) {
	var channelID, messageID, ticketID pgtype.UUID
	if channelID.Scan(thread.ChannelID) != nil || messageID.Scan(thread.MessageID) != nil {
		return false, nil, messages.ErrNotFound // they aren't even IDs
	}
	err = s.db.QueryRow(ctx, `
		SELECT t.id FROM messages AS m
		LEFT JOIN tickets AS t ON t.workspace_id = m.workspace_id AND t.thread_id = m.id
		WHERE m.workspace_id = $1 AND m.channel_id = $3 AND m.id = $4 AND m.thread_id IS NULL
			AND m.channel_id IN (SELECT channel_id FROM visible_channels($1, $2))`, workspaceID, userID, channelID, messageID).Scan(&ticketID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil, messages.ErrNotFound
	}
	if err != nil {
		return false, nil, fmt.Errorf("find ticket of a thread: %w", err)
	}
	if !ticketID.Valid {
		return false, nil, nil
	}
	found, err := look(ctx, s.db, workspaceID, userID, ticketID)
	if errors.Is(err, ErrNotFound) {
		return true, nil, nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("find ticket of a thread: %w", err)
	}
	return true, &found, nil
}
