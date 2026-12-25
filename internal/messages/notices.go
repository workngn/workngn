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

// Place is where a notice goes: a channel, or a thread in it. It only works inside the
// transaction that locked it.
type Place struct {
	tx                             pgx.Tx
	workspaceID, channelID, userID string
	firstID                        string // empty for a notice that starts a thread

	// FirstDeleted says that the thread is still there, but the text of its first message is gone.
	FirstDeleted bool
}

// LockPlace is the first of two steps to post a notice, a line such as "Sam created APP-12", as
// part of another team's change. userID is the person it is about, the same one that you gave to
// members.Lock. Someone who isn't a member any more gets members.ErrNotFound. They must be able to
// see the channel, but don't have to be in it. firstID is the first message of a thread, or empty to
// start a new one. Until the change is saved, the channel can't be archived. It refuses a
// conversation with channels.ErrDirect.
//
// Call it after members.Lock and before you lock anything of your own. Then call PostNotice.
func LockPlace(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID, firstID string) (Place, error) {
	if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil { // costs nothing if you already hold it
		return Place{}, err
	}
	channel, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen)
	if err == nil && channel.Archived {
		err = channels.ErrArchived
	}
	if err != nil {
		return Place{}, fmt.Errorf("lock place for a notice: %w", err)
	}
	deleted := false
	if firstID != "" {
		first, err := findFirst(ctx, tx, workspaceID, channel.ID, firstID, true)
		if err != nil {
			return Place{}, fmt.Errorf("lock place for a notice: %w", err)
		}
		firstID, deleted = first.ID, first.Deleted
	}
	return Place{tx, workspaceID, channel.ID, userID, firstID, deleted}, nil
}

// LockHidden is like LockPlace for a change by an owner that reaches channels which the owner may not
// see. So never tell the owner about the result, not even how many there are. Archived channels are left
// out, because nobody can write there.
//
// Unlike LockPlace, call it after your own locks: this lock only keeps out whoever archives or renames
// the channel, and they never wait for anything but the workspace's counter.
func LockHidden(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID string) (place Place, open bool, err error) {
	var archived bool
	err = tx.QueryRow(ctx, "SELECT archived_at IS NOT NULL FROM channels WHERE workspace_id = $1 AND id = $2 FOR KEY SHARE", workspaceID, channelID).Scan(&archived)
	if err != nil {
		return Place{}, false, fmt.Errorf("lock hidden channel for a notice: %w", err)
	}
	return Place{tx: tx, workspaceID: workspaceID, channelID: channelID, userID: userID}, !archived, nil
}

// PostNotice posts a notice and returns its ID. The text is the whole line, with the person's name.
//
// If it returns an error, your change must fail too, so return that error. The update for open
// pages may already be recorded, and saving it alone would announce a message that doesn't exist.
//
// It takes the workspace's counter, so call it after every lock of your own. Your change must run
// inside events.Log.Save, which tells the open pages. Anywhere else, this fails.
func (p Place) PostNotice(ctx context.Context, text string) (id string, err error) {
	return p.PostNews(ctx, text, "")
}

// PostNews is PostNotice for a line about what an agent did in a run.
func (p Place) PostNews(ctx context.Context, text, runID string) (id string, err error) {
	id, err = p.post(ctx, text, runID, false)
	if err != nil {
		return "", err
	}
	err = unread.Changed(ctx, p.tx, p.workspaceID, unread.Message{
		AuthorID: p.userID, ChannelID: p.channelID, ThreadID: p.firstID, InChannel: p.firstID == "",
	})
	if err != nil {
		return "", fmt.Errorf("post notice: %w", err)
	}
	return id, nil
}

// PostQuietNotice is for a line that is nobody's news, such as "Bo joined". It never counts as
// unread. Everything else is as with PostNotice, but your change may also run outside events.Log.Save
// if you call Announce after saving.
func (p Place) PostQuietNotice(ctx context.Context, text string) error {
	_, err := p.post(ctx, text, "", true)
	return err
}

// LockThread is like LockPlace for a line about an agent's run. Nobody is behind it, so it asks for no
// rights, and it also works after the person who started the run has left. The caller has locked the
// channel and knows that it isn't archived. Then call PostRun.
func LockThread(ctx context.Context, tx pgx.Tx, workspaceID, channelID, firstID string) (Place, error) {
	first, err := findFirst(ctx, tx, workspaceID, channelID, firstID, true)
	if err != nil {
		return Place{}, fmt.Errorf("lock thread for a notice: %w", err)
	}
	return Place{tx: tx, workspaceID: workspaceID, channelID: channelID, firstID: first.ID, FirstDeleted: first.Deleted}, nil
}

// PostRun posts a notice about an agent's run, such as "Claude started on APP-12". A quiet one never
// counts as unread. It counts for everyone else who follows the thread, but not for the starter, whom the
// caller tells in the inbox. Everything else is as with PostNotice.
func (p Place) PostRun(ctx context.Context, runID, starterID, text string, quiet bool) error {
	p.userID = starterID
	var err error
	if quiet {
		_, err = p.post(ctx, text, runID, true)
	} else {
		_, err = p.PostNews(ctx, text, runID)
	}
	return err
}

// PostComment posts what an agent wrote in a thread, and returns its ID. Everyone who follows the thread sees that
// there is something new, also the starter. A name in it calls nobody. Everything else is as with PostNotice.
func (p Place) PostComment(ctx context.Context, runID, starterID, agentID, text string) (id string, err error) {
	if text, err = NamesIn(ctx, p.tx, p.workspaceID, text); err != nil {
		return "", fmt.Errorf("post comment: %w", err)
	}
	id, err = p.save(ctx, newMessage{authorID: starterID, text: text, runID: runID, agentID: agentID})
	if err != nil {
		return "", err
	}
	err = unread.Changed(ctx, p.tx, p.workspaceID, unread.Message{AuthorID: agentID, ChannelID: p.channelID, ThreadID: p.firstID, InChannel: p.firstID == ""})
	if err != nil {
		return "", fmt.Errorf("post comment: %w", err)
	}
	return id, nil
}

func (p Place) post(ctx context.Context, text, runID string, quiet bool) (id string, err error) {
	return p.save(ctx, newMessage{authorID: p.userID, text: text, notice: true, quiet: quiet, runID: runID})
}

// save gives the message its ID, its number and its place.
func (p Place) save(ctx context.Context, message newMessage) (id string, err error) {
	if message.text, err = cleanText(message.text, false); err != nil {
		return "", err
	}
	if err := p.tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		return "", fmt.Errorf("post notice: %w", err)
	}
	number, err := events.Record(ctx, p.tx, p.workspaceID, events.Event{Kind: events.MessageSent, ChannelID: p.channelID, MessageID: id})
	if err != nil {
		return "", err
	}
	message.id, message.number, message.channelID, message.firstID = id, number, p.channelID, p.firstID
	if err = insert(ctx, p.tx, p.workspaceID, message); err != nil {
		return "", fmt.Errorf("post notice: %w", err)
	}
	return id, nil
}
