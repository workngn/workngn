//go:build !windows

package copies

import (
	"errors"
	"testing"
)

func TestStartingAgainAndContinuingAfterATakeover(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first := w.firstRun()
	w.write(first.Folder+"/manual.txt", "finished by hand")
	w.gitIn(first.Folder, "add", "manual.txt")
	w.gitIn(first.Folder, "commit", "-qm", "Finish by hand")
	tip := w.gitIn(first.Folder, "rev-parse", "HEAD")
	w.write(first.Folder+"/manual.txt", "still editing")

	order := w.order()
	order.Run, order.RunID = 2, secondRun
	fresh, err := w.copies.Make(t.Context(), order)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Start != first.Start || w.exists(fresh.Folder+"/manual.txt") {
		t.Fatal("a fresh start picked up the person's work")
	}
	next := w.further()
	next.Run, next.RunID = 3, "copies-test-third"
	if _, err := w.copies.Continue(t.Context(), next); !errors.Is(err, ErrUnsaved) {
		t.Fatalf("continue with an edit: %v", err)
	}
	if w.read(first.Folder+"/manual.txt") != "still editing" {
		t.Fatal("the person's edit changed")
	}
	w.write(first.Folder+"/manual.txt", "finished by hand")
	continued, err := w.copies.Continue(t.Context(), next)
	if err != nil {
		t.Fatal(err)
	}
	if continued.Start != tip || w.read(continued.Folder+"/manual.txt") != "finished by hand" {
		t.Fatal("the follow-up missed the person's commit")
	}
}
