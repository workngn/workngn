package messages

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/inbox"
	"workbench/internal/members"
)

var ErrNoItem = errors.New("no such item in this inbox")

// InboxItem is an item with its message as it is now, or nil if it has none.
type InboxItem struct {
	inbox.Item
	Message *Message
	Mention *Message // the one of MentionID
}

// InboxPage is a part of someone's inbox, newest first.
type InboxPage struct {
	Items   []InboxItem
	Earlier bool // whether there are items before these
}

// Inbox returns the newest open items of a person, or the done ones, or the ones just before an item.
func (s *Service) Inbox(ctx context.Context, workspaceID, userID string, done bool, before string) (InboxPage, error) {
	if before != "" && !isID(before) {
		return InboxPage{}, ErrInvalidID
	}
	page := InboxPage{Items: []InboxItem{}}
	err := pgx.BeginTxFunc(ctx, s.db, oneMoment, func(tx pgx.Tx) error {
		items, err := inbox.List(ctx, tx, workspaceID, userID, done, before, pageSize+1) // one more, to learn whether there are earlier ones
		if err != nil {
			return err
		}
		if len(items) > pageSize {
			items, page.Earlier = items[:pageSize], true
		}
		var ids []string
		for _, item := range items {
			if item.MessageID != "" {
				ids = append(ids, item.MessageID)
			}
			if item.MentionMessageID != "" {
				ids = append(ids, item.MentionMessageID)
			}
		}
		rows, _ := tx.Query(ctx, selectMessages+" AND m.id = ANY($2::uuid[])", workspaceID, ids) // CollectRows reports the error
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
		if err != nil {
			return err
		}
		found := map[string]*Message{}
		for i := range list {
			found[list[i].ID] = &list[i]
		}
		for _, item := range items {
			page.Items = append(page.Items, InboxItem{item, found[item.MessageID], found[item.MentionMessageID]})
		}
		return nil
	})
	if err != nil {
		return InboxPage{}, fmt.Errorf("read inbox: %w", err)
	}
	return page, nil
}

// SetDone marks an item in the person's own inbox as done, or takes that back.
func (s *Service) SetDone(ctx context.Context, workspaceID, userID, itemID string, done bool) error {
	return s.changeInbox(ctx, workspaceID, userID, func(tx pgx.Tx) error {
		if !isID(itemID) {
			return ErrNoItem
		}
		found, err := inbox.SetDone(ctx, tx, workspaceID, userID, itemID, done)
		if err == nil && !found {
			return ErrNoItem
		}
		return err
	})
}

// ClearInbox marks everything in the person's own inbox as done, up to and including one item. It returns
// the moment, with which UnclearInbox takes it back.
func (s *Service) ClearInbox(ctx context.Context, workspaceID, userID, upTo string) (moment time.Time, err error) {
	err = s.changeInbox(ctx, workspaceID, userID, func(tx pgx.Tx) (err error) {
		if !isID(upTo) {
			return ErrInvalidID
		}
		moment, err = inbox.Clear(ctx, tx, workspaceID, userID, upTo)
		return err
	})
	return moment, err
}

// UnclearInbox brings back what ClearInbox marked as done at that moment, and nothing else.
func (s *Service) UnclearInbox(ctx context.Context, workspaceID, userID string, moment time.Time) error {
	return s.changeInbox(ctx, workspaceID, userID, func(tx pgx.Tx) error {
		return inbox.Unclear(ctx, tx, workspaceID, userID, moment)
	})
}

// SetNotifications changes which system notifications the person's own pages show.
func (s *Service) SetNotifications(ctx context.Context, workspaceID, userID string, chosen inbox.Notifications) error {
	return s.changeInbox(ctx, workspaceID, userID, func(tx pgx.Tx) error {
		return inbox.SetNotifications(ctx, tx, workspaceID, userID, chosen)
	})
}

func (s *Service) changeInbox(ctx context.Context, workspaceID, userID string, change func(tx pgx.Tx) error) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		return change(tx)
	})
	if err != nil {
		return fmt.Errorf("change inbox: %w", err)
	}
	return nil
}

func isID(text string) bool {
	var id pgtype.UUID
	return id.Scan(text) == nil
}
