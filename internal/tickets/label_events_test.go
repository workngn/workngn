package tickets_test

import (
	"testing"

	"workbench/internal/events"
	"workbench/internal/tickets"
)

func TestLabelDeletionEvents(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	used, unused := s.label(t, "Bug"), s.label(t, "Slow")
	for _, title := range []string{"Login fails", "Search fails"} {
		id := s.create(t, s.ana, title).ID
		s.change(t, s.ana, id, tickets.Changes{AddLabels: []string{used}})
	}

	for _, label := range []string{unused, used} {
		before, err := s.log.Last(ctx, s.acme)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.projects.DeleteLabel(ctx, s.acme, s.web, s.bo, label); err != nil {
			t.Fatal(err)
		}
		list, err := s.log.After(ctx, s.acme, before)
		if err != nil {
			t.Fatal(err)
		}
		counts := map[events.Kind]int{}
		for _, event := range list {
			if event.ChannelID != s.app {
				t.Errorf("update outside the home channel: %+v", event)
			}
			counts[event.Kind]++
		}
		want := 0
		if label == used {
			want = 1
		}
		if len(list) != 1+want || counts[events.ProjectsChanged] != 1 || counts[events.TicketsChanged] != want {
			t.Errorf("want one project update and %d ticket updates, got %+v", want, list)
		}
	}
}
