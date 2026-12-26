//go:build !windows

package copies

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// Nobody looks when an old copy goes. So it goes only if all work in it is on a branch, and the branch stays.
func TestAnOldCopy(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		change func(w *world, copy string)
		want   error // nothing means that it goes
	}{
		"nothing":  {func(*world, string) {}, nil},
		"its time": {func(w *world, _ string) { os.Chtimes(w.copies.recordPath(name), time.Time{}, time.Now()) }, ErrTooNew},
		"a deleted branch": {func(w *world, copy string) {
			w.gitIn(copy, "checkout", "-q", "--detach", "main")
			w.gitIn(copy, "checkout", "-q", "agent/"+name, "--", ".")
			w.gitIn(w.project, "branch", "-D", "agent/"+name)
			w.remember()
		}, ErrOnNoBranch},
		"a deleted branch that was merged": {func(w *world, copy string) {
			w.gitIn(copy, "checkout", "-q", "--detach")
			w.gitIn(w.project, "merge", "-q", "agent/"+name)
			w.gitIn(w.project, "branch", "-D", "agent/"+name)
			w.remember()
		}, nil},
		// At the end, the files are the same as on the branch. Only these commits have the step between.
		"commits on no branch": {func(w *world, copy string) {
			w.gitIn(copy, "checkout", "-q", "--detach")
			w.write(copy+"/idea", "mine")
			w.gitIn(copy, "add", "idea")
			w.gitIn(copy, "commit", "-qm", "An idea")
			w.gitIn(copy, "rm", "-q", "idea")
			w.gitIn(copy, "commit", "-qm", "Not now")
		}, ErrOnNoBranch},
		"a person's own file":      {func(w *world, copy string) { w.write(copy+"/notes.log", "mine") }, ErrOnNoBranch},
		"in a folder for programs": {func(w *world, copy string) { w.write(copy+"/node_modules/a/mine", "mine") }, ErrChanged},
		"a person's change":        {func(w *world, copy string) { w.write(copy+"/work", "mine") }, ErrChanged},
		"another folder":           {func(w *world, copy string) { os.Rename(copy, w.home+"/mine"); w.write(copy+"/work", "work") }, errAny},
		"all copies are away":      {func(w *world, _ string) { os.Rename(w.runs, w.home+"/other-disk") }, errAny},
		"no project":               {func(w *world, _ string) { os.Rename(w.project, w.home+"/moved"); w.before = nil }, errAny},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.ready()
			w.write(made.Folder+"/work", "work")
			w.write(made.Folder+"/node_modules/a/x", "x")
			if err := w.copies.RemoveOld(t.Context(), name, runID, time.Now().Add(time.Hour)); !errors.Is(err, ErrNotSaved) {
				t.Errorf("before it's saved: %v", err)
			}
			w.save()
			if err := w.copies.RemoveOld(t.Context(), name, "another run", time.Now().Add(time.Hour)); err == nil {
				t.Error("it goes for another run")
			}
			w.aged()
			test.change(w, made.Folder)
			err := w.copies.RemoveOld(t.Context(), name, runID, time.Now().Add(-7*24*time.Hour))
			if test.want == nil {
				if err != nil {
					t.Fatal(err)
				}
				w.gone()
				if !strings.Contains(what, "branch") && w.inCommit("work") != "work" {
					t.Error("the branch lost the work")
				}
				return
			}
			if err == nil || test.want != errAny && !errors.Is(err, test.want) {
				t.Errorf("%v, want %v", err, test.want)
			}
			if strings.Contains(what, "disk") || strings.Contains(what, "away") {
				made.Folder = w.home + "/other-disk/" + name
			}
			if !w.exists(made.Folder + "/work") {
				t.Error("the work is gone")
			}
			if list, _ := w.copies.List(); len(list) != 1 {
				t.Error("it isn't on the list any more")
			}
			if what == "no project" {
				os.Rename(w.home+"/moved", w.project)
				w.remember()
			}
		})
	}
}

var errAny = errors.New("any reason")

// aged makes the copy look as if it was saved eight days ago.
func (w *world) aged() {
	w.Helper()
	then := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(w.copies.recordPath(name), then, then); err != nil {
		w.Fatal(err)
	}
}

// Files of the agent that its commit doesn't have are work too. Once a person has deleted them, the copy goes.
func TestAnOldCopyWithFilesThatAreNotOnTheBranch(t *testing.T) {
	t.Parallel()
	for what, add := range map[string]func(w *world, copy string) (file string){
		"hidden": func(w *world, copy string) string {
			w.write(copy+"/.gitignore", "node_modules/\n*.log\n/report\n")
			w.write(copy+"/report", "work")
			return copy + "/report"
		},
		"left out": func(w *world, copy string) string {
			w.write(w.home+"/elsewhere", "shared")
			if err := os.Link(w.home+"/elsewhere", copy+"/shared"); err != nil {
				w.Fatal(err)
			}
			return copy + "/shared"
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.ready()
			file := add(w, made.Folder)
			w.save()
			w.aged()
			week := time.Now().Add(-7 * 24 * time.Hour)
			if err := w.copies.RemoveOld(t.Context(), name, runID, week); !errors.Is(err, ErrOnNoBranch) || !w.exists(file) {
				t.Fatalf("%v", err)
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if err := w.copies.RemoveOld(t.Context(), name, runID, week); err != nil {
				t.Fatal(err)
			}
			w.gone()
		})
	}
}

func TestTheSizeOfACopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	before := w.copies.Size(made)
	w.write(made.Folder+"/big", strings.Repeat("x", 100_000))
	if err := os.Link(made.Folder+"/big", made.Folder+"/again"); err != nil { // takes no room
		t.Fatal(err)
	}
	w.write(w.home+"/large", strings.Repeat("x", 500_000))
	w.link(w.home+"/large", made.Folder+"/link")
	if more := w.copies.Size(made) - before; more < 100_000 || more > 110_000 {
		t.Errorf("%d bytes", more)
	}
}

// The removal and a follow-up run come at the same moment. Whoever is first, the work stays.
func TestAnOldCopyThatGoesOnJustNow(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/work", "work")
	w.save()
	w.aged()
	removed := make(chan error)
	go func() {
		removed <- w.copies.RemoveOld(t.Context(), name, runID, time.Now().Add(-7*24*time.Hour))
	}()
	var on Continued
	err := ErrBusy
	for errors.Is(err, ErrBusy) {
		on, err = w.copies.Continue(t.Context(), Further{Name: name, Project: w.project, From: "main", Ticket: "APP-12", Run: 2, RunID: "copies-second"})
	}
	gone := <-removed
	if err != nil || on.New != (gone == nil) || w.inCommit("work") != "work" || w.read(on.Folder+"/work") != "work" {
		t.Errorf("continue: %+v, %v. Remove: %v", on, err, gone)
	}
}

// Files that the project's own rules ignore are on no branch either, and nobody was told about them. What was
// there before the agent, and folders for programs, may go.
func TestAnOldCopyWithIgnoredFiles(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		file  string
		stays bool
	}{
		"a result": {"results.log", true}, "in a folder": {"data/more/result", true}, "a changed one": {"before.log", true},
		"a package": {"node_modules/new/index.js", false}, "in an earlier folder": {"cache/x", false}, "nothing": {"work", false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.write(w.project+"/.gitignore", "node_modules/\n*.log\n/data/\n/cache/\n")
			w.commit("rules")
			w.remember()
			made := w.make()
			if err := w.copies.Prepare(t.Context(), name, "mkdir cache && echo 1 >cache/a && echo 1 >before.log", time.Minute, nil, nil); err != nil {
				t.Fatal(err)
			}
			w.write(made.Folder+"/"+test.file, "work")
			w.save()
			w.aged()
			err := w.copies.RemoveOld(t.Context(), name, runID, time.Now().Add(-7*24*time.Hour))
			if test.stays && (!errors.Is(err, ErrOnNoBranch) || w.read(made.Folder+"/"+test.file) != "work") || !test.stays && err != nil {
				t.Fatalf("%v", err)
			}
			if !test.stays {
				w.gone()
			}
		})
	}
}

// If the folder isn't at its place, nobody knows whether a person deleted it, or moved it and works there.
func TestAnOldCopyWhoseFolderIsGone(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"deleted", "moved", "moved, with a commit on no branch"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.ready()
			w.write(made.Folder+"/work", "work")
			w.save()
			mine := w.home + "/my-login"
			if err := os.Rename(made.Folder, mine); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(what, "commit") {
				w.gitIn(mine, "checkout", "-q", "--detach")
				w.gitIn(mine, "commit", "-q", "--allow-empty", "-m", "An idea")
			}
			if what == "deleted" {
				if err := os.RemoveAll(mine); err != nil {
					t.Fatal(err)
				}
			}
			w.aged()
			err := w.copies.RemoveOld(t.Context(), name, runID, time.Now().Add(-7*24*time.Hour))
			list, _ := w.copies.List()
			if kept := strings.Contains(what, "commit"); kept != errors.Is(err, ErrOnNoBranch) || !kept && err != nil || kept != (len(list) == 1) {
				t.Fatalf("%v, %d on the list", err, len(list))
			}
			if what != "deleted" {
				w.gitIn(mine, "log", "-1")
				return
			}
			// Git's note doesn't stand in the way of a later run.
			on, err := w.copies.Continue(t.Context(), Further{Name: name, Project: w.project, From: "main", Ticket: "APP-12", Run: 2, RunID: "copies-second"})
			if err != nil || w.read(on.Folder+"/work") != "work" {
				t.Fatalf("%v", err)
			}
		})
	}
}

// Git looks at the time in whole seconds. So a change right after Save that keeps the size is only seen because
// Git's index isn't newer than the file. Our copy of the index must not lose that.
func TestAChangeInTheSameSecond(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	// Give both writes and the index the same timestamp, even if Save
	// takes several seconds. The later check gets a fresh index copy.
	stamp := time.Now().Add(-time.Minute).Truncate(time.Second)
	atStamp := func(path string) {
		t.Helper()
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	path := made.Folder + "/work"
	w.write(path, "work")
	atStamp(path)
	w.copies.at = func(step string) {
		if step == "save: open the copy to Git" {
			atStamp(w.copies.place(name) + "/git/index")
		}
	}
	w.save()
	w.write(path, "mine")
	atStamp(path)
	index := w.gitIn(made.Folder, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if info, err := os.Stat(index); err != nil {
		t.Error(err)
	} else if !info.ModTime().Equal(stamp) {
		t.Errorf("copied index time %v, want %v", info.ModTime(), stamp)
	}
	w.aged()
	if err := w.copies.RemoveOld(t.Context(), name, runID, time.Now().Add(-7*24*time.Hour)); !errors.Is(err, ErrChanged) || w.read(path) != "mine" {
		t.Errorf("a same-size edit must prevent removal, got %v", err)
	}
}
