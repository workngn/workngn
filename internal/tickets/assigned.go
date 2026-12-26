package tickets

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"workbench/internal/inbox"
)

// assigned is the kind of the item that tells somebody that a ticket is theirs now.
const assigned = "ticket_assigned"

// RunEnded is the kind of the item that tells somebody how a run ended that they started. Its About is
// like the one of a ticket, with a slash and the run's number after it.
const RunEnded = "run_ended"

// RunAccepted is the kind of the item that tells the owner of a computer that someone accepted the work on it.
// Its About is the same.
const RunAccepted = "run_accepted"

const toMerge = ". It's ready to merge"

// RunAsks is the kind of the item that tells somebody that a run which they started waits for an answer. Its
// About is the same.
const RunAsks = "run_asks"

// RunAnswered keeps the answerer's name in Done items with the same link.
const RunAnswered = "run_answered"

// tellAssignees puts a ticket into the inbox of its new assignee, unless they took it themselves. The one
// before loses their item, also if it's done. Agents have no inbox.
//
// The ticket's channels are locked, so nobody can lose sight of it at the same moment and keep the item.
// Only items may be locked after this.
func tellAssignees(ctx context.Context, tx pgx.Tx, workspaceID, userID, home string, before, after Ticket) error {
	about := after.ProjectID + "/" + after.ID // what the page needs to open it
	if before.AssigneeID == after.AssigneeID {
		// A finished ticket doesn't wait for anyone, whoever finished it. Its line stays among the done ones.
		if after.AssigneeID == "" || !after.Status.finished() || before.Status.finished() {
			return nil
		}
		return inbox.Settle(ctx, tx, workspaceID, assigned, about, after.AssigneeID)
	}
	if before.AssigneeID != "" {
		if err := inbox.EndAbout(ctx, tx, workspaceID, assigned, about, before.AssigneeID); err != nil {
			return err
		}
	}
	if after.AssigneeID == "" || after.AssigneeID == userID {
		return nil
	}
	return tellTicket(ctx, tx, workspaceID, userID, home, after, assigned, after.AssigneeID)
}

// A change between Done and Cancelled replaces the previous item, even if it was marked as done.
func tellCreator(ctx context.Context, tx pgx.Tx, workspaceID, userID, home string, before, after Ticket) error {
	if before.Status.finished() {
		if err := inbox.EndAbout(ctx, tx, workspaceID, inbox.TicketFinished, after.ProjectID+"/"+after.ID, after.CreatorID); err != nil {
			return err
		}
	}
	if !after.Status.finished() || after.CreatorID == userID {
		return nil
	}
	return tellTicket(ctx, tx, workspaceID, userID, home, after, inbox.TicketFinished, after.CreatorID)
}

func tellTicket(ctx context.Context, tx pgx.Tx, workspaceID, userID, home string, after Ticket, kind, recipient string) error {
	var name, prefix string
	err := tx.QueryRow(ctx, "SELECT u.name, p.prefix FROM users AS u, projects AS p WHERE u.id = $1 AND p.workspace_id = $2 AND p.id = $3",
		userID, workspaceID, after.ProjectID).Scan(&name, &prefix)
	if err != nil {
		return fmt.Errorf("read the name and ticket prefix for the inbox: %w", err)
	}
	number := fmt.Sprintf("%s-%d", prefix, after.Number)
	line := name + " assigned " + number + " to you"
	if kind == inbox.TicketFinished {
		verb := "finished"
		if after.Status == Cancelled {
			verb = "cancelled"
		}
		line = name + " " + verb + " " + number
	}
	news := inbox.News{
		Kind: kind, People: []string{recipient}, By: userID, ChannelID: home,
		About: after.ProjectID + "/" + after.ID, Text: line, // without the title, see WithTitles
	}
	if after.ChannelID != home {
		news.OtherID = after.ChannelID
	}
	return inbox.Add(ctx, tx, workspaceID, news)
}

// WithTitles adds the titles to the lines of the tickets in a person's inbox, as they are now. The inbox
// has no copy, because somebody may have changed a title that said too much. If the person can't see a
// ticket any more, its line stays without one.
func (s *Service) WithTitles(ctx context.Context, workspaceID, userID string, items []*inbox.Item) error {
	of := map[string][]*inbox.Item{} // several runs can be about one ticket
	byThread := map[string][]*inbox.Item{}
	var ids, threads, ended []string
	for _, item := range items {
		if item.Kind == memberLeft {
			if err := s.addCount(ctx, workspaceID, userID, item); err != nil {
				return err
			}
			continue
		}
		if item.Kind == inbox.Reply && item.ThreadID != "" {
			byThread[item.ThreadID] = append(byThread[item.ThreadID], item)
			threads = append(threads, item.ThreadID)
			continue
		}
		if item.Kind == RunEnded {
			ended = append(ended, item.About)
		}
		parts := strings.Split(item.About, "/")
		if len(parts) > 1 && (item.Kind == assigned || item.Kind == inbox.TicketFinished || item.Kind == RunEnded || item.Kind == RunAsks || item.Kind == RunAnswered || item.Kind == RunAccepted) {
			id := parts[1]
			of[id] = append(of[id], item)
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 && len(threads) == 0 {
		return nil
	}
	rows, _ := s.db.Query(ctx, `SELECT t.id::text, t.thread_id::text, p.prefix, t.number, t.title,
		(SELECT jsonb_object_agg(r.number, u.name || CASE WHEN r.accepted_by IS NOT NULL
			THEN ' accepted the result.' ELSE ' stopped the run.' END)
		 FROM runs AS r JOIN users AS u ON u.id = coalesce(r.accepted_by, CASE WHEN r.state = 'stopped' THEN r.stop_asked_by END)
		 WHERE r.workspace_id = t.workspace_id AND r.ticket_id = t.id
			AND concat(r.project_id, '/', r.ticket_id, '/', r.number) = ANY($5::text[]))`+
		ticketTables+visibleTicket+" AND (t.id = ANY($3::uuid[]) OR t.thread_id = ANY($4::uuid[]))", workspaceID, userID, ids, threads, ended) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		ID, ThreadID, Prefix string
		Number               int
		Title                string
		Decisions            map[string]string
	}])
	if err != nil {
		return fmt.Errorf("read the titles for the inbox: %w", err)
	}
	for _, ticket := range list {
		for _, item := range byThread[ticket.ThreadID] {
			item.Text = fmt.Sprintf("%s-%d: %s", ticket.Prefix, ticket.Number, ticket.Title)
		}
		for _, item := range of[ticket.ID] {
			line, end := item.Text, ""
			if item.Kind == RunAccepted {
				line, end = strings.TrimSuffix(line, toMerge), toMerge
			}
			if parts := strings.Split(item.About, "/"); item.Kind == RunEnded && len(parts) == 3 {
				if decision := ticket.Decisions[parts[2]]; decision != "" {
					end = ". " + decision
				}
			}
			item.Text = line + ": " + ticket.Title + end
		}
	}
	return nil
}
