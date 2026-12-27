// Package inbox keeps what somebody needs to know: they were mentioned, someone replied to them, a
// ticket is theirs now. Only the person themselves sees it, so it's part of their own state.
//
// An item about something in a channel is only there while the person can see the channel.
// Everything that takes the channel away calls LoseChannel, and reading asks the rule again.
//
// Items are locked last of all, even after the workspace's counter:
//   - A change to other people's items takes the counter first. So only one at a time can hold any,
//     and it never waits for something that others hold while they wait for the counter.
//   - People change their own items without the counter, and lock nothing afterwards.
//   - Whoever locks several items of one person does it in the order of their IDs.
package inbox

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
)

// The kinds of this team. Every message tells a person at most once, as one of these.
const (
	Mention = "mention"
	Reply   = "reply"   // in a thread that the person follows
	Direct  = "direct"  // in a conversation
	Message = "message" // in a channel of which the person wants to hear everything
)

// TicketFinished tells the creator that someone finished or cancelled their ticket.
const TicketFinished = "ticket_finished"

// AINeedsOwner tells the owners of a workspace that an AI service doesn't work until one of them repairs it. Its
// About is the service's ID.
const AINeedsOwner = "ai_needs_owner"

// ToolNeedsOwner tells the owners of a workspace that a connected tool doesn't work until one of them does
// something. Its About is the tool's ID.
const ToolNeedsOwner = "tool_needs_owner"

const textLimit = 500 // characters

// News is something to tell some people.
type News struct {
	Done      bool     // a record of a decision that needs no attention
	Kind      string   // a word of your own, such as "ticket_assigned"
	People    []string // their IDs
	By        string   // whoever did it isn't told. Empty if nobody did
	ChannelID string   // only people who can see this channel are told. Empty if it's about none
	OtherID   string   // a second channel that they must see too, such as the one with a ticket's thread
	MessageID string   // the message to open in that channel, or empty
	About     string   // what your own page needs to open it, such as a ticket's ID, or empty
	Text      string   // the line to show, such as "Sam assigned APP-12 to you"
}

// Item is something in a person's inbox.
type Item struct {
	ID, Kind, ChannelID, MessageID, About, Text string
	CreatedAt                                   time.Time

	// The direct messages of a conversation are one item in the list, and so are the mentions and replies
	// of a thread: the newest one stands for all that are open. Every other item stands for itself.
	Count    int
	OldestID string
	Mentions int    // how many of them are mentions
	ThreadID string // the thread of a reply, for the current ticket title
	FirstID  string // the oldest message among them that the person hasn't read, or the oldest one of all

	// The newest mention among them, because the item itself can be a reply that came later. Empty without one.
	MentionID, MentionMessageID string
}

// Add puts news into the inbox of each of the people, and tells their open pages. It leaves out
// everyone who doesn't belong to the workspace or can't see the channel. Calling it twice adds two
// items, except for the kinds of a message.
//
// Call it inside events.Log.Save, as the last step. It takes the workspace's counter, so nothing but
// items may be locked after it. If there is a channel, lock it before, as LockPlace in messages or Find
// with KeepOpen in channels do. Otherwise someone could lose the channel at the same moment and keep the item.
//
// The people need no lock. If one of them is being removed, either the removal has the counter first
// and they are left out here, or it comes later and ends this item too.
func Add(ctx context.Context, tx pgx.Tx, workspaceID string, news News) error {
	ofMessage := news.Kind == Mention || news.Kind == Reply || news.Kind == Direct || news.Kind == Message
	if news.Kind == "" || (news.Text == "") != ofMessage || utf8.RuneCountInString(news.Text) > textLimit {
		return errors.New("add to inbox: it needs a kind, and a text of 1 to 500 characters")
	}
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	// A message that mentions someone later becomes a mention, and is new again.
	rows, _ := tx.Query(ctx, `
		INSERT INTO inbox_items (workspace_id, user_id, kind, channel_id, message_id, about, text, other_channel_id, done_at)
		SELECT m.workspace_id, m.user_id, $2, NULLIF($5, '')::uuid, NULLIF($6, '')::uuid, $7, $8, NULLIF($9, '')::uuid, CASE WHEN $10 THEN now() END FROM members AS m
		WHERE m.workspace_id = $1 AND m.user_id = ANY($3::uuid[]) AND m.removed_at IS NULL
			AND m.user_id IS DISTINCT FROM NULLIF($4, '')::uuid
			AND ($5 = '' OR NULLIF($5, '')::uuid IN (SELECT channel_id FROM visible_channels($1, m.user_id)))
			AND ($9 = '' OR NULLIF($9, '')::uuid IN (SELECT channel_id FROM visible_channels($1, m.user_id)))
		ON CONFLICT (workspace_id, message_id, user_id) WHERE kind IN ('mention', 'reply', 'direct', 'message')
			DO UPDATE SET id = uuidv7(), kind = excluded.kind, created_at = now(), done_at = NULL
			WHERE inbox_items.kind <> 'mention' AND excluded.kind = 'mention'
		RETURNING user_id::text`,
		workspaceID, news.Kind, news.People, news.By, news.ChannelID, news.MessageID, news.About, news.Text, news.OtherID, news.Done) // CollectRows reports the error
	return tell(tx, "add to inbox", rows)
}

