package messages

import (
	"context"
	"regexp"
	"slices"

	"github.com/jackc/pgx/v5"

	"workbench/internal/inbox"
)

// A mention is written into the text with the person's ID, so it survives a new name. The page shows
// the name instead, and writes this when somebody chooses a name. The word before the colon says
// what kind of mention it is. One of an agent is only a name: it tells nobody, and it doesn't ask the agent.
const mentionPattern = `<@person:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})>|<@(channel)>|<@agent:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})>`

var findMentions = regexp.MustCompile(mentionPattern)

// joinMentions adds the names of the people and agents that each message m mentions, as mentions.list. Only
// those of this workspace count, because anyone can write any ID. Who was removed still counts.
const joinMentions = `
	CROSS JOIN LATERAL (
		SELECT coalesce(json_agg(json_build_object('id', p.id, 'name', p.name) ORDER BY lower(p.name), p.id), '[]') AS list
		FROM (
			SELECT p.id, p.name FROM users AS p JOIN members AS k ON k.workspace_id = m.workspace_id AND k.user_id = p.id
			WHERE NOT m.notice AND p.id IN (SELECT found[1]::uuid FROM regexp_matches(m.text, '` + mentionPattern + `', 'g') AS found)
			UNION ALL
			SELECT a.id, a.name FROM agents AS a
			WHERE NOT m.notice AND a.workspace_id = m.workspace_id
				AND a.id IN (SELECT found[3]::uuid FROM regexp_matches(m.text, '` + mentionPattern + `', 'g') AS found)
		) AS p
	) AS mentions`

// NamesIn is WithNames for a text that isn't a message, such as the description of a ticket.
func NamesIn(ctx context.Context, tx pgx.Tx, workspaceID, text string) (string, error) {
	var people []Person
	err := tx.QueryRow(ctx, "SELECT mentions.list FROM (SELECT $1::uuid AS workspace_id, $2::text AS text, false AS notice) AS m"+joinMentions, workspaceID, text).Scan(&people)
	return WithNames(text, people), err
}

// MentionTokens returns the original mention markers, including the kind and ID.
func MentionTokens(text string) []string {
	return findMentions.FindAllString(text, -1)
}

// WithNames writes the names where the text has IDs, the way people see it. An ID of nobody
// becomes "someone".
func WithNames(text string, people []Person) string {
	return findMentions.ReplaceAllStringFunc(text, func(mention string) string {
		if mention == "<@channel>" {
			return "@channel"
		}
		for _, person := range people {
			if mention == "<@person:"+person.ID+">" || mention == "<@agent:"+person.ID+">" {
				return "@" + person.Name
			}
		}
		return "@someone"
	})
}

// mentions is who a text calls.
type mentions struct {
	people   []string // IDs, each one once. They may be made up
	everyone bool     // everyone in the channel
}

func readMentions(text string) mentions {
	var found mentions
	for _, match := range findMentions.FindAllStringSubmatch(text, -1) {
		if match[2] != "" {
			found.everyone = true
		} else if match[1] != "" && !slices.Contains(found.people, match[1]) {
			found.people = append(found.people, match[1])
		}
	}
	return found
}

// since returns the mentions that weren't there before an edit.
func (m mentions) since(before mentions) mentions {
	added := mentions{everyone: m.everyone && !before.everyone}
	for _, personID := range m.people {
		if !slices.Contains(before.people, personID) {
			added.people = append(added.people, personID)
		}
	}
	return added
}

// calling is what telling people about a message needs.
type calling struct {
	workspaceID, channelID, messageID, firstID, authorID string
	shown                                                bool // the channel or conversation shows it, not only a thread
	direct                                               bool // it's in a conversation
}

// followIfMentioned makes people follow the thread that mentions them, or that the message may
// start. Whoever stopped before doesn't start again. from is the first number that is new for them there.
// It locks the first message, so the caller has locked that, or has no number yet.
func followIfMentioned(ctx context.Context, tx pgx.Tx, in calling, called mentions, from int64) error {
	if len(called.people) == 0 {
		return nil
	}
	threadID := in.firstID
	if threadID == "" {
		threadID = in.messageID
	}
	return addFollowers(ctx, tx, in.workspaceID, in.channelID, threadID, called.people, in.authorID, from)
}

// followIfDirect makes everyone in a conversation follow the thread of a reply, because what is
// written there is for all of them. Whoever stopped before doesn't start again. The caller has locked
// the first message, and from is the reply's own number.
func followIfDirect(ctx context.Context, tx pgx.Tx, in calling, from int64) error {
	if !in.direct {
		return nil
	}
	people, err := peopleIn(ctx, tx, in, "true")
	if err != nil {
		return err
	}
	return addFollowers(ctx, tx, in.workspaceID, in.channelID, in.firstID, people, in.authorID, from)
}

// FollowTicket starts people at the end of a ticket's thread. The caller holds the channel
// and the first message. As with a mention, leave an earlier choice alone.
func FollowTicket(ctx context.Context, tx pgx.Tx, workspaceID, channelID, threadID string, people ...string) error {
	return addFollowers(ctx, tx, workspaceID, channelID, threadID, people, "", 0)
}

