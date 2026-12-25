package channels

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Notify is what someone in a channel wants to hear about from it.
type Notify string

const (
	NotifyAll      Notify = "all"      // every message of the channel reaches their inbox
	NotifyMentions Notify = "mentions" // the default, also for whoever isn't in the channel
	NotifyMuted    Notify = "muted"    // only what names them, and replies in threads that they follow
)

var ErrInvalidNotify = errors.New("the choice must be all, mentions or muted")

// SetNotify changes what a person hears about from a channel that they are in. Nobody else learns
// it. What is in their inbox already stays there.
func (s *Service) SetNotify(ctx context.Context, workspaceID, channelID, userID string, notify Notify) (Channel, error) {
	if notify != NotifyAll && notify != NotifyMentions && notify != NotifyMuted {
		return Channel{}, ErrInvalidNotify
	}
	var channel Channel
	// The channel is locked, so a message is either told in the old way or in the new one.
	err := s.withChannel(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, before Channel) error {
		channel = before
		if channel.Archived {
			return ErrArchived
		}
		if !channel.Joined {
			return ErrNotJoined
		}
		if channel.Notify == notify {
			return nil
		}
		channel.Notify = notify
		if _, err := tx.Exec(ctx, "UPDATE channel_members SET notify = $1 WHERE channel_id = $2 AND user_id = $3", notify, channel.ID, userID); err != nil {
			return err
		}
		return recordFor(ctx, tx, workspaceID, userID)
	})
	if err != nil {
		return Channel{}, err
	}
	return channel, nil
}
