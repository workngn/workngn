package ai

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

// This file decides which private channels AI help may read. It takes two people: an owner allows it for
// the workspace, and someone inside turns it on in their channel. Owners can't see private channels that
// they aren't in. So an owner can't decide about one, and nothing here tells them which ones use it.
//
// What someone inside agreed to is a kind of help with one service. Everything that ends one of the two
// deletes the lines in ai_channels, so nothing comes back on by itself. Whoever changes that table holds
// the locks of lockServices.

var (
	// ErrNotAllowed means that no owner allowed AI help in private channels.
	ErrNotAllowed = errors.New("no owner allowed AI help in private channels")
	// ErrPublic means that a channel needs no switch of its own.
	ErrPublic = errors.New("the channel is public, so the workspace's switch is enough")
)

// kinds are all kinds of help, in the order in which people see them.
var kinds = []Kind{Summaries, Drafts}

// PrivateAllowed reports whether someone inside a private channel may turn AI help on there. Every member may know.
func (s *Services) PrivateAllowed(ctx context.Context, workspace workspaces.Workspace) (allowed bool, err error) {
	if allowed, err = privateAllowed(ctx, s.db, workspace.ID); err != nil {
		return false, fmt.Errorf("read whether AI help is allowed in private channels: %w", err)
	}
	return allowed, nil
}

func privateAllowed(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, workspaceID string) (allowed bool, err error) {
	err = db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM ai_limits WHERE workspace_id = $1 AND private_channels)", workspaceID).Scan(&allowed)
	return allowed, err
}

// AllowPrivate lets people turn AI help on in their private channels, or ends it in all of them. When it is
// allowed, a notice in #general says so.
func (s *Services) AllowPrivate(ctx context.Context, workspace workspaces.Workspace, userID string, allow bool) error {
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		general, err := channels.General(ctx, tx, workspace.ID)
		if err != nil {
			return err
		}
		place, err := messages.LockPlace(ctx, tx, workspace.ID, general, userID, "")
		if err != nil {
			return err
		}
		if _, err := lockLimit(ctx, tx, workspace.ID); err != nil {
			return err
		}
		if err := lockServices(ctx, tx, workspace.ID); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, "UPDATE ai_limits SET private_channels = $1 WHERE workspace_id = $2 AND private_channels <> $1", allow, workspace.ID)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		if allow {
			person, err := nameOf(ctx, tx, userID)
			if err != nil {
				return err
			}
			if _, err := place.PostNotice(ctx, person+" allowed AI help in private channels. It stays off in each of them until someone in that channel turns it on. Direct messages are never sent."); err != nil {
				return err
			}
		} else if err := endInChannels(ctx, tx, workspace.ID, userID, ending{}, func(person, _ string) string {
			return person + " left private channels out of AI help, so it's off here. Nothing more from this channel goes to an AI service."
		}); err != nil {
			return err
		}
		return record(ctx, tx, workspace.ID)
	})
	if err != nil {
		return fmt.Errorf("allow AI help in private channels: %w", err)
	}
	return nil
}

// Here is what one channel can use.
type Here struct {
	Allowed bool // whether someone in it may turn AI help on. Always true for a public one
	Kinds   []KindHere
}

// KindHere is a kind of help that is on in the workspace.
type KindHere struct {
	Kind    Kind
	Service Service
	On      bool // whether it's also on in this channel
}

// InChannel says which AI help a channel has, for someone who can see it.
func (s *Services) InChannel(ctx context.Context, workspaceID, channelID, userID string) (here Here, err error) {
	oneMoment := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err = pgx.BeginTxFunc(ctx, s.db, oneMoment, func(tx pgx.Tx) error {
		channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.NoLock)
		if err != nil {
			return err
		}
		if here.Allowed, err = privateAllowed(ctx, tx, workspaceID); err != nil {
			return err
		}
		here.Allowed = here.Allowed || !channel.Private
		here.Kinds, err = s.kindsIn(ctx, tx, workspaceID, channel)
		return err
	})
	if err != nil {
		return Here{}, fmt.Errorf("read the AI help of a channel: %w", err)
	}
	return here, nil
}

func (s *Services) kindsIn(ctx context.Context, tx pgx.Tx, workspaceID string, channel channels.Channel) (list []KindHere, err error) {
	for _, kind := range kinds {
		service, _, err := s.chosen(ctx, tx, workspaceID, kind)
		if errors.Is(err, ErrOff) {
			continue
		}
		if err != nil {
			return nil, err
		}
		on := !channel.Private
		if !on {
			if on, err = isOnIn(ctx, tx, workspaceID, channel.ID, kind); err != nil {
				return nil, err
			}
		}
		list = append(list, KindHere{kind, service.Service, on})
	}
	return list, nil
}

