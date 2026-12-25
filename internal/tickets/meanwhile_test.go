package tickets_test

import (
	"errors"
	"sync"
	"testing"

	"workbench/internal/tickets"
)

// Two people change the same title.
func TestTheSecondSaveDoesNotReplaceTheFirst(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, s.ana, "Login fails").ID
	save := func(title string, from *string) error {
		_, err := s.Change(t.Context(), s.acme, id, s.bo, tickets.Changes{Title: &title, TitleFrom: from})
		return err
	}
	now := func() string {
		ticket, err := s.Get(t.Context(), s.acme, id, s.ana)
		if err != nil {
			t.Fatal(err)
		}
		return ticket.Title
	}
	old := "Login fails"
	texts := []string{"Login is slow", "Login is broken"}
	errs := make([]error, 2)
	var all sync.WaitGroup
	for n, text := range texts {
		all.Go(func() { errs[n] = save(text, &old) })
	}
	all.Wait()
	winner := 0
	if errs[0] != nil {
		winner = 1
	}
	if errs[winner] != nil || !errors.Is(errs[1-winner], tickets.ErrChangedMeanwhile) {
		t.Fatalf("one must win and the other must hear about it: %v", errs)
	}
	if got := now(); got != texts[winner] {
		t.Errorf("%q, want %q", got, texts[winner])
	}
	// The first answer got lost, so the page sends the same again. There is nothing to replace.
	if err := save(texts[winner], &old); err != nil {
		t.Error(err)
	}
	// Whoever has seen the other one can replace it.
	if err := save(texts[1-winner], &texts[winner]); err != nil {
		t.Error(err)
	}
	if got := now(); got != texts[1-winner] {
		t.Errorf("%q, want %q", got, texts[1-winner])
	}
}
