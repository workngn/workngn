package copies

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// After Save, the copy also holds files that are in no commit: those that Git ignores, and those that
// we left out. A person may add to them or change them, and Remove must not delete that without a
// word. So Save notes the size and the time of every file.

const mostChanged = 100

// ChangedError is an ErrChanged that says what Remove would delete for good.
type ChangedError struct {
	Files []string // the first 100
	Count int      // of all
	Seen  string   // stands for exactly this state. RemoveAnyway needs it
	Away  string   // the folder of a copy that was never saved, if it isn't there any more
}

func (c *ChangedError) Error() string {
	if c.Away != "" {
		return fmt.Sprintf("the folder %s isn't there, and its work was never saved. If you moved it, move it back and try again", c.Away)
	}
	if c.Count == 1 {
		return fmt.Sprintf("%v: %q", ErrChanged, c.Files[0])
	}
	return fmt.Sprintf("%v: %d files, such as %q", ErrChanged, c.Count, c.Files[0])
}

func (c *ChangedError) Unwrap() error { return ErrChanged }

// notesPath is where the notes are: the name of a file, a zero byte, what we noted, a zero byte.
func (r *run) notesPath() string { return filepath.Join(r.place(r.id), "files") }

// persons stands in the notes for a file that a person changed between two runs. It fits no real file, so
// that file counts as changed for as long as it's there, and Remove asks about it.
const persons = "a person's"

func (r *run) noteFiles() error {
	files, err := r.allFiles()
	if err != nil {
		return err
	}
	earlier, err := r.notedFiles()
	if err != nil {
		return err
	}
	for name, about := range earlier {
		if _, there := files[name]; there && about == persons {
			files[name] = persons
		}
	}
	return r.writeNotes(files)
}

// markPersons remembers files that a person changed, before the next run works beside them.
func (r *run) markPersons(names []string) error {
	if len(names) == 0 {
		return nil
	}
	noted, err := r.notedFiles()
	if err != nil {
		return err
	}
	for _, name := range names {
		noted[name] = persons
	}
	return r.writeNotes(noted)
}

func (r *run) writeNotes(files map[string]string) error {
	var text strings.Builder
	for name, about := range files {
		text.WriteString(name + "\x00" + about + "\x00")
	}
	return replaceFile(r.notesPath(), []byte(text.String()), 0o600)
}