// Unmention is for an edited message that still mentions only these people. For the others, their
// item ends. It may still be news for them in another way: as a direct message, as a message of a
// channel of which they want to hear everything, or as a reply in a thread that they follow. For the
// first two, shown says that the channel or conversation shows the message, not only a thread.
// Items that are done stay as they are. So if the mention comes back, it isn't new again.
// Like Add, it takes the workspace's counter.
func Unmention(ctx context.Context, tx pgx.Tx, workspaceID, messageID, threadID string, shown, direct bool, still []string) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `
		WITH wrong AS (
			SELECT id, CASE
				WHEN $5 AND $6 THEN 'direct'
				WHEN $5 AND EXISTS (
					SELECT 1 FROM channel_members AS c WHERE c.channel_id = i.channel_id AND c.user_id = i.user_id AND c.notify = 'all'
				) THEN 'message'
				WHEN EXISTS (
					SELECT 1 FROM thread_followers AS f
					WHERE f.workspace_id = $1 AND f.thread_id = NULLIF($3, '')::uuid AND f.user_id = i.user_id AND f.following
				) THEN 'reply'
			END AS becomes
			FROM inbox_items AS i
			WHERE workspace_id = $1 AND message_id = $2 AND kind = 'mention' AND user_id <> ALL($4::uuid[]) AND done_at IS NULL
			ORDER BY id FOR UPDATE
		), gone AS (
			DELETE FROM inbox_items AS i USING wrong WHERE i.id = wrong.id AND becomes IS NULL RETURNING i.user_id
		), changed AS (
			UPDATE inbox_items AS i SET kind = becomes FROM wrong WHERE i.id = wrong.id AND becomes IS NOT NULL RETURNING i.user_id
		)
		SELECT user_id::text FROM gone UNION ALL SELECT user_id::text FROM changed`,
		workspaceID, messageID, threadID, still, shown, direct) // CollectRows reports the error
	return tell(tx, "end mentions", rows)
}

// AddForOwners tells every owner of the workspace about a thing that waits for one of them. Whoever was told
// already isn't told again until EndForAll, also if they marked it as done. So it doesn't matter how often, or how
// many at the same moment, notice the same thing. Like Add, it takes the workspace's counter first, and only then
// looks who is an owner and who was told. LoseOwner is the other half: together, only owners have such an item.
func AddForOwners(ctx context.Context, tx pgx.Tx, workspaceID, kind, about, text string) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `
		SELECT user_id::text FROM members AS m WHERE workspace_id = $1 AND role = 'owner' AND removed_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM inbox_items AS i WHERE i.workspace_id = $1 AND i.user_id = m.user_id AND i.kind = $2 AND i.about = $3)`,
		workspaceID, kind, about) // CollectRows reports the error
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("look for the owners to tell: %w", err)
	}
	return Add(ctx, tx, workspaceID, News{Kind: kind, People: people, About: about, Text: text})
}

