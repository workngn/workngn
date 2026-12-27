package runs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/messages"
	"workbench/internal/tickets"
)

// While it works, an agent can look things up in the workspace. We assume that a text can make it do
// anything. So it only gets what everyone who sees its ticket can see too, and then it can tell nobody
// anything new. scopeOf has that rule. Everything is checked again for each request. It can also write
// a little, see workspace_write.go.

// Lookup is one thing that an agent asks for.
type Lookup struct {
	Number int               // counted by the computer. With the same one, it asks again after a lost answer
	Kind   string            // one of the seven below
	About  string            // the words to search for, the ID of a message in the thread, the name of the ticket, or a new ticket's title
	Text   string            // of a comment, or the description of a new ticket
	Change tickets.Suggested // only for a suggestion
}

const (
	searchMessages = "search-messages"
	searchTickets  = "search-tickets"
	readThread     = "read-thread"
	readTicket     = "read-ticket"
	comment        = "comment"
	createTicket   = "create-ticket"
	suggestChange  = "suggest-change"
)

const (
	mostLookups       = 100   // for one run, all its stretches together
	commentsPerRun    = 5     // the same
	ticketsPerRun     = 10    // the same
	suggestionsPerRun = 10    // the same
	commentLength     = 4_000 // characters
	mostFound         = 20    // results of one search
	foundLimit        = 1_000 // characters of one message in a search
	aboutLimit        = 200   // characters
)

var ErrInvalidLookup = errors.New("an agent can't ask for this")

// LookupState says what became of a request.
type LookupState string

const (
	Done LookupState = "done"
	// Unavailable is the same answer for what is hidden, what doesn't exist, and what this run may not do.
	Unavailable  LookupState = "not-available"
	LimitReached LookupState = "limit"
)

// Answer is what the agent gets to read.
type Answer struct {
	State    LookupState
	Messages []FoundMessage // the newest first in a search, the oldest first in a thread
	Tickets  []FoundTicket
	More     bool // there is more than this
}

// FoundMessage is a message, with names instead of IDs in its text.
type FoundMessage struct {
	ID, Channel, Author, Text string
	SentAt                    time.Time
	Cut                       bool // the end of the text is missing
}

// FoundTicket is a ticket. In a search, the description is empty.
type FoundTicket struct {
	Name, Title, Description, Status, Priority string
	Assignee                                   string   // a person or an agent, or empty
	ThreadID                                   string   // the message that its thread begins with
	Labels, ProjectLabels                      []string // the names of its own, and of all that it could have. Only if the agent reads the ticket
}

func (l Lookup) clean() (Lookup, bool) {
	l.About = strings.TrimSpace(plain(strings.ToValidUTF8(l.About, " ")))
	if l.Number <= 0 || l.Number >= 1e9 {
		return l, false
	}
	if l.Kind != suggestChange && l.Change != (tickets.Suggested{}) {
		return l, false
	}
	switch l.Kind {
	case comment:
		l.Text = strings.TrimSpace(plain(strings.ToValidUTF8(l.Text, " ")))
		return l, l.About == "" && l.Text != "" && utf8.RuneCountInString(l.Text) <= commentLength
	case createTicket:
		var err error
		l.About, l.Text, err = tickets.CleanNew(l.About, plain(strings.ToValidUTF8(l.Text, " ")))
		return l, err == nil
	case suggestChange:
		for _, text := range []*string{&l.Change.Title, &l.Change.Description, &l.Change.AddLabel, &l.Change.RemoveLabel} {
			*text = strings.TrimSpace(plain(strings.ToValidUTF8(*text, " ")))
		}
		var err error
		l.Change, err = tickets.CleanSuggested(l.Change)
		return l, err == nil && l.Text == "" && l.About != "" && utf8.RuneCountInString(l.About) <= aboutLimit
	}
	kinds := []string{searchMessages, searchTickets, readThread, readTicket}
	return l, l.Text == "" && slices.Contains(kinds, l.Kind) && l.About != "" && utf8.RuneCountInString(l.About) <= aboutLimit
}

