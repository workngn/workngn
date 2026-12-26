// Package channels handles the channels of a workspace and who is in them.
// The access check has already made sure that the person belongs to the workspace.
package channels

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"

	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/names"
	"workbench/internal/unread"
)

// general is the channel every workspace starts with. Everyone is always in it.
const general = "general"

var (
	ErrInvalidName = errors.New("a channel name must have 1 to 80 letters, numbers, - or _")
	ErrNameTaken   = errors.New("another public channel in the workspace has this name")
	ErrInvalidID   = errors.New("the ID of a request must be a UUID")
	ErrNotFound    = errors.New("no such channel in this workspace")
	ErrArchived    = errors.New("the channel is archived")
	// ErrChangedMeanwhile protects a name that the person hasn't seen yet.
	ErrChangedMeanwhile = errors.New("someone else renamed the channel in the meantime")
	ErrGeneral          = errors.New("#general can't be renamed, left, archived or made private")

	ErrNotJoined    = errors.New("only people in the channel can do this")
	ErrLastPerson   = errors.New("the last person can't leave a private channel")
	ErrNoSuchPerson = errors.New("this person doesn't belong to the workspace")
	ErrOwnersOnly   = errors.New("only an owner can make a channel private")
)

// Channel is a channel as one person sees it.
type Channel struct {
	ID, Name         string
	Archived, Joined bool
	General          bool
	Private          bool // only the people in it can see it
	Direct           bool // a conversation: no name, and nobody comes or goes. See direct.go
	Closed           bool // only a conversation can be
	Notify           Notify
}

// Writable returns why nobody can write in the channel or change anything there, or nil.
func (c Channel) Writable() error {
	switch {
	case c.Archived:
		return ErrArchived
	case c.Closed:
		return ErrClosed
	}
	return nil
}

// Service does the work. Create it with New.
type Service struct {
	db  *pgxpool.Pool
	log *events.Log
}

func New(db *pgxpool.Pool, log *events.Log) *Service { return &Service{db: db, log: log} }

// CreateGeneral is a step of creating a workspace.
func CreateGeneral(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	if _, err := tx.Exec(ctx, "INSERT INTO channels (workspace_id, name) VALUES ($1, $2)", workspaceID, general); err != nil {
		return fmt.Errorf("create #general: %w", err)
	}
	return nil
}

// General returns the ID of #general. Every workspace has it, and it's never private.
func General(ctx context.Context, tx pgx.Tx, workspaceID string) (id string, err error) {
	err = tx.QueryRow(ctx, "SELECT id::text FROM channels WHERE workspace_id = $1 AND name = $2", workspaceID, general).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("find #general: %w", err)
	}
	return id, nil
}

// JoinGeneral is a step of becoming a member of a workspace.
func JoinGeneral(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	id, err := General(ctx, tx, workspaceID)
	if err == nil {
		err = join(ctx, tx, workspaceID, id, userID)
	}
	if err != nil {
		return fmt.Errorf("join #general: %w", err)
	}
	return nil
}

// Every query for channels starts with this. visible_channels is the rule for who can see what,
// and lives in the database: internal/database/migrations/00025_direct_messages.sql.
const selectChannel = `
	SELECT c.id::text, c.name, c.archived_at IS NOT NULL,
		EXISTS (SELECT 1 FROM channel_members AS m WHERE m.channel_id = c.id AND m.user_id = $2),
		c.name = 'general', c.private, c.direct_key IS NOT NULL,
		c.direct_key IS NOT NULL AND EXISTS (
			SELECT 1 FROM channel_members AS p JOIN members AS m ON m.workspace_id = p.workspace_id AND m.user_id = p.user_id
			WHERE p.channel_id = c.id AND m.removed_at IS NOT NULL),
		coalesce((SELECT m.notify FROM channel_members AS m WHERE m.channel_id = c.id AND m.user_id = $2), 'mentions')
	FROM channels AS c
	WHERE c.workspace_id = $1 AND c.id IN (SELECT channel_id FROM visible_channels($1, $2))`

