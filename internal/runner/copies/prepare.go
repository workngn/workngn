package copies

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"context"
)

// Prepare runs the command that the computer's owner chose, for example "pnpm install". Without a
// command, it only checks the copy. Nothing else may work in the copy before Prepare worked: only
// then do we know that no link leads out, and that no file is shared with another project. out gets
// what the command writes, and may be nil.
//
// mayRead is the owner's list "May also read", with full paths. A link may lead out of the copy only
// into these folders, for example to the installed Python. That is safe only as long as the sandbox
// forbids writing there. We never follow such a link ourselves, except to see where it leads.
//
// The command has all rights of the person. It's the project's own script, from before the agent.
func (c *Copies) Prepare(ctx context.Context, name, command string, limit time.Duration, mayRead []string, out io.Writer) error {
	return c.prepare(ctx, name, command, limit, mayRead, out, command != "")
}

// AfterInstall checks a copy after the runner ran the owner's command itself.
func (c *Copies) AfterInstall(ctx context.Context, name string, mayRead []string) error {
	return c.prepare(ctx, name, "", 0, mayRead, nil, true)
}

func (c *Copies) prepare(ctx context.Context, name, command string, limit time.Duration, mayRead []string, out io.Writer, installed bool) error {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return err
	}
	defer r.close()
	if r.Stage != Made {
		return fmt.Errorf("%s can't be prepared, because it is already %s", name, r.Stage)
	}
	if installed && (r.GoesOn || r.First != r.Start) {
		return errors.New("a prepare command must not run on an agent's work")
	}
	if err := r.isOurs(); err != nil {
		return err
	}
	if err := r.allow(mayRead); err != nil {
		return err
	}
	if command != "" {
		if err := r.command(command, limit, out); err != nil {
			return err
		}
	}
	r.at("prepare: check")
	tooDeep, err := r.walk(r.checkFolder)
	if err != nil {
		return explain(err)
	}
	if len(tooDeep) > 0 {
		return fmt.Errorf("the folder %q is too deep to check its links", tooDeep[0])
	}
	if !r.GoesOn {
		r.at("prepare: ignore rules")
		if err := r.addRules(); err != nil {
			return explain(err)
		}
		r.at("prepare: hooks")
		if r.Hooks, err = r.firstHooks(); err != nil {
			return explain(err)
		}
		if r.Ignored, err = r.ignored(); err != nil {
			return explain(err)
		}
	}
	if installed {
		if err := r.notePrepared(); err != nil {
			return explain(err)
		}
	}
	r.Hydrated = nil
	r.at("prepare: done")
	r.Stage = Ready
	return explain(r.write())
}

// Use the original bytes, even when two names would look alike after cleaning.
// Keep private names out of the notes for a later review.
func pathMark(name string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(name))) }