// isOnIn reports whether a private channel may be read for this kind of help. It asks for everything at
// once: an owner allows it, and someone inside turned it on for the service that is chosen now.
func isOnIn(ctx context.Context, tx pgx.Tx, workspaceID, channelID string, kind Kind) (on bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM ai_channels AS c
			JOIN ai_uses AS u ON u.workspace_id = c.workspace_id AND u.kind = c.kind AND u.service_id = c.service_id
			JOIN ai_limits AS l ON l.workspace_id = c.workspace_id AND l.private_channels
			WHERE c.workspace_id = $1 AND c.channel_id = $2 AND c.kind = $3)`, workspaceID, channelID, kind).Scan(&on)
	return on, err
}

// TurnOnIn turns on all help that the workspace has in one private channel. Anyone in it can do that, and a
// notice tells the others. saw is what the page showed the person: every kind with its service. If that isn't
// how it is now, nothing changes, because they agreed to something else.
func (s *Services) TurnOnIn(ctx context.Context, workspaceID, channelID, userID string, saw map[Kind]Agreed) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		place, err := messages.LockPlace(ctx, tx, workspaceID, channelID, userID, "") // first the channel, as in send
		if err != nil {
			return err
		}
		channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.NoLock)
		if err != nil {
			return err
		}
		if !channel.Private {
			return ErrPublic
		}
		if _, err := lockLimit(ctx, tx, workspaceID); err != nil { // so that no owner ends it meanwhile
			return err
		}
		if err := lockServices(ctx, tx, workspaceID); err != nil {
			return err
		}
		if allowed, err := privateAllowed(ctx, tx, workspaceID); err != nil {
			return err
		} else if !allowed {
			return ErrNotAllowed
		}
		now, err := s.kindsIn(ctx, tx, workspaceID, channel)
		if err != nil {
			return err
		}
		if len(now) == 0 || len(now) != len(saw) {
			return ErrOtherService
		}
		var sentences []string
		for _, one := range now {
			if saw[one.Kind] != (Agreed{one.Service.ID, one.Service.Name()}) {
				return ErrOtherService
			}
			if one.On {
				continue
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO ai_channels (workspace_id, channel_id, kind, service_id, turned_on_by) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (channel_id, kind) DO UPDATE SET service_id = $4, turned_on_by = $5, turned_on_at = now()`,
				workspaceID, channel.ID, one.Kind, one.Service.ID, userID); err != nil {
				return err
			}
			sentences = append(sentences, one.Kind.noticeHere(one.Service.Name()))
		}
		if len(sentences) == 0 {
			return nil
		}
		person, err := nameOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		if _, err := place.PostNotice(ctx, person+" turned on AI help in this private channel. "+strings.Join(sentences, " ")); err != nil {
			return err
		}
		return recordIn(ctx, tx, workspaceID, channel.ID)
	})
	if err != nil {
		return fmt.Errorf("turn on AI help in a channel: %w", err)
	}
	return nil
}

// TurnOffIn ends all AI help in one private channel. Anyone in it can do that, also when it's archived. It
// also succeeds if it was already off.
func (s *Services) TurnOffIn(ctx context.Context, workspaceID, channelID, userID string) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen)
		if err != nil {
			return err
		}
		var place messages.Place
		if !channel.Archived {
			if place, err = messages.LockPlace(ctx, tx, workspaceID, channelID, userID, ""); err != nil {
				return err
			}
		}
		if !channel.Private {
			return ErrPublic
		}
		if err := lockServices(ctx, tx, workspaceID); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, "DELETE FROM ai_channels WHERE workspace_id = $1 AND channel_id = $2", workspaceID, channel.ID)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		if !channel.Archived { // nobody can write there any more
			person, err := nameOf(ctx, tx, userID)
			if err != nil {
				return err
			}
			if _, err := place.PostNotice(ctx, person+" turned off AI help in this private channel. Nothing more from it goes to an AI service."); err != nil {
				return err
			}
		}
		return recordIn(ctx, tx, workspaceID, channel.ID)
	})
	if err != nil {
		return fmt.Errorf("turn off AI help in a channel: %w", err)
	}
	return nil
}

// recordIn tells only the pages of people who can see the channel. AIChanged would tell everyone that
// something happened, and so that there is a private channel.
func recordIn(ctx context.Context, tx pgx.Tx, workspaceID, channelID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.ChannelsChanged, ChannelID: channelID})
	return err
}

// ending says which help ends in private channels. Empty fields mean all kinds, and all services.
type ending struct {
	kind      Kind
	serviceID string
}

// endInChannels turns help off in every private channel that has it, and tells the people there who did
// it. words gets that person's name, and the help that ended, such as "summaries and ticket drafts". The
// person can be an owner who isn't in the channel and must not learn that it uses AI help. Hold the locks
// of lockServices, and lock nothing of your own afterwards.
func endInChannels(ctx context.Context, tx pgx.Tx, workspaceID, userID string, what ending, words func(person, help string) string) error {
	rows, _ := tx.Query(ctx, `
		WITH gone AS (
			DELETE FROM ai_channels WHERE workspace_id = $1 AND ($2 = '' OR kind = $2) AND ($3 = '' OR service_id::text = $3)
			RETURNING channel_id, kind
		)
		SELECT channel_id::text, array_agg(kind) FROM gone GROUP BY channel_id ORDER BY channel_id`, workspaceID, string(what.kind), what.serviceID) // CollectRows reports the error
	type channel struct {
		ID    string
		Kinds []string
	}
	ended, err := pgx.CollectRows(rows, pgx.RowToStructByPos[channel])
	if err != nil || len(ended) == 0 {
		return err
	}
	person, err := nameOf(ctx, tx, userID)
	if err != nil {
		return err
	}
	type line struct {
		place messages.Place
		text  string
	}
	var lines []line
	for _, one := range ended { // all locks come before the first notice
		place, open, err := messages.LockHidden(ctx, tx, workspaceID, one.ID, userID)
		if err != nil {
			return err
		}
		var help []string
		for _, kind := range kinds {
			if slices.Contains(one.Kinds, string(kind)) {
				help = append(help, kind.many())
			}
		}
		if open {
			lines = append(lines, line{place, words(person, strings.Join(help, " and "))})
		}
	}
	for _, one := range lines {
		if _, err := one.place.PostNotice(ctx, one.text); err != nil {
			return err
		}
	}
	return nil
}

func nameOf(ctx context.Context, tx pgx.Tx, userID string) (name string, err error) {
	err = tx.QueryRow(ctx, "SELECT name FROM users WHERE id = $1", userID).Scan(&name)
	return name, err
}
