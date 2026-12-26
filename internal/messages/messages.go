// Package messages handles what people write in channels.
// The access check has already made sure that the person belongs to the workspace.
package messages

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/inbox"
	"workbench/internal/members"
	"workbench/internal/unread"
)

const (
	pageSize  = 50
	textLimit = 10_000 // characters
)

var (
	ErrInvalidText = errors.New("a message must have 1 to 10,000 characters, or files")
	ErrInvalidID   = errors.New("the message ID is not a UUID")
	ErrNotFound    = errors.New("no such message in this channel")
	ErrNotJoined   = errors.New("only people in the channel can write in it")
	// ErrChangedMeanwhile protects a text that the author changed elsewhere and doesn't see here.
	ErrChangedMeanwhile = errors.New("the text was changed in the meantime")
	ErrNotYours         = errors.New("someone else wrote this message")
	ErrIDTaken          = errors.New("another message has this ID")
	ErrIsReply          = errors.New("a reply can't have a thread of its own")
	ErrIsNotice         = errors.New("nobody can change a notice")
)

// Message is one message, with the name of the person who wrote it.
type Message struct {
	ID                   string
	Number               int64 // the order in the workspace
	AuthorID, AuthorName string
	Text                 string // may be empty if it has files
	SentAt               time.Time
	EditedAt             *time.Time // nil if it was never edited
	Deleted              bool       // the text is gone, but the message still has replies
	ThreadID             string     // the first message of its thread, empty if this isn't a reply
	AlsoInChannel        bool       // whether a reply was also sent to the channel
	ReplyCount           int
	LastReplyAt          *time.Time // nil if it has no replies
	Notice               bool       // Workbench wrote the line, and nobody can change it
	Reactions            []Reaction // in the order the emoji were first used
	Mentions             []Person   // the people and agents that the text mentions, for their names
	Files                []files.File
	Run                  *Run     // the agent's run that a notice is about, or that wrote this, or nil
	Asked                *Asked   // the agent that this message asks, or nil
	Answer               *Answer  // what an agent's answer is based on. Nil for every other message
	ByAgent              bool     // an agent wrote it. Then the author is the agent
	Unreached            []Person `db:"-"` // mentioned, but they can't see it. Only known after sending or editing
}

// Run is what a page needs to show whose line it is and to open the run. It isn't
// there if the ticket's project has a private channel of its own, because then people who see this
// thread may not see the ticket.
type Run struct {
	Number    int    `json:"number"` // 1 for the ticket's first run
	TicketID  string `json:"ticketId"`
	ProjectID string `json:"projectId"`
	AgentID   string `json:"agentId"`
	AgentName string `json:"agentName"`
	StarterID string `json:"starterId"` // these two can delete what the agent wrote
	OwnerID   string `json:"ownerId"`   // of the agent and its computer
}

// Page is a part of a channel's history, oldest first.
type Page struct {
	Messages []Message
	Earlier  bool // whether there are messages before these
}

// Service does the work. Create it with New.
type Service struct {
	db  *pgxpool.Pool
	log *events.Log
}

func New(db *pgxpool.Pool, log *events.Log) *Service { return &Service{db: db, log: log} }

