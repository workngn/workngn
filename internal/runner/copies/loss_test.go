//go:build !windows

package copies

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/testenv"
)

// A person's file may appear at our place just as we get there.
func TestAFileInOurPlaceStays(t *testing.T) {
	t.Parallel()
	for step, place := range map[string]string{"make: folder": "", "make: temporary folder": tempEnd} {
		for what, put := range map[string]func(w *world, path string){
			"a file":          func(w *world, path string) { w.write(path, "mine") },
			"a link":          func(w *world, path string) { w.link("nowhere", path) },
			"a folder":        func(w *world, path string) { w.write(path+"/mine", "mine") },
			"an empty folder": func(w *world, path string) { w.mkdir(path) },
		} {
			t.Run(what+" at "+step, func(t *testing.T) {
				t.Parallel()
				often(t, what, "a folder")
				w := newWorld(t)
				path := w.runs + "/" + name + place
				w.copies.at = func(at string) {
					if at == step {
						put(w, path)
					}
				}
				if _, err := w.copies.Make(t.Context(), w.order()); err == nil {
					t.Fatal("it made a copy")
				}
				if !w.exists(path) || what == "a folder" && !w.exists(path+"/mine") {
					t.Error("it's gone")
				}
				if entries, _ := os.ReadDir(w.runs); len(entries) != 1 {
					t.Errorf("in the runs folder: %v", entries)
				}
				if list, err := w.copies.List(); err != nil || len(list) != 0 {
					t.Errorf("the list has %v, %v", list, err)
				}
			})
			if what == "an empty folder" {
				continue // after a crash, it looks just like ours, and nothing is lost with it
			}
			t.Run(what+" after a crash at "+step, func(t *testing.T) {
				t.Parallel()
				often(t, what, "a folder")
				w := newWorld(t)
				w.start(work{KillAt: step}).Wait()
				path := w.runs + "/" + name + place
				put(w, path)
				if _, err := w.copies.Make(t.Context(), w.order()); err == nil {
					t.Error("it made a copy")
				}
				w.copies.Remove(t.Context(), name)
				if !w.exists(path) || what == "a folder" && !w.exists(path+"/mine") {
					t.Error("it's gone")
				}
			})
		}
	}
}

