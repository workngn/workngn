package channels_test

import (
	"errors"
	"sync"
	"testing"

	"workbench/internal/channels"
)

// Two people rename the same channel.
func TestTheSecondSaveDoesNotReplaceTheFirst(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, "app")
	save := func(name string, from *string) error {
		_, err := s.RenameFrom(t.Context(), s.acme, id, s.ana, name, from)
		return err
	}
	now := func() string {
		for _, channel := range s.list(t, s.ana) {
			if channel.ID == id {
				return channel.Name
			}
		}
		return ""
	}
	old := "app"
	texts := []string{"web", "shop"}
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
	if errs[winner] != nil || !errors.Is(errs[1-winner], channels.ErrChangedMeanwhile) {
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