// Every query for messages starts with this. A deleted message is only there while something is in its
// thread. Replies are counted here each time, because a stored number could become wrong. Lines that
// Workbench wrote are no replies, but the answer of an agent is one, although it is stored as a notice. The reactions and
// the names of mentioned people and the files come along in the same query, so a page of messages needs only one.
const selectMessages = `
	SELECT m.id::text, m.number, coalesce(m.agent_id, m.author_id)::text, coalesce(by.name, u.name), m.text, m.sent_at, m.edited_at,
		m.deleted_at IS NOT NULL, coalesce(m.thread_id::text, ''), m.also_in_channel, replies.count, replies.last, m.notice, reactions.list, mentions.list, attached.list,
		(SELECT json_build_object('number', r.number, 'ticketId', r.ticket_id, 'projectId', r.project_id, 'agentId', a.id, 'agentName', a.name, 'starterId', r.starter_id, 'ownerId', a.owner_id)
			FROM runs AS r JOIN agents AS a ON a.id = r.agent_id JOIN projects AS p ON p.id = r.project_id JOIN channels AS home ON home.id = p.home_channel_id
			WHERE r.id = m.run_id AND (home.id = m.channel_id OR NOT home.private)),` + askedAndAnswer + `, m.agent_id IS NOT NULL
	FROM messages AS m JOIN users AS u ON u.id = m.author_id LEFT JOIN agents AS by ON by.id = m.agent_id
	CROSS JOIN LATERAL (
		SELECT count(*) FILTER (WHERE written) AS count, max(r.sent_at) FILTER (WHERE written) AS last, count(*) > 0 AS something
		FROM messages AS r CROSS JOIN LATERAL (SELECT NOT r.notice OR r.answer_id IS NOT NULL AS written) AS kind
		WHERE r.workspace_id = m.workspace_id AND r.thread_id = m.id AND r.deleted_at IS NULL
	) AS replies
	CROSS JOIN LATERAL (
		SELECT coalesce(json_agg(json_build_object('emoji', emoji, 'people', people) ORDER BY first), '[]') AS list
		FROM (
			SELECT r.emoji, min(r.number) AS first, json_agg(json_build_object('id', p.id, 'name', p.name) ORDER BY r.number) AS people
			FROM reactions AS r JOIN users AS p ON p.id = r.user_id
			WHERE r.workspace_id = m.workspace_id AND r.message_id = m.id GROUP BY r.emoji
		) AS each_emoji
	) AS reactions` + joinMentions + `
	CROSS JOIN LATERAL (
		SELECT coalesce(json_agg(json_build_object('id', f.id, 'name', f.name, 'size', f.size, 'type', f.type, 'width', coalesce(f.width, 0), 'height', coalesce(f.height, 0)) ORDER BY f.place), '[]') AS list
		FROM files AS f WHERE f.workspace_id = m.workspace_id AND f.message_id = m.id AND f.removed_at IS NULL
	) AS attached
	WHERE m.workspace_id = $1 AND (m.deleted_at IS NULL OR replies.something)`

// oneMoment makes everything in a transaction read the database as it was at one moment. Otherwise a
// person could lose sight of a channel after the check, and still get a text written after that.
var oneMoment = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

// List returns the newest messages, or the ones just before a number. Zero means the newest.
func (s *Service) List(ctx context.Context, workspaceID, channelID, userID string, before int64) (Page, error) {
	var page Page
	err := pgx.BeginTxFunc(ctx, s.db, oneMoment, func(tx pgx.Tx) error {
		channel, err := channels.FindAny(ctx, tx, workspaceID, channelID, userID, channels.NoLock)
		if err != nil {
			return err
		}
		page, err = readPage(ctx, tx, "m.channel_id = $2 AND (m.thread_id IS NULL OR m.also_in_channel)", workspaceID, channel.ID, before)
		return err
	})
	if err != nil {
		return Page{}, fmt.Errorf("list messages: %w", err)
	}
	return page, nil
}

// readPage reads the newest messages of a place, or the ones just before a number. The place is a
// condition, in which $2 is the ID of a channel or a thread.
func readPage(ctx context.Context, tx pgx.Tx, place, workspaceID, placeID string, before int64) (Page, error) {
	if before == 0 {
		before = math.MaxInt64
	}
	// One more than a page, to learn whether there are earlier messages.
	rows, _ := tx.Query(ctx, selectMessages+" AND "+place+" AND m.number < $3 ORDER BY m.number DESC LIMIT $4", // CollectRows reports the error
		workspaceID, placeID, before, pageSize+1)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	if err != nil {
		return Page{}, err
	}
	page := Page{Messages: list}
	if len(page.Messages) > pageSize {
		page.Messages, page.Earlier = page.Messages[:pageSize], true
	}
	slices.Reverse(page.Messages)
	return page, nil
}

