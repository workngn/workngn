//go:build !windows

package copies

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestWhatARunChanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	long := ""
	for i := range 40 {
		long += fmt.Sprintf("line %d\n", i+1)
	}
	w.write(w.project+"/long.txt", long)
	w.write(w.project+"/moved.txt", long+"moved\n")
	w.commit("long files")
	w.remember()
	made := w.ready()
	in := made.Folder + "/"
	w.write(in+"long.txt", strings.Replace(long, "line 20\n", "@@ -1 +1 @@\n-- twenty\n", 1))
	w.write(in+"[new] ü.sh", "echo\n")
	if err := os.Chmod(in+"[new] ü.sh", 0o755); err != nil {
		t.Fatal(err)
	}
	w.write(in+"picture.png", "\x89PNG\x00\x00")
	w.write(in+"huge.txt", strings.Repeat("0123456789\n", mostSource/10))
	// An agent can't hide a file from the readers by calling it binary.
	w.write(in+".gitattributes", "* -diff\n")
	for _, change := range []func() error{
		func() error { return os.Remove(in + "src/old.go") },
		func() error { return os.Rename(in+"moved.txt", in+"src/moved.txt") },
	} {
		if err := change(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.copies.OpenChanges(t.Context(), made); !errors.Is(err, ErrNotSaved) {
		t.Errorf("before saving: %v", err)
	}
	w.save()
	// A person goes on working there, or deletes the folder.
	if err := os.RemoveAll(made.Folder); err != nil {
		t.Fatal(err)
	}

	all, err := w.copies.OpenChanges(t.Context(), w.onList())
	if err != nil {
		t.Fatal(err)
	}
	defer all.Close()
	var seen []string
	files := map[string]Change{}
	for _, one := range all.Files {
		seen = append(seen, fmt.Sprintf("%s %s %s +%d -%d %t", one.Kind, one.OldName, one.Name, one.Added, one.Removed, one.Executable))
		files[one.Name] = one
	}
	if want := []string{
		"added  .gitattributes +1 -0 false", "added  [new] ü.sh +1 -0 true", "added  huge.txt +524288 -0 false", "changed  long.txt +2 -1 false",
		"added  picture.png +0 -0 false", "renamed moved.txt src/moved.txt +0 -0 false", "deleted  src/old.go +0 -1 false",
	}; !slices.Equal(seen, want) {
		t.Errorf("%q", seen)
	}
	parts, err := all.Parts(files["long.txt"])
	if err != nil || len(parts) != 1 || parts[0].OldStart != 10 || parts[0].NewStart != 10 || len(parts[0].Lines) != 23 ||
		!slices.Equal(parts[0].Lines[9:14], []string{" line 19", "-line 20", "+@@ -1 +1 @@", "+-- twenty", " line 21"}) {
		t.Errorf("%+v, %v", parts, err)
	}
	if parts, err := all.Parts(files["[new] ü.sh"]); err != nil || len(parts) != 1 || !slices.Equal(parts[0].Lines, []string{"+echo"}) {
		t.Errorf("%+v, %v", parts, err)
	}
	if parts, err := all.Parts(files["src/moved.txt"]); err != nil || len(parts) != 0 {
		t.Errorf("%+v, %v", parts, err)
	}
	if _, err := all.Parts(files["picture.png"]); !errors.Is(err, ErrNoText) {
		t.Error(err)
	}
	if _, err := all.Parts(files["huge.txt"]); !errors.Is(err, ErrLarge) {
		t.Error(err)
	}
}

func TestARunThatChangedNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.ready()
	w.save()
	all, err := w.copies.OpenChanges(t.Context(), w.onList())
	if err != nil || len(all.Files) != 0 {
		t.Fatalf("%+v, %v", all, err)
	}
	all.Close()
}

// A name also means everything in a folder with that name. The lines of the file in there must not come along,
// because its own name could say that nobody may read it.
func TestAFolderInPlaceOfAFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.project+"/config", "plain\n")
	w.write(w.project+"/end.txt", "a\nb")
	w.commit("a file")
	w.remember()
	in := w.ready().Folder + "/"
	if err := os.Remove(in + "config"); err != nil {
		t.Fatal(err)
	}
	w.write(in+"config/.env", "very-secret")
	w.write(in+"end.txt", "a\nb\n")
	w.save()
	all, err := w.copies.OpenChanges(t.Context(), w.onList())
	if err != nil {
		t.Fatal(err)
	}
	defer all.Close()
	got := ""
	for _, one := range all.Files {
		parts, err := all.Parts(one)
		if err != nil || len(parts) != 1 {
			t.Fatalf("%s: %+v, %v", one.Name, parts, err)
		}
		got += fmt.Sprintf("%s %s %d %d %q\n", one.Kind, one.Name, parts[0].OldStart, parts[0].NewStart, parts[0].Lines)
	}
	if want := `deleted config 1 0 ["-plain"]
added config/.env 0 1 ["+very-secret" "\\ No newline at end of file"]
changed end.txt 1 1 [" a" "-b" "\\ No newline at end of file" "+b"]
`; got != want {
		t.Errorf("%s", got)
	}
}

func (w *world) onList() Copy {
	w.Helper()
	list, err := w.copies.List()
	if err != nil || len(list) != 1 {
		w.Fatalf("%+v, %v", list, err)
	}
	return list[0]
}
