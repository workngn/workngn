package runs

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/members"
	"workbench/internal/projects"
	"workbench/internal/tickets"
)

// suggests returns the state of the answer.
func (w *curious) suggests(run Run, number int, name string, change tickets.Suggested) string {
	w.t.Helper()
	answer, err := w.runs.LookUp(w.t.Context(), w.laptop, run.ID, Lookup{Number: number, Kind: suggestChange, About: name, Change: change})
	if err != nil {
		return "error: " + err.Error()
	}
	return string(answer.State)
}

// open returns what waits on a ticket, one text for each suggestion.
func (w *curious) open(ticketID, personID string) (all []string) {
	w.t.Helper()
	list, err := w.withRuns().Suggestions(w.t.Context(), w.acme, ticketID, personID)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, one := range list {
		line := one.AgentName
		for _, change := range one.Changes {
			line += "; " + change.Field + ": " + change.From + " > " + change.To
			if change.Outdated {
				line += " (outdated)"
			}
		}
		all = append(all, line)
	}
	return all
}

// firstOpen is the ID of the suggestion that waits longest on a ticket.
func (w *curious) firstOpen(ticketID string) string {
	w.t.Helper()
	return w.text("SELECT id::text FROM ticket_suggestions WHERE ticket_id = $1 AND state = 'open' ORDER BY made_at LIMIT 1", ticketID)
}

func (w *curious) decides(personID, ticketID, suggestionID string, accept bool, stop ...string) (tickets.Ticket, error) {
	return w.withRuns().Decide(w.t.Context(), w.acme, ticketID, personID, suggestionID, accept, strings.Join(stop, ""))
}

