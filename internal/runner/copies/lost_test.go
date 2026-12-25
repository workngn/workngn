//go:build !windows

package copies

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"testing"
)

// isChanged checks that a person was asked about some files, and that nothing is gone.
func (w *world) isChanged(err error, files ...string) *ChangedError {
	w.Helper()
	var changed *ChangedError
	if !errors.As(err, &changed) {
		w.Fatalf("nobody was asked: %v", err)
	}
	if !slices.Equal(changed.Files, files) {
		w.Errorf("it names %q, want %q", changed.Files, files)
	}
	for _, file := range files {
		if !w.exists(w.runs + "/" + name + "/" + file) {
			w.Errorf("%s is gone", file)
		}
	}
	return changed
}

// The runner was killed while it removed the copy, and a person goes on working there.
func TestRemoveAgainAfterAKill(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"remove: move", "remove: check", "remove: delete"} {
		for _, person := range []bool{true, false} {
			t.Run(step, func(t *testing.T) {
				t.Parallel()
				w := newWorld(t)
				w.start(work{KillAt: step}).Wait()
				folder := w.runs + "/" + name
				if !w.exists(folder) {
					folder = aside(folder)
				}
				if step == "remove: delete" { // a part of it is already gone
					os.Remove(folder + "/.gitignore")
					os.Remove(folder + "/README.md")
				}
				if person {
					w.write(folder+"/mine.txt", "mine")
					w.write(folder+"/node_modules/x", "changed")
					changed := w.isChanged(w.copies.Remove(t.Context(), name), "mine.txt", "node_modules/x")
					w.write(w.runs+"/"+name+"/later", "mine")
					changed = w.isChanged(w.copies.RemoveAnyway(t.Context(), name, changed.Seen), "later", "mine.txt", "node_modules/x")
					if err := w.copies.RemoveAnyway(t.Context(), name, changed.Seen); err != nil {
						t.Fatal(err)
					}
				} else {
					w.remove()
				}
				w.gone()
			})
		}
	}
}

func TestAFileThatAppearsDuringRemove(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.save()
	w.copies.at = func(step string) {
		if step == "remove: check" { // an editor makes the folder again if it's missing
			w.write(aside(made.Folder)+"/mine", "mine")
			w.write(made.Folder+"/editor", "mine")
		}
	}
	if err := w.copies.Remove(t.Context(), name); !errors.Is(err, ErrChanged) || !w.exists(aside(made.Folder)+"/mine") || !w.exists(made.Folder+"/editor") {
		t.Fatalf("both places: %v", err)
	}
	os.RemoveAll(made.Folder)
	w.copies.at = func(string) {}
	w.isChanged(w.copies.Remove(t.Context(), name), "mine")
	if list, _ := w.copies.List(); list[0].Stage != Saved {
		t.Errorf("it's %s", list[0].Stage)
	}
	os.Remove(made.Folder + "/mine")
	w.copies.at = func(step string) {
		if step == "remove: move" {
			w.write(made.Folder+"/mine.log", "mine")
		}
	}
	w.isChanged(w.copies.Remove(t.Context(), name), "mine.log")
}

// The folder of a killed Make looks finished, so a person may begin to work there.
func TestMakeWasKilledAndAPersonWorksThere(t *testing.T) {
	t.Parallel()
	for step, files := range map[string][]string{
		"make: our own Git folder": {"mine.log", "mine.txt", "src/login.go"},
		"make: ignore rules":       {"mine.log", "mine.txt", "src/login.go"},
		"make: done":               {"mine.log", "mine.txt", "src/login.go"},
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.start(work{KillAt: step}).Wait()
			folder := w.runs + "/" + name
			w.write(folder+"/mine.log", "mine")
			w.write(folder+"/mine.txt", "mine")
			w.write(folder+"/src/login.go", "changed")
			_, err := w.copies.Make(t.Context(), w.order())
			w.isChanged(err, files...)
			changed := w.isChanged(w.copies.Remove(t.Context(), name), files...)
			if err := w.copies.RemoveAnyway(t.Context(), name, changed.Seen); err != nil {
				t.Fatal(err)
			}
			w.gone()
		})
	}
}

// The disk with the copies isn't connected for a moment, or someone moved the folder.
func TestTheFolderIsAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "a day of work")
	for _, away := range []string{w.runs, made.Folder} {
		os.Rename(away, w.home+"/away")
		err := w.copies.Remove(t.Context(), name)
		var changed *ChangedError
		if err == nil || errors.As(err, &changed) != (away == made.Folder) {
			t.Fatalf("%s is away: %v", away, err)
		}
		os.Rename(w.home+"/away", away)
	}
	w.save()
	if w.inCommit("work") != "a day of work" {
		t.Error("the work is lost")
	}
	os.Rename(w.runs, w.home+"/away")
	if err := w.copies.Remove(t.Context(), name); err == nil {
		t.Error("the saved copy went off the list, although its disk is away")
	}
	os.Rename(w.home+"/away", w.runs)
	w.remove()
	w.gone()
}

// A person deleted the folder of an unsaved copy by hand. After a yes, it goes off the list.
func TestAnUnsavedCopyThatIsGone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	os.RemoveAll(w.ready().Folder)
	changed := w.isChanged(w.copies.Remove(t.Context(), name))
	if err := w.copies.RemoveAnyway(t.Context(), name, changed.Seen); err != nil {
		t.Fatal(err)
	}
	w.gone()
}

// A person committed something after Save. If Remove breaks off, the next one doesn't ask about it.
func TestRemoveBreaksOffAfterAPersonsCommit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.save()
	w.write(made.Folder+"/new", "x")
	w.gitIn(made.Folder, "add", "new")
	w.gitIn(made.Folder, "commit", "-qm", "x")
	w.copies.at = func(step string) {
		if step == "remove: delete" {
			os.Remove(aside(made.Folder) + "/README.md")
			runtime.Goexit() // like a kill, but the lock is free again
		}
	}
	done := make(chan bool)
	go func() {
		defer close(done)
		w.copies.Remove(t.Context(), name)
	}()
	<-done
	w.copies.at = func(string) {}
	w.remove()
	w.gone()
}

// aside is where a copy is while it's being removed.
func aside(folder string) string {
	return (&run{record: record{Copy: Copy{Folder: folder}}}).asidePath()
}
