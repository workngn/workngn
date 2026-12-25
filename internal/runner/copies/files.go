package copies

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// unfinished begins the name of a file that is still being written. If we are killed, it stays
// behind, and the next look through the copy removes it.
const unfinished = ".workngn-unfinished-"

// loosen makes sure that we may read a file, and change a folder. The agent may have closed them.
func loosen(path string, info fs.FileInfo) error {
	if err := unlock(path, info); err != nil {
		return err
	}
	need := fs.FileMode(0o400)
	if info.IsDir() {
		need = 0o700
	} else if !info.Mode().IsRegular() {
		return nil
	}
	if mode := info.Mode().Perm(); mode&need != need {
		if err := os.Chmod(path, mode|need); err != nil {
			return err
		}
	}
	return openList(path, uint32(need>>6))
}

// wipe deletes a file or a folder with everything in it. It never follows a link.
func wipe(path string) error {
	if os.RemoveAll(path) == nil {
		return nil
	}
	filepath.WalkDir(path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil // RemoveAll below says what is wrong
		}
		if info, err := entry.Info(); err == nil {
			loosen(path, info)
		}
		return nil
	})
	if os.RemoveAll(path) == nil {
		return nil
	}
	openLists(path)
	return os.RemoveAll(path)
}

// walk calls visit for every folder in the copy, with what is in it. It opens closed folders, never
// follows a link, and returns the folders whose path is too long for the system. visit returns the
// entries that are still there.
func (r *run) walk(visit func(folder string, entries []fs.DirEntry) ([]fs.DirEntry, error)) (tooDeep []string, err error) {
	var into func(folder string) error
	into = func(folder string) error {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(r.here(), folder)
		info, err := os.Lstat(path)
		if err == nil {
			err = loosen(path, info)
		}
		var entries []fs.DirEntry
		if err == nil {
			entries, err = os.ReadDir(path)
		}
		if errors.Is(err, syscall.ENAMETOOLONG) {
			tooDeep = append(tooDeep, folder)
			return nil
		}
		if err != nil {
			return err
		}
		if entries, err = visit(folder, entries); err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				if err := into(filepath.Join(folder, entry.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return tooDeep, into(".")
}

// copyOver puts a copy of the open file at a path, in one step. add gets the content too.
func copyOver(from *os.File, path string, mode fs.FileMode, add io.Writer) error {
	to, err := os.CreateTemp(filepath.Dir(path), unfinished+"*")
	if err != nil {
		return err
	}
	defer os.Remove(to.Name()) // does nothing after the rename
	_, err = io.Copy(io.MultiWriter(to, add), from)
	if err := errors.Join(err, to.Chmod(mode), to.Close()); err != nil {
		return err
	}
	return os.Rename(to.Name(), path)
}
