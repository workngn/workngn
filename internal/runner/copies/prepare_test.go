//go:build !windows

package copies

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPrepareRunsInTheCopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.copies.env = append(w.copies.env, "GIT_DIR="+w.project+"/.git", "MINE=yes")
	made := w.make()
	var out bytes.Buffer
	command := `pwd; echo "mine=$MINE git=$GIT_DIR"; echo installed > node_modules_done; git rev-parse --git-dir || echo no Git here`
	if err := w.copies.Prepare(t.Context(), name, command, time.Minute, nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{made.Folder + "\n", "mine=yes git=\n", "no Git here"} {
		contains(t, &out, part)
	}
	if !w.exists(made.Folder + "/node_modules_done") {
		t.Error("it ran somewhere else")
	}
	if list, _ := w.copies.List(); len(list) != 1 || list[0].Stage != Ready {
		t.Errorf("the list has %+v", list)
	}
}

func TestPrepareThatFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.make()
	if err := w.copies.Prepare(t.Context(), name, "exit 3", time.Minute, nil, nil); err == nil || !strings.Contains(err.Error(), "3") {
		t.Errorf("prepare: %v", err)
	}
	if list, _ := w.copies.List(); len(list) != 1 || list[0].Stage != Made {
		t.Errorf("the list has %+v", list)
	}
	if err := w.copies.Prepare(t.Context(), name, "true", time.Minute, nil, nil); err != nil {
		t.Errorf("the second try: %v", err)
	}
}

// Everything that the command started must end with it: when it takes too long, and also when it
// ends by itself and leaves something behind.
func TestPrepareLeavesNothingRunning(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		end   string
		limit time.Duration
		works bool
	}{
		"too long": {"sleep 60", time.Second, false},
		"ended":    {"true", time.Minute, true},
		"failed":   {"false", time.Minute, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			made := w.make()
			began := time.Now()
			err := w.copies.Prepare(t.Context(), name, "sleep 61 & echo $! > child.log; "+test.end, test.limit, nil, new(bytes.Buffer))
			if (err == nil) != test.works {
				t.Errorf("prepare: %v", err)
			}
			if what == "too long" && (err == nil || !strings.Contains(err.Error(), "1s")) {
				t.Errorf("it doesn't name the limit: %v", err)
			}
			if took := time.Since(began); took > 40*time.Second {
				t.Errorf("it took %v", took)
			}
			w.ended(made.Folder + "/child.log")
		})
	}
}

// Something that still runs could make a link after the check.
func TestNothingRunsDuringTheCheck(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.make()
	checked := false
	w.copies.at = func(step string) {
		if step == "prepare: check" {
			checked = true
			w.ended(made.Folder + "/child.log")
		}
	}
	if err := w.copies.Prepare(t.Context(), name, "sleep 61 >/dev/null 2>&1 & echo $! > child.log", time.Minute, nil, nil); err != nil || !checked {
		t.Errorf("prepare: %v", err)
	}
}

