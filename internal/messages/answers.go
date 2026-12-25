package messages

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/unread"
)

// This file is what the package answers needs: a new message can ask an agent, and its answer becomes a
// reply. Who may ask, and whether an answer may still be posted, is decided there.

// Asked is the agent that a message asks, and how far its answer is.
type Asked struct {
	AgentID   string `json:"agentId"`
	AgentName string `json:"agentName"`
	State     string `json:"state"`  // "waiting", "working", "answered" or "failed"
	Reason    string `json:"reason"` // why it failed, as a short code
}

// Answer is what a page shows with an agent's answer.
type Answer struct {
	AgentID   string   `json:"agentId"`
	AgentName string   `json:"agentName"`
	OwnerID   string   `json:"ownerId"` // of the agent. They can delete the answer
	Project   string   `json:"project"` // empty if people who see this channel may not see the project any more
	Branch    string   `json:"branch"`
	Commit    string   `json:"commit"`
	Seconds   int      `json:"seconds"`
	Cost      *float64 `json:"cost"` // in US$. Nil if nobody knows it
	Cut       bool     `json:"cut"`  // the end is missing
}

const askedAndAnswer = `
		(SELECT json_build_object('agentId', a.id, 'agentName', a.name, 'state', q.state, 'reason', q.reason)
			FROM agent_answers AS q JOIN agents AS a ON a.id = q.agent_id
			WHERE q.workspace_id = m.workspace_id AND q.question_id = m.id AND m.deleted_at IS NULL),
		(SELECT json_build_object('agentId', a.id, 'agentName', a.name, 'ownerId', a.owner_id,
				'project', CASE WHEN home.id = m.channel_id OR NOT home.private THEN p.name ELSE '' END, 'branch', q.branch, 'commit', q.commit_id,
				'seconds', extract(epoch FROM q.ended_at - q.taken_at)::int, 'cost', q.cost, 'cut', q.cut)
			FROM agent_answers AS q JOIN agents AS a ON a.id = q.agent_id JOIN projects AS p ON p.id = q.project_id JOIN channels AS home ON home.id = p.home_channel_id
			WHERE q.id = m.answer_id)`

// Unsent is a message that is about to be saved.
type Unsent struct{ ID, ChannelID, Text string }

// AlsoDo is a change that belongs to a new message. It runs after the person, the channel and the thread are
// locked, and before the workspace's counter. If it fails, the message isn't sent either. It also runs when the
// same message is sent again.
type AlsoDo func(ctx context.Context, tx pgx.Tx, message Unsent) error

// SendWith is Send with such a change.
func (s *Service) SendWith(ctx context.Context, workspaceID, channelID, userID, messageID, text string, also AlsoDo, fileIDs ...string) (Message, error) {
	return s.save(ctx, workspaceID, channelID, userID, messageID, text, fileIDs, nil, also)
}

// SendReplyWith is SendReply with such a change.
func (s *Service) SendReplyWith(ctx context.Context, workspaceID, channelID, userID, firstID, messageID, text string, alsoInChannel bool, also AlsoDo, fileIDs ...string) (Message, error) {
	return s.save(ctx, workspaceID, channelID, userID, messageID, text, fileIDs, &replyTo{firstID, alsoInChannel}, also)
}

// nobody stands for the author where an answer must also be news for the person who asked.
const nobody = "00000000-0000-0000-0000-000000000000"

// LockQuestion locks a message that asks an agent, and the first message of its thread. Nobody can delete it
// until the step ends. It returns ErrNotFound if it's deleted. The caller has locked the channel and has no number yet.
func LockQuestion(ctx context.Context, tx pgx.Tx, workspaceID, channelID, questionID string) (Place, error) {
	id, err := readID(questionID)
	if err != nil {
		return Place{}, err
	}
	question, err := find(ctx, tx, workspaceID, channelID, id)
	if err != nil {
		return Place{}, err
	}
	firstID := question.ThreadID
	if firstID == "" {
		firstID = question.ID
	}
	place, err := LockThread(ctx, tx, workspaceID, channelID, firstID)
	if err != nil {
		return Place{}, err
	}
	if err := lockMessage(ctx, tx, workspaceID, channelID, id); err != nil {
		return Place{}, err
	}
	if question, err = find(ctx, tx, workspaceID, channelID, id); err == nil && question.Deleted {
		err = ErrNotFound
	}
	return place, err
}

