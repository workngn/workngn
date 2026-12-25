//go:build !windows

package copies

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func (w *world) afresh() Continued {
	w.Helper()
	further := w.further()
	further.Fresh = true
	next, err := w.copies.Continue(w.Context(), further)
	if err != nil {
		w.Fatalf("continue: %v", err)
	}
	if err := w.copies.Prepare(w.Context(), next.Name, "", 0, nil, nil); err != nil {
		w.Fatalf("prepare: %v", err)
	}
	return next
}

// The next run gets a new folder with only what is on the branch. The earlier one stays, with everything in it.
func TestTheEarlierCopyIsSetAside(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.firstRun()
	if err := w.copies.Remember(t.Context(), name, Session{ID: "a-session", Spent: 1}); err != nil {
		t.Fatal(err)
	}
	next := w.afresh()
	if !next.New || next.Aside != "APP-12-1-old-1" || next.Name != name || next.Folder != made.Folder || next.First != made.First || next.Session.ID != "" || !slices.Equal(next.Runs, []string{secondRun}) {
		t.Errorf("%+v", next)
	}
	if w.exists(next.Folder+"/data.log") || w.exists(next.Folder+"/node_modules") || w.read(next.Folder+"/src/login.go") != "package login // run 1\n" {
		t.Error("the new folder has something else than the branch")
	}
	w.write(next.Folder+"/second.txt", "x")
	w.saveSecond()
	if got := w.subjects(); got != "APP-12, run 2 < APP-12, run 1 < first" {
		t.Errorf("the branch: %s", got)
	}
	kept, err := w.copies.ListKept()
	list, err2 := w.copies.List()
	if err != nil || err2 != nil || len(kept) != 1 || len(list) != 1 || kept[0].Entry() != next.Aside || !slices.Equal(kept[0].Runs, []string{runID}) {
		t.Fatalf("%+v, %+v, %v, %v", kept, list, err, err2)
	}
	if w.read(kept[0].Folder+"/data.log/db") != "x" {
		t.Error("a file of the earlier copy is gone")
	}

	// It goes only after a yes, if something was changed there since.
	w.write(kept[0].Folder+"/mine.txt", "mine")
	var changed *ChangedError
	if err := w.copies.Remove(t.Context(), next.Aside); !errors.As(err, &changed) || !slices.Equal(changed.Files, []string{"mine.txt"}) || w.read(kept[0].Folder+"/mine.txt") != "mine" {
		t.Fatalf("nobody was asked: %v", err)
	}
	if err := w.copies.RemoveAnyway(t.Context(), next.Aside, changed.Seen); err != nil || w.exists(kept[0].Folder) {
		t.Errorf("after a yes: %v", err)
	}
	if w.read(next.Folder+"/second.txt") != "x" || w.gitIn(next.Folder, "status", "--porcelain") != "" {
		t.Error("the new copy changed")
	}
	if err := w.copies.Remove(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	w.gone()
}

// A person's work in no commit would be missing in the new copy, so it holds up the run as always.
func TestACopyWithAPersonsWorkIsNotSetAside(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.firstRun()
	w.write(made.Folder+"/mine.txt", "mine")
	before := w.everything(made.Folder)
	further := w.further()
	further.Fresh = true
	if _, err := w.copies.Continue(t.Context(), further); !errors.Is(err, ErrUnsaved) || w.everything(made.Folder) != before {
		t.Errorf("%v", err)
	}
}

// Nobody can save it, so only a yes helps. A no leaves it unsaved, and doesn't make it look saved.
func TestRemovingACopyThatWasNeverSaved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work.txt", "work")
	if err := w.copies.RemoveUnsaved(t.Context(), name, "", gone("another run")); !errors.Is(err, ErrMayWork) {
		t.Errorf("without proof: %v", err)
	}
	changed := w.isChanged(w.copies.RemoveUnsaved(t.Context(), name, "", gone(runID)), "work.txt")
	if list, _ := w.copies.List(); len(list) != 1 || list[0].Stage != Ready || w.read(made.Folder+"/work.txt") != "work" {
		t.Fatalf("after a no: %+v", list)
	}
	if err := w.copies.RemoveUnsaved(t.Context(), name, changed.Seen, gone(runID)); err != nil {
		t.Fatal(err)
	}
	w.gone()
}

func TestKilledWhileSettingAside(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.firstRun()
	var steps []string
	w.copies.at = func(step string) { steps = append(steps, step) }
	w.afresh()
	if !slices.Contains(steps, "set aside: decide") || !slices.Contains(steps, "set aside: done") {
		t.Fatalf("only %q", steps)
	}
	for _, step := range steps {
		if !strings.HasPrefix(step, "set aside") && step != "continue: check" && step != "make: list" {
			continue
		}
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.firstRun()
			further := w.further()
			further.Fresh = true
			var exit *exec.ExitError
			if err := w.start(work{KillAt: step, Further: &further}).Wait(); !errors.As(err, &exit) || exit.Exited() {
				t.Fatalf("it wasn't killed: %v", err)
			}
			// What the next start of the runner does.
			list, err := w.copies.List()
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range list {
				if one.Stage == Continuing {
					err = w.copies.Settle(t.Context(), name)
				} else if one.Stage == Making {
					err = w.copies.Remove(t.Context(), name)
				}
				if err != nil {
					t.Fatalf("%s: %v", one.Stage, err)
				}
			}
			next := w.afresh()
			kept, err := w.copies.ListKept()
			if err != nil || len(kept) != 1 || w.read(kept[0].Folder+"/data.log/db") != "x" || w.exists(next.Folder+"/data.log") {
				t.Fatalf("%+v, %v", kept, err)
			}
			w.saveSecond()
			for _, one := range []string{name, kept[0].Entry()} {
				if err := w.copies.Remove(t.Context(), one); err != nil {
					t.Errorf("remove %s: %v", one, err)
				}
			}
			w.gone()
			if entries, _ := os.ReadDir(w.settings + "/copies"); len(entries) != 0 {
				t.Errorf("left on the list: %v", entries)
			}
		})
	}
}