// errAlreadySaved stops a repeated send without saving anything.
var errAlreadySaved = errors.New("already saved")

// Send saves a new message. If the same person sends the same ID again, because the first
// answer got lost, they get the message that was already saved. The files must be unsent uploads of
// this person.
func (s *Service) Send(ctx context.Context, workspaceID, channelID, userID, messageID, text string, fileIDs ...string) (Message, error) {
	return s.save(ctx, workspaceID, channelID, userID, messageID, text, fileIDs, nil, nil)
}

// replyTo says that a new message is a reply.
type replyTo struct {
	firstID       string
	alsoInChannel bool
}

// save does the work of Send and SendReply. reply is nil for an ordinary message.
func (s *Service) save(ctx context.Context, workspaceID, channelID, userID, messageID, text string, fileIDs []string, reply *replyTo, also AlsoDo) (Message, error) {
	text, err := cleanText(text, len(fileIDs) > 0)
	if err != nil {
		return Message{}, err
	}
	var id pgtype.UUID
	if id.Scan(messageID) != nil {
		return Message{}, ErrInvalidID
	}
	var sent Message
	err = s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		channel, err := channels.FindAny(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen)
		if err != nil {
			return err
		}
		var first Message // stays empty if this isn't a reply
		if reply != nil {
			// Locked before the number is taken, like every message that changes. Otherwise a reply
			// and an edit of the first message could wait for each other forever.
			if first, err = findFirst(ctx, tx, workspaceID, channel.ID, reply.firstID, true); err != nil {
				return err
			}
		}
		if err := files.Lock(ctx, tx, workspaceID, userID, fileIDs); err != nil {
			return err
		}
		if also != nil {
			if err := also(ctx, tx, Unsent{ID: id.String(), ChannelID: channel.ID, Text: text}); err != nil {
				return err
			}
		}
		// From here on, other messages in this workspace wait until this one is saved.
		number, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.MessageSent, ChannelID: channel.ID, MessageID: id.String()})
		if err != nil {
			return err
		}
		var mine, deleted bool
		err = tx.QueryRow(ctx, `
			SELECT author_id = $3 AND channel_id = $4 AND coalesce(thread_id::text, '') = $5, deleted_at IS NOT NULL
			FROM messages WHERE workspace_id = $1 AND id = $2`, workspaceID, id, userID, channel.ID, first.ID).Scan(&mine, &deleted)
		switch {
		case err == nil && !mine:
			return ErrIDTaken
		case err == nil && deleted:
			return ErrNotFound
		case err == nil:
			sent, err = findSent(ctx, tx, workspaceID, channel.ID, id)
			return errors.Join(err, errAlreadySaved)
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if err := channel.Writable(); err != nil {
			return err
		}
		if !channel.Joined {
			return ErrNotJoined
		}
		err = insert(ctx, tx, workspaceID, newMessage{
			id: id.String(), channelID: channel.ID, authorID: userID, number: number, text: text,
			firstID: first.ID, alsoInChannel: reply != nil && reply.alsoInChannel,
		})
		if err != nil {
			return err
		}
		if err := files.Attach(ctx, tx, workspaceID, userID, id.String(), fileIDs); err != nil {
			return err
		}
		in, called := calling{workspaceID, channel.ID, id.String(), first.ID, userID, reply == nil || reply.alsoInChannel, channel.Direct}, readMentions(text)
		if reply != nil {
			if err := followAfterReply(ctx, tx, workspaceID, channel.ID, first, userID, number); err != nil {
				return err
			}
			if err := followIfDirect(ctx, tx, in, number); err != nil {
				return err
			}
		}
		if err := followIfMentioned(ctx, tx, in, called, number); err != nil {
			return err
		}
		err = unread.Changed(ctx, tx, workspaceID, unread.Message{
			AuthorID: userID, ChannelID: channel.ID, ThreadID: first.ID, InChannel: reply == nil || reply.alsoInChannel,
		})
		if err != nil {
			return err
		}
		if err := tellMentioned(ctx, tx, in, called); err != nil { // first, because each message tells a person once
			return err
		}
		if err := tellPlace(ctx, tx, in); err != nil {
			return err
		}
		if reply != nil {
			if err := tellFollowers(ctx, tx, in); err != nil {
				return err
			}
		}
		sent, err = findSent(ctx, tx, workspaceID, channel.ID, id)
		return err
	})
	if err != nil && !(errors.Is(err, errAlreadySaved) && sent.ID != "") {
		return Message{}, fmt.Errorf("send message: %w", err)
	}
	return sent, nil
}

