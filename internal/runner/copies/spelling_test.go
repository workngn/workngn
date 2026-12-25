//go:build !windows

package copies

import (
	"os"
	"strings"
	"testing"
	"time"
)

// needSame skips a test on a disk where two spellings are two different files.
func (w *world) needSame(path, other string) {
	w.Helper()
	one, err := os.Stat(path)
	if err != nil {
		w.Fatal(err)
	}
	if two, err := os.Stat(other); err != nil || !os.SameFile(one, two) {
		w.Skipf("on this disk, %q isn't %q", other, path)
	}
}

// Most Macs find a folder under several spellings. A closed one must stay closed under all of them.
func TestClosedFoldersInOtherSpellings(t *testing.T) {
	t.Parallel()
	const composed, apart = "caf\u00e9", "cafe\u0301" // the same letter in two forms
	for what, test := range map[string]struct {
		project string // below the home folder
		link    string // where it leads, also below the home folder
		folder  string // under "May also read"
		same    [2]string
	}{
		"the project in capitals":      {"code/web-app", "code/WEB-APP/README.md", "code", [2]string{"code/web-app", "code/WEB-APP"}},
		"the project itself":           {"code/web-app", "code/Web-App", "code", [2]string{"code/web-app", "code/Web-App"}},
		"nothing there yet":            {"code/web-app", "code/WEB-APP/new/file", "code", [2]string{"code/web-app", "code/WEB-APP"}},
		"Git's data":                   {"code/web-app", "code/WEB-APP/.GIT/config", "code", [2]string{"code/web-app", "code/WEB-APP"}},
		"a folder above in capitals":   {"code/web-app", "CODE/web-app/README.md", ".", [2]string{"code", "CODE"}},
		"on the list in capitals":      {"code/web-app", "code/WEB-APP/README.md", "code/WEB-APP", [2]string{"code/web-app", "code/WEB-APP"}},
		"on the list, deep inside":     {"code/web-app", "code/WEB-APP/.git/refs/heads/main", "code/WEB-APP/.git/refs/heads", [2]string{"code/web-app", "code/WEB-APP"}},
		"through a second link":        {"code/web-app", "store/other", ".", [2]string{"code/web-app", "code/WEB-APP"}},
		"up and in again":              {"code/web-app", "code/lib/../WEB-APP/README.md", "code", [2]string{"code/web-app", "code/WEB-APP"}},
		"the copies":                   {"code/web-app", "WORKBENCH-RUNS/APP-9-1", ".", [2]string{"code", "CODE"}},
		"large files":                  {"code/web-app", "LARGE/objects", ".", [2]string{"code", "CODE"}},
		"a letter in its second form":  {"code/" + composed, "code/" + apart + "/README.md", "code", [2]string{"code/" + composed, "code/" + apart}},
		"a letter in its first form":   {"code/" + apart, "code/" + composed + "/README.md", "code", [2]string{"code/" + apart, "code/" + composed}},
		"a large letter in both forms": {"code/" + composed, "code/CAFE\u0301/README.md", "code", [2]string{"code/" + composed, "code/CAFE\u0301"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "the project in capitals", "Git's data", "the copies", "a letter in its second form")
			w := newWorld(t)
			if test.project != "code/web-app" {
				if err := os.Rename(w.project, w.home+"/"+test.project); err != nil {
					t.Fatal(err)
				}
				w.project = w.home + "/" + test.project
			}
			w.needSame(w.home+"/"+test.same[0], w.home+"/"+test.same[1]) // before anything changes in the project
			w.mkdir(w.home + "/code/lib")
			w.gitIn(w.project, "config", "lfs.storage", w.home+"/large") // it doesn't exist yet
			w.link(w.home+"/code/WEB-APP/README.md", w.home+"/store/other")
			w.remember()
			w.make()
			err := w.copies.Prepare(t.Context(), name, `ln -s "$HOME/`+test.link+`" link`, time.Minute, []string{w.home + "/" + test.folder}, nil)
			if err == nil {
				t.Fatal("it allowed the link")
			}
			if !strings.Contains(err.Error(), "stays closed") {
				t.Errorf("the reason: %v", err)
			}
		})
	}
}

// A closed folder that doesn't exist yet closes nothing beside it.
func TestOpenFoldersBesideClosedOnes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.gitIn(w.project, "config", "lfs.storage", w.home+"/store/large") // it doesn't exist yet
	w.write(w.home+"/store/file", "x")
	w.write(w.home+"/code/web-app-2/file", "x")
	w.link("../store/file", w.home+"/store/around")
	w.remember()
	w.make()
	command := `ln -s "$HOME/store" a; ln -s "$HOME/store/file" b; ln -s "$HOME/store/around" c; ln -s "$HOME/code/web-app-2/file" d`
	if err := w.copies.Prepare(t.Context(), name, command, time.Minute, []string{w.home + "/store", w.home + "/code"}, nil); err == nil || !strings.Contains(err.Error(), `"c"`) {
		t.Errorf("only c leaves its folder: %v", err)
	}
	if err := w.copies.Prepare(t.Context(), name, "", time.Minute, []string{w.home}, nil); err != nil {
		t.Errorf("prepare: %v", err)
	}
}

func TestRunsFolderInOtherSpellings(t *testing.T) {
	t.Parallel()
	t.Run("inside the project", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.needSame(w.project, w.home+"/code/WEB-APP")
		w.runs = w.home + "/code/WEB-APP/runs" // it doesn't exist yet
		w.copies = w.open()
		if _, err := w.copies.Make(t.Context(), w.order()); err == nil || !strings.Contains(err.Error(), "inside the project") {
			t.Errorf("make: %v", err)
		}
	})
	t.Run("around the project", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.needSame(w.home+"/code", w.home+"/CODE")
		w.runs = w.home + "/CODE"
		w.copies = w.open()
		if _, err := w.copies.Make(t.Context(), w.order()); err == nil || !strings.Contains(err.Error(), "inside the runs folder") {
			t.Errorf("make: %v", err)
		}
	})
}