// The next seven take the workspace's counter too, so call them after every other lock.

// EndMessage ends what a deleted message told people: mentions, replies and messages. Other kinds stay.
func EndMessage(ctx context.Context, tx pgx.Tx, workspaceID, messageID string) error {
	return end(ctx, tx, workspaceID, "message_id = $2 AND kind IN ('mention', 'reply', 'direct', 'message')", messageID)
}

// EndAbout ends what a person was told about one thing, such as a ticket that isn't theirs any more.
// The done items go too, so nobody can take back one that is no longer true.
func EndAbout(ctx context.Context, tx pgx.Tx, workspaceID, kind, about, personID string) error {
	return end(ctx, tx, workspaceID, "kind = $2 AND about = $3 AND user_id = $4", kind, about, personID)
}

// EndForAll does that for everybody.
func EndForAll(ctx context.Context, tx pgx.Tx, workspaceID, kind, about string) error {
	return end(ctx, tx, workspaceID, "kind = $2 AND about = $3", kind, about)
}

// LoseOwner ends what only owners are told, for somebody who isn't one any more. Call it after that change.
func LoseOwner(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	return end(ctx, tx, workspaceID, "kind = ANY($2) AND user_id = $3", []string{AINeedsOwner, ToolNeedsOwner}, personID)
}

// GainOwner tells a new owner what the other owners were told and nobody has repaired yet. Otherwise it would be
// lost when they leave. Whatever is repaired has no items any more, see EndForAll.
func GainOwner(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `
		SELECT DISTINCT ON (kind, about) kind, about, text FROM inbox_items AS i
		WHERE workspace_id = $1 AND kind = ANY($2)
			AND NOT EXISTS (SELECT 1 FROM inbox_items AS o WHERE o.workspace_id = $1 AND o.user_id = $3 AND o.kind = i.kind AND o.about = i.about)
		ORDER BY kind, about, id DESC`, workspaceID, []string{AINeedsOwner, ToolNeedsOwner}, personID) // CollectRows reports the error
	open, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (news News, err error) {
		news.People = []string{personID}
		return news, row.Scan(&news.Kind, &news.About, &news.Text)
	})
	if err != nil {
		return fmt.Errorf("look for what waits for an owner: %w", err)
	}
	for _, news := range open {
		if err := Add(ctx, tx, workspaceID, news); err != nil {
			return err
		}
	}
	return nil
}

// Settle marks what a person was told about one thing as done, because they have just decided about it
// themselves, or because it doesn't wait for them any more. about is the start of what the items are about, such as a ticket for all of its runs.
func Settle(ctx context.Context, tx pgx.Tx, workspaceID, kind, about, personID string) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	return finish(ctx, tx, "i.kind = $3 AND starts_with(i.about, $4)", workspaceID, personID, kind, about)
}

// SettleForAll marks the notices about a decision as done for everyone who got one.
func SettleForAll(ctx context.Context, tx pgx.Tx, workspaceID, kind, about string) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	return finishMatching(ctx, tx, "i.kind = $2 AND starts_with(i.about, $3)", workspaceID, kind, about)
}

// Resolve keeps an existing notice in Done items with the outcome in place of the request.
// The original audience and channel restrictions stay with it.
func Resolve(ctx context.Context, tx pgx.Tx, workspaceID, kind, about, resolvedKind, text string) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `
		UPDATE inbox_items SET kind = $4, text = $5, done_at = now()
		WHERE workspace_id = $1 AND kind = $2 AND about = $3
		RETURNING user_id::text`, workspaceID, kind, about, resolvedKind, text)
	return tell(tx, "resolve inbox item", rows)
}

// LoseChannel ends every item about a channel for whoever can't see it any more. Call it after the
// change that hides it. With an empty personID, it looks at everyone.
func LoseChannel(ctx context.Context, tx pgx.Tx, workspaceID, channelID, personID string) error {
	return end(ctx, tx, workspaceID, `$2 IN (channel_id, other_channel_id) AND ($3 = '' OR user_id = NULLIF($3, '')::uuid)
		AND $2 NOT IN (SELECT v.channel_id FROM visible_channels($1, user_id) AS v)`, channelID, personID)
}

