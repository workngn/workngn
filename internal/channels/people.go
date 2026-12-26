package channels

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/members"
	"workbench/internal/unread"
)

// Person is someone who is in a channel.
type Person struct{ ID, Name string }

// People returns who is in a channel or conversation, sorted by name. Everyone who can see it may ask.
func (s *Service) People(ctx context.Context, workspaceID, channelID, userID string) ([]Person, error) {
	var list []Person
	// Everything is read as it was at one moment, so nobody gets a list from after they were removed.
	oneMoment := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.db, oneMoment, func(tx pgx.Tx) error {
		channel, err := FindAny(ctx, tx, workspaceID, channelID, userID, NoLock)
		if err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, `
			SELECT u.id::text, u.name FROM channel_members AS m JOIN users AS u ON u.id = m.user_id
			WHERE m.channel_id = $1 ORDER BY lower(u.name), u.id`, channel.ID) // CollectRows reports the error
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Person])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list people in a channel: %w", err)
	}
	return list, nil
}

// Add is a step of adding someone to a channel. userID is the person who does it, and must be in the
// channel. Lock both people with members.LockWith first, and then the channel. The result is the line to post about it, which also tells the new
// person that they can read the earlier messages. It's empty if they were already there.
func Add(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID, personID string) (line string, err error) {
	channel, err := Find(ctx, tx, workspaceID, channelID, userID, NoLock)
	if err != nil {
		return "", err
	}
	if !channel.Joined {
		return "", ErrNotJoined
	}
	personID = cleanID(personID)
	var by, name string
	var already bool
	// They are locked, so nobody can remove them from the workspace between this and the end.
	err = tx.QueryRow(ctx, `
		SELECT adder.name, u.name, EXISTS (SELECT 1 FROM channel_members WHERE channel_id = $2 AND user_id = u.id)
		FROM members AS m JOIN users AS u ON u.id = m.user_id, users AS adder
		WHERE m.workspace_id = $1 AND m.user_id = NULLIF($3, '')::uuid AND m.removed_at IS NULL AND adder.id = $4`,
		workspaceID, channel.ID, personID, userID).Scan(&by, &name, &already)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoSuchPerson
	}
	if err != nil || already {
		return "", err
	}
	if err := join(ctx, tx, workspaceID, channel.ID, personID); err != nil {
		return "", err
	}
	if channel.Private {
		// The new person's pages left out every change here while they couldn't see the channel. If they
		// were in it before, they miss some messages now. With both IDs, the live connection makes their
		// pages load everything again.
		again := events.Event{Kind: events.ChannelsChanged, ChannelID: channel.ID, PersonID: personID}
		if _, err := events.Record(ctx, tx, workspaceID, again); err != nil {
			return "", err
		}
	}
	if err := record(ctx, tx, workspaceID, channel.ID); err != nil {
		return "", err
	}
	if channel.Private {
		return by + " added " + name + ", who can now read the earlier messages too.", nil
	}
	return by + " added " + name + ".", nil
}

// RemovePerson takes someone out of a channel. userID is the person who does it, and must be in the
// channel too. It also succeeds if the other one was already gone.
func (s *Service) RemovePerson(ctx context.Context, workspaceID, channelID, userID, personID string) error {
	err := s.withChannel(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, channel Channel) error {
		if channel.General {
			return ErrGeneral
		}
		if !channel.Joined {
			return ErrNotJoined
		}
		personID = cleanID(personID)
		gone, err := leave(ctx, tx, workspaceID, channel, personID)
		if err != nil || !gone {
			return err
		}
		if err := record(ctx, tx, workspaceID, channel.ID); err != nil {
			return err
		}
		if note := removalNotice(channel, cleanID(userID), personID); note != nil {
			return inbox.Add(ctx, tx, workspaceID, *note)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("remove person from a channel: %w", err)
	}
	return nil
}

func removalNotice(channel Channel, userID, personID string) *inbox.News {
	if !channel.Private || userID == personID {
		return nil
	}
	// Keep only the name at removal. The person can no longer open the channel.
	return &inbox.News{
		Kind:   "channel_removed",
		People: []string{personID},
		Text:   "You were removed from #" + channel.Name + ". Anyone in the channel can add you again.",
	}
}

// MakePrivate hides a channel from everyone who isn't in it. This can't be undone, and it takes the
// earlier messages away from the others. So only an owner can do it, and only from inside the channel.
func (s *Service) MakePrivate(ctx context.Context, workspaceID, channelID, userID string) (Channel, error) {
	return s.change(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, channel *Channel) error {
		role, err := members.Lock(ctx, tx, workspaceID, userID) // costs nothing, because it is locked already
		if err != nil {
			return err
		}
		if role != members.Owner {
			return ErrOwnersOnly
		}
		if channel.General {
			return ErrGeneral
		}
		if channel.Archived {
			return ErrArchived
		}
		if !channel.Joined {
			return ErrNotJoined
		}
		if channel.Private {
			return nil
		}
		channel.Private = true
		// Before hiding it, because afterwards this would leave out the people who lose it.
		if err := unread.ChannelChanged(ctx, tx, workspaceID, channel.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE channels SET private = true WHERE id = $1", channel.ID); err != nil {
			return err
		}
		if err := unfollowOutside(ctx, tx, workspaceID, channel.ID); err != nil {
			return err
		}
		// For the people outside, the change of this channel is hidden now. So everyone also gets one
		// that doesn't name a channel, and their pages load the list again.
		if err := record(ctx, tx, workspaceID, ""); err != nil {
			return err
		}
		return inbox.LoseChannel(ctx, tx, workspaceID, channel.ID, "")
	})
}