// PostAnswer posts what an agent answered as a reply, and tells the person who asked. It's news for everyone
// who follows the thread, but it calls nobody: names in it are only words. It takes the workspace's counter
// and then inbox items, so call it as the last step.
func (p Place) PostAnswer(ctx context.Context, answerID, askerID, text string) error {
	text, err := cleanText(WithNames(text, nil), false)
	if err != nil {
		return err
	}
	var id string
	if err := p.tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		return err
	}
	number, err := events.Record(ctx, p.tx, p.workspaceID, events.Event{Kind: events.MessageSent, ChannelID: p.channelID, MessageID: id})
	if err != nil {
		return err
	}
	err = insert(ctx, p.tx, p.workspaceID, newMessage{id: id, channelID: p.channelID, authorID: askerID, number: number, text: text, firstID: p.firstID, notice: true, answerID: answerID})
	if err != nil {
		return fmt.Errorf("post an answer: %w", err)
	}
	// Whoever asked follows the thread from here on, unless they stopped before.
	added, err := p.tx.Exec(ctx, "INSERT INTO thread_followers (workspace_id, thread_id, user_id, following) VALUES ($1, $2, $3, true) ON CONFLICT DO NOTHING", p.workspaceID, p.firstID, askerID)
	if err != nil {
		return err
	}
	if added.RowsAffected() > 0 {
		if err := unread.StartAt(ctx, p.tx, p.workspaceID, askerID, p.channelID, p.firstID, number); err != nil {
			return err
		}
	}
	if err := unread.Changed(ctx, p.tx, p.workspaceID, unread.Message{AuthorID: nobody, ChannelID: p.channelID, ThreadID: p.firstID}); err != nil {
		return err
	}
	return inbox.Add(ctx, p.tx, p.workspaceID, inbox.News{Kind: inbox.Reply, People: []string{askerID}, ChannelID: p.channelID, MessageID: id})
}

// Said is a line of a thread as an agent gets it, with names instead of IDs.
type Said struct {
	Author string
	SentAt time.Time
	Text   string
}

// ReadForAnswer returns the thread up to a question, oldest first, and how many older messages didn't fit. The
// agents' earlier answers are in it, but no other notices. The question itself is always there, as the last one.
// The caller has checked who may see the channel.
func ReadForAnswer(ctx context.Context, tx pgx.Tx, workspaceID, channelID, questionID string, room int) (lines []Said, leftOut int, err error) {
	rows, _ := tx.Query(ctx, `
		SELECT coalesce(a.name || ' (agent)', u.name), m.sent_at, m.text, mentions.list
		FROM messages AS q JOIN messages AS m ON m.workspace_id = q.workspace_id AND m.channel_id = q.channel_id
			AND (m.id = coalesce(q.thread_id, q.id) OR m.thread_id = coalesce(q.thread_id, q.id))
		JOIN users AS u ON u.id = m.author_id
		LEFT JOIN agent_answers AS x ON x.id = m.answer_id LEFT JOIN agents AS a ON a.id = coalesce(m.agent_id, x.agent_id)`+joinMentions+`
		WHERE q.workspace_id = $1 AND q.channel_id = $2 AND q.id = $3 AND m.number <= q.number AND m.deleted_at IS NULL AND (NOT m.notice OR m.answer_id IS NOT NULL)
		ORDER BY m.number DESC`, workspaceID, channelID, questionID)
	defer rows.Close()
	for full := false; rows.Next(); {
		var line Said
		var people []Person
		if err := rows.Scan(&line.Author, &line.SentAt, &line.Text, &people); err != nil {
			return nil, 0, err
		}
		line.Text = strings.TrimSpace(WithNames(line.Text, people))
		room -= utf8.RuneCountInString(line.Text)
		if full = full || room < 0 && len(lines) > 0; full {
			leftOut++
			continue
		}
		lines = append(lines, line)
	}
	slices.Reverse(lines)
	return lines, leftOut, rows.Err()
}