// EndAll ends every item of someone who is removed from the workspace, also those that someone else
// has just added.
func EndAll(ctx context.Context, tx pgx.Tx, workspaceID, personID string) error {
	return end(ctx, tx, workspaceID, "user_id = $2", personID)
}

// end deletes the items that fit a condition, in which $1 is the workspace and the values follow.
func end(ctx context.Context, tx pgx.Tx, workspaceID, condition string, values ...any) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `
		WITH ended AS (SELECT id FROM inbox_items WHERE workspace_id = $1 AND `+condition+` ORDER BY id FOR UPDATE)
		DELETE FROM inbox_items AS i USING ended WHERE i.id = ended.id RETURNING i.user_id::text`, append([]any{workspaceID}, values...)...) // CollectRows reports the error
	return tell(tx, "end inbox items", rows)
}

// takeCounter locks the workspace's counter like events.Record, but without a new number. If this
// change has it already, nothing happens. It's a step of its own, so that the next one sees
// everything that was saved while this waited.
func takeCounter(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	if _, err := tx.Exec(ctx, "SELECT 1 FROM workspaces WHERE id = $1 FOR NO KEY UPDATE", workspaceID); err != nil {
		return fmt.Errorf("lock the workspace's counter: %w", err)
	}
	return nil
}

// List returns the open items of a person, or the done ones, newest first, or the ones just before an
// item. The direct messages of a conversation are one item, and so is what belongs to one thread. Done,
// they are one if they became done at the same moment, because taking it back brings back those.
func List(ctx context.Context, tx pgx.Tx, workspaceID, personID string, done bool, before string, limit int) ([]Item, error) {
	rows, _ := tx.Query(ctx, `
		SELECT id::text, kind, coalesce(channel_id::text, ''), coalesce(message_id::text, ''), about, text, created_at, count, oldest::text, mentions, coalesce(thread_id::text, ''), coalesce(first::text, ''),
			CASE WHEN mentions > 0 THEN mention::text ELSE '' END, CASE WHEN mentions > 0 THEN coalesce(mentioned_in::text, '') ELSE '' END
		FROM (
			SELECT i.*, m.thread_id, count(*) OVER same, first_value(i.id) OVER (same ORDER BY i.id) AS oldest, row_number() OVER (same ORDER BY i.id DESC) AS place,
				count(*) FILTER (WHERE i.kind = 'mention') OVER same AS mentions,
				first_value(i.message_id) OVER (same ORDER BY m.number <= coalesce(r.read_to, 0), m.number) AS first,
				first_value(i.id) OVER (same ORDER BY i.kind = 'mention' DESC, i.id DESC) AS mention,
				first_value(i.message_id) OVER (same ORDER BY i.kind = 'mention' DESC, i.id DESC) AS mentioned_in
			FROM (SELECT * FROM inbox_items WHERE `+theirs+` AND (done_at IS NOT NULL) = $5) AS i
			`+itemMessage+`
			LEFT JOIN read_marks AS r ON r.workspace_id = i.workspace_id AND r.user_id = i.user_id
				AND r.channel_id = m.channel_id AND r.thread_id IS NOT DISTINCT FROM m.thread_id
			WINDOW same AS (PARTITION BY `+row+`, i.done_at)
		) AS items
		WHERE place = 1 AND ($3 = '' OR id < NULLIF($3, '')::uuid)
		ORDER BY id DESC LIMIT $4`, workspaceID, personID, before, limit, done) // CollectRows reports the error
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
	if err != nil {
		return nil, fmt.Errorf("list inbox: %w", err)
	}
	return items, nil
}

// Even for a full inbox, look up just the message of each item. Without the limit Postgres
// can join the whole workspace's message history to the list.
const itemMessage = `LEFT JOIN LATERAL (
	SELECT id, channel_id, thread_id, number FROM messages
	WHERE workspace_id = i.workspace_id AND id = i.message_id LIMIT 1
) AS m ON true`

