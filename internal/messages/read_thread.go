package messages

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
)

// This file gives package ai the text of a thread, or of the newest messages in a channel. Nothing here
// asks an AI service.

// ThreadText is what people wrote in a thread, or in a channel since some message, as one person may
// read it now. In a channel there is no first message, so Replies counts all of them.
type ThreadText struct {
	Public   bool         // whether everyone in the workspace can see its channel
	Replies  int          // all replies that people wrote, also those that didn't fit
	Messages []ThreadLine // the first message, then the newest replies that fit, oldest first
}

type ThreadLine struct {
	ID, AuthorID, AuthorName string
	Text                     string // as it is now, without earlier versions. May be empty if it has files
	Number                   int64
	SentAt                   time.Time
	Reply                    bool     // to a first message. A channel can show replies too
	Mentions                 []Person // who the text mentions
	Files                    []string // only their names
}

// WithNames returns the text with names instead of the IDs of mentioned people.
func (l ThreadLine) WithNames() string { return WithNames(l.Text, l.Mentions) }

// ReadThread reads a thread, if the person can see its channel. As everywhere here, the caller has
// already made sure that they belong to the workspace. Deleted messages are left out. So
// are notices: Workbench wrote them, but a person is stored as their author, and nobody may take
// them for that person's words. The errors are those of Replies.
//
// fits is called for the first message, then for each reply from the newest back. The first one that
// doesn't fit ends it.
//
// It takes no lock and reads several times. For a thread as it was at one moment, the caller's
// transaction must be RepeatableRead, or have found the channel with channels.KeepOpen before. With
// KeepOpen, nobody can send, edit or delete in the channel or make it private until the transaction
// ends. This function can't check that.
func ReadThread(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID, firstID string, fits func(ThreadLine) bool) (ThreadText, error) {
	channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.NoLock)
	if err != nil {
		return ThreadText{}, err
	}
	first, err := findFirst(ctx, tx, workspaceID, channel.ID, firstID, false)
	if err != nil {
		return ThreadText{}, err
	}
	thread := ThreadText{Public: !channel.Private}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM messages WHERE workspace_id = $1 AND thread_id = $2 AND deleted_at IS NULL AND NOT notice",
		workspaceID, first.ID).Scan(&thread.Replies); err != nil {
		return ThreadText{}, err
	}
	if !first.Deleted && !first.Notice {
		line := ThreadLine{ID: first.ID, AuthorID: first.AuthorID, AuthorName: first.AuthorName, Text: first.Text, Number: first.Number, SentAt: first.SentAt, Mentions: first.Mentions}
		for _, file := range first.Files {
			line.Files = append(line.Files, file.Name)
		}
		if !fits(line) {
			return thread, nil
		}
		thread.Messages = append(thread.Messages, line)
	}
	replies, err := newestLines(ctx, tx, "m.workspace_id = $1 AND m.thread_id = $2", workspaceID, first.ID, 0, fits)
	if err != nil {
		return ThreadText{}, err
	}
	slices.Reverse(replies)
	thread.Messages = append(thread.Messages, replies...)
	return thread, nil
}

// inChannel is what a channel shows: no replies, except those that were also sent there. The index
// messages_in_channel has the same condition.
const inChannel = "m.workspace_id = $1 AND m.channel_id = $2 AND (m.thread_id IS NULL OR m.also_in_channel)"

// ReadChannel is ReadThread for what a channel shows after the message with a number, such as the last one
// that the person has read. They may choose any number, because they can read the whole channel anyway.
func ReadChannel(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID string, after int64, fits func(ThreadLine) bool) (ThreadText, error) {
	channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.NoLock)
	if err != nil {
		return ThreadText{}, err
	}
	text := ThreadText{Public: !channel.Private}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM messages AS m WHERE "+inChannel+" AND m.number > $3 AND m.deleted_at IS NULL AND NOT m.notice",
		workspaceID, channel.ID, after).Scan(&text.Replies); err != nil {
		return ThreadText{}, err
	}
	text.Messages, err = newestLines(ctx, tx, inChannel, workspaceID, channel.ID, after, fits)
	slices.Reverse(text.Messages)
	return text, err
}

// newestLines returns the messages after a number that fit, newest first. "where" says of which thread
// or channel. It reads 100 at a time, because of a very long one only the end fits.
func newestLines(ctx context.Context, tx pgx.Tx, where, workspaceID, placeID string, after int64, fits func(ThreadLine) bool) (replies []ThreadLine, err error) {
	const atOnce = 100
	for before := int64(0); ; {
		rows, _ := tx.Query(ctx, `
			SELECT m.id::text, coalesce(m.agent_id, m.author_id)::text, coalesce(by.name, u.name), m.text, m.number, m.sent_at, m.thread_id IS NOT NULL, mentions.list,
				ARRAY(SELECT f.name FROM files AS f WHERE f.workspace_id = m.workspace_id AND f.message_id = m.id AND f.removed_at IS NULL ORDER BY f.place)
			FROM messages AS m JOIN users AS u ON u.id = m.author_id LEFT JOIN agents AS by ON by.id = m.agent_id`+joinMentions+`
			WHERE `+where+` AND m.number > $5 AND m.deleted_at IS NULL AND NOT m.notice AND ($3::bigint = 0 OR m.number < $3)
			ORDER BY m.number DESC LIMIT $4`, workspaceID, placeID, before, atOnce, after) // CollectRows reports the error
		some, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ThreadLine])
		if err != nil {
			return nil, err
		}
		for _, reply := range some {
			if !fits(reply) {
				return replies, nil
			}
			replies = append(replies, reply)
		}
		if len(some) < atOnce {
			return replies, nil
		}
		before = some[len(some)-1].Number
	}
}

// Changes says what happened in a thread or channel since ReadThread or ReadChannel returned some of its messages.
type Changes struct {
	Gone   bool // one of them was deleted
	Edited bool // one of them has another text
	Newer  bool // people wrote newer ones
}

// CompareThread looks again at messages that ReadThread returned earlier. It doesn't check who may
// see the thread.
func CompareThread(ctx context.Context, tx pgx.Tx, workspaceID, firstID string, read []ThreadLine) (Changes, error) {
	return compare(ctx, tx, "m.workspace_id = $1 AND m.thread_id = $2", workspaceID, firstID, read)
}

// CompareChannel is the same for ReadChannel.
func CompareChannel(ctx context.Context, tx pgx.Tx, workspaceID, channelID string, read []ThreadLine) (Changes, error) {
	return compare(ctx, tx, inChannel, workspaceID, channelID, read)
}

func compare(ctx context.Context, tx pgx.Tx, where, workspaceID, placeID string, read []ThreadLine) (now Changes, err error) {
	ids, texts, newest := make([]string, len(read)), make([]string, len(read)), int64(0)
	for i, line := range read {
		ids[i], texts[i] = line.ID, line.Text
		newest = max(newest, line.Number)
	}
	err = tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE m.id IS NULL) > 0,
			coalesce(bool_or(m.text <> old.text), false),
			EXISTS (
				SELECT 1 FROM messages AS m WHERE `+where+` AND m.deleted_at IS NULL AND NOT m.notice AND m.number > $3)
		FROM unnest($4::uuid[], $5::text[]) AS old (id, text)
		LEFT JOIN messages AS m ON m.workspace_id = $1 AND m.id = old.id AND m.deleted_at IS NULL`,
		workspaceID, placeID, newest, ids, texts).Scan(&now.Gone, &now.Edited, &now.Newer)
	return now, err
}
