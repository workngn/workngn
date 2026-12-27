package tickets_test

import (
	"testing"

	"workbench/internal/tickets"
)

func TestHistoryOneTimePerSave(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Refund").ID
	s.change(t, s.bo, id, tickets.Changes{Title: to("Retry refund"), Description: to("Once"), DescriptionVersion: 1})
	lines, _, err := s.History(t.Context(), s.acme, id, s.bo, 0)
	if err != nil || len(lines) != 2 || !lines[0].ChangedAt.Equal(lines[1].ChangedAt) {
		t.Fatalf("one save: %+v, %v", lines, err)
	}
}
