package projects_test

import (
	"errors"
	"sync"
	"testing"

	"workbench/internal/projects"
)

// Two people change the name of the same project.
func TestTheSecondSaveDoesNotReplaceTheFirst(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, "Web", "WEB").ID
	save := func(name string, from *string) error {
		_, err := s.Change(t.Context(), s.acme, id, s.bo, projects.Changes{Name: &name, NameFrom: from})
		return err
	}
	now := func() string { return s.list(t, s.ana)[0].Name }
	old := "Web"
	texts := []string{"Website", "Web app"}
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
	if errs[winner] != nil || !errors.Is(errs[1-winner], projects.ErrChangedMeanwhile) {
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

func TestAPrefixThatNobodySawIsNotReplaced(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, "Web", "WEB").ID
	old, anas, bos, web, name := "WEB", "APP", "SHOP", "Web", "Shop"
	if _, err := s.Change(t.Context(), s.acme, id, s.ana, projects.Changes{Prefix: &anas, PrefixFrom: &old}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Change(t.Context(), s.acme, id, s.bo, projects.Changes{Name: &name, NameFrom: &web, Prefix: &bos, PrefixFrom: &old})
	if got := s.list(t, s.ana)[0]; !errors.Is(err, projects.ErrChangedMeanwhile) || got.Prefix != anas || got.Name != "Web" {
		t.Errorf("%+v %v", got, err) // all or nothing
	}
}