// notePrepared only reads the copy. Keep the original index and base so the
// final commit and review include all edits, even on a file changed twice.
func (r *run) notePrepared() error {
	out, err := r.inCopy(nil, "ls-files", "-z", "--modified", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	r.PreparedPaths = map[string]bool{}
	for _, name := range fields(out) {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		mark := pathMark(name)
		if before, ok := r.Hydrated[mark]; ok && r.isPlainFile(name) {
			same, err := r.sameLarge(name, before)
			if err != nil {
				return err
			}
			if same {
				continue
			}
		}
		r.PreparedPaths[mark] = true
	}
	return nil
}

// The first process waits until we end, however that happens, and then ends the whole group. It
// notices because the other end of its pipe is ours. The command itself doesn't get the pipe.
const withWatcher = `(read -r _ <&3; kill -KILL 0) >/dev/null 2>&1 & exec 3<&-; exec /bin/sh -c "$1"`

func (r *run) command(command string, limit time.Duration, out io.Writer) error {
	ctx, cancel := context.WithTimeout(r.ctx, limit)
	defer cancel()
	watched, ours, err := os.Pipe()
	if err != nil {
		return err
	}
	defer ours.Close()
	defer watched.Close()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", withWatcher, "sh", command)
	cmd.Dir = r.Folder
	// The runs folder may lie in another project, for example one for the whole home folder.
	cmd.Env = append(r.person(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(r.Folder), "PWD="+r.Folder)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.ExtraFiles = []*os.File{watched}
	together(cmd)
	cmd.Cancel = func() error { return endTogether(cmd) }
	cmd.WaitDelay = 2 * time.Second // for something in the background that still writes
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the prepare command: %w", err)
	}
	r.at("prepare: running")
	err = cmd.Wait()
	endTogether(cmd)
	switch {
	case r.ctx.Err() != nil:
		return r.ctx.Err()
	case ctx.Err() != nil:
		return fmt.Errorf("the prepare command took longer than %v", limit)
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		return fmt.Errorf("the prepare command didn't work: %w", err)
	}
	return nil
}

// checkFolder refuses links that lead out of the copy, and gives the copy its own version of files
// that other projects share.
func (r *run) checkFolder(folder string, entries []fs.DirEntry) ([]fs.DirEntry, error) {
	var stay []fs.DirEntry
	for _, entry := range entries {
		name := filepath.Join(folder, entry.Name())
		path := filepath.Join(r.Folder, name)
		switch {
		case strings.HasPrefix(entry.Name(), unfinished):
			if err := wipe(path); err != nil {
				return nil, err
			}
			continue
		case entry.Type()&fs.ModeSymlink != 0:
			if err := r.checkLink(name); err != nil {
				return nil, err
			}
		case entry.Type().IsRegular():
			if entry.Name() == ignoreFile {
				r.rules = append(r.rules, name)
			}
			if err := r.ownFile(folder, path); err != nil {
				return nil, fmt.Errorf("make a real copy of the shared file %q: %w", name, err)
			}
		}
		stay = append(stay, entry)
	}
	return stay, nil
}

// checkLink follows a link step by step, through other links too. Each step must lie in the copy or
// in a folder that the agent may read, also if the link would come back, or if there is nothing at
// the end yet.
func (r *run) checkLink(name string) error {
	at := r.Folder // always a real path
	next := strings.Split(name, "/")
	refuse := func(where string) error {
		where = filepath.Clean(where)
		switch {
		case r.mayBeAt(where):
			return fmt.Errorf("the link %q leaves the copy on its way to %q. Only a link with the full path may do that", name, where)
		case r.isClosed(where):
			return fmt.Errorf("the link %q leads out of the copy, to %q. That folder stays closed", name, where)
		}
		return fmt.Errorf(`the link %q leads out of the copy, to %q. If the agent may read there, add that folder under "May also read"`, name, where)
	}
	for links := 0; len(next) > 0; {
		part := next[0]
		next = next[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			at = filepath.Dir(at)
			if !r.mayBeAt(at) {
				return refuse(filepath.Join(at, filepath.Join(next...)))
			}
			continue
		}
		target, err := os.Readlink(filepath.Join(at, part))
		if err != nil {
			at = filepath.Join(at, part)
			if !r.mayBeAt(at) {
				return refuse(filepath.Join(at, filepath.Join(next...)))
			}
			// Either it's no link, or nothing is there. Outside, it may also be hidden from us.
			if errors.Is(err, fs.ErrPermission) && !isInside(at, r.Folder) {
				return fmt.Errorf("the link %q leads to %q, and we can't look at that", name, at)
			}
			continue
		}
		if links++; links > 40 {
			return fmt.Errorf("the link %q leads to itself", name)
		}
		if filepath.IsAbs(target) {
			start, rest, known := r.enter(target)
			if !known || !r.mayBeAt(start) {
				return refuse(filepath.Join(target, filepath.Join(next...)))
			}
			at, target = start, rest
		}
		next = append(strings.Split(target, "/"), next...)
	}
	return nil
}

// readable is a folder of the list "May also read", as the owner wrote it and without links.
type readable struct{ named, real string }

// allow takes over that list. A folder that doesn't exist opens nothing.
func (r *run) allow(folders []string) error {
	for _, folder := range folders {
		if !filepath.IsAbs(folder) {
			return fmt.Errorf(`%q under "May also read" needs its full path`, folder)
		}
		if real, err := filepath.EvalSymlinks(folder); err == nil {
			r.mayRead = append(r.mayRead, readable{filepath.Clean(folder), real})
		}
	}
	return nil
}

// enter finds the folder that a full path begins with, and returns its real path and the rest. The
// owner's own name for a folder counts too: Python's links often use one that is itself a link.
func (r *run) enter(target string) (start, rest string, known bool) {
	for _, folder := range append([]readable{{r.Folder, r.Folder}}, r.mayRead...) {
		for _, begin := range []string{folder.named, folder.real} {
			if isInside(target, begin) {
				return folder.real, strings.TrimPrefix(target, begin), true
			}
		}
	}
	return "", "", false
}

// mayBeAt says whether a step may lie at a real path. What is closed to the agent stays closed,
// also in a folder that it may read.
func (r *run) mayBeAt(path string) bool {
	if isInside(path, r.Folder) {
		return true
	}
	return !r.isClosed(path) && slices.ContainsFunc(r.mayRead, func(folder readable) bool { return isInside(path, folder.real) })
}

func (r *run) isClosed(path string) bool {
	return slices.ContainsFunc(r.Closed, func(folder string) bool { return mayLieIn(path, folder) })
}

// ownFile replaces a file that has more than one name with a real copy. Otherwise a change here
// would also change another project.
func (r *run) ownFile(folder, path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if _, names := identityOf(info); names < 2 {
		return nil
	}
	// The file stays shared until the rename, so its own rights must not change.
	from, err := os.Open(path)
	if err != nil {
		return err
	}
	defer from.Close()
	if err := copyOver(from, path, info.Mode().Perm(), io.Discard); err != nil {
		return err
	}
	return os.Chtimes(path, info.ModTime(), info.ModTime())
}