// notedFiles returns nothing if there are no notes. Then every file counts as new.
func (r *run) notedFiles() (map[string]string, error) {
	text, err := os.ReadFile(r.notesPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	files := map[string]string{}
	for pair := range slices.Chunk(fields(text), 2) {
		if len(pair) == 2 {
			files[pair[0]] = pair[1]
		}
	}
	return files, nil
}

func noteOf(info fs.FileInfo) string {
	return fmt.Sprint(info.Mode().Type(), info.Size(), info.ModTime().UnixNano())
}

// allFiles describes everything in the copy but its folders.
func (r *run) allFiles() (map[string]string, error) {
	files := map[string]string{}
	tooDeep, err := r.walk(func(folder string, entries []fs.DirEntry) ([]fs.DirEntry, error) {
		for _, entry := range entries {
			// The first is only a pointer to Git's data. Finder writes the second wherever a person looks.
			if entry.IsDir() || folder == "." && entry.Name() == ".git" && entry.Type().IsRegular() || entry.Name() == ".DS_Store" {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return nil, err
			}
			files[filepath.Join(folder, entry.Name())] = noteOf(info)
		}
		return entries, nil
	})
	for _, folder := range tooDeep {
		files[folder] = "too deep"
	}
	return files, err
}

// notInCommit returns the files that Save left out, and that the given commit doesn't have as they are now. A
// person can have repaired and committed one since. This only compares: Git gets nothing of these files.
func (r *run) notInCommit(commit string) ([]string, error) {
	names := slices.Concat(r.Result.LeftOut, r.Result.Secret)
	if len(names) == 0 {
		return nil, nil
	}
	there, err := r.filesOf(r.Common, commit)
	if err != nil {
		return names, nil // the branch is gone
	}
	var lines strings.Builder
	for _, name := range names {
		if one, is := there[name]; is {
			fmt.Fprintf(&lines, "%s %s 0\t%s\x00", one.mode, one.hash, name)
		}
	}
	for _, step := range []struct {
		in   string
		args []string
	}{
		{"", []string{"read-tree", "--empty"}},
		{lines.String(), []string{"update-index", "-z", "--index-info"}},
		{"", []string{"update-index", "-q", "--refresh"}},
	} {
		if _, err := r.withIndex("left-out", []byte(step.in), step.args...); err != nil {
			return nil, err
		}
	}
	out, err := r.withIndex("left-out", nil, "diff-files", "-z", "--name-only", "--no-ext-diff")
	if err != nil {
		return nil, err
	}
	differ := fields(out)
	return slices.DeleteFunc(names, func(name string) bool {
		_, is := there[name]
		return is && !slices.Contains(differ, name)
	}), nil
}

// inNoCommit returns the files that are new or changed since Save, and that only this copy has. The
// index check holds what Git just found in the copy.
func (r *run) inNoCommit(notInCommit []string) (changed []string, files map[string]string, err error) {
	noted, err := r.notedFiles()
	if err != nil {
		return nil, nil, err
	}
	if files, err = r.allFiles(); err != nil {
		return nil, nil, err
	}
	out, err := r.withIndex("check", nil, "ls-files", "-z", "--cached")
	if err != nil {
		return nil, nil, err
	}
	saved := map[string]bool{}
	for _, name := range fields(out) {
		saved[name] = true
	}
	for _, name := range notInCommit {
		saved[name] = false // Git has at most an older version
	}
	for name, about := range files {
		if noted[name] != about && !saved[name] {
			changed = append(changed, name)
		}
	}
	return changed, files, nil
}

// checkLoss makes sure that nothing in the copy would be lost for good, or that a person said yes to
// exactly that. Then it notes all files, and from now on those may be deleted.
func (r *run) checkLoss(seen string) error {
	var changed []string
	var files map[string]string
	var state string
	var err error
	if r.MayGo {
		// A part may already be gone. Only what is newer than the notes counts.
		var noted map[string]string
		if noted, err = r.notedFiles(); err == nil {
			files, err = r.allFiles()
		}
		for name, about := range files {
			if noted[name] != about {
				changed = append(changed, name)
			}
		}
	} else {
		changed, files, state, err = r.changes()
	}
	if err != nil {
		return err
	}
	if len(changed) > 0 {
		slices.Sort(changed)
		changed = slices.Compact(changed)
		now := sha256.New()
		fmt.Fprintln(now, state)
		for _, name := range changed {
			fmt.Fprintf(now, "%s\x00%s\x00", name, files[name])
		}
		asks := &ChangedError{Files: changed[:min(len(changed), mostChanged)], Count: len(changed), Seen: fmt.Sprintf("%x", now.Sum(nil))}
		if asks.Seen != seen {
			return asks
		}
	}
	if err := r.writeNotes(files); err != nil {
		return err
	}
	r.MayGo = true
	return r.write()
}

// startIndex prepares the index check for a copy that Make didn't finish.
func (r *run) startIndex() error {
	if err := r.makeShadow(); err != nil {
		return err
	}
	_, err := r.withIndex("check", nil, "read-tree", r.Start)
	return err
}

// changes finds what is new in the copy and on no branch. state stands for all files that Git sees.
func (r *run) changes() (changed []string, files map[string]string, state string, err error) {
	err = r.copyIndex(filepath.Join(r.shadow(), "check"), 0o600)
	if r.Stage == Making && errors.Is(err, fs.ErrNotExist) {
		err = r.startIndex()
	}
	if err != nil {
		return nil, nil, "", err
	}
	saved := r.Result.Commit
	if saved == "" {
		saved = r.Start
	}
	before, err := r.filesOf(r.Common, saved)
	if err != nil {
		return nil, nil, "", fmt.Errorf("the project isn't at %s any more, so nobody can tell whether the work is saved there. If you don't need the copy, delete %s yourself", r.Project, r.Folder)
	}
	notInCommit, err := r.notInCommit("refs/heads/" + r.Branch)
	if err != nil {
		return nil, nil, "", err
	}
	now, err := r.tree("check", before, notInCommit)
	if err != nil {
		return nil, nil, "", err
	}
	if changed, files, err = r.inNoCommit(notInCommit); err != nil {
		return nil, nil, "", err
	}
	// In a copy that isn't finished, files may still be missing.
	diff := []string{"diff-tree", "-r", "-z", "--name-only", "--no-renames", "--no-ext-diff"}
	if r.Stage == Making {
		diff = append(diff, "--diff-filter=d")
	}
	onBranch := false
	for _, commit := range []string{saved, "refs/heads/" + r.Branch} {
		tree, err := r.inProject(nil, "rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{tree}")
		onBranch = onBranch || err == nil && strings.TrimSpace(string(tree)) == now
	}
	if !onBranch {
		out, err := r.inCopy(nil, append(diff, saved, now)...)
		if err != nil {
			return nil, nil, "", err
		}
		changed = append(changed, fields(out)...)
	}
	for _, name := range r.Result.Secret { // the agent's work, and it's nowhere else
		if _, there := files[name]; there && slices.Contains(notInCommit, name) {
			changed = append(changed, name)
		}
	}
	// We may have been killed while we wrote one of these.
	changed = slices.DeleteFunc(changed, func(name string) bool {
		return r.Stage == Making && strings.HasPrefix(filepath.Base(name), unfinished)
	})
	return changed, files, now, nil
}