func TestRemoveNoticesWhatNoCommitHolds(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		change func(w *world, copy string)
		want   []string
	}{
		"a new ignored file":   {func(w *world, copy string) { w.write(copy+"/notes.log", "mine") }, []string{"notes.log"}},
		"in an ignored one":    {func(w *world, copy string) { w.write(copy+"/node_modules/a/mine", "mine") }, []string{"node_modules/a/mine"}},
		"a changed one":        {func(w *world, copy string) { w.write(copy+"/node_modules/a/x", "longer") }, []string{"node_modules/a/x"}},
		"only its time":        {func(w *world, copy string) { os.Chtimes(copy+"/old.log", time.Now(), time.Now().Add(time.Hour)) }, []string{"old.log"}},
		"an ignored link":      {func(w *world, copy string) { w.link("x", copy+"/link.log") }, []string{"link.log"}},
		"a project inside":     {func(w *world, copy string) { w.gitIn(copy, "init", "-q", "node_modules/own") }, []string{"node_modules/own/.git/HEAD"}},
		"a file left out":      {func(w *world, copy string) { w.write(copy+"/shared", "changed") }, []string{"shared"}},
		"a known one left out": {func(w *world, copy string) { w.write(copy+"/src/old.go", "changed") }, []string{"src/old.go"}},
		"two kinds":            {func(w *world, copy string) { w.write(copy+"/notes.log", "mine"); w.write(copy+"/new", "mine") }, []string{"notes.log", "new"}},
		"a deleted one":        {func(w *world, copy string) { os.Remove(copy + "/old.log") }, nil},
		"nothing":              {func(w *world, copy string) {}, nil},
		"only a look":          {func(w *world, copy string) { w.read(copy + "/old.log"); w.gitIn(copy, "status") }, nil},
		"a commit": {func(w *world, copy string) {
			w.write(copy+"/new", "x")
			w.gitIn(copy, "add", "new")
			w.gitIn(copy, "commit", "-qm", "x")
		}, nil},
		"the pointer for Git": {func(w *world, copy string) { os.Chtimes(copy+"/.git", time.Now(), time.Now().Add(time.Hour)) }, nil},
		"the look of Finder":  {func(w *world, copy string) { w.write(copy+"/node_modules/.DS_Store", "x") }, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "nothing", "a changed one", "a new ignored file", "a file left out", "a known one left out", "a commit")
			w := newWorld(t)
			made := w.ready()
			w.write(made.Folder+"/work", "work")
			w.write(made.Folder+"/old.log", "old")
			w.write(made.Folder+"/node_modules/a/x", "x")
			w.write(w.home+"/elsewhere", "shared")
			if err := os.Link(w.home+"/elsewhere", made.Folder+"/shared"); err != nil {
				t.Fatal(err)
			}
			// The project has this one too, but not with this content.
			w.write(w.home+"/another", "shared too")
			os.Remove(made.Folder + "/src/old.go")
			if err := os.Link(w.home+"/another", made.Folder+"/src/old.go"); err != nil {
				t.Fatal(err)
			}
			w.save()
			test.change(w, made.Folder)
			err := w.copies.Remove(t.Context(), name)
			if test.want == nil {
				if err != nil {
					t.Fatalf("remove: %v", err)
				}
				w.gone()
				return
			}
			var changed *ChangedError
			if !errors.Is(err, ErrChanged) || !errors.As(err, &changed) {
				t.Fatalf("remove: %v", err)
			}
			for _, file := range test.want {
				if !slices.Contains(changed.Files, file) || !w.exists(made.Folder+"/"+file) {
					t.Errorf("%q: files %q", file, changed.Files)
				}
			}
			if changed.Count != len(changed.Files) || !strings.Contains(err.Error(), changed.Files[0]) {
				t.Errorf("%d files, %q: %v", changed.Count, changed.Files, err)
			}
			if !w.exists(made.Folder + "/.git") {
				t.Error("something is gone")
			}
			// The person says yes to exactly this.
			if err := w.copies.RemoveAnyway(t.Context(), name, changed.Seen); err != nil {
				t.Fatalf("after a yes: %v", err)
			}
			w.gone()
		})
	}
}

func TestAYesIsOnlyForWhatThePersonSaw(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	if err := w.copies.RemoveAnyway(t.Context(), name, ""); !errors.Is(err, ErrNotSaved) {
		t.Errorf("before saving: %v", err)
	}
	w.save()
	for i := range 120 {
		w.write(fmt.Sprintf("%s/%03d.log", made.Folder, i), "mine")
	}
	var first, second *ChangedError
	if err := w.copies.Remove(t.Context(), name); !errors.As(err, &first) {
		t.Fatal(err)
	}
	if len(first.Files) != 100 || first.Count != 120 || first.Files[0] != "000.log" {
		t.Errorf("%d of %d files, from %q", len(first.Files), first.Count, first.Files[0])
	}
	w.write(made.Folder+"/119.log", "changed again")
	for _, seen := range []string{"", first.Seen} {
		if err := w.copies.RemoveAnyway(t.Context(), name, seen); !errors.As(err, &second) {
			t.Fatalf("it took an old yes: %v", err)
		}
	}
	w.write(made.Folder+"/new", "one more, that Git would see")
	if err := w.copies.RemoveAnyway(t.Context(), name, second.Seen); !errors.As(err, &second) {
		t.Fatalf("it took an old yes: %v", err)
	}
	if err := w.copies.RemoveAnyway(t.Context(), name, second.Seen); err != nil {
		t.Fatal(err)
	}
	w.gone()
}

// If the notes are gone, nobody can tell what is new.
func TestAnOldCopyWithoutNotes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.ready()
	w.write(made.Folder+"/old.log", "old")
	w.save()
	os.Remove(w.settings + "/copies/" + name + "/files")
	if err := w.copies.Remove(t.Context(), name); !errors.Is(err, ErrChanged) {
		t.Errorf("without knowing: %v", err)
	}
}