// row is the same for all items that are one row of the list. The items are i, and their messages m.
const row = `CASE WHEN i.kind = 'direct' THEN i.channel_id WHEN i.kind IN ('mention', 'reply') THEN coalesce(m.thread_id, m.id, i.id) ELSE i.id END`

// theirs are the items of a person that they may see. $1 is the workspace and $2 the person.
const theirs = `workspace_id = $1 AND user_id = $2
	AND (channel_id IS NULL OR channel_id IN (SELECT v.channel_id FROM visible_channels($1, $2) AS v))
	AND (other_channel_id IS NULL OR other_channel_id IN (SELECT v.channel_id FROM visible_channels($1, $2) AS v))`
const openItems = theirs + " AND done_at IS NULL"

// Summary returns how many rows of the list wait, and a mark that is another one whenever the list is. So
// a page knows when to load the list again, also if the number stays the same.
func Summary(ctx context.Context, db *pgxpool.Pool, workspaceID, personID string) (open int, mark string, err error) {
	err = db.QueryRow(ctx, `
		SELECT count(DISTINCT `+row+`), md5(coalesce(string_agg(i.id::text || i.kind, ',' ORDER BY i.id), ''))
		FROM (SELECT * FROM inbox_items WHERE `+openItems+`) AS i
		`+itemMessage, workspaceID, personID).Scan(&open, &mark)
	if err != nil {
		return 0, "", fmt.Errorf("sum up inbox: %w", err)
	}
	return open, mark, nil
}

// SetDone marks one item of the list as done, or takes that back. It returns false if the person has
// no such item. For a direct message, the older ones of its conversation become done with it, and for a
// mention or reply, the older ones of its thread. Newer ones stay open. Taking it back brings back those that became done at the same moment.
//
// The person must be locked, see members.Lock. Like Clear, ReadThread and ReadChannel, it
// must be the last step: nothing may be locked after it, not even the workspace's counter.
func SetDone(ctx context.Context, tx pgx.Tx, workspaceID, personID, itemID string, done bool) (found bool, err error) {
	var changed int
	err = tx.QueryRow(ctx, `
		WITH item AS (
			SELECT i.id, i.done_at, `+row+` AS row FROM (SELECT * FROM inbox_items WHERE `+theirs+` AND id = $3) AS i
			LEFT JOIN messages AS m ON m.workspace_id = i.workspace_id AND m.id = i.message_id
		), changes AS (
			SELECT i.id FROM inbox_items AS i
			LEFT JOIN messages AS m ON m.workspace_id = i.workspace_id AND m.id = i.message_id
			JOIN item ON i.id = item.id OR (
				`+row+` = item.row AND CASE WHEN $4 THEN i.id < item.id ELSE i.done_at = item.done_at END)
			WHERE i.workspace_id = $1 AND i.user_id = $2 AND (i.done_at IS NOT NULL) <> $4
			ORDER BY i.id FOR UPDATE OF i
		), saved AS (
			UPDATE inbox_items AS i SET done_at = CASE WHEN $4 THEN now() END FROM changes WHERE i.id = changes.id RETURNING i.id
		)
		SELECT (SELECT count(*) FROM saved) FROM item`, workspaceID, personID, itemID, done).Scan(&changed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("mark inbox item: %w", err)
	}
	if changed == 0 {
		return true, nil
	}
	return true, events.StateChanged(tx, personID)
}

// Clear marks a person's items as done, up to and including one. So an item that came after they
// looked stays. It returns the moment for Unclear. The person must be locked.
func Clear(ctx context.Context, tx pgx.Tx, workspaceID, personID, upTo string) (time.Time, error) {
	var moment time.Time
	if err := tx.QueryRow(ctx, "SELECT now()").Scan(&moment); err != nil { // the same during the whole transaction
		return time.Time{}, fmt.Errorf("clear inbox: %w", err)
	}
	return moment, finish(ctx, tx, "i.id <= $3", workspaceID, personID, upTo)
}