func (w *curious) refuses(what string, want, got error) {
	w.t.Helper()
	if !errors.Is(got, want) {
		w.t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func (w *curious) label(projectID, name string) string {
	w.t.Helper()
	made, err := projects.New(w.pool, w.log).CreateLabel(w.t.Context(), w.acme, projectID, w.ana, newID(), name, "teal")
	if err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

func TestAPersonAcceptsWhatAnAgentSuggests(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	other := w.ticketIn(w.app, "Two")
	bug, old := w.label(w.app, "Bug"), w.label(w.app, "Old")
	if _, err := w.tickets.Change(t.Context(), w.acme, other, w.ana, tickets.Changes{AddLabels: []string{old}}); err != nil {
		t.Fatal(err)
	}
	before, told := w.text("SELECT t::text FROM tickets AS t WHERE id = $1", other), w.text("SELECT count(*)::text FROM inbox_items")
	all := tickets.Suggested{Title: "Two, but better", Description: "Ask <@person:" + w.bo + ">", Status: tickets.InReview, Priority: tickets.High, AddLabel: "bug", RemoveLabel: "Old"}
	w.expectWrite("a suggestion", w.suggests(run, 1, "app-2", all), "done")
	w.expectWrite("the answer got lost", w.suggests(run, 1, "app-2", all), "done")
	w.expectWrite("nothing changes", w.text("SELECT t::text FROM tickets AS t WHERE id = $1", other), before)
	w.expectWrite("nobody is told", w.text("SELECT count(*)::text FROM inbox_items"), told)
	w.same("what waits", w.open(other, w.bo), "Claude; title: Two > Two, but better; description: About zebras > Ask @Bo; status: todo > in_review; priority: none > high; labels:  > Bug; labels: Old > ")

	changed, err := w.decides(w.bo, other, w.firstOpen(other), true)
	if err != nil || changed.Title != "Two, but better" || changed.Description != "Ask @Bo" || changed.Status != tickets.InReview || changed.Priority != tickets.High || changed.LabelIDs != bug {
		t.Errorf("%+v, %v", changed, err)
	}
	w.same("nothing waits", w.open(other, w.bo))
	lines, _, err := w.tickets.History(t.Context(), w.acme, other, w.ana, 0)
	if err != nil || len(lines) != 7 {
		t.Fatal(lines, err)
	}
	for _, line := range lines[:6] {
		if line.PersonName != "Bo" || line.AgentName != "" || line.SuggesterName != "Claude" {
			t.Errorf("%+v", line)
		}
	}
	if lines[6].SuggesterName != "" {
		t.Errorf("Ana's own change: %+v", lines[6])
	}
	use, err := w.runs.WorkspaceUse(t.Context(), w.acme, w.ana, run.ID)
	if err != nil || len(use) != 1 || !use[0].Done || use[0].TicketName != "APP-2" {
		t.Errorf("the list: %+v, %v", use, err)
	}

	w.expectWrite("another", w.suggests(run, 2, "APP-2", tickets.Suggested{Status: tickets.Done}), "done")
	waits := w.firstOpen(other)
	if after, err := w.decides(w.ana, other, waits, false); err != nil || after.Version != changed.Version {
		t.Errorf("declined: %+v, %v", after, err)
	}
	_, err = w.decides(w.bo, other, waits, true)
	w.refuses("after someone declined", tickets.ErrDecided, err)
}

func TestAnAgentSuggestsOnlyWhereTheSamePeopleSeeBoth(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	sec, oth := w.projectIn("SEC", w.secret), w.projectIn("OTH", w.other)
	mine := w.ticketIn(w.app, "One")
	hidden, elsewhere, public := w.ticketIn(sec, "Hidden"), w.ticketIn(oth, "Elsewhere"), w.ticketIn(w.app, "Two")
	inside := w.ticketIn(sec, "Inside")
	mixed := w.ticketIn(w.app, "Mixed")
	w.exec("UPDATE messages SET channel_id = $2 WHERE id = (SELECT thread_id FROM tickets WHERE id = $1)", mixed, w.other)
	done := tickets.Suggested{Status: tickets.Done}

	run := w.works(w.app, mine)
	w.expectWrite("its own ticket", w.suggests(run, 1, "APP-1", done), "not-available")
	w.expectWrite("a private ticket", w.suggests(run, 2, "SEC-1", done), "not-available")
	w.expectWrite("a private thread", w.suggests(run, 3, "APP-3", done), "not-available")
	w.expectWrite("no such ticket", w.suggests(run, 4, "APP-99", done), "not-available")
	w.expectWrite("no such label", w.suggests(run, 5, "APP-2", tickets.Suggested{AddLabel: "Bug"}), "not-available")
	w.expectWrite("nothing new", w.suggests(run, 6, "APP-2", tickets.Suggested{Status: tickets.Todo}), "not-available")
	w.expectWrite("a public ticket", w.suggests(run, 7, "APP-2", done), "done")
	w.end(run, Result{State: Finished})

	// From a private channel, a suggestion on a public ticket would tell everyone.
	run = w.works(sec, inside)
	w.expectWrite("out of the private channel", w.suggests(run, 1, "APP-2", done), "not-available")
	w.expectWrite("into another one", w.suggests(run, 2, "OTH-1", done), "not-available")
	w.expectWrite("inside the same", w.suggests(run, 3, "SEC-1", done), "done")
	w.expectWrite("only these two", w.text("SELECT count(*)::text FROM ticket_suggestions WHERE ticket_id IN ($1, $2, $3, $4)", public, hidden, elsewhere, mixed), "2")

	cy, _, err := accounts.New(w.pool, true).SignUp(t.Context(), "Cy", "cy@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	w.exec("INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, cy.ID)
	_, err = w.withRuns().Suggestions(t.Context(), w.acme, hidden, cy.ID)
	w.refuses("Cy looks", tickets.ErrNotFound, err)
	waits := w.firstOpen(hidden)
	_, err = w.decides(cy.ID, hidden, waits, true)
	w.refuses("Cy accepts", tickets.ErrNotFound, err)
	_, err = w.decides(cy.ID, public, waits, true)
	w.refuses("Cy accepts it for another ticket", tickets.ErrNoSuggestion, err)

	// Everything is checked again when a person decides.
	w.exec("DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2", w.secret, w.ana)
	w.same("the starter has left the channel", w.open(hidden, w.bo))
	_, err = w.decides(w.bo, hidden, waits, true)
	w.refuses("the starter has left the channel", tickets.ErrNoSuggestion, err)
	w.exec("UPDATE messages SET channel_id = $2 WHERE id = (SELECT thread_id FROM tickets WHERE id = $1)", mine, w.other)
	w.same("the run's ticket has become private", w.open(public, w.bo))
	_, err = w.decides(w.bo, public, w.firstOpen(public), true)
	w.refuses("the run's ticket has become private", tickets.ErrNoSuggestion, err)
	w.expectWrite("nothing changed", w.text("SELECT count(*)::text FROM tickets WHERE status = 'done'"), "0")
}

func TestASuggestionNeverOverwritesALaterChange(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	other := w.ticketIn(w.app, "Two")
	bug := w.label(w.app, "Bug")
	text := func(s string) *string { return &s }
	high := tickets.High
	for i, one := range []struct {
		what    string
		wanted  tickets.Suggested
		between tickets.Changes
		waits   string
	}{
		{"title", tickets.Suggested{Title: "The agent's", Status: tickets.Done}, tickets.Changes{Title: text("Ana's")}, "Claude; title: Ana's > The agent's (outdated); status: todo > done"},
		{"description", tickets.Suggested{Description: "The agent's"}, tickets.Changes{Description: text("Ana's"), DescriptionVersion: 1}, "Claude; description: Ana's > The agent's (outdated)"},
		{"priority", tickets.Suggested{Priority: tickets.Low}, tickets.Changes{Priority: &high}, "Claude; priority: high > low (outdated)"},
	} {
		w.expectWrite(one.what, w.suggests(run, 1+i, "APP-2", one.wanted), "done")
		before, err := w.tickets.Change(t.Context(), w.acme, other, w.ana, one.between)
		if err != nil {
			t.Fatal(err)
		}
		w.same(one.what, w.open(other, w.bo), one.waits)
		_, err = w.decides(w.bo, other, w.firstOpen(other), true)
		w.refuses(one.what, tickets.ErrOutdated, err)
		if after, err := w.tickets.Get(t.Context(), w.acme, other, w.bo); err != nil || after != before {
			t.Errorf("%s: %+v, %v", one.what, after, err)
		}
		if _, err := w.decides(w.bo, other, w.firstOpen(other), false); err != nil {
			t.Errorf("%s: %v", one.what, err)
		}
	}

	// Another field may change, and the same label may be there already.
	w.expectWrite("a label", w.suggests(run, 9, "APP-2", tickets.Suggested{AddLabel: "Bug"}), "done")
	if _, err := w.tickets.Change(t.Context(), w.acme, other, w.ana, tickets.Changes{Title: text("Again"), AddLabels: []string{bug}}); err != nil {
		t.Fatal(err)
	}
	if after, err := w.decides(w.bo, other, w.firstOpen(other), true); err != nil || after.LabelIDs != bug || after.Title != "Again" {
		t.Errorf("a label: %+v, %v", after, err)
	}
	w.expectWrite("a label that goes", w.suggests(run, 10, "APP-2", tickets.Suggested{RemoveLabel: "Bug", Status: tickets.Done}), "done")
	w.exec("DELETE FROM labels WHERE id = $1", bug)
	_, err := w.decides(w.bo, other, w.firstOpen(other), true)
	w.refuses("the label is gone", tickets.ErrOutdated, err)
}

func TestASuggestionStartsNoAgent(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	other := w.ticketIn(w.app, "Two")
	backlog := tickets.Backlog
	if _, err := w.withRuns().Change(t.Context(), w.acme, other, w.ana, tickets.Changes{Status: &backlog, AgentID: &w.claude}); err != nil {
		t.Fatal(err)
	}
	w.expectWrite("a suggestion", w.suggests(run, 1, "APP-2", tickets.Suggested{Status: tickets.Todo}), "done")
	_, err := w.decides(w.ana, other, w.firstOpen(other), true)
	w.refuses("it would start Claude", ErrNeedsYes, err)
	w.expectWrite("one run, and still in the backlog", w.text("SELECT (SELECT count(*) FROM runs) || ' ' || status FROM tickets WHERE id = $1", other), "1 backlog")
	w.same("it still waits", w.open(other, w.ana), "Claude; status: backlog > todo")

	w.exec("UPDATE members SET removed_at = now() WHERE user_id = $1", w.bo)
	_, err = w.decides(w.bo, other, w.firstOpen(other), true)
	w.refuses("someone who was removed", members.ErrNotFound, err)
}

func TestASuggestionStopsNoAgentWithoutAYes(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	helper, two := w.works(w.app, w.ticketIn(w.app, "One")), w.ticketIn(w.app, "Two")
	w.expectWrite("a suggestion", w.suggests(helper, 1, "APP-2", tickets.Suggested{Status: tickets.Done}), "done")
	w.end(helper, Result{State: Finished})
	run := w.works(w.app, two)
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", two, run.AgentID)
	waits := w.firstOpen(run.TicketID)
	_, err := w.decides(w.bo, run.TicketID, waits, true)
	w.refuses("without a yes", ErrStopNeedsYes, err)
	if now := w.now(run); now.State != Working || now.Stopping || w.firstOpen(run.TicketID) != waits {
		t.Errorf("it stopped, or the suggestion is gone: %+v", now)
	}
	if _, err := w.decides(w.bo, run.TicketID, waits, true, run.ID); err != nil || !w.now(run).Stopping {
		t.Errorf("with a yes: %v, %+v", err, w.now(run))
	}
}

func TestWhatAnAgentCantSuggest(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	w.ticketIn(w.app, "Two")
	status := tickets.Suggested{Status: tickets.Done}
	for name, wrong := range map[string]Lookup{
		"nothing":            {Number: 1, Kind: suggestChange, About: "APP-2"},
		"no ticket":          {Number: 1, Kind: suggestChange, Change: status},
		"a made-up status":   {Number: 1, Kind: suggestChange, About: "APP-2", Change: tickets.Suggested{Status: "deleted"}},
		"a made-up priority": {Number: 1, Kind: suggestChange, About: "APP-2", Change: tickets.Suggested{Priority: "top"}},
		"a long title":       {Number: 1, Kind: suggestChange, About: "APP-2", Change: tickets.Suggested{Title: strings.Repeat("a", 201)}},
		"a long description": {Number: 1, Kind: suggestChange, About: "APP-2", Change: tickets.Suggested{Description: strings.Repeat("a", 10_001)}},
		"a comment with one": {Number: 1, Kind: comment, Text: "Hello", Change: status},
	} {
		_, err := w.runs.LookUp(t.Context(), w.laptop, run.ID, wrong)
		w.refuses(name, ErrInvalidLookup, err)
	}
	_, err := w.runs.LookUp(t.Context(), w.computer(w.ana), run.ID, Lookup{Number: 1, Kind: suggestChange, About: "APP-2", Change: status})
	w.refuses("another computer", ErrNotFound, err)

	var all sync.WaitGroup
	for i := range 2 * suggestionsPerRun {
		all.Go(func() { w.suggests(run, 100+i, "APP-2", status) })
	}
	all.Wait()
	w.expectWrite("ten for each run", w.text("SELECT count(*)::text FROM ticket_suggestions"), "10")
	w.expectWrite("one more", w.suggests(run, 200, "APP-2", status), "limit")
	w.end(run, Result{State: Finished})
	_, err = w.runs.LookUp(t.Context(), w.laptop, run.ID, Lookup{Number: 201, Kind: suggestChange, About: "APP-2", Change: status})
	w.refuses("after the end", ErrOver, err)
}

// Two people decide at the same moment, while someone else changes the ticket and the agent suggests more.
// Each suggestion is decided once, and an accepted one never overwrites what came in between.
func TestTwoPeopleDecideAtOnce(t *testing.T) {
	t.Parallel()
	w := newCurious(t)
	run := w.works(w.app, w.ticketIn(w.app, "One"))
	other := w.ticketIn(w.app, "Two")
	for round, end := 0, time.Now().Add(5*time.Second); round < suggestionsPerRun-1 && time.Now().Before(end); round++ {
		title := "Agent " + string(rune('A'+round))
		w.expectWrite("a suggestion", w.suggests(run, 1+round, "APP-2", tickets.Suggested{Title: title}), "done")
		waits := w.firstOpen(other)
		var all sync.WaitGroup
		var results [3]error
		all.Go(func() { _, results[0] = w.decides(w.ana, other, waits, true) })
		all.Go(func() { _, results[1] = w.decides(w.bo, other, waits, false) })
		all.Go(func() {
			own := "Bo " + string(rune('A'+round))
			_, results[2] = w.withRuns().Change(t.Context(), w.acme, other, w.bo, tickets.Changes{Title: &own})
		})
		all.Wait()
		accepted, declined := results[0] == nil, results[1] == nil
		if results[2] != nil || accepted == declined { // whoever is second learns it, or the suggestion is outdated
			t.Fatalf("round %d: %v", round, results)
		}
		// Bo's own change came last or before the suggestion was refused. So it's never lost silently.
		overwritten := w.text(`SELECT count(*)::text FROM ticket_changes AS c JOIN ticket_changes AS b ON b.ticket_id = c.ticket_id AND b.number = c.number - 1
			WHERE c.suggested_by IS NOT NULL AND c.old_value = $1`, "Bo "+string(rune('A'+round)))
		w.expectWrite("overwritten", overwritten, "0")
		w.expectWrite("nothing waits", w.text("SELECT count(*)::text FROM ticket_suggestions WHERE state = 'open'"), "0")
	}
}