// ended waits until the process whose number is in the file is gone.
func (w *world) ended(path string) {
	w.Helper()
	number, err := strconv.Atoi(strings.TrimSpace(w.read(path)))
	if err != nil || number < 2 {
		w.Fatalf("invalid child PID %d: %v", number, err)
	}
	for range 400 { // 20 seconds, much less than the program would run by itself
		if syscall.Kill(number, 0) != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.Errorf("child %d did not exit after preparation", number)
}

func TestRefusesLinksThatLeadOut(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		make  string
		works bool
	}{
		"inside":                       {"ln -s README.md link", true},
		"inside, from a folder":        {"mkdir -p a/b; ln -s ../../README.md a/b/link", true},
		"inside, full path":            {`ln -s "$PWD/README.md" link`, true},
		"inside, to nothing":           {"ln -s later link", true},
		"to a folder":                  {"ln -s src link; ln -s link/login.go second", true},
		"to itself":                    {"ln -s link link", false},
		"full path":                    {"ln -s /etc/hosts link", false},
		"to the folder above":          {"ln -s .. link", false},
		"far up":                       {"mkdir a; ln -s ../../../x a/link", false},
		"to nothing outside":           {"ln -s ../later link", false},
		"through another link":         {"mkdir -p a/b; ln -s a/b deep; ln -s deep/../../../x link", false},
		"through a missing folder":     {"ln -s missing/../../x link", false},
		"a folder with a similar name": {`mkdir "$PWD-other"; ln -s "$PWD-other" link; rmdir "$PWD-other"`, false},
		"deep in an ignored folder":    {"mkdir -p node_modules/x; ln -s /etc node_modules/x/link", false},
		"in a hidden folder":           {"mkdir .cache; ln -s /etc .cache/link", false},
		"in a closed folder":           {"mkdir closed; ln -s /etc closed/link; chmod 0 closed", false},
		"out and back in":              {`ln -s "../APP-12-1/README.md" link`, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "to a folder", "full path", "through another link", "out and back in", "inside")
			w := newWorld(t)
			w.make()
			err := w.copies.Prepare(t.Context(), name, test.make, time.Minute, nil, nil)
			if (err == nil) != test.works {
				t.Fatalf("prepare: %v", err)
			}
			if err != nil && !strings.Contains(err.Error(), "link") {
				t.Errorf("the reason isn't clear: %v", err)
			}
			w.save() // the work is saved in any case
			w.remove()
		})
	}
	t.Run("from the project itself", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.link(w.home, w.project+"/home")
		w.commit("a link out")
		w.remember()
		w.make()
		if err := w.copies.Prepare(t.Context(), name, "", time.Minute, nil, nil); err == nil || !strings.Contains(err.Error(), "home") {
			t.Errorf("prepare: %v", err)
		}
	})
}