// Unclear brings back what became done at one moment. What was done before or after it stays done. The
// person must be locked.
func Unclear(ctx context.Context, tx pgx.Tx, workspaceID, personID string, moment time.Time) error {
	rows, _ := tx.Query(ctx, `
		WITH back AS (
			SELECT id FROM inbox_items WHERE `+theirs+` AND done_at = $3 ORDER BY id FOR UPDATE
		), saved AS (
			UPDATE inbox_items AS i SET done_at = NULL FROM back WHERE i.id = back.id RETURNING i.user_id
		)
		SELECT DISTINCT user_id::text FROM saved`, workspaceID, personID, moment) // CollectRows reports the error
	return tell(tx, "bring back inbox", rows)
}

// ReadThread marks the replies in a thread as done that a person has read there, up to a number.
// Mentions stay, because somebody may wait for an answer. The person must be locked.
//
// A reply that was also sent to the channel or conversation counts as read in either place.
func ReadThread(ctx context.Context, tx pgx.Tx, workspaceID, personID, threadID string, upTo int64) error {
	return finish(ctx, tx, `i.kind IN ('reply', 'direct', 'message') AND EXISTS (
		SELECT 1 FROM messages AS m WHERE m.workspace_id = $1 AND m.id = i.message_id AND m.thread_id = $3 AND m.number <= $4)`,
		workspaceID, personID, threadID, upTo)
}

// ReadChannel does the same for the messages of a channel or conversation. Replies that are only in a
// thread stay.
func ReadChannel(ctx context.Context, tx pgx.Tx, workspaceID, personID, channelID string, upTo int64) error {
	return finish(ctx, tx, `i.kind IN ('direct', 'message') AND i.channel_id = $3 AND EXISTS (
		SELECT 1 FROM messages AS m WHERE m.workspace_id = $1 AND m.id = i.message_id AND m.number <= $4)`,
		workspaceID, personID, channelID, upTo)
}

// LeaveChannel marks what somebody heard about a channel as done when they leave it and still can see
// it: its messages, and replies in its threads. Mentions stay, because somebody may wait for an answer.
// It takes the workspace's counter, so call it after every other lock.
func LeaveChannel(ctx context.Context, tx pgx.Tx, workspaceID, channelID, personID string) error {
	if err := takeCounter(ctx, tx, workspaceID); err != nil {
		return err
	}
	return finish(ctx, tx, "i.kind IN ('reply', 'message') AND i.channel_id = $3", workspaceID, personID, channelID)
}

// finish marks a person's open items as done that fit a condition, and tells their pages once.
func finish(ctx context.Context, tx pgx.Tx, condition string, values ...any) error {
	return finishMatching(ctx, tx, "user_id = $2 AND "+condition, values...)
}

func finishMatching(ctx context.Context, tx pgx.Tx, condition string, values ...any) error {
	rows, _ := tx.Query(ctx, `
		WITH read AS (
			SELECT id FROM inbox_items AS i
			WHERE workspace_id = $1 AND done_at IS NULL AND `+condition+` ORDER BY id FOR UPDATE
		), saved AS (
			UPDATE inbox_items AS i SET done_at = now() FROM read WHERE i.id = read.id RETURNING i.user_id
		)
		SELECT DISTINCT user_id::text FROM saved`, values...) // CollectRows reports the error
	return tell(tx, "clear inbox", rows)
}

// tell sends their new state to everyone whose ID is in the rows.
func tell(tx pgx.Tx, what string, rows pgx.Rows) error {
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	for _, personID := range people {
		if err := events.StateChanged(tx, personID); err != nil {
			return err
		}
	}
	return nil
}

// CleanUp deletes items 30 days after they were done.
func CleanUp(ctx context.Context, db *pgxpool.Pool) error {
	if _, err := db.Exec(ctx, "DELETE FROM inbox_items WHERE done_at < now() - interval '30 days'"); err != nil {
		return fmt.Errorf("delete old inbox items: %w", err)
	}
	return nil
}