// LookUp answers a request of an agent. It counts it first, in a step of its own, so a request that fails
// on the way counts too, and two at once can't pass the limit.
func (s *Service) LookUp(ctx context.Context, computer computers.Known, runID string, lookup Lookup) (Answer, error) {
	id, ok := uuid(runID)
	if !ok {
		return Answer{}, ErrNotFound
	}
	if lookup, ok = lookup.clean(); !ok {
		return Answer{}, ErrInvalidLookup
	}
	var full bool
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		full, err = count(ctx, tx, computer, id.String(), lookup)
		return err
	})
	if err != nil {
		return Answer{}, fmt.Errorf("count a request: %w", err)
	}
	if full {
		return Answer{State: LimitReached}, nil
	}
	if slices.Contains([]string{comment, createTicket, suggestChange}, lookup.Kind) {
		answer, err := s.write(ctx, computer, id.String(), lookup)
		if err == nil && answer.State == Unavailable {
			_, err = s.db.Exec(ctx, "UPDATE run_requests SET found = 0 WHERE run_id = $1 AND number = $2 AND NOT done", id, lookup.Number)
		}
		return answer, err
	}
	var answer Answer
	var messageID, ticketID string
	// At one moment, so nobody can leave a channel between the check and the reading.
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (err error) {
		answer, messageID, ticketID, err = s.answer(ctx, tx, computer, id.String(), lookup)
		return err
	})
	if err != nil {
		return Answer{}, fmt.Errorf("answer a request: %w", err)
	}
	// If it asks again and gets less now, the list still says what it got the first time.
	_, err = s.db.Exec(ctx, `
		UPDATE run_requests SET done = done OR $3, found = greatest(found, $4),
			message_id = coalesce(NULLIF($5, '')::uuid, message_id), ticket_id = coalesce(NULLIF($6, '')::uuid, ticket_id)
		WHERE run_id = $1 AND number = $2`, id, lookup.Number, answer.State == Done, len(answer.Messages)+len(answer.Tickets), messageID, ticketID)
	if err != nil {
		return Answer{}, fmt.Errorf("save a request: %w", err)
	}
	return answer, nil
}

