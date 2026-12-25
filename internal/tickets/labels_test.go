package tickets_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/projects"
	"workbench/internal/tickets"
)

func (s setup) label(t *testing.T, name string) (id string) {
	t.Helper()
	label, err := s.projects.CreateLabel(t.Context(), s.acme, s.web, s.ana, newID(), name, "teal")
	if err != nil {
		t.Fatal(err)
	}
	return label.ID
}

func TestLabelsOfATicket(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id, bug, slow := s.create(t, s.ana, "Login fails").ID, s.label(t, "Bug"), s.label(t, "Slow")
	if got := s.change(t, s.bo, id, tickets.Changes{AddLabels: []string{slow, bug, bug}}); strings.Count(got.LabelIDs, ",") != 1 || got.Version != 2 {
		t.Errorf("two labels: %+v", got)
	}
	before := s.recorded(t)
	if got := s.change(t, s.bo, id, tickets.Changes{AddLabels: []string{bug}}); got.Version != 2 || s.recorded(t) != before {
		t.Errorf("one that it has: %+v", got)
	}
	if got := s.change(t, s.ana, id, tickets.Changes{RemoveLabels: []string{bug}}); got.LabelIDs != slow || got.Version != 3 {
		t.Errorf("one less: %+v", got)
	}
	want := `["1 bo labels >Bug" "2 bo labels >Slow" "3 ana labels Bug>"]`
	if got := fmt.Sprintf("%q", s.history(t, id)); got != want {
		t.Errorf("history: %s", got)
	}

	// A label that somebody deletes leaves a line on the tickets that had it, and only there.
	other, gone := s.create(t, s.ana, "Search is slow").ID, s.label(t, "Gone")
	s.change(t, s.ana, id, tickets.Changes{AddLabels: []string{gone}})
	if err := s.projects.DeleteLabel(t.Context(), s.acme, s.web, s.bo, gone); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(t.Context(), s.acme, id, s.ana); err != nil || got.LabelIDs != slow || got.Version != 5 {
		t.Errorf("after deleting a label: %+v, %v", got, err)
	}
	if got := s.history(t, id); got[len(got)-1] != "5 bo labels Gone>" {
		t.Errorf("history after deleting a label: %q", got)
	}
	if got := s.history(t, other); len(got) != 0 {
		t.Errorf("history of a ticket without the label: %q", got)
	}

	// Labels of other projects, deleted ones, and texts that aren't IDs. The title stays too.
	for _, wrong := range []string{newID(), "x"} {
		_, err := s.Change(t.Context(), s.acme, id, s.ana, tickets.Changes{Title: to("New"), AddLabels: []string{slow, wrong}})
		if !errors.Is(err, tickets.ErrInvalidLabel) {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	if got, _ := s.Get(t.Context(), s.acme, id, s.ana); got.Title != "Login fails" || got.LabelIDs != slow {
		t.Errorf("after refusals: %+v", got)
	}

	// An archived home channel makes everything read-only.
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if err := s.projects.DeleteLabel(t.Context(), s.acme, s.web, s.ana, slow); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("in an archived project: %v", err)
	}
}

// Two people add different labels at once. Both stay. Someone deletes a label while it's being added:
// the ticket has it or not, but nothing breaks.
func TestLabelsAtOnce(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	var all sync.WaitGroup
	for n := range 10 {
		label := s.label(t, fmt.Sprint("Label ", n))
		for _, person := range []string{s.ana, s.bo} {
			all.Go(func() {
				if _, err := s.Change(t.Context(), s.acme, id, person, tickets.Changes{AddLabels: []string{label}}); err != nil && !errors.Is(err, tickets.ErrInvalidLabel) {
					t.Error(err)
				}
			})
		}
		if n%2 == 0 {
			all.Go(func() {
				if err := s.projects.DeleteLabel(t.Context(), s.acme, s.web, s.bo, label); err != nil {
					t.Error(err)
				}
			})
		}
	}
	all.Wait()
	if got := s.list(t, s.ana)[0].LabelIDs; strings.Count(got, ",") != 4 {
		t.Errorf("labels: %q", got)
	}
	same := make(chan error, 2)
	for range 2 {
		all.Go(func() {
			_, err := s.projects.CreateLabel(t.Context(), s.acme, s.web, s.ana, newID(), "Same", "pink")
			same <- err
		})
	}
	all.Wait()
	if one, two := <-same, <-same; (one == nil) == (two == nil) || !errors.Is(errors.Join(one, two), projects.ErrLabelTaken) {
		t.Errorf("the same name twice: %v, %v", one, two)
	}
}

func TestRecent(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for _, title := range []string{"Open", "Fresh", "Old", "Older"} {
		id := s.create(t, s.ana, title).ID
		switch title {
		case "Fresh", "Old":
			s.change(t, s.ana, id, tickets.Changes{Status: to(tickets.Done)})
		case "Older":
			s.change(t, s.ana, id, tickets.Changes{Status: to(tickets.Cancelled)})
		}
	}
	s.exec(t, "UPDATE tickets SET finished_at = now() - interval '13 days' WHERE title = 'Fresh'")
	s.exec(t, "UPDATE tickets SET finished_at = now() - interval '15 days' WHERE title IN ('Old', 'Older')")
	list, older, err := s.Recent(t.Context(), s.acme, s.web, s.bo)
	if err != nil || older[tickets.Done] != 1 || older[tickets.Cancelled] != 1 || len(list) != 2 || list[0].Title != "Fresh" || list[1].Title != "Open" {
		t.Errorf("%v older, %+v, %v", older, list, err)
	}
	if all := s.list(t, s.bo); len(all) != 4 {
		t.Errorf("all: %+v", all)
	}
	s.makePrivate(t, s.app)
	if _, _, err := s.Recent(t.Context(), s.acme, s.web, s.bo); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("from outside: %v", err)
	}
}
