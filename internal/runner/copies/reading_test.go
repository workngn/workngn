//go:build darwin || linux

package copies

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"workbench/internal/runner/process"
)

const answerID = "0f1e2d3c-4b5a-4968-8776-655443322110"

// An agent that only reads gets the files of the commit. What Git doesn't know isn't there, and no link
// leads out.
func TestReading(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	secret := w.home + "/secret.txt"
	w.write(secret, "a secret")
	w.link(secret, w.project+"/notes.txt")
	w.link(w.home, w.project+"/src/home")
	w.write(w.project+"/node_modules/x/package.json", "{}")
	w.script(w.project+"/run.sh", "#!/bin/sh\n")
	w.write(w.project+"/lib/.gitattributes", "*.go text eol=lf\n")
	w.write(w.project+"/lib/left out.txt", "a key")
	w.commit("second")
	w.write(w.project+"/.env", "KEY=1")
	w.write(w.project+"/README.md", "# not committed\n")
	w.remember()

	made, err := w.copies.MakeReading(t.Context(), w.project, "main", answerID, func(name string) bool { return name == "lib/left out.txt" })
	if err != nil {
		t.Fatal(err)
	}
	if made.From != "main" || made.Commit != w.gitIn(w.project, "rev-parse", "main") {
		t.Errorf("%+v", made)
	}
	if w.read(made.Folder+"/README.md") != "# Web app\n" || w.read(made.Folder+"/src/login.go") != "package login\n" {
		t.Error("the files aren't those of the commit")
	}
	for _, missing := range []string{".env", "node_modules", ".git", "lib/left out.txt"} {
		if w.exists(made.Folder + "/" + missing) {
			t.Errorf("%s is there", missing)
		}
	}
	// Links are small files with their target, as Git writes them where links don't exist.
	for link, target := range map[string]string{"notes.txt": secret, "src/home": w.home} {
		if info, err := os.Lstat(filepath.Join(made.Folder, link)); err != nil || !info.Mode().IsRegular() || w.read(made.Folder+"/"+link) != target {
			t.Errorf("%s: %v, %v", link, info, err)
		}
	}
	if entries, err := os.ReadDir(made.Temp); err != nil || len(entries) > 0 {
		t.Errorf("the temporary folder: %v, %v", entries, err)
	}
	for _, closed := range []string{w.project, w.project + "/.git", w.runs} {
		if !isClosed(made.Closed, closed) {
			t.Errorf("%s isn't closed", closed)
		}
	}
	w.unchanged() // no branch, no worktree, nothing in the index

	if err := w.copies.RemoveReading(answerID, process.Gone{}); !errors.Is(err, ErrMayWork) || !w.exists(made.Folder) {
		t.Errorf("removed without a proof: %v", err)
	}
	for range 2 { // again is fine
		if err := w.copies.RemoveReading(answerID, gone(answerID)); err != nil {
			t.Error(err)
		}
	}
	if entries, _ := os.ReadDir(w.runs); len(entries) > 0 {
		t.Errorf("left behind: %v", entries)
	}
}

func isClosed(all []string, path string) bool {
	for _, one := range all {
		if isInside(path, one) {
			return true
		}
	}
	return false
}

// Nothing that the project names is started, and if something is wrong, nothing is left behind.
func TestReadingStartsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	trap := w.trap()
	w.gitIn(w.project, "config", "filter.x.smudge", trap)
	w.gitIn(w.project, "config", "filter.x.required", "true")
	w.gitIn(w.project, "config", "core.fsmonitor", trap)
	w.gitIn(w.project, "config", "core.hooksPath", filepath.Dir(trap))
	w.script(w.project+"/.git/hooks/post-checkout", "#!/bin/sh\n"+trap+"\n")
	w.remember()
	made, err := w.copies.MakeReading(t.Context(), w.project, "main", answerID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.copies.MakeReading(t.Context(), w.project, "main", answerID, nil); err == nil {
		t.Error("made the same one twice")
	}
	if !w.exists(made.Folder + "/README.md") {
		t.Error("the second try removed the first copy")
	}
	if err := w.copies.RemoveReading(answerID, gone(answerID)); err != nil {
		t.Error(err)
	}
	for name, try := range map[string][3]string{
		"another branch":  {w.project, "nowhere", answerID},
		"no branch":       {w.project, "", answerID},
		"another project": {w.home, "main", answerID},
		"a path as an ID": {w.project, "main", "../../x"},
		"no ID":           {w.project, "main", ""},
	} {
		if _, err := w.copies.MakeReading(t.Context(), try[0], try[1], try[2], nil); err == nil {
			t.Errorf("%s: made a copy", name)
		}
	}
	if err := w.copies.RemoveReading("../home", gone("../home")); err == nil {
		t.Error("removed another folder")
	}
	if entries, _ := os.ReadDir(w.runs); len(entries) > 0 {
		t.Errorf("left behind: %v", entries)
	}
}
