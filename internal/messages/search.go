package messages

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const searchLimit = 200 // characters

var ErrLongSearch = errors.New("a search has at most 200 characters")

// Search is what somebody looks for. Whatever is empty doesn't matter, but all of the rest must fit.
type Search struct {
	Words       string    // each one is a word of the text or of a mentioned name, or its beginning. Or all are in one file's name
	PersonID    string    // who wrote it. No agent's answer fits
	ChannelID   string    // or a conversation
	From, Until time.Time // Until itself is too late
	Before      int64     // only messages with a lower number
	Scope       *Scope    // nil for everything that the person can see
	original    string    // also try the spelling before Clean, for texts stored that way
}

// Scope makes a search smaller than what the person can see: only public channels, and one private one.
// Direct messages are never in it.
type Scope struct {
	PrivateID string // or empty for none
}

// Limits returns the two values that a query with a scope needs.
func (s Search) Limits() (everything bool, privateID string) {
	if s.Scope == nil {
		return true, ""
	}
	return false, s.Scope.PrivateID
}

// Clean checks a search that came from a page, and removes what no text can have.
func (s Search) Clean() (Search, error) {
	s.Words = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(s.Words, " "), "\x00", " "))
	switch {
	case utf8.RuneCountInString(s.Words) > searchLimit:
		return Search{}, ErrLongSearch
	case s.PersonID != "" && !isID(s.PersonID), s.ChannelID != "" && !isID(s.ChannelID):
		return Search{}, ErrInvalidID
	case s.Before < 0:
		return Search{}, ErrInvalidNumber
	}
	if words := strings.TrimSpace(strings.Map(searchRune, s.Words)); words != s.Words && words != "" {
		s.original, s.Words = s.Words, words
	}
	return s, nil
}

// Keep distinctions such as Japanese voicing and Thai vowels. Only drop optional
// Arabic vowel marks, kashida and Hebrew points, not every combining sign.
func searchRune(r rune) rune {
	switch {
	case r >= '！' && r <= '～':
		return r - '！' + '!'
	case r == 'İ':
		return 'i'
	case r == 'ـ' || r >= 0x064b && r <= 0x0652 || r == 0x0670:
		return -1
	case r >= 0x0591 && r <= 0x05c7 && unicode.IsMark(r):
		return -1
	case unicode.Is(unicode.Pd, r) || r == '−':
		return '-'
	case r > 127 && (unicode.IsPunct(r) || unicode.IsSpace(r) || r == 0x200b):
		return ' '
	}
	return r
}

// Each spelling must match in full. Turkish capital I can also stand for ı.
func (s Search) spellings() []string {
	forms := []string{s.Words}
	if s.original != "" {
		forms = append(forms, s.original)
	}
	if strings.Contains(s.Words, "I") {
		forms = append(forms, strings.ReplaceAll(s.Words, "I", "ı"))
	}
	// The index lowercases an uppercase Turkish I to i, even in a word like KAPI.
	if strings.Contains(s.Words, "ı") {
		forms = append(forms, strings.ReplaceAll(s.Words, "ı", "i"))
	}
	// A number in the text may itself have been typed with wide digits.
	wide := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r + ('０' - '0')
		}
		return r
	}, s.Words)
	if wide != s.Words && wide != s.original {
		forms = append(forms, wide)
	}
	return forms
}

// Empty says that nobody asked for anything. Then nothing is found.
func (s Search) Empty() bool {
	return s.Words == "" && s.PersonID == "" && s.ChannelID == "" && s.From.IsZero() && s.Until.IsZero()
}

// Prepare turns the words into a tsquery for a column that search_words filled. It's nil if any words
// will do, and empty if there is no word, only signs. The search itself must follow in the same transaction.
func (s Search) Prepare(ctx context.Context, tx pgx.Tx) (query *string, err error) {
	// The best way to search depends on how rare the words are. Without this, Postgres would after
	// a few searches settle on one way for all of them.
	if _, err := tx.Exec(ctx, "SET LOCAL plan_cache_mode = force_custom_plan"); err != nil {
		return nil, err
	}
	if s.Words == "" {
		return nil, nil
	}
	err = tx.QueryRow(ctx, `
		SELECT coalesce(string_agg(q, ' | '), '') FROM (
			SELECT string_agg(quote_literal(lexeme) || ':*', ' & ') AS q
			FROM unnest($1::text[]) AS forms(spelling) CROSS JOIN LATERAL unnest(search_words(spelling))
			GROUP BY spelling
		) AS queries`, s.spellings()).Scan(&query)
	return query, err
}

// withNames is the query of Prepare for messages. There each word also stands for the people and agents whose
// name has it, because a text only has their IDs. As in joinMentions, only those of this workspace count.
// Otherwise the search would tell a name that the page doesn't show.
const withNames = `
	WITH named AS MATERIALIZED (
		SELECT u.id, search_words(u.name) AS words FROM members AS k JOIN users AS u ON u.id = k.user_id WHERE k.workspace_id = $1
		UNION ALL
		SELECT id, search_words(name) FROM agents WHERE workspace_id = $1
	)
	SELECT string_agg(q, ' | ') FROM (
		SELECT string_agg('(' || quote_literal(w.lexeme) || ':*' || coalesce(n.ids, '') || ')', ' & ') AS q
		FROM unnest($2::text[]) AS forms(spelling) CROSS JOIN LATERAL unnest(search_words(spelling)) AS w
		CROSS JOIN LATERAL (
			SELECT string_agg(' | ' || quote_literal('@' || id), '') AS ids FROM named WHERE words @@ (quote_literal(w.lexeme) || ':*')::tsquery
		) AS n GROUP BY spelling
	) AS queries`