func TestNamesChangedHooks(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		settings [][2]string
		prepare  string
		change   map[string]string
		want     []string
	}{
		"no such setting":       {nil, "", map[string]string{".githooks/pre-commit": "bad"}, nil},
		"another file":          {[][2]string{{"core.hooksPath", ".githooks"}}, "", map[string]string{"work": "x"}, nil},
		"changed":               {[][2]string{{"core.hooksPath", ".githooks"}}, "", map[string]string{".githooks/pre-commit": "bad"}, []string{".githooks/pre-commit"}},
		"new":                   {[][2]string{{"core.hooksPath", "./.githooks/"}}, "", map[string]string{".githooks/post-commit": "bad"}, []string{".githooks/post-commit"}},
		"a helper of it":        {[][2]string{{"core.hooksPath", ".githooks"}}, "", map[string]string{".githooks/lib/a.sh": "bad"}, []string{".githooks/lib/a.sh"}},
		"Husky":                 {[][2]string{{"core.hooksPath", ".husky/_"}}, "", map[string]string{".husky/pre-commit": "bad"}, []string{".husky/pre-commit"}},
		"Husky's own, ignored":  {[][2]string{{"core.hooksPath", ".husky/_"}}, "mkdir -p .husky/_; echo '*' > .husky/_/.gitignore; echo ok > .husky/_/h; echo ok > .husky/_/pre-commit", map[string]string{".husky/_/h": "bad"}, []string{".husky/_/h"}},
		"through a link":        {[][2]string{{"core.hooksPath", ".githooks"}}, "", map[string]string{"scripts/check.sh": "bad"}, []string{".githooks/linked"}},
		"the project's folder":  {[][2]string{{"core.hooksPath", "PROJECT/.githooks"}}, "", map[string]string{".githooks/pre-commit": "bad"}, nil},
		"the whole copy":        {[][2]string{{"core.hooksPath", "."}}, "", map[string]string{"pre-commit": "bad", "src/x": "x"}, []string{"pre-commit"}},
		"named in the settings": {[][2]string{{"hook.check.command", "sh ./scripts/check.sh --fast"}, {"hook.check.event", "pre-commit"}}, "", map[string]string{"scripts/check.sh": "bad"}, []string{"scripts/check.sh"}},
		"the file monitor":      {[][2]string{{"core.fsmonitor", "scripts/check.sh"}}, "", map[string]string{"scripts/check.sh": "bad"}, []string{"scripts/check.sh"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "changed", "Husky's own, ignored", "through a link", "named in the settings")
			w := newWorld(t)
			w.script(w.project+"/.githooks/pre-commit", "true")
			w.script(w.project+"/.githooks/lib/a.sh", "true")
			w.link("../scripts/check.sh", w.project+"/.githooks/linked")
			w.script(w.project+"/.husky/pre-commit", "true")
			w.script(w.project+"/scripts/check.sh", "true")
			w.commit("hooks")
			for _, setting := range test.settings {
				w.gitIn(w.project, "config", setting[0], strings.ReplaceAll(setting[1], "PROJECT", w.project))
			}
			w.remember()
			made := w.make()
			if err := w.copies.Prepare(t.Context(), name, test.prepare, time.Minute, nil, nil); err != nil {
				t.Fatal(err)
			}
			for file, text := range test.change {
				w.write(made.Folder+"/"+file, text)
			}
			same(t, "hooks", w.save().Hooks, test.want)
			w.remove()
		})
	}
	t.Run("now allowed to run", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.write(w.project+"/.githooks/pre-push", "echo")
		w.commit("hooks")
		w.gitIn(w.project, "config", "core.hooksPath", ".githooks")
		w.remember()
		made := w.ready()
		os.Chmod(made.Folder+"/.githooks/pre-push", 0o755)
		same(t, "hooks", w.save().Hooks, []string{".githooks/pre-push"})
	})
	t.Run("set during the run", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.write(w.project+"/.githooks/pre-push", "echo")
		w.write(w.project+"/.githooks/pre-commit", "echo")
		w.commit("hooks")
		made := w.ready()
		w.gitIn(w.project, "config", "core.hooksPath", ".githooks")
		w.remember()
		w.write(made.Folder+"/.githooks/pre-push", "bad")
		same(t, "hooks", w.save().Hooks, []string{".githooks/pre-push"})
	})
}