// List returns every channel that the person can see, archived ones too, sorted by name. Their
// conversations are in ListDirect instead.
func (s *Service) List(ctx context.Context, workspaceID, userID string) ([]Channel, error) {
	rows, _ := s.db.Query(ctx, selectChannel+" AND c.direct_key IS NULL ORDER BY c.name, c.id", workspaceID, userID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Channel])
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	return list, nil
}

// Visible returns which of these channels and conversations the person can see.
func (s *Service) Visible(ctx context.Context, workspaceID, userID string, channelIDs []string) (map[string]bool, error) {
	rows, _ := s.db.Query(ctx, "SELECT channel_id::text FROM visible_channels($1, $2) WHERE channel_id = ANY($3::uuid[])",
		workspaceID, userID, channelIDs) // CollectRows reports the error
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find visible channels: %w", err)
	}
	visible := map[string]bool{}
	for _, id := range ids {
		visible[id] = true
	}
	return visible, nil
}

// Lock says what must wait while someone uses a channel.
type Lock string

const (
	NoLock Lock = "" // for reading
	// KeepOpen is for using a channel. It can't be changed or archived until that is done.
	//
	// It isn't FOR SHARE. Those locks may overtake a change that waits, so in a busy channel nobody
	// could ever leave. With this one, everybody waits in line. That costs little, because messages
	// wait for each other anyway, for the workspace's counter.
	KeepOpen Lock = " FOR NO KEY UPDATE"
	change   Lock = " FOR UPDATE"
)

// Find finds a channel, if the person can see it. It refuses a conversation with ErrDirect, so what
// is only for channels needs no check of its own. Someone outside gets ErrNotFound for that too.
func Find(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID string, lock Lock) (Channel, error) {
	found, err := FindAny(ctx, tx, workspaceID, channelID, userID, lock)
	if err == nil && found.Direct {
		return Channel{}, ErrDirect
	}
	return found, err
}

// FindAny finds a channel or a conversation, if the person can see it. Everything inside one starts
// here or with Find, so nothing in a hidden one can be read or changed. It gives the same ErrNotFound
// as a missing one. Only use it for something that direct messages should have too.
//
// With a lock, it looks twice. Before, because waiting for a hidden channel would show that it
// exists. And after, because the person may lose sight of the channel while this waits.
func FindAny(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID string, lock Lock) (Channel, error) {
	var id pgtype.UUID
	if id.Scan(channelID) != nil {
		return Channel{}, ErrNotFound // it isn't even an ID
	}
	found, err := look(ctx, tx, workspaceID, userID, id)
	if err != nil || lock == NoLock {
		return found, err
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM channels WHERE workspace_id = $1 AND id = $2"+string(lock), workspaceID, id); err != nil {
		return Channel{}, err
	}
	return look(ctx, tx, workspaceID, userID, id)
}

func look(ctx context.Context, tx pgx.Tx, workspaceID, userID string, id pgtype.UUID) (Channel, error) {
	rows, _ := tx.Query(ctx, selectChannel+" AND c.id = $3", workspaceID, userID, id) // CollectExactlyOneRow reports the error
	found, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Channel])
	if errors.Is(err, pgx.ErrNoRows) {
		return Channel{}, ErrNotFound
	}
	return found, err
}

// Create makes a public channel with this person in it.
func (s *Service) Create(ctx context.Context, workspaceID, userID, name string) (Channel, error) {
	return s.CreateOnce(ctx, workspaceID, userID, "", name, false)
}

// CreatePrivate makes a private channel with only this person in it. Another one may have the same name.
func (s *Service) CreatePrivate(ctx context.Context, workspaceID, userID, name string) (Channel, error) {
	return s.CreateOnce(ctx, workspaceID, userID, "", name, true)
}