func addFollowers(ctx context.Context, tx pgx.Tx, workspaceID, channelID, threadID string, candidates []string, except string, from int64) error {
	// Start marks only for the people just added. A zero start means the current
	// end of the workspace. Otherwise the calling message itself is new.
	_, err := tx.Exec(ctx, `
		WITH added AS (
			INSERT INTO thread_followers (workspace_id, thread_id, user_id, following)
			SELECT m.workspace_id, $2, m.user_id, true FROM members AS m
			WHERE m.workspace_id = $1 AND m.user_id = ANY($3::uuid[]) AND m.user_id IS DISTINCT FROM NULLIF($4, '')::uuid AND m.removed_at IS NULL
				AND $5::uuid IN (SELECT channel_id FROM visible_channels($1, m.user_id))
			ON CONFLICT DO NOTHING RETURNING workspace_id, user_id, thread_id
		)
		INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
		SELECT a.workspace_id, a.user_id, $5, a.thread_id,
			CASE WHEN $6::bigint = 0 THEN w.last_number ELSE $6 - 1 END
		FROM added AS a JOIN workspaces AS w ON w.id = a.workspace_id
		ON CONFLICT (workspace_id, user_id, channel_id, thread_id) DO UPDATE SET read_to = excluded.read_to`,
		workspaceID, threadID, candidates, except, channelID, from)
	return err
}

// tellMentioned puts a message into the inbox of everyone it calls. Only people who can see the
// channel are told. Whoever muted it hears only what names them.
func tellMentioned(ctx context.Context, tx pgx.Tx, in calling, called mentions) error {
	people := called.people
	if called.everyone {
		all, err := peopleIn(ctx, tx, in, "notify <> 'muted'")
		if err != nil {
			return err
		}
		people = append(all, people...)
	}
	return in.add(ctx, tx, inbox.Mention, people)
}

// tellPlace puts a message into the inbox of everyone in a conversation, or of those in a channel
// who want to hear of every message there.
func tellPlace(ctx context.Context, tx pgx.Tx, in calling) error {
	if !in.shown {
		return nil
	}
	kind, who := inbox.Message, "notify = 'all'"
	if in.direct {
		kind, who = inbox.Direct, "true"
	}
	people, err := peopleIn(ctx, tx, in, who)
	if err != nil {
		return err
	}
	return in.add(ctx, tx, kind, people)
}

// peopleIn returns the people in the channel or conversation who fit a condition.
func peopleIn(ctx context.Context, tx pgx.Tx, in calling, condition string) ([]string, error) {
	return peopleIDs(ctx, tx, "SELECT user_id::text FROM channel_members WHERE workspace_id = $1 AND channel_id = $2 AND "+condition, in.workspaceID, in.channelID)
}

// unmention ends what an edited message told people who aren't called any more.
func unmention(ctx context.Context, tx pgx.Tx, in calling, now mentions) error {
	still := append([]string{}, now.people...) // never nil, which would mean everyone to the database
	if now.everyone {
		all, err := peopleIn(ctx, tx, in, "notify <> 'muted'")
		if err != nil {
			return err
		}
		still = append(still, all...)
	}
	return inbox.Unmention(ctx, tx, in.workspaceID, in.messageID, in.firstID, in.shown, in.direct, still)
}

// tellFollowers puts a reply into the inbox of everyone who follows the thread.
func tellFollowers(ctx context.Context, tx pgx.Tx, in calling) error {
	people, err := peopleIDs(ctx, tx, "SELECT user_id::text FROM thread_followers WHERE workspace_id = $1 AND thread_id = $2 AND following", in.workspaceID, in.firstID)
	if err != nil {
		return err
	}
	return in.add(ctx, tx, inbox.Reply, people)
}

func (in calling) add(ctx context.Context, tx pgx.Tx, kind string, people []string) error {
	if len(people) == 0 {
		return nil
	}
	return inbox.Add(ctx, tx, in.workspaceID, inbox.News{
		Kind: kind, People: people, By: in.authorID, ChannelID: in.channelID, MessageID: in.messageID,
	})
}

func peopleIDs(ctx context.Context, tx pgx.Tx, sql string, values ...any) ([]string, error) {
	rows, _ := tx.Query(ctx, sql, values...) // CollectRows reports the error
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// findUnreached returns who a message mentions although they can't see it. Only its writer is told.
func findUnreached(ctx context.Context, tx pgx.Tx, workspaceID, channelID string, message *Message) error {
	ids := readMentions(message.Text).people
	if len(message.Mentions) == 0 || len(ids) == 0 {
		return nil
	}
	reached, err := peopleIDs(ctx, tx, `
		SELECT m.user_id::text FROM members AS m
		WHERE m.workspace_id = $1 AND m.user_id = ANY($2::uuid[]) AND m.removed_at IS NULL
			AND $3::uuid IN (SELECT channel_id FROM visible_channels($1, m.user_id))`, workspaceID, ids, channelID)
	if err != nil {
		return err
	}
	for _, person := range message.Mentions {
		if slices.Contains(ids, person.ID) && !slices.Contains(reached, person.ID) {
			message.Unreached = append(message.Unreached, person)
		}
	}
	return nil
}