// Result is a message that was found, and where it is.
type Result struct {
	ChannelID string
	Message   Message
}

// SearchPage is a part of what was found, newest first.
type SearchPage struct {
	Results []Result
	Earlier bool // whether there are results before these
}

// findWords finds the messages. The rule for who sees what is part of it, so nothing hidden ever
// leaves the database, and a hidden channel gives the same answer as one that doesn't exist.
//
// The names of files are a search of their own, because one with "OR" couldn't use the indexes.
// An agent, which always has a scope, finds only texts, and no answers of agents or names in mentions.
//
// An agent's answer is a notice with the person who asked as its author. So people find it, but not as
// something that this person wrote. No other notice is ever found.
//
// The channels come as a list. With a join, Postgres may look up every message once for each channel.
const findWords = `
	SELECT id::text, channel_id::text FROM (
		(` + fitting + ` AND ($3::text IS NULL OR m.words @@ $12::text::tsquery) ORDER BY m.number DESC LIMIT $9)
		UNION
		(` + fitting + ` AND $3::text IS NOT NULL AND $10 AND m.id IN (
			SELECT message_id FROM files WHERE workspace_id = $1 AND message_id IS NOT NULL AND removed_at IS NULL
				AND search_words(name) @@ $3::text::tsquery
		) ORDER BY m.number DESC LIMIT $9)
	) AS found ORDER BY number DESC LIMIT $9`

const fitting = `
	SELECT m.id, m.channel_id, m.number FROM messages AS m
	WHERE m.workspace_id = $1 AND m.deleted_at IS NULL AND (NOT m.notice OR m.answer_id IS NOT NULL) AND ($10 OR NOT m.notice)
		AND m.channel_id = ANY(ARRAY(SELECT channel_id FROM visible_channels($1, $2)))
		AND ($4::uuid IS NULL OR m.author_id = $4 AND m.agent_id IS NULL AND m.answer_id IS NULL)
		AND ($5::uuid IS NULL OR m.channel_id = $5)
		AND ($6::timestamptz IS NULL OR m.sent_at >= $6)
		AND ($7::timestamptz IS NULL OR m.sent_at < $7)
		AND m.number < $8
		AND ($10 OR m.channel_id IN (SELECT id FROM channels WHERE workspace_id = $1 AND (NOT private OR id = NULLIF($11, '')::uuid)))`

// Search finds messages that the person may see, also in threads and conversations.
func (s *Service) Search(ctx context.Context, workspaceID, userID string, search Search) (page SearchPage, err error) {
	err = pgx.BeginTxFunc(ctx, s.db, oneMoment, func(tx pgx.Tx) error {
		page, err = SearchIn(ctx, tx, workspaceID, userID, search)
		return err
	})
	if err != nil {
		return SearchPage{Results: []Result{}}, fmt.Errorf("search messages: %w", err)
	}
	return page, nil
}

// SearchIn is Search inside a transaction that sees everything at one moment.
func SearchIn(ctx context.Context, tx pgx.Tx, workspaceID, userID string, search Search) (SearchPage, error) {
	page := SearchPage{Results: []Result{}}
	search, err := search.Clean()
	if err != nil || search.Empty() {
		return page, err
	}
	if search.Before == 0 {
		search.Before = math.MaxInt64
	}
	query, err := search.Prepare(ctx, tx)
	if err != nil || query != nil && *query == "" {
		return page, err
	}
	everything, privateID := search.Limits()
	inText := query
	if query != nil && everything {
		if err := tx.QueryRow(ctx, withNames, workspaceID, search.spellings()).Scan(&inText); err != nil {
			return SearchPage{}, err
		}
	}
	rows, _ := tx.Query(ctx, findWords, workspaceID, userID, query, unlessZero(search.PersonID), unlessZero(search.ChannelID),
		unlessZero(search.From), unlessZero(search.Until), search.Before, pageSize+1, everything, privateID, inText) // CollectRows reports the error
	type place struct{ ID, ChannelID string }
	places, err := pgx.CollectRows(rows, pgx.RowToStructByPos[place])
	if err != nil {
		return SearchPage{}, err
	}
	if len(places) > pageSize { // one more than a page, to learn whether there are earlier ones
		places, page.Earlier = places[:pageSize], true
	}
	var ids []string
	for _, one := range places {
		ids = append(ids, one.ID)
	}
	rows, _ = tx.Query(ctx, selectMessages+" AND m.id = ANY($2::uuid[])", workspaceID, ids) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	if err != nil {
		return SearchPage{}, err
	}
	found := map[string]Message{}
	for _, message := range list {
		found[message.ID] = message
	}
	for _, one := range places {
		page.Results = append(page.Results, Result{one.ChannelID, found[one.ID]})
	}
	return page, nil
}

// unlessZero turns an empty value into null.
func unlessZero[T comparable](value T) *T {
	var zero T
	if value == zero {
		return nil
	}
	return &value
}
