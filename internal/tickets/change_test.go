package tickets_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/projects"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func to[T any](value T) *T { return &value }

func (s setup) change(t *testing.T, person, ticket string, changes tickets.Changes) tickets.Ticket {
	t.Helper()
	changed, err := s.Change(t.Context(), s.acme, ticket, person, changes)
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

// history describes the changes, oldest first, such as "1 bo status todo>done".
func (s setup) history(t *testing.T, ticket string) (all []string) {
	t.Helper()
	lines, _, err := s.History(t.Context(), s.acme, ticket, s.ana, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range slices.Backward(lines) {
		all = append(all, fmt.Sprintf("%d %s %s %s>%s", line.Number, line.PersonName, line.Field, line.From, line.To))
	}
	return all
}

func TestChangeEveryField(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	first := s.create(t, s.ana, "Login fails")
	other := s.create(t, s.ana, "Other")
	if first.Priority != tickets.None || first.AssigneeID != "" || first.Version != 1 || first.DescriptionVersion != 1 {
		t.Errorf("new: %+v", first)
	}
	if got := s.history(t, first.ID); len(got) != 0 {
		t.Errorf("history of a new ticket: %q", got)
	}

	// Bo isn't in #app, but sees it. That's enough.
	want := first
	want.Title, want.Version = "Login is slow", 2
	if got := s.change(t, s.bo, first.ID, tickets.Changes{Title: to("  Login is slow ")}); got != want {
		t.Errorf("title: %+v", got)
	}
	want.Description, want.DescriptionVersion, want.Version = "On **Mondays**", 2, 3
	if got := s.change(t, s.ana, first.ID, tickets.Changes{Description: to("\nOn **Mondays** "), DescriptionVersion: 1}); got != want {
		t.Errorf("description: %+v", got)
	}
	want.Status, want.Priority, want.AssigneeID, want.AssigneeName, want.Version = tickets.InReview, tickets.Urgent, s.bo, "bo", 4
	all := tickets.Changes{Status: to(tickets.InReview), Priority: to(tickets.Urgent), AssigneeID: to(strings.ToUpper(s.bo))}
	if got := s.change(t, s.ana, first.ID, all); got != want {
		t.Errorf("the rest: %+v", got)
	}
	// The same again changes nothing, not even the history.
	before := s.recorded(t)
	all.Title, all.Description = to("Login is slow"), to("On **Mondays**") // also without a version
	if got := s.change(t, s.bo, first.ID, all); got != want || s.recorded(t) != before {
		t.Errorf("again: %+v", got)
	}
	want.AssigneeID, want.AssigneeName, want.Version = "", "", 5
	if got := s.change(t, s.bo, first.ID, tickets.Changes{AssigneeID: to("")}); got != want {
		t.Errorf("nobody: %+v", got)
	}
	if got, err := s.Get(t.Context(), s.acme, first.ID, s.ana); err != nil || got != want {
		t.Errorf("%+v %v", got, err)
	}

	lines := []string{
		"1 bo title Login fails>Login is slow", "2 ana description >", "3 ana status todo>in_review", "4 ana priority none>urgent",
		"5 ana assignee >bo", "6 bo assignee bo>",
	}
	if got := s.history(t, first.ID); !slices.Equal(got, lines) {
		t.Errorf("history: %q", got)
	}
	if got, err := s.Get(t.Context(), s.acme, other.ID, s.ana); err != nil || got != other || len(s.history(t, other.ID)) != 0 {
		t.Errorf("the other ticket: %+v %v", got, err)
	}
	var kept int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM ticket_changes WHERE concat(old_value, new_value) LIKE '%Mondays%'").Scan(&kept); err != nil || kept != 0 {
		t.Errorf("the history keeps a description: %d %v", kept, err)
	}
}

func TestNobodyOverwritesAnUnseenDescription(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	s.change(t, s.ana, id, tickets.Changes{Description: to("Ana's"), DescriptionVersion: 1})
	s.change(t, s.ana, id, tickets.Changes{Status: to(tickets.Done)}) // this doesn't count
	for _, started := range []int{0, 1, 3} {
		bos := tickets.Changes{Description: to("Bo's"), DescriptionVersion: started, Title: to("Bo's title")}
		if _, err := s.Change(t.Context(), s.acme, id, s.bo, bos); !errors.Is(err, tickets.ErrDescriptionChanged) {
			t.Errorf("from version %d: %v", started, err)
		}
	}
	if got, err := s.Get(t.Context(), s.acme, id, s.bo); err != nil || got.Description != "Ana's" || got.Title != "Login fails" {
		t.Errorf("%+v %v", got, err) // all or nothing
	}
	if got := s.change(t, s.bo, id, tickets.Changes{Description: to("Both"), DescriptionVersion: 2}); got.Description != "Both" || got.DescriptionVersion != 3 {
		t.Errorf("%+v", got)
	}
}

func TestRefusedChanges(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	before := s.recorded(t)
	for name, tt := range map[string]struct {
		changes tickets.Changes
		want    error
	}{
		"no title":         {tickets.Changes{Title: to(" ")}, tickets.ErrInvalidTitle},
		"long description": {tickets.Changes{Description: to(strings.Repeat("x", 10_001)), DescriptionVersion: 1}, tickets.ErrInvalidDescription},
		"status":           {tickets.Changes{Status: to(tickets.Status("later"))}, tickets.ErrInvalidStatus},
		"priority":         {tickets.Changes{Priority: to(tickets.Priority(""))}, tickets.ErrInvalidPriority},
		"not an ID":        {tickets.Changes{AssigneeID: to("bo")}, tickets.ErrInvalidAssignee},
		"nobody's ID":      {tickets.Changes{AssigneeID: to(missing)}, tickets.ErrInvalidAssignee},
		"not a member":     {tickets.Changes{AssigneeID: to(s.cy), Title: to("New")}, tickets.ErrInvalidAssignee},
	} {
		if _, err := s.Change(t.Context(), s.acme, id, s.bo, tt.changes); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, wrong := range []string{missing, "7"} {
		if _, err := s.Change(t.Context(), s.acme, wrong, s.bo, tickets.Changes{Title: to("New")}); !errors.Is(err, tickets.ErrNotFound) {
			t.Errorf("ticket %q: %v", wrong, err)
		}
	}
	if _, err := s.Change(t.Context(), s.acme, id, s.cy, tickets.Changes{Title: to("New")}); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("an outsider: %v", err)
	}
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(t.Context(), s.acme, id, s.bo, tickets.Changes{Title: to("New")}); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("in an archived channel: %v", err)
	}
	if got, err := s.Get(t.Context(), s.acme, id, s.ana); err != nil || got.Version != 1 || len(s.history(t, id)) != 0 || s.recorded(t) != before+1 {
		t.Errorf("%+v %v", got, err) // only the archiving was recorded
	}
}

