package copies

import (
	"errors"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
)

// unlock takes away the mark with which macOS protects a file from everyone, also from its owner.
func unlock(path string, info fs.FileInfo) error {
	const immutable, appendOnly = 0x2, 0x4
	flags := info.Sys().(*syscall.Stat_t).Flags
	if flags&(immutable|appendOnly) == 0 {
		return nil
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		// Go would follow the link and change another file.
		return exec.Command("/usr/bin/chflags", "-h", "nouchg,nouappnd", path).Run()
	}
	return syscall.Chflags(path, int(flags&^(immutable|appendOnly)))
}

// openList takes away the access list of a file, a second set of rights that macOS has, if it keeps
// us from what we need: 4 is reading, 7 is everything.
func openList(path string, need uint32) error {
	if syscall.Access(path, need) == nil {
		return nil
	}
	return exec.Command("/bin/chmod", "-N", path).Run()
}

// openLists does that for everything in a folder. An access list can forbid only deleting, and that
// shows only when it happens.
func openLists(path string) error {
	var paths []string
	filepath.WalkDir(path, func(path string, entry fs.DirEntry, err error) error {
		// chmod would follow a link and change another file.
		if err == nil && entry.Type()&fs.ModeSymlink == 0 {
			paths = append(paths, path)
		}
		return nil
	})
	var problems []error
	for some := range slices.Chunk(paths, 200) {
		problems = append(problems, exec.Command("/bin/chmod", append([]string{"-N"}, some...)...).Run())
	}
	return errors.Join(problems...)
}
