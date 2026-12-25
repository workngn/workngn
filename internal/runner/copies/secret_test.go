//go:build !windows

package copies

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// has is a simple Holds, for a value that is easy to see.
func has(value string) Holds {
	return func(from io.Reader) (bool, error) {
		text, err := io.ReadAll(from)
		return strings.Contains(string(text), value), err
	}
}

func (w *world) saveWithout(value string) Result {
	w.Helper()
	result, err := w.copies.Save(w.Context(), name, gone(runID), has(value))
	if err != nil {
		w.Fatalf("save: %v", err)
	}
	return result
}

// neverInGit makes sure that Git got nothing with the value, also not outside of the branch.
func (w *world) neverInGit(value string) {
	w.Helper()
	for object := range strings.Lines(w.gitIn(w.project, "cat-file", "--batch-all-objects", "--batch-check=%(objecttype) %(objectname)") + "\n") {
		kind, hash, _ := strings.Cut(strings.TrimSpace(object), " ")
		if kind != "" && strings.Contains(w.gitIn(w.project, "cat-file", "-p", hash), value) {
			w.Errorf("Git has the value in the %s %s", kind, hash)
		}
	}
}

func TestAFileWithAKeyNeverGetsOntoTheBranch(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/good.txt", "fine")
	w.write(made.Folder+"/new/config.txt", "key=THE-KEY")
	w.write(made.Folder+"/README.md", "# Web app\nTHE-KEY\n") // it was there before
	w.write(made.Folder+"/THE-KEY.txt", "x")
	w.link("/somewhere/THE-KEY", made.Folder+"/link")
	w.write(made.Folder+"/node_modules/x", "THE-KEY") // ignored, so it's never on the branch
	os.Remove(made.Folder + "/src/old.go")
	result := w.saveWithout("THE-KEY")
	same(t, "with a key", result.Secret, []string{"README.md", "THE-KEY.txt", "link", "new/config.txt"})
	same(t, "files", result.Files, []string{"good.txt", "src/old.go"})
	same(t, "left out", result.LeftOut, nil)
	if got := w.inCommit("README.md"); got != "# Web app" {
		t.Errorf("README.md is %q on the branch", got)
	}
	w.neverInGit("THE-KEY")

	// Nothing of it is lost: the copy stays until a person says yes to exactly these files.
	err := w.copies.Remove(t.Context(), name)
	var asks *ChangedError
	if !errors.As(err, &asks) || !slices.Equal(asks.Files, result.Secret) {
		t.Fatalf("removing the copy: %v", err)
	}
	w.aged()
	if err := w.copies.RemoveOld(t.Context(), name, runID, time.Now().Add(-7*24*time.Hour)); !errors.Is(err, ErrOnNoBranch) {
		t.Errorf("when the copy is old: %v", err)
	}
	if got := w.read(made.Folder + "/new/config.txt"); got != "key=THE-KEY" {
		t.Errorf("the file has %q", got)
	}
	if err := w.copies.RemoveAnyway(t.Context(), name, asks.Seen); err != nil {
		t.Error(err)
	}
	w.gone()
}

func TestOnlyFilesWithAKey(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/config.txt", "THE-KEY")
	if result := w.saveWithout("THE-KEY"); result.Commit != "" || len(result.Files) != 0 || !slices.Equal(result.Secret, []string{"config.txt"}) {
		t.Errorf("saved %+v", result)
	}
}

// If nobody can look, nothing gets onto the branch, and the next try works.
func TestSaveNeedsToLookIntoEveryFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/config.txt", "x")
	broken := errors.New("broken")
	if _, err := w.copies.Save(t.Context(), name, gone(runID), func(io.Reader) (bool, error) { return false, broken }); !errors.Is(err, broken) {
		t.Errorf("it says %v", err)
	}
	if got := w.gitIn(w.project, "rev-parse", "agent/APP-12-1"); got != made.Start {
		t.Errorf("the branch moved to %s", got)
	}
	same(t, "files", w.saveWithout("THE-KEY").Files, []string{"config.txt"})
}

// The run goes on in the same copy, and by then the person has a new key.
func TestAnOldKeyStaysOffTheBranchInTheNextRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/config.txt", "OLD-KEY")
	w.write(made.Folder+"/other.txt", "OLD-KEY")
	same(t, "with a key", w.saveWithout("OLD-KEY").Secret, []string{"config.txt", "other.txt"})
	next := w.goOn()
	w.write(next.Folder+"/other.txt", "the agent took it out")
	w.write(next.Folder+"/more.txt", "x")
	result, err := w.copies.Save(t.Context(), name, gone(next.RunID), has("NEW-KEY"))
	if err != nil {
		t.Fatal(err)
	}
	same(t, "with a key", result.Secret, []string{"config.txt"})
	same(t, "files", result.Files, []string{"more.txt", "other.txt"})
	w.neverInGit("OLD-KEY")
}

// The page asks people to take the key out. Once they have done that and committed the file, it's like any other.
func TestAFileThatAPersonCleanedAndCommitted(t *testing.T) {
	t.Parallel()
	week := time.Now().Add(-7 * 24 * time.Hour)
	for what, after := range map[string]func(w *world) error{
		"the next run": func(w *world) error {
			next, err := w.copies.Continue(t.Context(), w.further())
			if err != nil {
				return err
			}
			if err := w.copies.Prepare(t.Context(), next.Name, "", 0, nil, nil); err != nil {
				return err
			}
			w.write(next.Folder+"/config.txt", "the agent's next change")
			result, err := w.copies.Save(t.Context(), name, gone(next.RunID), has("THE-KEY"))
			same(t, "files", result.Files, []string{"config.txt", "work"})
			same(t, "with a key", result.Secret, nil)
			return err
		},
		"removing the copy":  func(w *world) error { return w.copies.Remove(t.Context(), name) },
		"when it's old":      func(w *world) error { w.aged(); return w.copies.RemoveOld(t.Context(), name, runID, week) },
		"the key comes back": nil,
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.ready()
			w.write(made.Folder+"/config.txt", "key=THE-KEY")
			w.write(made.Folder+"/work", "work")
			same(t, "with a key", w.saveWithout("THE-KEY").Secret, []string{"config.txt"})
			w.write(made.Folder+"/config.txt", "key=")
			w.gitIn(made.Folder, "add", "config.txt")
			w.gitIn(made.Folder, "commit", "-qm", "Take the key out")
			if after != nil {
				if err := after(w); err != nil {
					t.Error(err)
				}
				return
			}
			w.write(made.Folder+"/config.txt", "key=THE-KEY")
			if _, err := w.copies.Continue(t.Context(), w.further()); !errors.Is(err, ErrUnsaved) || !strings.Contains(err.Error(), "config.txt") {
				t.Errorf("continue: %v", err)
			}
			if err := w.copies.Remove(t.Context(), name); !errors.Is(err, ErrChanged) {
				t.Errorf("remove: %v", err)
			}
			w.aged()
			if err := w.copies.RemoveOld(t.Context(), name, runID, week); err == nil {
				t.Error("the old copy went")
			}
			w.neverInGit("THE-KEY")
		})
	}
}
