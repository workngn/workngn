package copies

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	// ErrTooNew means that the copy was saved or changed by us too recently.
	ErrTooNew = errors.New("this copy isn't old enough")
	// ErrOnNoBranch means that some work in the copy would be lost.
	ErrOnNoBranch = errors.New("some work in this copy is on no branch")
)

// RemoveOld is a Remove that no person asked for. So it's more careful: the copy must still belong to this
// run, and must have been saved before the given time. All of the agent's work must be on some branch, and so
// must the commit that a person has open in the copy. Otherwise everything stays, with an error.
func (c *Copies) RemoveOld(ctx context.Context, name, runID string, before time.Time) error {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return err
	}
	defer r.close()
	if r.RunID != runID {
		return fmt.Errorf("the copy %s belongs to another run now", name)
	}
	if r.Stage != Saved {
		return ErrNotSaved
	}
	// We write the record when we save the copy, and also when it couldn't be removed.
	info, err := os.Stat(r.recordPath(name))
	if err != nil {
		return explain(err)
	}
	if !info.ModTime().Before(before) {
		return ErrTooNew
	}
	if err := r.checkBranches(); err != nil {
		return explain(err)
	}
	r.unasked = true
	return r.remove("")
}

var hashText = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// checkBranches makes sure that some branch of the project has all commits of the copy, and that the agent
// left nothing outside of them.
func (r *run) checkBranches() error {
	_, err := os.Lstat(r.Folder)
	gone := errors.Is(err, fs.ErrNotExist) // a person deleted it, or only moved it and works there
	if !gone {
		if err := r.onBranch(r.saved()); err != nil {
			return err
		}
	}
	if admin := r.admin(); admin != "" {
		if err := r.checkHead(admin); err != nil {
			return err
		}
	}
	if gone {
		return nil
	}
	notInCommit, err := r.notInCommit("refs/heads/" + r.Branch)
	if err != nil {
		return err
	}
	outside := slices.DeleteFunc(slices.Concat(notInCommit, r.Result.Hidden), func(name string) bool {
		_, err := os.Lstat(filepath.Join(r.Folder, name))
		return errors.Is(err, fs.ErrNotExist)
	})
	if len(outside) > 0 {
		return fmt.Errorf("%w: the file %q", ErrOnNoBranch, outside[0])
	}
	if r.Result.HiddenCount > len(r.Result.Hidden) {
		return fmt.Errorf("%w: %d files", ErrOnNoBranch, r.Result.HiddenCount-len(r.Result.Hidden))
	}
	now, err := r.ignored()
	if err != nil {
		return err
	}
	for name, about := range now {
		if r.Ignored[name] != about {
			return fmt.Errorf("%w: Git ignores %q", ErrOnNoBranch, name)
		}
	}
	return nil
}

// checkHead makes sure that the commit that is open in the copy is on a branch.
func (r *run) checkHead(admin string) error {
	text, err := os.ReadFile(filepath.Join(admin, "HEAD"))
	if err != nil {
		return err
	}
	if head := strings.TrimSpace(string(text)); hashText.MatchString(head) { // otherwise it names a branch
		return r.onBranch(head)
	}
	return nil
}

func (r *run) onBranch(commit string) error {
	branch, err := r.inProject(nil, "for-each-ref", "--count=1", "--contains", commit, "refs/heads")
	if err == nil && len(branch) == 0 {
		err = fmt.Errorf("%w: the commit %.7s", ErrOnNoBranch, commit)
	}
	return err
}

// ignored returns what Git ignores in the copy: folders that it ignores as a whole, and single files.
// Folders that are for programs, such as node_modules, aren't among them.
func (r *run) ignored() (map[string]string, error) {
	out, err := r.inCopy(nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	found := map[string]string{}
	for _, name := range fields(out) {
		parts := strings.Split(strings.TrimSuffix(name, "/"), "/")
		if parts[len(parts)-1] == ".DS_Store" || slices.ContainsFunc(parts, func(part string) bool { return slices.Contains(buildFolders, part) }) {
			continue
		}
		info, err := os.Lstat(filepath.Join(r.Folder, name))
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			found[name] = "folder"
		} else {
			found[name] = noteOf(info)
		}
	}
	return found, nil
}

// Size is about how many bytes a copy uses on the disk, with our own notes about it. What can't be read isn't
// counted. It follows no link, and changes nothing.
func (c *Copies) Size(one Copy) (bytes int64) {
	seen := map[identity]bool{}
	for _, folder := range []string{one.Folder, one.Temp, one.Folder + skillsEnd, c.place(one.Entry())} {
		filepath.WalkDir(folder, func(_ string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return nil
			}
			if which, names := identityOf(info); names > 1 {
				if seen[which] {
					return nil
				}
				seen[which] = true
			}
			bytes += info.Size()
			return nil
		})
	}
	return bytes
}
