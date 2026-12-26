package channels_test

import (
	"testing"

	"workbench/internal/dbtest"
)

func TestConcurrentArchive(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	id := s.create(t, "app")
	before := dbtest.Changes(t, s.pool, "channels_changed", id)
	answers := dbtest.Together(t, s.pool, func(i int) error {
		got, err := s.Archive(t.Context(), s.acme, id, []string{s.ana, s.bo}[i])
		if !got.Archived || got.ID != id {
			t.Errorf("reply %d: %+v", i, got)
		}
		return err
	})
	if answers != [2]error{} {
		t.Fatal(answers)
	}
	if n := dbtest.Changes(t, s.pool, "channels_changed", id) - before; n != 1 {
		t.Errorf("%d channel updates", n)
	}
	for _, one := range s.list(t, s.bo) {
		if one.ID == id && one.Archived {
			return
		}
	}
	t.Error("missing archived channel")
}
