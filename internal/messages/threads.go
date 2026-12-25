package messages

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/unread"
)

// Thread is a first message with a part of its replies, oldest first.
type Thread struct {
	First Message
	Page
	Following bool // whether the person who asks follows it
}

// Replies returns a thread with its newest replies, or the ones just before a number. Zero means the newest.
func (s *Service) Replies(ctx context.Context, workspaceID, channelID, userID, firstID string, before int64) (Thread, error) {
	var thread Thread
	err := pgx.BeginTxFunc(ctx, s.db, oneMoment, func(tx pgx.Tx) error {
		channel, err := channels.FindAny(ctx, tx, workspaceID, channelID, userID, channels.NoLock)
		if err != nil {
			return err
		}
		if thread.First, err = findFirst(ctx, tx, workspaceID, channel.ID, firstID, false); err != nil {
			return err
		}
		if thread.Page, err = readPage(ctx, tx, "m.thread_id = $2 AND m.deleted_at IS NULL", workspaceID, thread.First.ID, before); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM thread_followers
			WHERE workspace_id = $1 AND thread_id = $2 AND user_id = $3 AND following)`, workspaceID, thread.First.ID, userID).Scan(&thread.Following)
	})
	if err != nil {
		return Thread{}, fmt.Errorf("list replies: %w", err)
	}
	return thread, nil
}

// SendReply saves a reply to the first message of a thread. Sending again works as in Send.
func (s *Service) SendReply(ctx context.Context, workspaceID, channelID, userID, firstID, messageID, text string, alsoInChannel bool, fileIDs ...string) (Message, error) {
	return s.save(ctx, workspaceID, channelID, userID, messageID, text, fileIDs, &replyTo{firstID, alsoInChannel}, nil)
}

// Follow makes the person follow a thread, or stop. Only their own pages are told, because it
// changes what is unread for them.
func (s *Service) Follow(ctx context.Context, workspaceID, channelID, firstID, userID string, following bool) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		channel, err := channels.FindAny(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen) // an archived one is fine too
		if err != nil {
			return err
		}
		first, err := findFirst(ctx, tx, workspaceID, channel.ID, firstID, true)
		if err != nil {
			return err
		}
		changed, err := setFollowing(ctx, tx, workspaceID, channel.ID, first.ID, userID, following)
		if err != nil || !changed {
			return err
		}
		return events.StateChanged(tx, userID)
	})
	if err != nil {
		return fmt.Errorf("follow thread: %w", err)
	}
	return nil
}

// setFollowing changes whether a person follows a thread. If they start now, they read on from here.
// It returns false if it was like that already.
func setFollowing(ctx context.Context, tx pgx.Tx, workspaceID, channelID, threadID, userID string, following bool) (changed bool, err error) {
	saved, err := tx.Exec(ctx, `
		INSERT INTO thread_followers (workspace_id, thread_id, user_id, following) VALUES ($1, $2, $3, $4)
		ON CONFLICT (workspace_id, thread_id, user_id) DO UPDATE SET following = excluded.following
		WHERE thread_followers.following <> excluded.following`, workspaceID, threadID, userID, following)
	if err != nil || saved.RowsAffected() == 0 {
		return false, err
	}
	if following {
		err = unread.Start(ctx, tx, workspaceID, userID, channelID, threadID)
	}
	return true, err
}

// followAfterReply adds the two people who follow a thread by themselves: the one who replied,
// and the one who wrote the first message. The second may have stopped, and then it stays so. They
// may also have lost sight of the channel, and then they must not hear about the thread. The number
// is the reply's own. For someone who follows only now, it's the first new one.
func followAfterReply(ctx context.Context, tx pgx.Tx, workspaceID, channelID string, first Message, userID string, number int64) error {
	added, err := tx.Exec(ctx, `
		INSERT INTO thread_followers (workspace_id, thread_id, user_id, following)
		SELECT $1, $2, $3, true FROM visible_channels($1, $3) WHERE channel_id = $4
		ON CONFLICT DO NOTHING`, workspaceID, first.ID, first.AuthorID, channelID)
	if err != nil {
		return err
	}
	if added.RowsAffected() > 0 {
		if err := unread.StartAt(ctx, tx, workspaceID, first.AuthorID, channelID, first.ID, number); err != nil {
			return err
		}
	}
	_, err = setFollowing(ctx, tx, workspaceID, channelID, first.ID, userID, true)
	return err
}

// findFirst finds a message that has a thread or can start one. A deleted one counts while it has replies.
func findFirst(ctx context.Context, tx pgx.Tx, workspaceID, channelID, messageID string, lock bool) (Message, error) {
	id, err := readID(messageID)
	if err != nil {
		return Message{}, err
	}
	if lock {
		if err := lockMessage(ctx, tx, workspaceID, channelID, id); err != nil {
			return Message{}, err
		}
	}
	first, err := find(ctx, tx, workspaceID, channelID, id)
	if err == nil && first.ThreadID != "" {
		return Message{}, ErrIsReply
	}
	return first, err
}