// Some package tools share files between projects as hard links: one file with two names.
func TestSharedFilesBecomeRealCopies(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	store := w.home + "/store"
	w.script(store+"/tool", "echo tool")
	w.write(store+"/closed", "closed")
	os.Chmod(store+"/closed", 0o444)
	made := w.make()
	command := `mkdir -p node_modules/closed; ln "$HOME/store/tool" node_modules/tool; ln "$HOME/store/closed" node_modules/closed/file; chmod 555 node_modules/closed`
	if err := w.copies.Prepare(t.Context(), name, command, time.Minute, nil, nil); err != nil {
		t.Fatal(err)
	}
	for file, original := range map[string]string{"tool": "tool", "closed/file": "closed"} {
		mine, err := os.Stat(made.Folder + "/node_modules/" + file)
		if err != nil {
			t.Fatal(err)
		}
		theirs, _ := os.Stat(store + "/" + original)
		if os.SameFile(mine, theirs) {
			t.Errorf("%s is still shared", file)
		}
		if mine.Mode() != theirs.Mode() || !mine.ModTime().Equal(theirs.ModTime()) {
			t.Errorf("%s changed: %v %v, want %v %v", file, mine.Mode(), mine.ModTime(), theirs.Mode(), theirs.ModTime())
		}
	}
	if err := os.WriteFile(made.Folder+"/node_modules/tool", []byte("changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.read(store+"/tool"), "echo tool") {
		t.Error("another project's file changed")
	}
	if entries, _ := os.ReadDir(made.Folder + "/node_modules/closed"); len(entries) != 1 {
		t.Errorf("something is left over: %v", entries)
	}
	w.save()
	w.remove()
	w.gone()
}

func TestPrepareOnlyBeforeTheWork(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.ready()
	w.save()
	if err := w.copies.Prepare(t.Context(), name, "touch late", time.Minute, nil, nil); err == nil {
		t.Error("it prepared a run that is over")
	}
}

// python makes a folder like that of an installed Python, and one like a normal .venv in the copy.
func (w *world) python() (folder, command string) {
	w.Helper()
	w.script(w.home+"/python/3.13/bin/python3.13", "true")
	w.write(w.home+"/python/3.13/lib/os.py", "os")
	w.link("python3.13", w.home+"/python/3.13/bin/python3")
	w.link("python/3.13", w.home+"/current")
	return w.home + "/python/3.13", `mkdir -p .venv/bin; echo "*" > .venv/.gitignore; ln -s "$HOME/python/3.13/bin/python3" .venv/bin/python3; ln -s python3 .venv/bin/python`
}

func TestLinksIntoFoldersThatMayBeRead(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		command string   // empty means a normal .venv
		folders []string // below the home folder
		says    []string // empty means that it works
	}{
		"no list":                         {"", nil, []string{".venv/bin/python", "/python/3.13/bin/python3", "May also read"}},
		"the folder":                      {"", []string{"python/3.13"}, nil},
		"a folder above":                  {"", []string{"python"}, nil},
		"the second of two":               {"", []string{"store", "python/3.13"}, nil},
		"another folder":                  {"", []string{"store"}, []string{"May also read"}},
		"a similar name":                  {"", []string{"python/3.1"}, []string{"May also read"}},
		"a folder that is gone":           {"", []string{"python/2"}, []string{"May also read"}},
		"named by a link":                 {`ln -s "$HOME/current/bin/python3" link`, []string{"current"}, nil},
		"the real name":                   {`ln -s "$HOME/python/3.13/bin/python3" link`, []string{"current"}, nil},
		"a link outside on the way":       {`ln -s "$HOME/current/bin/python3" link`, []string{"python/3.13"}, []string{"/current/bin/python3"}},
		"the folder itself":               {`ln -s "$HOME/python/3.13" link`, []string{"python/3.13"}, nil},
		"nothing there yet":               {`ln -s "$HOME/python/3.13/later" link`, []string{"python/3.13"}, nil},
		"up and out again":                {`ln -s "$HOME/python/3.13/../../secret" link`, []string{"python/3.13"}, []string{"/secret"}},
		"out, and back in":                {`ln -s "$HOME/python/3.13/../3.13/bin" link`, []string{"python/3.13"}, []string{"link"}},
		"a second link leads out":         {`ln -s "$HOME/store/out" link`, []string{"store"}, []string{"/secret"}},
		"a second link into another":      {`ln -s "$HOME/store/python" link`, []string{"store", "python"}, nil},
		"a second link into a closed one": {`ln -s "$HOME/store/python" link`, []string{"store"}, []string{"/python/3.13"}},
		"a hidden way":                    {`ln -s "$HOME/store/shut/x" link`, []string{"store"}, []string{"link"}},
		"back into the copy":              {`ln -s "$HOME/store/back" link`, []string{"store"}, nil},
		"to the project":                  {`ln -s "$HOME/code/web-app/README.md" link`, []string{"code"}, []string{"closed"}},
		"to another copy":                 {`ln -s "$HOME/workbench-runs/APP-9-1" link`, []string{"."}, []string{"closed"}},
		"around the end":                  {`ln -s ../../python/3.13 link`, []string{"python/3.13"}, []string{"full path"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			often(t, what, "the folder", "a second link leads out", "a link outside on the way", "another folder", "back into the copy")
			w := newWorld(t)
			_, command := w.python()
			w.write(w.home+"/secret", "secret")
			w.link(w.home+"/secret", w.home+"/store/out")
			w.link(w.home+"/python/3.13", w.home+"/store/python")
			w.link(w.runs+"/APP-12-1/README.md", w.home+"/store/back")
			w.link(w.home+"/secret", w.home+"/store/shut/x")
			os.Chmod(w.home+"/store/shut", 0)
			defer os.Chmod(w.home+"/store/shut", 0o700)
			w.mkdir(w.home + "/python/3.1")
			if test.command != "" {
				command = test.command
			}
			var folders []string
			for _, folder := range test.folders {
				folders = append(folders, w.home+"/"+folder)
			}
			w.make()
			err := w.copies.Prepare(t.Context(), name, command, time.Minute, folders, nil)
			if test.says == nil {
				if err != nil {
					t.Errorf("prepare: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("it allowed the link")
			}
			for _, part := range test.says {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("the reason doesn't say %q: %v", part, err)
				}
			}
		})
	}
	t.Run("not a full path", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.make()
		for _, bad := range []string{"", "python", "../python"} {
			if err := w.copies.Prepare(t.Context(), name, "", time.Minute, []string{bad}, nil); err == nil {
				t.Errorf("it took %q", bad)
			}
		}
	})
}