// leave takes someone out of a channel that is locked. It returns false if they weren't in it.
func leave(ctx context.Context, tx pgx.Tx, workspaceID string, channel Channel, personID string) (gone bool, err error) {
	done, err := tx.Exec(ctx, "DELETE FROM channel_members WHERE channel_id = $1 AND user_id = NULLIF($2, '')::uuid", channel.ID, personID)
	if err != nil || done.RowsAffected() == 0 {
		return false, err
	}
	if channel.Private {
		var empty bool
		if err := tx.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 FROM channel_members WHERE channel_id = $1)", channel.ID).Scan(&empty); err != nil {
			return false, err
		}
		if empty {
			return false, ErrLastPerson
		}
	}
	if err := events.StateChanged(tx, personID); err != nil { // nothing in it is unread any more
		return false, err
	}
	if _, err := Find(ctx, tx, workspaceID, channel.ID, personID, NoLock); err == nil {
		return true, inbox.LeaveChannel(ctx, tx, workspaceID, channel.ID, personID)
	} else if !errors.Is(err, ErrNotFound) {
		return false, err
	}
	if err := unfollowOutside(ctx, tx, workspaceID, channel.ID); err != nil {
		return false, err
	}
	if err := recordFor(ctx, tx, workspaceID, personID); err != nil {
		return false, err
	}
	return true, inbox.LoseChannel(ctx, tx, workspaceID, channel.ID, personID)
}

// LeaveAll is a step of removing someone from a workspace. It ends everything that a private channel
// gave them. So if they come back, they start afresh. Only their conversations stay theirs: those are
// closed until then. Lock all members of the workspace first, and call EndAccess at the end.
func LeaveAll(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	rows, _ := tx.Query(ctx, `
		DELETE FROM channel_members AS m USING channels AS c
		WHERE m.workspace_id = $1 AND m.user_id = $2 AND c.id = m.channel_id AND c.direct_key IS NULL
		RETURNING CASE WHEN c.private THEN c.id::text ELSE '' END`, workspaceID, personID) // CollectRows reports the error
	hidden, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, channelID := range hidden {
		if channelID == "" {
			continue // public: they may follow threads there without being in it
		}
		if err := unfollowOutside(ctx, tx, workspaceID, channelID); err != nil {
			return err
		}
	}
	return nil
}

// EndAccess is the last step of removing someone from a workspace. It tells their pages, and empties
// their inbox. It takes the workspace's counter, so call it after every other lock.
func EndAccess(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	if err := recordFor(ctx, tx, workspaceID, personID); err != nil {
		return err
	}
	return inbox.EndAll(ctx, tx, workspaceID, personID)
}

// recordFor makes the open pages of one person load the list of channels again. Nobody else hears
// of it, and it doesn't say which channel. It's for what only they may know: that they can't see a
// channel any more, or what they chose for it. It takes the workspace's counter, so call it after every lock.
func recordFor(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.ChannelsChanged, PersonID: personID})
	return err
}

// unfollowOutside makes everyone who isn't in a private channel stop following its threads. If they
// come back, they start again. Who stopped by themselves stays so.
func unfollowOutside(ctx context.Context, tx pgx.Tx, workspaceID, channelID string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM thread_followers AS f USING messages AS m
		WHERE m.workspace_id = $1 AND m.channel_id = $2 AND f.workspace_id = m.workspace_id AND f.thread_id = m.id AND f.following
			AND NOT EXISTS (SELECT 1 FROM channel_members AS p WHERE p.channel_id = $2 AND p.user_id = f.user_id)`, workspaceID, channelID)
	return err
}

// cleanID writes an ID the way the database does. The result is empty if it isn't an ID.
func cleanID(text string) string {
	var id pgtype.UUID
	if id.Scan(text) != nil {
		return ""
	}
	return id.String()
}