// findSent finds a message for its writer, who also learns which mentioned people can't see it.
func findSent(ctx context.Context, tx pgx.Tx, workspaceID, channelID string, id pgtype.UUID) (Message, error) {
	message, err := find(ctx, tx, workspaceID, channelID, id)
	if err != nil {
		return Message{}, err
	}
	err = findUnreached(ctx, tx, workspaceID, channelID, &message)
	return message, err
}

// newMessage is a line that insert adds to the messages.
type newMessage struct {
	id, channelID, authorID string
	number                  int64
	text                    string
	firstID                 string // empty if it isn't a reply
	alsoInChannel, notice   bool
	quiet                   bool   // only for a notice
	runID                   string // of the agent's run that a notice is about, or that wrote this, or empty
	answerID                string // of the agent's answer that this is, or empty
	agentID                 string // who wrote it for the author, or empty
}

// insert saves a new message that already has its number. The first message of its thread must be locked.
func insert(ctx context.Context, tx pgx.Tx, workspaceID string, message newMessage) error {
	if message.firstID != "" {
		// Look again, because the last reply of a deleted first message may have gone while this
		// waited for its number. Nothing else can go now, so a finished thread never comes back.
		if _, err := findFirst(ctx, tx, workspaceID, message.channelID, message.firstID, false); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text, thread_id, also_in_channel, notice, quiet, run_id, answer_id, agent_id)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')::uuid, $8, $9, $10, NULLIF($11, '')::uuid, NULLIF($12, '')::uuid, NULLIF($13, '')::uuid)`,
		workspaceID, message.id, message.channelID, message.authorID, message.number, message.text, message.firstID, message.alsoInChannel, message.notice, message.quiet, message.runID, message.answerID, message.agentID)
	if err != nil || message.firstID == "" {
		return err
	}
	return recordCount(ctx, tx, workspaceID, message.channelID, message.firstID)
}

// Edit changes the text of the person's own message, whatever text it has now. Its files stay.
func (s *Service) Edit(ctx context.Context, workspaceID, channelID, messageID, userID, text string) (Message, error) {
	return s.EditFrom(ctx, workspaceID, channelID, messageID, userID, text, nil)
}