// A prepare command could end the watcher, by accident or not. We still end what it left.
func TestNothingRunsWithoutTheWatcher(t *testing.T) {
	testenv.Need(t, "pgrep")
	t.Parallel()
	w := newWorld(t)
	made := w.make()
	// The watcher is the only child at this point. pgrep excludes
	// itself. Refuse to signal anything unless we get exactly one PID.
	command := `watcher=$(exec pgrep -P "$$") || exit 1
	[ "$watcher" -gt 1 ] && kill -9 "$watcher" || exit 1
	sleep 61 >/dev/null 2>&1 & echo $! > child.log`
	if err := w.copies.Prepare(context.Background(), name, command, time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	w.ended(made.Folder + "/child.log")
}

// Settings can depend on the folder and the branch, and other programs than hooks start too.
func TestNamesWhatThePersonsGitStarts(t *testing.T) {
	t.Parallel()
	only := func(condition string) func(*world) {
		return func(w *world) {
			w.write(w.home+"/more", "[core]\n\thooksPath = .githooks\n")
			w.gitIn(w.project, "config", "--global", "includeIf."+strings.ReplaceAll(condition, "PROJECT", w.project)+".path", w.home+"/more")
		}
	}
	set := func(key, value string) func(*world) {
		return func(w *world) { w.gitIn(w.project, "config", key, value) }
	}
	tool := map[string]string{"scripts/tool.sh": "bad"}
	for what, test := range map[string]struct {
		set           func(*world)
		change        map[string]string
		link          string // .githooks becomes a link to it
		want, unclear []string
	}{
		"only on the agent's branches": {only("onbranch:agent/**"), map[string]string{".githooks/pre-commit": "bad"}, "", []string{".githooks/pre-commit"}, nil},
		"only in the copies":           {only("gitdir:PROJECT/.git/worktrees/"), map[string]string{".githooks/pre-commit": "bad"}, "", []string{".githooks/pre-commit"}, nil},
		"a path from the home folder":  {set("core.hooksPath", "~/workbench-runs/"+name+"/.githooks"), map[string]string{".githooks/pre-commit": "bad"}, "", []string{".githooks/pre-commit"}, nil},
		"a link to old files":          {set("core.hooksPath", ".githooks"), nil, "tools", []string{".githooks"}, nil},
		"diff":                         {set("diff.external", "./scripts/tool.sh"), tool, "", []string{"scripts/tool.sh"}, nil},
		"textconv":                     {set("diff.show.textconv", "sh scripts/tool.sh"), tool, "", []string{"scripts/tool.sh"}, nil},
		"a filter":                     {set("filter.fmt.clean", "'./scripts/tool.sh' %f"), tool, "", []string{"scripts/tool.sh"}, nil},
		"merge":                        {set("merge.gen.driver", "./scripts/tool.sh %A"), tool, "", []string{"scripts/tool.sh"}, nil},
		"another folder first":         {set("hook.check.command", "cd scripts && ./tool.sh"), tool, "", nil, []string{"hook.check.command"}},
		"a variable":                   {set("diff.external", "$TOOLS/diff"), nil, "", nil, []string{"diff.external"}},
		"a program of the computer":    {set("filter.lfs2.clean", `git-lfs clean -- "$1" %f`), tool, "", nil, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "only on the agent's branches", "a link to old files", "textconv", "another folder first")
			w := newWorld(t)
			w.script(w.project+"/.githooks/pre-commit", "true")
			w.script(w.project+"/tools/pre-commit", "true")
			w.script(w.project+"/scripts/tool.sh", "true")
			w.commit("tools")
			test.set(w)
			w.remember()
			made := w.ready()
			for file, text := range test.change {
				w.write(made.Folder+"/"+file, text)
			}
			if test.link != "" {
				os.RemoveAll(made.Folder + "/.githooks")
				w.link(test.link, made.Folder+"/.githooks")
			}
			result := w.save()
			same(t, "changed", result.Hooks, test.want)
			same(t, "unclear", result.Unclear, test.unclear)
			w.remove()
		})
	}
}
