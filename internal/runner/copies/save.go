package copies

import (
	"bytes"
	"context"
	"crypto/sha1"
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
	"unicode"

	"workbench/internal/runner/process"
)

// Save removes all Git data that appeared in the copy, and saves the changes as one commit on the
// run's branch. Afterwards, the person can use Git in the copy as usual. Saving twice returns the
// same result.
//
// It needs proof that no program of the run works any more. That is true only for a moment, so call
// process.CheckGone right before.
//
// holds says if a text has a value that must stay on this computer. Files with one don't get into the
// commit. Without holds, nobody looks.
func (c *Copies) Save(ctx context.Context, name string, gone process.Gone, holds Holds) (Result, error) {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return Result{}, err
	}
	defer r.close()
	switch r.Stage {
	case Saved:
		return r.Result, nil
	case Made, Ready:
	default:
		return Result{}, fmt.Errorf("%s has nothing to save", name)
	}
	if !gone.Of(r.RunID) {
		return Result{}, ErrMayWork
	}
	if err := r.isOurs(); err != nil {
		return Result{}, err
	}
	if err := r.save(holds); err != nil {
		return Result{}, explain(err)
	}
	return r.Result, nil
}

func (r *run) save(holds Holds) error {
	if _, err := r.inProject(nil, "cat-file", "-e", r.Start+"^{commit}"); err != nil {
		if r.ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("the project isn't at %s any more. If it has moved, move it back and try again. The work is still in %s", r.Project, r.Folder)
	}
	before, err := r.filesOf(r.Common, r.Start)
	if err != nil {
		return err
	}
	branch, err := r.hash(r.Common, "refs/heads/"+r.Branch)
	if err != nil {
		return err
	}
	r.at("save: clean")
	shared, tooDeep, err := r.clean(before)
	if err != nil {
		return err
	}
	for _, name := range r.KeepOut {
		if _, err := os.Lstat(filepath.Join(r.Folder, name)); err == nil && !slices.Contains(shared, name) {
			shared = append(shared, name)
		}
	}
	// If we were killed after moving the branch, the commit is already there.
	if r.Result.Commit == "" || branch != r.Result.Commit {
		if err := r.commit(before, shared, tooDeep, branch, holds); err != nil {
			return err
		}
	}
	r.at("save: open the copy to Git")
	if err := r.showGit(); err != nil {
		return err
	}
	r.at("save: note the files")
	if err := r.noteFiles(); err != nil {
		return err
	}
	r.at("save: done")
	r.Stage = Saved
	return r.write()
}

func (r *run) commit(before map[string]file, shared, tooDeep []string, branch string, holds Holds) error {
	r.at("save: look for secrets")
	var err error
	if r.Result.Secret, err = r.secret(holds, shared); err != nil { // before Git gets anything
		return err
	}
	r.at("save: files")
	tree, err := r.tree("index", before, slices.Concat(shared, r.Result.Secret))
	if err != nil {
		return err
	}
	if r.Result.LeftOut, err = r.stillThere(shared); err != nil {
		return err
	}
	r.Result.LeftOut = append(r.Result.LeftOut, tooDeep...)
	if r.Result.Hidden, err = r.hidden(); err != nil {
		return err
	}
	if r.Result.HiddenCount = len(r.Result.Hidden); r.Result.HiddenCount > mostHidden {
		r.Result.Hidden = r.Result.Hidden[:mostHidden]
	}
	old, err := r.inCopy(nil, "rev-parse", r.Start+"^{tree}")
	if err != nil {
		return err
	}
	if tree == strings.TrimSpace(string(old)) {
		r.Result.Commit, r.Result.Files = "", nil
		if r.Began != r.Start {
			r.Result.Files, _ = r.namesBetween(r.Began, r.Start) // if a person removed the first one, nobody knows
		}
		return r.changedHooks(before)
	}
	if branch != "" && branch != r.Start {
		return fmt.Errorf("someone changed the branch %s during the run, so the work isn't saved on it. It is still in %s", r.Branch, r.Folder)
	}
	commit, err := r.inCopy([]byte(fmt.Sprintf("%s, run %d\n", r.Ticket, r.Run)), "commit-tree", tree, "-p", r.Start, "-F", "-")
	if err != nil {
		return err
	}
	r.Result.Commit = strings.TrimSpace(string(commit))
	if r.Result.Files, err = r.namesBetween(r.Began, r.Result.Commit); err != nil && r.Began != r.Start {
		r.Result.Files, err = r.namesBetween(r.Start, r.Result.Commit) // a person removed the first one
	}
	if err != nil {
		return err
	}
	if err := r.changedHooks(before); err != nil {
		return err
	}
	r.at("save: note the commit")
	if err := r.write(); err != nil {
		return err
	}
	r.at("save: branch")
	return r.moveBranch(r.Result.Commit, branch)
}