// CreateOnce makes a public or private channel with this person in it. If the same person sends the
// same request ID again, because the first answer got lost, they get the channel that was already
// created, as it is now. An empty request ID always creates one.
func (s *Service) CreateOnce(ctx context.Context, workspaceID, userID, requestID, name string, private bool) (Channel, error) {
	name, err := cleanName(name)
	if err != nil {
		return Channel{}, err
	}
	id, err := idFor(workspaceID, userID, requestID)
	if err != nil {
		return Channel{}, err
	}
	created := Channel{Name: name, Joined: true, Private: private, Notify: NotifyMentions}
	err = s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// The person is locked, so the same request can't run twice at the same moment.
		var before bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM channels WHERE workspace_id = $1 AND id = $2)", workspaceID, id).Scan(&before)
		if err != nil {
			return err
		}
		if before {
			created, err = Find(ctx, tx, workspaceID, id.String(), userID, NoLock) // they may have left it since
			return err
		}
		if !private {
			if err := checkPublicName(ctx, tx, workspaceID, name, nil); err != nil {
				return err
			}
		}
		err = tx.QueryRow(ctx, "INSERT INTO channels (workspace_id, id, name, private) VALUES ($1, coalesce($2, uuidv7()), $3, $4) RETURNING id::text",
			workspaceID, id, name, private).Scan(&created.ID)
		if err != nil {
			return nameTaken(err)
		}
		if err := join(ctx, tx, workspaceID, created.ID, userID); err != nil {
			return err
		}
		return record(ctx, tx, workspaceID, created.ID)
	})
	if err != nil {
		return Channel{}, fmt.Errorf("create channel: %w", err)
	}
	return created, nil
}

// idFor makes the ID of a new channel from the ID of a request. It is empty if there is none.
//
// It isn't the request's own ID. Otherwise someone could choose the ID of a hidden channel, and learn
// from the refusal that it exists. This way, two people never get the same one.
func idFor(workspaceID, userID, requestID string) (id pgtype.UUID, err error) {
	if requestID == "" {
		return id, nil
	}
	var request pgtype.UUID
	if request.Scan(requestID) != nil {
		return id, ErrInvalidID
	}
	sum := sha256.Sum256([]byte(workspaceID + " " + userID + " " + request.String()))
	id.Valid = true
	copy(id.Bytes[:], sum[:])
	id.Bytes[6], id.Bytes[8] = id.Bytes[6]&0x0f|0x80, id.Bytes[8]&0x3f|0x80 // says "a UUID made in a way of our own"
	return id, nil
}

// Rename gives a channel another name, whatever name it has now.
func (s *Service) Rename(ctx context.Context, workspaceID, channelID, userID, name string) (Channel, error) {
	return s.RenameFrom(ctx, workspaceID, channelID, userID, name, nil)
}

// RenameFrom is Rename for someone who saw the name "from". If the channel has another one by now, it
// returns ErrChangedMeanwhile.
func (s *Service) RenameFrom(ctx context.Context, workspaceID, channelID, userID, name string, from *string) (Channel, error) {
	name, err := cleanName(name)
	if err != nil {
		return Channel{}, err
	}
	return s.change(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, channel *Channel) error {
		if channel.General {
			return ErrGeneral
		}
		if channel.Archived {
			return ErrArchived
		}
		if from != nil && *from != channel.Name && name != channel.Name {
			return ErrChangedMeanwhile
		}
		if !channel.Private {
			if err := checkPublicName(ctx, tx, workspaceID, name, &channel.ID); err != nil {
				return err
			}
		}
		channel.Name = name
		_, err := tx.Exec(ctx, "UPDATE channels SET name = $1 WHERE id = $2", name, channel.ID)
		return nameTaken(err)
	})
}

// Join adds the person to a channel, unless they're already in it.
func (s *Service) Join(ctx context.Context, workspaceID, channelID, userID string) (Channel, error) {
	return s.change(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, channel *Channel) error {
		if channel.Archived {
			return ErrArchived
		}
		channel.Joined = true
		return join(ctx, tx, workspaceID, channel.ID, userID)
	})
}

// Leave takes the person out of a channel, if they're in it. The last one can't leave a private
// channel, because nobody could ever open it again.
func (s *Service) Leave(ctx context.Context, workspaceID, channelID, userID string) (Channel, error) {
	return s.change(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, channel *Channel) error {
		if channel.General {
			return ErrGeneral
		}
		channel.Joined, channel.Notify = false, NotifyMentions
		_, err := leave(ctx, tx, workspaceID, *channel, userID)
		return err
	})
}

