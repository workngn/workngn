package copies

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Holds says if a text has a value that must stay on this computer.
type Holds func(text io.Reader) (bool, error)

// secret finds the files that Git would add to the commit now, and that hold such a value, also in their name
// or as the place that a link leads to. A file that can't be read is an error, because nobody knows then.
func (r *run) secret(holds Holds, leaveOut []string) (found []string, err error) {
	earlier, err := r.stillSecret()
	if err != nil {
		return nil, err
	}
	if holds == nil && len(earlier) == 0 {
		return nil, nil
	}
	out, err := r.inCopy(nil, "ls-files", "-z", "--modified", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	names := fields(out)
	slices.Sort(names)
	for _, name := range slices.Compact(names) { // one that is both would come twice
		if slices.Contains(leaveOut, name) {
			continue
		}
		is := slices.Contains(earlier, name)
		if !is && holds != nil {
			if is, err = r.holdsSecret(name, holds); err != nil {
				return nil, err
			}
		}
		if is {
			found = append(found, name)
		}
	}
	return found, nil
}

func (r *run) holdsSecret(name string, holds Holds) (bool, error) {
	path := filepath.Join(r.Folder, name)
	if !r.inPlainFolders(name) {
		return false, nil // its folder is gone, or is a link or a file now. Git saves only that one
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir() {
		return false, nil // deleted, and Git only notes that
	}
	if err != nil {
		return false, err
	}
	if in, err := holds(strings.NewReader(name)); err != nil || in {
		return in, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		to, err := os.Readlink(path)
		if err != nil {
			return false, err
		}
		return holds(strings.NewReader(to))
	}
	if !info.Mode().IsRegular() {
		return false, nil // Git doesn't save those
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	return holds(file)
}

// stillSecret returns those of KeepSecret that nobody has changed since the earlier run was saved.
func (r *run) stillSecret() ([]string, error) {
	if len(r.KeepSecret) == 0 {
		return nil, nil
	}
	noted, err := r.notedFiles()
	if err != nil {
		return nil, err
	}
	files, err := r.allFiles()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(r.KeepSecret), func(name string) bool {
		about, there := files[name]
		return !there || noted[name] != about
	}), nil
}