// stillThere returns the files of a list that Git would otherwise have saved.
func (r *run) stillThere(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out, err := r.inCopy(nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, name := range fields(out) {
		known[name] = true
	}
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !known[name] }), nil
}

// tree saves the files of the copy into Git's data and returns the hash of the whole. Without the
// files to leave out: those stay as they were at the start.
func (r *run) tree(index string, before map[string]file, leaveOut []string) (string, error) {
	if err := r.dropOwnRule(); err != nil {
		return "", err
	}
	hash, err := r.treeWithRules(index, before, leaveOut)
	var failed *gitError
	if errors.As(err, &failed) && !errors.Is(err, ErrDiskFull) {
		// The agent may have written rules in .gitattributes that Git can't follow. Its work counts
		// more than its rules, so try again with those of the project.
		r.rulesFrom = r.Start
		hash, err = r.treeWithRules(index, before, leaveOut)
		if errors.As(err, &failed) && !errors.Is(err, ErrDiskFull) && !r.hasEncodings() {
			return r.treeWithoutEncodings(index, before, leaveOut)
		}
	}
	return hash, err
}

const (
	encodingRule = "working-tree-encoding"
	ownRule      = "* !" + encodingRule + "\n" // the first line, only while treeWithoutEncodings works
)

func (r *run) rulesFile() string { return filepath.Join(r.shadow(), "info", "attributes") }

// dropOwnRule removes the line that a killed runner left. With it, encodings that do exist would be ignored.
func (r *run) dropOwnRule() error {
	text, err := os.ReadFile(r.rulesFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	rest, ours := bytes.CutPrefix(text, []byte(ownRule))
	switch {
	case !ours:
		return nil
	case len(rest) == 0:
		return os.Remove(r.rulesFile())
	default:
		return replaceFile(r.rulesFile(), rest, 0o600)
	}
}

// treeWithoutEncodings is for a Git before 2.41. It doesn't know GIT_ATTR_SOURCE, so it still follows the
// agent's rules. An encoding that doesn't exist is the one that stops it. Our own rules come before those.
func (r *run) treeWithoutEncodings(index string, before map[string]file, leaveOut []string) (hash string, err error) {
	old, err := os.ReadFile(r.rulesFile())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(r.rulesFile()), 0o700); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, r.dropOwnRule()) }() // a later run may add an encoding that does exist
	if err := replaceFile(r.rulesFile(), append([]byte(ownRule), old...), 0o600); err != nil {
		return "", err
	}
	return r.treeWithRules(index, before, leaveOut)
}

