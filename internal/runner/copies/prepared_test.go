//go:build !windows

package copies

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"
	"time"
)

// Look at the saved copy again, just as the runner does when sending the review.
func (w *world) preparation(saved Copy, want map[string]bool) {
	w.Helper()
	changes, err := w.open().OpenChanges(w.Context(), saved)
	if err != nil {
		w.Fatal(err)
	}
	defer changes.Close()
	got := map[string]bool{}
	for _, file := range changes.Files {
		got[file.Name] = file.Prepared
	}
	if !maps.Equal(got, want) {
		w.Errorf("preparation marks = %v, want %v", got, want)
	}
}

func TestPreparedPaths(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.project+"/packages.lock", "old\n")
	w.write(w.project+"/same", "no change\n")
	w.write(w.project+"/back", "old\n")
	w.write(w.project+"/remove", "gone\n")
	w.write(w.project+"/move", strings.Repeat("long enough to find a rename\n", 20))
	w.write(w.project+"/.gitignore", "build/\n")
	w.commit("tracked inputs")
	w.remember()
	made := w.make()
	in := made.Folder + "/"
	// In production the runner executes the owner's command before the safety checks.
	w.write(in+"packages.lock", "installed\n")
	w.write(in+"generated [1]", "made during install\n")
	w.write(in+"build/private", "ignored\n")
	w.write(in+"back", "installer changed it\n")
	w.write(in+"same", "no change\n")
	w.write(in+"move", w.read(in+"move")+"installed\n")
	if err := os.Remove(in + "remove"); err != nil {
		t.Fatal(err)
	}
	if err := w.copies.AfterInstall(t.Context(), name, nil); err != nil {
		t.Fatal(err)
	}
	if w.onList().PreparedPaths[pathMark("build/private")] {
		t.Error("noted an ignored file")
	}
	// Overlap, an edit by the agent alone, and an installer change undone by the agent.
	w.write(in+"packages.lock", "installed\nagent\n")
	w.write(in+"same", "agent\n")
	w.write(in+"back", "old\n")
	if err := os.Rename(in+"move", in+"moved"); err != nil {
		t.Fatal(err)
	}
	result := w.save()
	if result.Commit == "" || len(result.Files) != 6 || w.inCommit("packages.lock") != "installed\nagent" {
		t.Error("lost changes or changed the file count")
	}
	want := map[string]bool{
		"packages.lock": true, "generated [1]": true, "moved": true, "remove": true, "same": false,
	}
	w.preparation(w.onList(), want)
	made.Result = result
	w.preparation(made, want)
}

func TestPreparedPathsInLaterReview(t *testing.T) {
	t.Parallel()
	for _, folder := range []string{"same", "missing", "fresh"} {
		t.Run(folder, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			first := w.make()
			if err := w.copies.Prepare(t.Context(), name, "echo installed > created", time.Minute, nil, nil); err != nil {
				t.Fatal(err)
			}
			w.save()
			older := w.onList()
			if folder == "missing" {
				if err := os.RemoveAll(first.Folder); err != nil {
					t.Fatal(err)
				}
			}
			var next Continued
			if folder == "fresh" {
				next = w.afresh()
			} else {
				next = w.goOn()
			}
			w.write(next.Folder+"/created", "changed again\n")
			w.write(next.Folder+"/later", "agent\n")
			w.saveSecond()
			saved := w.onList()
			w.preparation(saved, map[string]bool{"created": true, "later": false})
			// Without the first commit the review shows only the second run.
			saved.Began = strings.Repeat("0", len(saved.Began))
			w.preparation(saved, map[string]bool{"created": false, "later": false})
			w.preparation(older, map[string]bool{"created": true})
		})
	}
}

func TestPreparedLargeFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	text := "large file already present"
	oid := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	w.write(w.project+"/.gitattributes", "*.bin filter=lfs diff=lfs merge=lfs -text\n")
	for _, file := range []string{"first.bin", "second.bin"} {
		w.write(w.project+"/"+file, fmt.Sprintf(pointer, sha256.Sum256([]byte(text)), len(text)))
	}
	w.commit("large files")
	w.write(w.project+"/.git/lfs/objects/"+oid[:2]+"/"+oid[2:4]+"/"+oid, text)
	w.remember()
	in := w.make().Folder + "/"
	if w.read(in+"first.bin") != text {
		t.Fatal("missing large file")
	}
	w.write(in+"second.bin", "installer changed this one")
	if err := w.copies.AfterInstall(t.Context(), name, nil); err != nil {
		t.Fatal(err)
	}
	w.write(in+"first.bin", "agent changed this one")
	w.save()
	w.preparation(w.onList(), map[string]bool{"first.bin": false, "second.bin": true})
}
