package messages

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/inbox"
	"workbench/internal/members"
	"workbench/internal/unread"
)

var ErrInvalidNumber = errors.New("messages have numbers from 1")

// MarkRead says that a person has read a channel up to a message, on any of their devices. With
// firstID, it's about the thread of that message instead. A mark never moves back.
// Reading also clears what they read from their inbox, except for mentions.
func (s *Service) MarkRead(ctx context.Context, workspaceID, channelID, firstID, userID string, upTo int64) error {
	if upTo < 1 {
		return ErrInvalidNumber
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// No lock on the channel. If it changes at this moment, the mark does no harm.
		channel, err := channels.FindAny(ctx, tx, workspaceID, channelID, userID, channels.NoLock)
		if err != nil {
			return err
		}
		if firstID != "" {
			// Locked before the mark. A reply locks the first message and then gives its author a mark,
			// and the database looks at that message when a new mark is stored.
			first, err := findFirst(ctx, tx, workspaceID, channel.ID, firstID, true)
			if err != nil {
				return err
			}
			firstID = first.ID
		}
		if err := unread.Move(ctx, tx, workspaceID, userID, channel.ID, firstID, upTo); err != nil {
			return err
		}
		// The inbox comes last, because nothing may be locked after its items.
		if firstID != "" {
			return inbox.ReadThread(ctx, tx, workspaceID, userID, firstID, upTo)
		}
		return inbox.ReadChannel(ctx, tx, workspaceID, userID, channel.ID, upTo)
	})
	if err != nil {
		return fmt.Errorf("mark as read: %w", err)
	}
	return nil
}
