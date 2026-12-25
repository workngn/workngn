package workspaces

import (
	"errors"
	"sync"
	"testing"
)

// Two owners rename the same workspace.
func TestTheSecondSaveDoesNotReplaceTheFirst(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana := addUser(t, pool, "ana")
	acme, err := service.Create(t.Context(), ana, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	save := func(name string, from *string) error {
		_, err := service.RenameFrom(t.Context(), acme, ana, name, from)
		return err
	}
	now := func() string {
		found, err := service.Access(t.Context(), acme.ID, ana)
		if err != nil {
			t.Fatal(err)
		}
		return found.Name
	}
	old := "Acme"
	texts := []string{"Acme Ltd", "Acme Shop"}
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
	if errs[winner] != nil || !errors.Is(errs[1-winner], ErrChangedMeanwhile) {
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
