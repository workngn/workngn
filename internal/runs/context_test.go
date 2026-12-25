package runs

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"workbench/internal/tickets"
)

// linked returns what a text has of other tickets, such as "APP-2 parent: Title".
func linked(text Text) (all []string) {
	for _, part := range text.Parts {
		if part.Kind == "linked" {
			all = append(all, part.Ticket+" "+part.About+": "+part.Text+part.Gone)
		}
	}
	return all
}

// privateHome makes a project whose home is a private channel with Ana.
func (w *world) privateHome(prefix string) (projectID, channelID string) {
	w.t.Helper()
	projectID = w.project(prefix)
	channelID = w.text("INSERT INTO channels (workspace_id, name, private) VALUES ($1, lower($2), true) RETURNING id::text", w.acme, prefix)
	w.exec("INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3)", w.acme, channelID, w.ana)
	w.exec("UPDATE projects SET home_channel_id = $2 WHERE id = $1", projectID, channelID)
	return projectID, channelID
}

// Everyone who can see a ticket can read what its agent got. So it only gets linked tickets that all of them
// can see, also if the starter could see more, and also if that changes later.
func TestLinkedTicketsForAnAgent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	secret, _ := w.privateHome("SEC")
	link := func(from, to string, kind tickets.LinkKind) {
		t.Helper()
		if _, err := w.tickets.AddLink(t.Context(), w.acme, from, w.ana, kind, to); err != nil {
			t.Fatal(err)
		}
	}
	name := func(id, title, description string) {
		w.exec("UPDATE tickets SET title = $2, description = $3 WHERE id = $1", id, title, description)
	}
	ticket, parent, other, hidden := w.ticket(w.app), w.ticket(w.app), w.ticket(w.app), w.ticket(secret)
	name(parent, "Paying", "Ask <@person:"+w.bo+">")
	name(other, "Refunds", "")
	name(hidden, "The takeover", "Nobody may know")
	link(ticket, other, tickets.RelatesTo)
	link(ticket, parent, tickets.Parent)
	// AddLink refuses this one. It could be from a time when both had the same readers.
	w.exec("INSERT INTO ticket_links (workspace_id, ticket_id, kind, other_id) VALUES ($1, least($2::uuid, $3::uuid), 'relates', greatest($2::uuid, $3::uuid))", w.acme, ticket, hidden)

	offered, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticket, w.claude, "", nil)
	want := []string{"APP-2 parent: Paying\n\nAsk @Bo", "APP-3 relates_to: Refunds"}
	if err != nil || !slices.Equal(linked(offered.Gets), want) {
		t.Fatalf("%q, %v", linked(offered.Gets), err)
	}
	before := w.yes(ticket, w.claude, w.ana)
	name(parent, "Paying", "Something else")
	if after := w.yes(ticket, w.claude, w.ana); *after == *before {
		t.Error("the yes is the same for another linked text")
	}
	run, err := w.start(ticket, w.claude, w.ana)
	if err != nil {
		t.Fatal(err)
	}

	// While the run waits, one gets another text, and the other becomes private.
	name(parent, "Paying", "The password is hunter2")
	_, closed := w.privateHome("OLD")
	w.exec("UPDATE messages SET channel_id = $2 WHERE id = (SELECT thread_id FROM tickets WHERE id = $1)", other, closed)
	taken, err := w.runs.Take(t.Context(), w.laptop, w.taking())
	if err != nil || taken == nil || taken.ID != run.ID {
		t.Fatal(taken, err)
	}
	got, err := w.runs.ForAgent(t.Context(), *taken)
	if want := []string{" : changed", " : changed"}; err != nil || !slices.Equal(linked(got), want) {
		t.Errorf("%q, %v", linked(got), err)
	}
	if err := w.runs.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := w.text("SELECT count(*)::text FROM run_parts WHERE kind = 'linked' AND text <> ''"); left != "0" {
		t.Error("the texts are still in the database")
	}
}

// Within one private channel, everyone sees both tickets.
func TestLinkedTicketsOfOnePrivateChannel(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	secret, _ := w.privateHome("SEC")
	ticket, other, open := w.ticket(secret), w.ticket(secret), w.ticket(w.app)
	w.exec("UPDATE tickets SET description = repeat('x', $2) WHERE id = $1", other, linkedLimit)
	w.exec("INSERT INTO ticket_links (workspace_id, ticket_id, kind, other_id) VALUES ($1, $2, 'blocks', $3), ($1, $2, 'blocks', $4)", w.acme, ticket, other, open)
	offered, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticket, w.claude, "", nil)
	want := []string{"SEC-2 blocks: Do it" + tooLong, "APP-1 blocks: Do it"}
	got := linked(offered.Gets)
	slices.Sort(got)
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%.200q, %v", got, err)
	}
}

// The computer sends the project's file before the agent gets it, and everyone here can read it.
func TestTheProjectsOwnFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	waits := w.waiting()
	save := func(name, text string) error {
		return w.runs.SaveProjectFile(t.Context(), w.laptop, waits.ID, name, text)
	}
	if err := save("CLAUDE.md", "Use tabs"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no computer has it yet: %v", err)
	}
	run, err := w.runs.Take(t.Context(), w.laptop, w.taking())
	if err != nil || run == nil {
		t.Fatal(run, err)
	}
	for _, bad := range [][2]string{{"", "x"}, {"a\u202e.md", "x"}, {"CLAUDE.md", " "}, {"CLAUDE.md", "a\x00"}, {"CLAUDE.md", strings.Repeat("x", projectLimit+1)}} {
		if err := save(bad[0], bad[1]); !errors.Is(err, ErrInvalidResult) {
			t.Errorf("%.20q: %v", bad, err)
		}
	}
	if err := w.runs.SaveProjectFile(t.Context(), w.computer(w.ana), run.ID, "CLAUDE.md", "Mine"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another computer: %v", err)
	}
	for range 2 {
		if err := save("CLAUDE.md", "Use tabs"); err != nil {
			t.Fatal(err)
		}
	}
	if err := save("CLAUDE.md", "Use spaces"); !errors.Is(err, ErrInvalidResult) {
		t.Errorf("another text: %v", err)
	}
	sent, err := w.runs.Sent(t.Context(), w.acme, w.bo, run.ID)
	if err != nil || len(sent.Parts) < 2 || sent.Parts[1].Kind != "project" || sent.Parts[1].About != "CLAUDE.md" || sent.Parts[1].Text != "Use tabs" {
		t.Errorf("%+v, %v", sent, err)
	}
	w.end(*run, Result{State: Finished})
	if err := save("CLAUDE.md", "Use tabs"); !errors.Is(err, ErrOver) {
		t.Errorf("after the end: %v", err)
	}
}