// EditFrom is Edit for someone who saw the text "from". They may have changed the message in another tab
// since then, and wouldn't know what they replace. Then it returns ErrChangedMeanwhile.
func (s *Service) EditFrom(ctx context.Context, workspaceID, channelID, messageID, userID, text string, from *string) (Message, error) {
	text, err := cleanText(text, true) // whether it has files is only known below
	if err != nil {
		return Message{}, err
	}
	return s.change(ctx, workspaceID, channelID, messageID, userID, func(tx pgx.Tx, person actor, message *Message) error {
		if message.AuthorID != userID {
			return ErrNotYours
		}
		if text == "" && len(message.Files) == 0 {
			return ErrInvalidText
		}
		if message.Text == text {
			return findUnreached(ctx, tx, workspaceID, channelID, message)
		}
		if from != nil && *from != message.Text {
			return ErrChangedMeanwhile
		}
		before, now := readMentions(message.Text), readMentions(text)
		in := calling{workspaceID, channelID, message.ID, message.ThreadID, userID, message.ThreadID == "" || message.AlsoInChannel, person.direct}
		var next int64 // whoever is called into an old thread doesn't have to catch up
		if err := tx.QueryRow(ctx, "SELECT last_number + 1 FROM workspaces WHERE id = $1", workspaceID).Scan(&next); err != nil {
			return err
		}
		if err := followIfMentioned(ctx, tx, in, now.since(before), next); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE messages SET text = $1, edited_at = now() WHERE workspace_id = $2 AND id = $3", text, workspaceID, message.ID); err != nil {
			return err
		}
		if _, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.MessageChanged, ChannelID: channelID, MessageID: message.ID}); err != nil {
			return err
		}
		// Only inbox items may be locked from here on.
		if err := unmention(ctx, tx, in, now); err != nil {
			return err
		}
		if err := tellMentioned(ctx, tx, in, now.since(before)); err != nil {
			return err
		}
		// Read again, because replies may have come or gone while this waited for its number.
		rows, _ := tx.Query(ctx, selectMessages+" AND m.id = $2", workspaceID, message.ID) // CollectExactlyOneRow reports the error
		var err error
		if *message, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Message]); err != nil {
			return err
		}
		return findUnreached(ctx, tx, workspaceID, channelID, message)
	})
}

// Delete removes a message, its text, its reactions and its files. People can delete their own, and owners any.
// An agent's answer belongs to the person who asked and to the agent's owner. What an agent wrote in a run
// can also be deleted by who started the run, and by the agent's owner.
func (s *Service) Delete(ctx context.Context, workspaceID, channelID, messageID, userID string) error {
	return s.withMessage(ctx, workspaceID, channelID, messageID, userID, func(tx pgx.Tx, person actor, message *Message) error {
		if message.Notice && message.Answer == nil {
			return ErrIsNotice
		}
		ofMyAgent := message.Answer != nil && message.Answer.OwnerID == userID
		behind := message.ByAgent && message.Run != nil && (message.Run.StarterID == userID || message.Run.OwnerID == userID)
		if message.AuthorID != userID && !ofMyAgent && !behind && person.role != members.Owner {
			return ErrNotYours
		}
		if _, err := tx.Exec(ctx, "UPDATE messages SET text = '', deleted_at = now() WHERE workspace_id = $1 AND id = $2", workspaceID, message.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM reactions WHERE workspace_id = $1 AND message_id = $2", workspaceID, message.ID); err != nil {
			return err
		}
		if err := files.Remove(ctx, tx, workspaceID, message.ID); err != nil {
			return err
		}
		if _, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.MessageDeleted, ChannelID: channelID, MessageID: message.ID}); err != nil {
			return err
		}
		// Only inbox items may be locked from here on.
		if err := inbox.EndMessage(ctx, tx, workspaceID, message.ID); err != nil {
			return err
		}
		author := message.AuthorID
		if message.Answer != nil {
			author = nobody
		}
		err := unread.Changed(ctx, tx, workspaceID, unread.Message{
			AuthorID: author, ChannelID: channelID, ThreadID: message.ThreadID, InChannel: message.ThreadID == "" || message.AlsoInChannel,
		})
		if err != nil {
			return err
		}
		if message.ThreadID == "" {
			return nil
		}
		return recordCount(ctx, tx, workspaceID, channelID, message.ThreadID)
	})
}

// recordCount tells open pages that a first message has one reply more or less.
func recordCount(ctx context.Context, tx pgx.Tx, workspaceID, channelID, firstID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.MessageChanged, ChannelID: channelID, MessageID: firstID})
	return err
}