func TestOnlyPeopleWhoSeeATicketGetIt(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	s.change(t, s.ana, id, tickets.Changes{AssigneeID: &s.bo})

	// Bo loses sight of #app. It stays Bo's ticket, but can't be given to Bo again.
	s.exec(t, onlyMembersSee)
	if got := s.change(t, s.ana, id, tickets.Changes{AssigneeID: &s.bo, Status: to(tickets.Done)}); got.AssigneeID != s.bo || got.Status != tickets.Done {
		t.Errorf("%+v", got)
	}
	s.change(t, s.ana, id, tickets.Changes{AssigneeID: to("")})
	if _, err := s.Change(t.Context(), s.acme, id, s.ana, tickets.Changes{AssigneeID: &s.bo}); !errors.Is(err, tickets.ErrInvalidAssignee) {
		t.Errorf("someone who can't see it: %v", err)
	}
	if _, err := s.channels.Join(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	s.exec(t, "INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ('"+s.acme+"', '"+s.app+"', '"+s.bo+"')")
	s.change(t, s.ana, id, tickets.Changes{AssigneeID: &s.bo})
}

func TestSomeoneWhoWasRemovedGetsNoTicket(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	s.change(t, s.ana, id, tickets.Changes{AssigneeID: &s.bo})
	if err := workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme}, s.ana, s.bo); err != nil {
		t.Fatal(err)
	}
	if got := s.change(t, s.ana, id, tickets.Changes{Title: to("New")}); got.AssigneeName != "bo" {
		t.Errorf("%+v", got) // the ticket keeps the one it had
	}
	s.change(t, s.ana, id, tickets.Changes{AssigneeID: to("")})
	if _, err := s.Change(t.Context(), s.acme, id, s.ana, tickets.Changes{AssigneeID: &s.bo}); !errors.Is(err, tickets.ErrInvalidAssignee) {
		t.Errorf("err=%v, want tickets.ErrInvalidAssignee", err)
	}
	if got := s.history(t, id); got[0] != "1 ana assignee >bo" { // the name stays
		t.Errorf("%q", got)
	}
}

