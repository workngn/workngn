package messages_test

import (
	"errors"
	"sync"
	"testing"

	"workbench/internal/messages"
)

// Someone edits the same message in two tabs.
func TestTheSecondSaveDoesNotReplaceTheFirst(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.bo, 1, "Lunch at 12")
	save := func(text string, from *string) error {
		_, err := s.EditFrom(t.Context(), s.acme, s.general, id(1), s.bo, text, from)
		return err
	}
	now := func() string { return s.list(t, 0).Messages[0].Text }
	old := "Lunch at 12"
	texts := []string{"Lunch at 1", "Lunch at 2"}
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
	if errs[winner] != nil || !errors.Is(errs[1-winner], messages.ErrChangedMeanwhile) {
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