// hasEncodings says if the project or the person has rules for encodings. Without them, Git would save
// those files in another way than before. If we can't tell, the answer is yes.
func (r *run) hasEncodings() bool {
	before, err := r.filesOf(r.Common, r.Start) // later commits have the agent's rules
	if err != nil {
		return true
	}
	has := func(text []byte, err error) bool {
		return err != nil && !errors.Is(err, fs.ErrNotExist) || bytes.Contains(text, []byte(encodingRule))
	}
	for name, file := range before {
		if strings.EqualFold(filepath.Base(name), ".gitattributes") && has(r.inProject(nil, "cat-file", "blob", file.hash)) {
			return true
		}
	}
	personal := []string{r.rulesFile()}
	for _, setting := range r.Settings {
		if setting[0] == "core.attributesFile" && setting[1] != "" {
			personal = append(personal, setting[1])
		}
	}
	return slices.ContainsFunc(personal, func(name string) bool { return has(os.ReadFile(name)) })
}

func (r *run) treeWithRules(index string, before map[string]file, leaveOut []string) (string, error) {
	large, err := r.saveLarge(index, before, leaveOut)
	if err != nil {
		return "", err
	}
	paths := []string{":(top)"}
	for _, name := range leaveOut {
		paths = append(paths, ":(exclude,top,literal)"+name)
	}
	for _, one := range large {
		paths = append(paths, ":(exclude,top,literal)"+one.name)
	}
	if _, err := r.withIndex(index, []byte(strings.Join(paths, "\x00")), "add", "--all", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
		return "", err
	}
	if len(large) > 0 {
		var lines strings.Builder
		for _, one := range large {
			fmt.Fprintf(&lines, "%s %s 0\t%s\x00", one.mode, one.hash, one.name)
		}
		if _, err := r.withIndex(index, []byte(lines.String()), "update-index", "-z", "--replace", "--index-info"); err != nil {
			return "", err
		}
	}
	tree, err := r.withIndex(index, nil, "write-tree")
	return strings.TrimSpace(string(tree)), err
}

// clean removes Git data from the copy. It returns the files that also have a name outside of it, and
// the folders that are too deep to look into. Git can't save those either.
func (r *run) clean(before map[string]file) (shared, tooDeep []string, err error) {
	type names struct {
		all   int
		found []string
	}
	files := map[identity]*names{}
	var plain []string // folders that look like Git data without being named .git
	remove := func(name string) error {
		if name != ".git" || !r.isOwnGitFile() {
			r.Result.Removed = append(r.Result.Removed, name)
			// Say so before doing it. After a crash, nobody would know.
			if err := r.write(); err != nil {
				return err
			}
		}
		if err := wipe(filepath.Join(r.Folder, name)); err != nil {
			return fmt.Errorf("remove Git's data at %q: %w", name, err)
		}
		return nil
	}
	tooDeep, err = r.walk(func(folder string, entries []fs.DirEntry) ([]fs.DirEntry, error) {
		var stay []fs.DirEntry
		has := map[string]bool{}
		for _, entry := range entries {
			name := filepath.Join(folder, entry.Name())
			link := entry.Type()&fs.ModeSymlink != 0
			// Git would wait forever for someone to write into a pipe.
			pipe := !link && !entry.IsDir() && !entry.Type().IsRegular() && isRulesName(entry.Name())
			if strings.HasPrefix(entry.Name(), unfinished) {
				if err := wipe(filepath.Join(r.Folder, name)); err != nil {
					return nil, err
				}
				continue
			}
			if isGitName(entry.Name()) || pipe || link && isModulesName(entry.Name()) {
				if err := remove(name); err != nil {
					return nil, err
				}
				continue
			}
			stay = append(stay, entry)
			has[strings.ToLower(entry.Name())] = true
			if !entry.Type().IsRegular() {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return nil, err
			}
			if err := loosen(filepath.Join(r.Folder, name), info); err != nil {
				return nil, err
			}
			if which, all := identityOf(info); all > 1 {
				if files[which] == nil {
					files[which] = &names{all: all}
				}
				files[which].found = append(files[which].found, name)
			}
		}
		if has["head"] && (has["commondir"] || has["objects"] && has["refs"]) {
			plain = append(plain, folder)
		}
		return stay, nil
	})
	if err != nil {
		return nil, nil, err
	}
	// Git also treats a folder with the right content as its own, whatever its name is. Without the
	// file HEAD, it doesn't.
	for _, folder := range plain {
		if r.isUnchanged(folder, before) {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(r.Folder, folder))
		if err != nil {
			return nil, nil, err
		}
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), "HEAD") {
				if err := remove(filepath.Join(folder, entry.Name())); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	for _, one := range files {
		if len(one.found) < one.all {
			shared = append(shared, one.found...)
		}
	}
	slices.Sort(shared)
	return shared, tooDeep, nil
}