// Archive makes a channel read-only.
func (s *Service) Archive(ctx context.Context, workspaceID, channelID, userID string) (Channel, error) {
	return s.change(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, channel *Channel) error {
		if channel.General {
			return ErrGeneral
		}
		channel.Archived = true
		if _, err := tx.Exec(ctx, "UPDATE channels SET archived_at = coalesce(archived_at, now()) WHERE id = $1", channel.ID); err != nil {
			return err
		}
		return unread.ChannelChanged(ctx, tx, workspaceID, channel.ID)
	})
}

// Restore brings an archived channel back, with the same people in it.
func (s *Service) Restore(ctx context.Context, workspaceID, channelID, userID string) (Channel, error) {
	return s.change(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, channel *Channel) error {
		channel.Archived = false
		if _, err := tx.Exec(ctx, "UPDATE channels SET archived_at = NULL WHERE id = $1", channel.ID); err != nil {
			return err
		}
		return unread.ChannelChanged(ctx, tx, workspaceID, channel.ID)
	})
}

// change runs edit, and records what changed.
func (s *Service) change(ctx context.Context, workspaceID, channelID, userID string, edit func(tx pgx.Tx, channel *Channel) error) (Channel, error) {
	var channel Channel
	err := s.withChannel(ctx, workspaceID, channelID, userID, func(tx pgx.Tx, before Channel) error {
		channel = before
		if err := edit(tx, &channel); err != nil || channel == before {
			return err
		}
		return record(ctx, tx, workspaceID, channel.ID)
	})
	if err != nil {
		return Channel{}, fmt.Errorf("change channel: %w", err)
	}
	return channel, nil
}

// withChannel finds a channel and locks it, so that two changes can't mix. For example, nobody
// can join in the middle of archiving. Then it runs do, and saves everything or nothing.
func (s *Service) withChannel(ctx context.Context, workspaceID, channelID, userID string, do func(tx pgx.Tx, channel Channel) error) error {
	return s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		channel, err := Find(ctx, tx, workspaceID, channelID, userID, change)
		if err != nil {
			return err
		}
		return do(tx, channel)
	})
}

func record(ctx context.Context, tx pgx.Tx, workspaceID, channelID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.ChannelsChanged, ChannelID: channelID})
	return err
}

// join adds the person, unless they're already in the channel. They read on from here.
func join(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID string) error {
	joined, err := tx.Exec(ctx, "INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
		workspaceID, channelID, userID)
	if err != nil || joined.RowsAffected() == 0 {
		return err
	}
	return unread.Start(ctx, tx, workspaceID, userID, channelID, "")
}

// Older channels keep their spelling. The unique index handles concurrent writes in NFC.
func checkPublicName(ctx context.Context, tx pgx.Tx, workspaceID, name string, except *string) error {
	var taken bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM channels WHERE workspace_id = $1 AND NOT private
		AND id IS DISTINCT FROM $3::uuid AND normalize(name, NFC) = $2
	)`, workspaceID, name, except).Scan(&taken)
	if err != nil {
		return err
	}
	if taken {
		return ErrNameTaken
	}
	return nil
}

// nameTaken recognises the database's refusal of a repeated name. It only looks at public channels,
// and at "general", which every workspace has. So it never tells anyone about a private channel.
func nameTaken(err error) error {
	var problem *pgconn.PgError
	if errors.As(err, &problem) && (problem.ConstraintName == "channels_public_name" || problem.ConstraintName == "channels_general_is_public") {
		return ErrNameTaken
	}
	return err
}

var allowedName = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_-]+$`) // letters and numbers of any language

// cleanName turns " #Web App" into "web-app".
func cleanName(name string) (string, error) {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "#"))
	name = strings.ReplaceAll(strings.ToLower(name), " ", "-")
	name = norm.NFC.String(name)
	if !allowedName.MatchString(name) || utf8.RuneCountInString(name) > 80 || !names.Visible(name) {
		return "", ErrInvalidName
	}
	return name, nil
}