// count writes down what was asked, or says that the run has no request left.
func count(ctx context.Context, tx pgx.Tx, computer computers.Known, runID string, lookup Lookup) (full bool, err error) {
	var open bool
	err = tx.QueryRow(ctx, "SELECT state = 'working' AND stop_asked_at IS NULL AND workspace_tools FROM runs WHERE id = $1 AND computer_id = $2 FOR UPDATE", runID, computer.ID).Scan(&open)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if !open {
		return false, ErrOver
	}
	before := Lookup{Text: lookup.Text, Change: lookup.Change} // these aren't saved here
	err = tx.QueryRow(ctx, "SELECT number, kind, about FROM run_requests WHERE run_id = $1 AND number = $2", runID, lookup.Number).Scan(&before.Number, &before.Kind, &before.About)
	if err == nil && before != lookup {
		return false, ErrInvalidLookup // otherwise the list would show something else than the agent got
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	same, most := requestLimit(lookup.Kind)
	// Until an answer is saved, -1 means the server didn't answer. A refusal saves zero.
	added, err := tx.Exec(ctx, `
		INSERT INTO run_requests (workspace_id, run_id, number, kind, about, found)
		SELECT $1, $2, $3, $4, $5, -1 WHERE (SELECT count(*) FROM run_requests WHERE run_id = $2 AND kind = ANY ($6)) < $7`,
		computer.WorkspaceID, runID, lookup.Number, lookup.Kind, lookup.About, same, most)
	return added.RowsAffected() == 0, err
}

func requestLimit(kind string) ([]string, int) {
	switch kind {
	case comment:
		return []string{comment}, commentsPerRun
	case createTicket:
		return []string{createTicket}, ticketsPerRun
	case suggestChange:
		return []string{suggestChange}, suggestionsPerRun
	default:
		return []string{searchMessages, searchTickets, readThread, readTicket}, mostLookups
	}
}

// scopeOf says what an agent may read while it works on a ticket, or nil if that is nothing. Everyone who
// sees the ticket must see all of it. They see the home channel of its project and the channel of its
// thread. So if both are public, that is everything public. If both are the same private channel, it comes
// with that. If they differ and one is private, others can read the thread than the ticket. Then it's nothing.
func scopeOf(ctx context.Context, tx pgx.Tx, workspaceID, ticketID string) (*messages.Scope, error) {
	var fits bool
	var scope messages.Scope
	err := tx.QueryRow(ctx, `
		SELECT h.id = c.id OR NOT h.private AND NOT c.private, CASE WHEN h.private THEN h.id::text ELSE '' END
		FROM tickets AS t JOIN projects AS p ON p.workspace_id = t.workspace_id AND p.id = t.project_id
		JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id
		JOIN channels AS h ON h.id = p.home_channel_id JOIN channels AS c ON c.id = m.channel_id
		WHERE t.workspace_id = $1 AND t.id = $2`, workspaceID, ticketID).Scan(&fits, &scope.PrivateID)
	if err != nil || !fits {
		return nil, err
	}
	return &scope, nil
}

// ready returns the run and what it may reach right now, or nil if that is nothing. "lock" is empty, or
// FOR UPDATE to keep the run as it is until the end of the transaction.
func (s *Service) ready(ctx context.Context, tx pgx.Tx, computer computers.Known, runID, lock string) (Run, *messages.Scope, error) {
	run, err := one(ctx, tx, "WHERE id = $1 AND computer_id = $2 "+lock, runID, computer.ID)
	if err != nil {
		return Run{}, nil, err
	}
	var may bool // the agent's owner can switch it off during the run
	err = tx.QueryRow(ctx, "SELECT workspace_tools AND archived_at IS NULL AND computer_id = $2 FROM agents WHERE id = $1", run.AgentID, computer.ID).Scan(&may)
	if err != nil || !may || !run.WorkspaceTools || run.State != Working || run.Stopping {
		return run, nil, err
	}
	if allowed, err := s.allowed(ctx, tx, run.WorkspaceID, run.TicketID, run.AgentID, run.StarterID); err != nil || !allowed {
		return run, nil, err
	}
	scope, err := scopeOf(ctx, tx, run.WorkspaceID, run.TicketID)
	return run, scope, err
}

// answer reads what the agent asked for, if the run may have it right now.
func (s *Service) answer(ctx context.Context, tx pgx.Tx, computer computers.Known, runID string, lookup Lookup) (answer Answer, messageID, ticketID string, err error) {
	no := Answer{State: Unavailable}
	run, scope, err := s.ready(ctx, tx, computer, runID, "")
	if err != nil || scope == nil {
		return no, "", "", err
	}
	answer.State = Done
	switch lookup.Kind {
	case searchMessages:
		answer.Messages, answer.More, err = foundMessages(ctx, tx, run, scope, lookup.About)
	case searchTickets:
		answer.Tickets, answer.More, err = foundTickets(ctx, tx, run, scope, lookup.About)
	case readThread:
		answer.Messages, answer.More, messageID, err = thread(ctx, tx, run, scope, lookup.About)
	case readTicket:
		var found FoundTicket
		if found, ticketID, err = ticket(ctx, tx, run, scope, lookup.About); err == nil {
			err = addLabels(ctx, tx, run.WorkspaceID, ticketID, &found)
		}
		answer.Tickets = []FoundTicket{found}
	}
	if errors.Is(err, ErrNotFound) {
		return no, "", "", nil
	}
	return answer, messageID, ticketID, err
}

func foundMessages(ctx context.Context, tx pgx.Tx, run Run, scope *messages.Scope, words string) (list []FoundMessage, more bool, err error) {
	page, err := messages.SearchIn(ctx, tx, run.WorkspaceID, run.StarterID, messages.Search{Words: words, Scope: scope})
	if err != nil {
		return nil, false, err
	}
	results := page.Results[:min(len(page.Results), mostFound)]
	ids := []string{}
	for _, one := range results {
		ids = append(ids, one.ChannelID)
	}
	names, err := namesOf(ctx, tx, "SELECT id::text, name FROM channels WHERE id = ANY ($1::uuid[])", ids)
	if err != nil {
		return nil, false, err
	}
	for _, one := range results {
		text := messages.WithNames(one.Message.Text, one.Message.Mentions)
		found := FoundMessage{ID: one.Message.ID, Channel: names[one.ChannelID], Author: one.Message.AuthorName, Text: text, SentAt: one.Message.SentAt}
		if all := []rune(text); len(all) > foundLimit {
			found.Text, found.Cut = string(all[:foundLimit]), true
		}
		list = append(list, found)
	}
	return list, page.Earlier || len(page.Results) > mostFound, nil
}

func foundTickets(ctx context.Context, tx pgx.Tx, run Run, scope *messages.Scope, words string) (list []FoundTicket, more bool, err error) {
	page, err := tickets.SearchIn(ctx, tx, run.WorkspaceID, run.StarterID, messages.Search{Words: words, Scope: scope}, "")
	if err != nil {
		return nil, false, err
	}
	prefixes, err := prefixesOf(ctx, tx, page.Tickets)
	if err != nil {
		return nil, false, err
	}
	for _, one := range page.Tickets {
		found := foundTicket(one, prefixes)
		found.Description = ""
		list = append(list, found)
	}
	return list, page.Earlier, nil
}

func foundTicket(one tickets.Ticket, prefixes map[string]string) FoundTicket {
	return FoundTicket{
		Name: fmt.Sprintf("%s-%d", prefixes[one.ProjectID], one.Number), Title: one.Title, Description: one.Description,
		Status: string(one.Status), Priority: string(one.Priority), Assignee: one.AssigneeName + one.AgentName, ThreadID: one.ThreadID, // never both
	}
}

// ticket reads one ticket by its name, such as APP-12. A search for a name has it first.
func ticket(ctx context.Context, tx pgx.Tx, run Run, scope *messages.Scope, name string) (FoundTicket, string, error) {
	page, err := tickets.SearchIn(ctx, tx, run.WorkspaceID, run.StarterID, messages.Search{Words: name, Scope: scope}, "")
	if err != nil {
		return FoundTicket{}, "", err
	}
	if len(page.Tickets) == 0 {
		return FoundTicket{}, "", ErrNotFound
	}
	prefixes, err := prefixesOf(ctx, tx, page.Tickets[:1])
	if err != nil {
		return FoundTicket{}, "", err
	}
	found := foundTicket(page.Tickets[0], prefixes)
	if !strings.EqualFold(found.Name, name) {
		return FoundTicket{}, "", ErrNotFound
	}
	found.Description, err = messages.NamesIn(ctx, tx, run.WorkspaceID, found.Description)
	return found, page.Tickets[0].ID, err
}

// addLabels says which labels a ticket has and could have, so that the agent can suggest one.
func addLabels(ctx context.Context, tx pgx.Tx, workspaceID, ticketID string, found *FoundTicket) error {
	rows, _ := tx.Query(ctx, `
		SELECT l.name, EXISTS (SELECT FROM ticket_labels AS has WHERE has.workspace_id = t.workspace_id AND has.ticket_id = t.id AND has.label_id = l.id)
		FROM tickets AS t JOIN labels AS l ON l.workspace_id = t.workspace_id AND l.project_id = t.project_id
		WHERE t.workspace_id = $1 AND t.id = $2 ORDER BY lower(l.name)`, workspaceID, ticketID) // ForEachRow reports the error
	var name string
	var has bool
	_, err := pgx.ForEachRow(rows, []any{&name, &has}, func() error {
		found.ProjectLabels = append(found.ProjectLabels, name)
		if has {
			found.Labels = append(found.Labels, name)
		}
		return nil
	})
	return err
}

// thread reads the thread of a message, as much of its end as an agent gets at the start of a run.
func thread(ctx context.Context, tx pgx.Tx, run Run, scope *messages.Scope, messageID string) (list []FoundMessage, more bool, firstID string, err error) {
	id, ok := uuid(messageID)
	if !ok {
		return nil, false, "", ErrNotFound
	}
	var channelID, channel string
	err = tx.QueryRow(ctx, `
		SELECT c.id::text, c.name, coalesce(m.thread_id, m.id)::text FROM messages AS m JOIN channels AS c ON c.id = m.channel_id
		WHERE m.workspace_id = $1 AND m.id = $2 AND (NOT c.private OR c.id = NULLIF($3, '')::uuid)`, run.WorkspaceID, id, scope.PrivateID).Scan(&channelID, &channel, &firstID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, "", ErrNotFound
	}
	if err != nil {
		return nil, false, "", err
	}
	room := threadLimit
	read, err := messages.ReadThread(ctx, tx, run.WorkspaceID, channelID, run.StarterID, firstID, func(line messages.ThreadLine) bool {
		room -= utf8.RuneCountInString(line.Text)
		return room >= 0
	})
	if errors.Is(err, channels.ErrNotFound) || errors.Is(err, channels.ErrDirect) || errors.Is(err, messages.ErrNotFound) {
		return nil, false, "", ErrNotFound
	}
	replies := 0
	for _, line := range read.Messages {
		if line.Reply {
			replies++
		}
		list = append(list, FoundMessage{ID: line.ID, Channel: channel, Author: line.AuthorName, Text: line.WithNames(), SentAt: line.SentAt})
	}
	return list, replies < read.Replies, firstID, err
}

func prefixesOf(ctx context.Context, tx pgx.Tx, list []tickets.Ticket) (map[string]string, error) {
	ids := []string{}
	for _, one := range list {
		ids = append(ids, one.ProjectID)
	}
	return namesOf(ctx, tx, "SELECT id::text, prefix FROM projects WHERE id = ANY ($1::uuid[])", ids)
}

func namesOf(ctx context.Context, tx pgx.Tx, query string, ids []string) (map[string]string, error) {
	names := map[string]string{}
	rows, _ := tx.Query(ctx, query, ids) // ForEachRow reports the error
	var id, name string
	_, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil })
	return names, err
}