// isUnchanged says whether a folder has only files that the project had before the run.
func (r *run) isUnchanged(folder string, before map[string]file) bool {
	return filepath.WalkDir(filepath.Join(r.Folder, folder), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(r.Folder, path)
		if err != nil || !entry.Type().IsRegular() {
			return errors.Join(err, errChanged)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		info, err := in.Stat()
		if err != nil {
			return err
		}
		sum := sha1.New()
		if r.Format == "sha256" {
			sum = sha256.New()
		}
		fmt.Fprintf(sum, "blob %d\x00", info.Size())
		n, err := io.Copy(sum, in)
		if err != nil || n != info.Size() || before[name].hash != fmt.Sprintf("%x", sum.Sum(nil)) {
			return errors.Join(err, errChanged)
		}
		return nil
	}) == nil
}

var errChanged = errors.New("changed")

// isGitName finds every name that Git, macOS or Windows may read as .git. A person can also open
// the branch on another system.
func isGitName(name string) bool {
	for part := range strings.SplitSeq(name, `\`) {
		part = plainName(part)
		if part == ".git" || part == "git~1" {
			return true
		}
	}
	return false
}

// isRulesName finds the files that Git reads in every folder.
func isRulesName(name string) bool {
	name = plainName(name)
	return name == ".gitignore" || name == ".gitattributes"
}

var shortModulesName = regexp.MustCompile(`^(gitmod~[1-4]|gi7eb.*~[0-9]+)$`)

// isModulesName finds .gitmodules. Git refuses to save a link with that name.
func isModulesName(name string) bool {
	name = plainName(name)
	return name == ".gitmodules" || shortModulesName.MatchString(name)
}

func plainName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1 // invisible, and older disks of macOS leave these out
		}
		return unicode.ToLower(r)
	}, name)
	name, _, _ = strings.Cut(name, ":")
	return strings.TrimRight(name, " .")
}

func (r *run) gitFile() string {
	if admin := r.admin(); admin != "" {
		return "gitdir: " + admin + "\n"
	}
	return ""
}

// isOwnGitFile says whether the copy's .git is the one from an earlier try to save. It opens only a
// small plain file: reading a pipe or a device could take forever.
func (r *run) isOwnGitFile() bool {
	path, own := filepath.Join(r.Folder, ".git"), r.gitFile()
	info, err := os.Lstat(path)
	if err != nil || own == "" || !info.Mode().IsRegular() || info.Size() != int64(len(own)) {
		return false
	}
	text, err := os.ReadFile(path)
	return err == nil && string(text) == own
}

// showGit lets the person use Git in the copy. If they made Git forget it, there is nothing to do.
func (r *run) showGit() error {
	admin := r.admin()
	if admin == "" {
		return nil
	}
	if err := r.copyIndex(filepath.Join(admin, "index"), 0o644); err != nil {
		return err
	}
	return replaceFile(filepath.Join(r.Folder, ".git"), []byte(r.gitFile()), 0o644)
}

// copyIndex keeps the index's time. Git compares only whole seconds, and looks into a file that is as new as
// the index. With a newer index, it would miss a change in the same second that keeps the size.
func (r *run) copyIndex(to string, mode fs.FileMode) error {
	from := filepath.Join(r.shadow(), "index")
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	index, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := replaceFile(to, index, mode); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