// Find returns some messages of a workspace by ID. Deleted ones are missing from the result, unless they have replies.
// It doesn't check who may see them. The live connection does that itself, after reading them.
func (s *Service) Find(ctx context.Context, workspaceID string, messageIDs []string) (map[string]Message, error) {
	rows, _ := s.db.Query(ctx, selectMessages+" AND m.id = ANY($2::uuid[])", workspaceID, messageIDs) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	if err != nil {
		return nil, fmt.Errorf("find messages: %w", err)
	}
	found := map[string]Message{}
	for _, message := range list {
		found[message.ID] = message
	}
	return found, nil
}

// actor is what counts about the person who changes a message, as it is now.
type actor struct {
	role   members.Role
	joined bool // whether they are in the channel
	direct bool // whether it's a conversation
}

// change edits a message, which nobody can do to a notice. It returns the message after that.
func (s *Service) change(ctx context.Context, workspaceID, channelID, messageID, userID string, edit func(tx pgx.Tx, person actor, message *Message) error) (Message, error) {
	var changed Message
	err := s.withMessage(ctx, workspaceID, channelID, messageID, userID, func(tx pgx.Tx, person actor, message *Message) error {
		if message.Notice {
			return ErrIsNotice
		}
		err := edit(tx, person, message)
		changed = *message
		return err
	})
	if err != nil {
		return Message{}, err
	}
	return changed, nil
}

// withMessage finds a message and locks it, so that two changes can't mix. Then it runs do.
func (s *Service) withMessage(ctx context.Context, workspaceID, channelID, messageID, userID string, do func(tx pgx.Tx, person actor, message *Message) error) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		role, err := members.Lock(ctx, tx, workspaceID, userID)
		if err != nil {
			return err
		}
		channel, err := channels.FindAny(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen)
		if err != nil {
			return err
		}
		if err := channel.Writable(); err != nil {
			return err
		}
		id, err := readID(messageID)
		if err != nil {
			return err
		}
		if err := lockMessage(ctx, tx, workspaceID, channel.ID, id); err != nil {
			return err
		}
		message, err := find(ctx, tx, workspaceID, channel.ID, id)
		if err != nil {
			return err
		}
		if message.Deleted {
			return ErrNotFound // it's only still there because it has replies
		}
		return do(tx, actor{role, channel.Joined, channel.Direct}, &message)
	})
	if err != nil {
		return fmt.Errorf("change message: %w", err)
	}
	return nil
}

// lockMessage makes other changes to a message, and new replies to it, wait for this one. Whoever
// already has a number must not call it: an edit locks the message first and takes a number second,
// so the two could wait forever.
//
// Read the message after this, never in the same query. A query that waits for a lock still counts
// the replies from before it waited.
func lockMessage(ctx context.Context, tx pgx.Tx, workspaceID, channelID string, id pgtype.UUID) error {
	_, err := tx.Exec(ctx, "SELECT 1 FROM messages WHERE workspace_id = $1 AND channel_id = $2 AND id = $3 FOR UPDATE", workspaceID, channelID, id)
	return err
}

// find finds a message in a channel. A deleted one is only there while it has replies.
func find(ctx context.Context, tx pgx.Tx, workspaceID, channelID string, id pgtype.UUID) (Message, error) {
	rows, _ := tx.Query(ctx, selectMessages+" AND m.channel_id = $2 AND m.id = $3", workspaceID, channelID, id) // CollectExactlyOneRow reports the error
	message, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Message])
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	return message, err
}

func readID(messageID string) (id pgtype.UUID, err error) {
	if id.Scan(messageID) != nil {
		return id, ErrNotFound // it isn't even an ID
	}
	return id, nil
}

// cleanText removes empty lines around the text and spaces at its end.
// Spaces at the start stay, because pasted code may need them.
func cleanText(text string, mayBeEmpty bool) (string, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimLeft(strings.TrimRightFunc(text, unicode.IsSpace), "\n")
	if (text == "" && !mayBeEmpty) || strings.Contains(text, "\x00") || utf8.RuneCountInString(text) > textLimit {
		return "", ErrInvalidText
	}
	return text, nil
}