func TestWhenATicketWasFinished(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	finished := func() (at string) {
		if err := s.pool.QueryRow(t.Context(), "SELECT coalesce(finished_at::text, '') FROM tickets WHERE id = $1", id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	status := func(next tickets.Status) string {
		s.change(t, s.ana, id, tickets.Changes{Status: &next})
		return finished()
	}
	if at := status(tickets.InProgress); at != "" {
		t.Errorf("in progress, but finished at %s", at)
	}
	first := status(tickets.Done)
	if first == "" || status(tickets.Cancelled) != first {
		t.Errorf("done at %q, cancelled at %q", first, finished())
	}
	if at := status(tickets.Backlog); at != "" {
		t.Errorf("open again, but finished at %s", at)
	}
	if again := status(tickets.Done); again == "" || again == first {
		t.Errorf("done again at %q", again)
	}
}

// Every change must be in the history, once and in order, however many people change a ticket at once.
func TestManyChangeOneTicket(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "0").ID
	var all sync.WaitGroup
	for n := range 60 {
		all.Go(func() {
			person := []string{s.ana, s.bo}[n%2]
			if _, err := s.Change(t.Context(), s.acme, id, person, tickets.Changes{Title: to(fmt.Sprint(n + 1))}); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	got, err := s.Get(t.Context(), s.acme, id, s.ana)
	if err != nil || got.Version != 61 {
		t.Errorf("%+v %v", got, err)
	}
	newest, earlier, err := s.History(t.Context(), s.acme, id, s.bo, 0)
	if err != nil || !earlier || len(newest) != 50 {
		t.Fatalf("%d lines, earlier=%v %v", len(newest), earlier, err)
	}
	oldest, earlier, err := s.History(t.Context(), s.acme, id, s.bo, int64(newest[49].Number))
	if err != nil || earlier || len(oldest) != 10 {
		t.Fatalf("%d lines, earlier=%v %v", len(oldest), earlier, err)
	}
	title := "0"
	for i, line := range slices.Backward(append(newest, oldest...)) {
		if line.Number != 60-i || line.From != title {
			t.Errorf("line %d: %+v, but the title was %s", 60-i, line, title)
		}
		title = line.To
	}
	if title != got.Title {
		t.Errorf("the history ends with %s, but the title is %s", title, got.Title)
	}
	if _, _, err := s.History(t.Context(), s.acme, missing, s.bo, 0); !errors.Is(err, tickets.ErrNotFound) {
		t.Error(err)
	}
}

// Bo may change it when the request starts, but loses sight of the channel while waiting for it.
func TestLosingSightOfATicketWhileWaiting(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	if _, err := s.channels.Join(t.Context(), s.acme, s.app, s.bo); err != nil {
		t.Fatal(err)
	}
	s.exec(t, onlyMembersSee)
	removing, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer removing.Rollback(t.Context())
	for _, sql := range []string{"SELECT 1 FROM channels WHERE name = 'app' FOR UPDATE", "DELETE FROM channel_members WHERE user_id = '" + s.bo + "'"} {
		if _, err := removing.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.Change(t.Context(), s.acme, id, s.bo, tickets.Changes{Title: to("too late")})
		result <- err
	}()
	s.someoneWaits(t)
	if err := removing.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, tickets.ErrNotFound) || errors.Is(err, projects.ErrNotFound) {
		t.Errorf("err=%v, want tickets.ErrNotFound", err)
	}
}

// Whoever holds a project can rely on its tickets staying as they are.
func TestAChangeWaitsForTheProject(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	holding, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holding.Rollback(t.Context())
	if _, err := holding.Exec(t.Context(), "SELECT 1 FROM projects WHERE id = $1 FOR NO KEY UPDATE", s.web); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.Change(t.Context(), s.acme, id, s.bo, tickets.Changes{Title: to("New")})
		result <- err
	}()
	s.someoneWaits(t)
	if err := holding.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Error(err)
	}
}
