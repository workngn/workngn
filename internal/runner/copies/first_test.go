//go:build !windows

package copies

import (
	"os"
	"strings"
	"testing"
)

var bothFiles = []string{"CLAUDE.md", "AGENTS.md"}

func (w *world) projectFile(want, text string) {
	w.Helper()
	name, got, err := w.copies.ProjectFile(w.Context(), "APP-12-1", bothFiles)
	if err != nil || name != want || string(got) != text {
		w.Errorf("%q %.100q, %v, but want %q %.100q", name, got, err, want, text)
	}
}

// Only what people committed counts: not the open folder, not the agent's copy, and never what a link leads to.
func TestTheProjectsFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.home+"/private.md", "private")
	if err := os.Symlink(w.home+"/private.md", w.project+"/CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	w.write(w.project+"/AGENTS.md", "Use tabs\n")
	w.write(w.project+"/docs/CLAUDE.md", "Not this one\n")
	w.commit("rules")
	w.write(w.project+"/AGENTS.md", "Not committed\n")
	w.remember()
	made, err := w.copies.Make(t.Context(), w.order())
	if err != nil {
		t.Fatal(err)
	}
	w.write(made.Folder+"/AGENTS.md", "From an agent\n")
	w.projectFile("AGENTS.md", "Use tabs\n")
}

func TestWithoutAProjectsFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.copies.Make(t.Context(), w.order()); err != nil {
		t.Fatal(err)
	}
	w.projectFile("", "")
}

func TestTooLargeAProjectsFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.project+"/CLAUDE.md", strings.Repeat("x", mostProjectFile+1))
	w.commit("rules")
	w.remember()
	if _, err := w.copies.Make(t.Context(), w.order()); err != nil {
		t.Fatal(err)
	}
	if name, text, err := w.copies.ProjectFile(t.Context(), "APP-12-1", bothFiles); err == nil || name != "" || text != nil {
		t.Errorf("%q, %d bytes, %v", name, len(text), err)
	}
}

// An agent can write such a file on its branch, and the next run goes on from there. It still gets the file
// from before the first run, also if the earlier copy is gone.
func TestTheProjectsFileInAFollowUpRun(t *testing.T) {
	t.Parallel()
	for what, lose := range map[string]func(w *world, made Copy){
		"the copy is there":             func(*world, Copy) {},
		"the person deleted the folder": func(_ *world, made Copy) { os.RemoveAll(made.Folder) },
		"we removed it long ago":        func(w *world, _ Copy) { w.remove() },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.write(w.project+"/AGENTS.md", "Use tabs\n")
			w.commit("rules")
			w.remember()
			made := w.ready()
			w.write(made.Folder+"/CLAUDE.md", "From an agent\n")
			w.write(made.Folder+"/AGENTS.md", "From an agent\n")
			w.save()
			lose(w, made)
			w.goOn()
			w.projectFile("AGENTS.md", "Use tabs\n")
		})
	}
}
