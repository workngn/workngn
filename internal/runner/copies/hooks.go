package copies

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Some projects keep their Git hooks in their own files, for example with Husky, or programs that
// compare, filter or merge. While we work, none of them runs. But the person may use Git in the saved copy, and then one that the agent changed
// runs with all of their rights. We can't forbid that, only name those files.

// programs are the settings with a command that Git starts by itself.
const programs = `^(core\.fsmonitor|hook\..*\.command|diff\.external|diff\..*\.(textconv|command)|filter\..*\.(clean|smudge|process)|merge\..*\.driver)$`

// markHooks describes every file in the copy that the person's Git would start there, or that lies
// beside a hook. What those start in turn, we can't know. unclear names the settings that we can't
// follow.
func (r *run) markHooks() (marks map[string]string, unclear []string, err error) {
	// Settings can depend on the folder and the branch, so ask as the person's Git will in the copy.
	data := r.admin()
	if data == "" {
		data = r.Common // the work still has to be saved
	}
	folders, err := r.settingsOf(r.here(), []string{"GIT_DIR=" + data}, "--type=path", "--get-regexp", `^core\.hookspath$`)
	if err != nil {
		return nil, nil, err
	}
	marks = map[string]string{}
	for _, line := range folders {
		if _, value, _ := strings.Cut(line, "\n"); value != "" {
			err = errors.Join(err, r.markFolder(value, marks))
		}
	}
	if err != nil {
		return nil, nil, err
	}
	commands, err := r.settingsOf(r.here(), []string{"GIT_DIR=" + data}, "--get-regexp", programs)
	if err != nil {
		return nil, nil, err
	}
	for _, line := range commands {
		key, value, _ := strings.Cut(line, "\n")
		if !r.markCommand(value, marks) && !slices.Contains(unclear, key) {
			unclear = append(unclear, key)
		}
	}
	return marks, unclear, nil
}

// arguments are what Git gives to a command. They are never the program.
var arguments = regexp.MustCompile(`\$[0-9@*#]`)

// markCommand marks every word of a command that is a file of the copy. It says false if the command
// may start something that we can't place.
func (r *run) markCommand(command string, marks map[string]string) bool {
	command = arguments.ReplaceAllString(command, "")
	clear := !strings.ContainsAny(command, "$`*?[")
	for _, word := range strings.FieldsFunc(command, func(c rune) bool { return strings.ContainsRune(" \t\n\"'`;|&()<>=", c) }) {
		if rest, ok := strings.CutPrefix(word, "~/"); ok {
			word = filepath.Join(r.variable("HOME"), rest)
		}
		path := r.fromCopy(word)
		if !isInside(path, r.Folder) || path == r.Folder {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			clear = false // it may go there first, or start what is in it
		} else if _, err := os.Lstat(path); err == nil {
			r.mark(path, path, marks)
		}
	}
	return clear
}

// fromCopy is what a path in the settings means to a Git that runs in the copy.
func (r *run) fromCopy(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(r.Folder, path)
}

func (r *run) markFolder(value string, marks map[string]string) error {
	folder := r.fromCopy(value)
	if filepath.Base(folder) == "_" {
		folder = filepath.Dir(folder) // Husky's own scripts there call those beside it
	}
	// A link on the way may lead to another folder than before.
	for path := folder; path != r.Folder && isInside(path, r.Folder); path = filepath.Dir(path) {
		if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			r.mark(path, path, marks)
		}
	}
	real, err := filepath.EvalSymlinks(folder)
	if err != nil || !isInside(real, r.Folder) {
		return nil // nothing is there, or it isn't the agent's
	}
	return filepath.WalkDir(real, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil // too deep, for example. Git couldn't start it either
		}
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() {
			r.mark(path, path, marks)
		} else if path != real && real == r.Folder {
			return fs.SkipDir // the whole copy isn't a folder of hooks, only what lies at its top
		}
		return nil
	})
}

// mark notes the content of a file, whether it may run, and where it leads if it's a link. It only
// opens plain files in the copy.
func (r *run) mark(named, path string, marks map[string]string) {
	name, err := filepath.Rel(r.Folder, named)
	if err != nil {
		return
	}
	target, _ := os.Readlink(path)
	about := "?"
	if real, err := filepath.EvalSymlinks(path); err == nil && isInside(real, r.Folder) {
		if info, err := os.Lstat(real); err == nil && info.Mode().IsRegular() {
			if file, err := os.Open(real); err == nil {
				sum := sha256.New()
				if _, err := io.Copy(sum, file); err == nil {
					about = fmt.Sprintf("%v %x", info.Mode()&0o111 != 0, sum.Sum(nil))
				}
				file.Close()
			}
		}
	}
	marks[name] = target + "\x00" + about
}

// firstHooks marks them before the agent's work. If the copy begins with an earlier run's work, what
// changed there gets no mark, so it counts as changed.
func (r *run) firstHooks() (map[string]string, error) {
	marks, _, err := r.markHooks()
	if err != nil || r.First == r.Start {
		return marks, err
	}
	changed, _ := r.namesBetween(r.First, r.Start) // if a person removed the first commit, nobody knows
	for _, name := range changed {
		delete(marks, name)
	}
	return marks, nil
}

func (r *run) namesBetween(from, to string) ([]string, error) {
	out, err := r.inCopy(nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", "--no-ext-diff", from, to)
	return fields(out), err
}

// changedHooks compares with the marks from before the agent's work, and in a follow-up run from before
// the first one: whoever uses Git in the copy starts what all of them changed. If the setting is newer
// than the marks, the commits still say what changed.
func (r *run) changedHooks(before map[string]file) error {
	now, unclear, err := r.markHooks()
	if err != nil {
		return err
	}
	files := r.Result.Files
	if r.First != r.Start {
		first, err1 := r.filesOf(r.Common, r.First)
		all, err2 := r.namesBetween(r.First, r.saved())
		if err1 == nil && err2 == nil { // a person may have removed the first commit
			before, files = first, all
		} else if r.ctx.Err() != nil {
			return r.ctx.Err()
		}
	}
	inCommit := map[string]bool{}
	for _, name := range files {
		inCommit[name] = true
	}
	var changed []string
	for name, about := range now {
		earlier, marked := r.Hooks[name]
		_, known := before[name]
		if marked && earlier != about || !marked && (!known || inCommit[name]) {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	r.Result.Hooks, r.Result.Unclear = changed, unclear
	return nil
}