// A permitted link leads to files of the computer's owner. Nothing we do may reach them.
func TestNothingFollowsAPermittedLink(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, command := w.python()
	store := w.home + "/store"
	w.write(store+"/closed", "closed")
	w.write(store+"/shared", "shared")
	w.write(store+"/HEAD", "ref: refs/heads/main\n")
	w.write(store+"/objects/x", "x")
	w.write(store+"/refs/x", "x")
	w.write(store+"/repo/.git/config", "[core]\n")
	w.write(store+"/"+unfinished+"1", "not ours")
	w.write(store+"/shut/x", "x")
	w.write(store+"/large.bin", "large")
	if err := os.Link(store+"/shared", store+"/second name"); err != nil {
		t.Fatal(err)
	}
	os.Chmod(store+"/closed", 0o200)
	os.Chmod(store+"/shut", 0o100)
	defer os.Chmod(store+"/shut", 0o700)
	outside := &world{T: t, project: w.home}
	picture := func() map[string]string {
		os.Chmod(store+"/closed", 0o600)
		os.Chmod(store+"/shut", 0o700)
		defer os.Chmod(store+"/closed", 0o200)
		defer os.Chmod(store+"/shut", 0o100)
		files := map[string]string{}
		for path, about := range outside.picture() {
			if strings.HasPrefix(path, "store") || strings.HasPrefix(path, "python") {
				files[path] = about
			}
		}
		return files
	}
	modes := func() (text string) {
		for _, name := range []string{"", "/closed", "/shared", "/shut", "/repo", "/repo/.git", "/objects"} {
			info, err := os.Lstat(store + name)
			if err != nil {
				t.Fatal(err)
			}
			which, names := identityOf(info)
			text += fmt.Sprintln(name, info.Mode(), which, names)
		}
		return text
	}
	files, rights := picture(), modes()

	made := w.make()
	command += `; ln -s "$HOME/store" store; for f in closed shared shut repo repo/.git large.bin; do ln -s "$HOME/store/$f" "link-$(basename $f)"; done; echo "*.bin filter=lfs" > .gitattributes; mkdir node_modules; ln -s "$HOME/store" node_modules/store; chmod 0 node_modules`
	if err := w.copies.Prepare(t.Context(), name, command, time.Minute, []string{store, w.home + "/python"}, nil); err != nil {
		t.Fatal(err)
	}
	w.link(store+"/repo/.git", made.Folder+"/src/.git")
	w.link(store, made.Folder+"/"+unfinished+"2")
	result := w.save()
	same(t, "removed", result.Removed, []string{"src/.git"})
	for _, path := range w.committed() {
		if strings.HasPrefix(path, "store/") {
			t.Errorf("a file from outside is in the commit: %s", path)
		}
	}
	if got := w.inCommit("store"); got != store {
		t.Errorf("the link is saved as %q", got)
	}
	if got := w.inCommit("link-large.bin"); got != store+"/large.bin" {
		t.Errorf("the link is saved as %q", got)
	}
	os.Chmod(made.Folder+"/node_modules", 0o500) // so that removing has to open it first
	w.remove()
	w.gone()
	if modes() != rights {
		t.Errorf("rights or names changed:\n%s\nbefore:\n%s", modes(), rights)
	}
	if after := picture(); !maps.Equal(after, files) {
		t.Errorf("files changed: %v\nbefore: %v", after, files)
	}
}
