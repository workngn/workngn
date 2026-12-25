package tickets

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/messages"
)

// SearchPage is a part of the tickets that were found.
type SearchPage struct {
	Tickets []Ticket // with their descriptions
	Earlier bool     // whether there are more below these
}

const searchPage = 10 // they stand above the messages that were found, so only a few

// ticketName is a search for one ticket, such as APP-12. A longer number can't exist.
var ticketName = regexp.MustCompile(`^([A-Za-z]{2,6})-([0-9]{1,9})$`)

// Search finds tickets that the person may see. selectTicket has the rule for that, so nothing hidden
// ever leaves the database. The words are looked for in the title and the description. The person is who
// created the ticket, and the channel is the home of its project or has its thread.
//
// Someone who types only a ticket's number gets that ticket first. After it, the newest come first.
// "before" is the ID of the last ticket that the page already has, or empty for the first ones.
func (s *Service) Search(ctx context.Context, workspaceID, userID string, search messages.Search, before string) (page SearchPage, err error) {
	// Everything at one moment, so that no page can miss what changes in between.
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		page, err = SearchIn(ctx, tx, workspaceID, userID, search, before)
		return err
	})
	if err != nil {
		return SearchPage{Tickets: []Ticket{}}, fmt.Errorf("search tickets: %w", err)
	}
	return page, nil
}

// SearchIn is Search inside a transaction that sees everything at one moment.
func SearchIn(ctx context.Context, tx pgx.Tx, workspaceID, userID string, search messages.Search, before string) (SearchPage, error) {
	page := SearchPage{Tickets: []Ticket{}}
	search, err := search.Clean()
	if err != nil || search.Empty() {
		return page, err
	}
	var last pgtype.UUID
	if before != "" && last.Scan(before) != nil {
		return page, messages.ErrInvalidID
	}
	prefix, number := "", 0
	if parts := ticketName.FindStringSubmatch(search.Words); parts != nil {
		prefix = strings.ToUpper(parts[1])
		number, _ = strconv.Atoi(parts[2]) // the pattern allows only what fits
	}
	var below *time.Time
	if last.Valid {
		ticket, err := look(ctx, tx, workspaceID, userID, last)
		if errors.Is(err, ErrNotFound) {
			return page, nil // the person lost sight of it, so what is below it can't be told
		}
		if err != nil {
			return SearchPage{}, err
		}
		below = &ticket.CreatedAt
	}
	query, err := search.Prepare(ctx, tx)
	if err != nil || query != nil && *query == "" {
		return page, err
	}
	everything, privateID := search.Limits()
	rows, _ := tx.Query(ctx, selectTicket+`
			AND ($3::text IS NULL OR t.words @@ $3::text::tsquery OR (p.prefix = $4 AND t.number = $5))
			AND ($6 = '' OR t.creator_id = NULLIF($6, '')::uuid AND t.made_by IS NULL)
			AND ($7 = '' OR NULLIF($7, '')::uuid IN (p.home_channel_id, m.channel_id))
			AND ($8::timestamptz IS NULL OR t.created_at >= $8)
			AND ($9::timestamptz IS NULL OR t.created_at < $9)
			AND ($10::timestamptz IS NULL OR ((t.created_at, t.id) < ($10, $11::uuid) AND NOT (p.prefix = $4 AND t.number = $5)))
			AND ($13 OR NOT EXISTS (SELECT 1 FROM channels AS c WHERE c.id IN (p.home_channel_id, m.channel_id) AND c.private AND c.id IS DISTINCT FROM NULLIF($14, '')::uuid))
		ORDER BY (p.prefix = $4 AND t.number = $5) DESC, t.created_at DESC, t.id DESC LIMIT $12`,
		workspaceID, userID, query, prefix, number, search.PersonID, search.ChannelID,
		unlessZero(search.From), unlessZero(search.Until), below, last, searchPage+1, everything, privateID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
	if err != nil {
		return SearchPage{}, err
	}
	if len(list) > searchPage { // one more than a page, to learn whether there are more
		list, page.Earlier = list[:searchPage], true
	}
	page.Tickets = append(page.Tickets, list...)
	return page, nil
}

// unlessZero turns an empty time into null.
func unlessZero(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}