// Used is a line in the list of what an agent asked for.
type Used struct {
	Number               int
	Kind                 string
	About                string
	AskedAt              time.Time
	Done                 bool
	Found                int
	Failed, LimitReached bool `db:"-"`
	// Where it is. Empty if this person can't see it, or it's gone.
	ChannelID, ChannelName, ThreadID string
	ProjectID, TicketID, TicketName  string
}

// WorkspaceUse returns what the agent of a run asked for, for someone who can see the ticket.
func (s *Service) WorkspaceUse(ctx context.Context, workspaceID, userID, runID string) (list []Used, err error) {
	id, ok := uuid(runID)
	if !ok {
		return nil, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		run, err := one(ctx, tx, "WHERE workspace_id = $1 AND id = $2", workspaceID, id)
		if err != nil {
			return err
		}
		if sees, err := s.rights.MaySee(ctx, tx, workspaceID, userID, run.TicketID); err != nil {
			return err
		} else if !sees {
			return ErrNotFound
		}
		rows, _ := tx.Query(ctx, `
			WITH seen AS (SELECT channel_id FROM visible_channels($1, $2))
			SELECT q.number, q.kind, q.about, q.asked_at, q.done, q.found, coalesce(c.id::text, ''), coalesce(c.name, ''), coalesce(m.id::text, ''),
				coalesce(t.project_id::text, ''), coalesce(t.id::text, ''), coalesce(t.name, '')
			FROM run_requests AS q
			LEFT JOIN messages AS m ON m.workspace_id = $1 AND m.id = q.message_id AND m.channel_id IN (SELECT channel_id FROM seen)
			LEFT JOIN channels AS c ON c.id = m.channel_id
			LEFT JOIN LATERAL (
				SELECT t.id, t.project_id, p.prefix || '-' || t.number AS name
				FROM tickets AS t JOIN projects AS p ON p.workspace_id = t.workspace_id AND p.id = t.project_id
				JOIN messages AS f ON f.workspace_id = t.workspace_id AND f.id = t.thread_id
				WHERE t.workspace_id = $1 AND t.id = q.ticket_id AND p.home_channel_id IN (SELECT channel_id FROM seen) AND f.channel_id IN (SELECT channel_id FROM seen)
			) AS t ON true
			WHERE q.run_id = $3 ORDER BY q.number`, workspaceID, userID, id) // CollectRows reports the error
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Used])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list what an agent asked for: %w", err)
	}
	markOutcomes(list)
	return list, nil
}

// markOutcomes keeps the stored failure marker out of the result count and marks each
// exhausted limit once. All read tools share one limit.
func markOutcomes(list []Used) {
	counts := map[string]int{}
	for i, one := range list {
		if one.Found < 0 {
			list[i].Failed = true
			list[i].Found = 0
		}
		same, most := requestLimit(one.Kind)
		counts[same[0]]++
		list[i].LimitReached = counts[same[0]] == most
	}
}
