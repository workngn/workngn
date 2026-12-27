package runner

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"workbench/internal/runner/keyplaces"
	"workbench/internal/visible"
)

var errMissingFolder = errors.New("this folder doesn't exist. Check the path and try again")

var errMissingGit = errors.New("this folder has no .git folder. Choose the top folder of a Git project")

// place is a folder as it was when the person said yes. The system numbers every folder. If another
// one takes its place, at least one of the numbers differs. There are two, because some disks give
// the number of a deleted folder to the next new one.
type place struct {
	Path   string `json:"path"` // without links, as the disk writes it
	Number uint64 `json:"number"`
	Git    uint64 `json:"git"` // of the folder with its Git data
}

// look finds the real folder behind a path. It refuses everything that isn't the top of an ordinary
// Git project, and everything that would open the home folder, keys or this program's own settings.
func (r *Runner) look(path string) (place, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return place{}, err
	}
	real, err := filepath.EvalSymlinks(full)
	if errors.Is(err, fs.ErrNotExist) {
		return place{}, errMissingFolder
	}
	if err != nil {
		return place{}, errors.New("can't open this folder. Check the path and whether you can read it")
	}
	info, err := os.Stat(real)
	if err != nil {
		return place{}, errors.New("can't open this folder. Check the path and whether you can read it")
	}
	if !info.IsDir() {
		return place{}, errors.New("this isn't a folder. Choose the top folder of a Git project")
	}
	if real, err = spelling(real); err != nil {
		return place{}, errors.New("can't open this folder. Check the path and whether you can read it")
	}
	if visible.FileName(real) != real {
		return place{}, errors.New("the path has characters that can't be shown here, so you couldn't check it. Rename the folder first")
	}
	if err := r.tooMuch(real); err != nil {
		return place{}, err
	}
	git, err := os.Lstat(filepath.Join(real, ".git"))
	if errors.Is(err, fs.ErrNotExist) {
		return place{}, errMissingGit
	}
	if err != nil {
		return place{}, errors.New("can't open the Git data. Check that you can read the .git folder")
	}
	if !git.IsDir() {
		return place{}, errors.New("the Git data of this folder lies somewhere else, as in a second working copy. Allow the main folder instead")
	}
	return place{Path: real, Number: number(info), Git: number(git)}, nil
}

// tooMuch refuses a folder that holds the temporary or home folder, or that holds or lies in our own settings.
// Whoever could write there could approve more folders.
func (r *Runner) tooMuch(folder string) error {
	if inside, err := holds(folder, os.TempDir()); err != nil {
		return err
	} else if inside {
		return errors.New("this folder includes the system folder for temporary files, where the runner keeps its connection to workspace tools. Choose a project folder that doesn't contain it")
	}
	if r.home == "" || r.store.folder == "" {
		return errors.New("can't find your home folder, so no folder can be checked")
	}
	for _, own := range []string{r.home, r.store.folder} {
		inside, err := holds(folder, own)
		if err != nil {
			return err
		}
		if inside {
			return errors.New("this folder includes your home folder or the runner's settings. Choose a project folder that contains neither")
		}
	}
	if inside, err := holds(r.store.folder, folder); err != nil {
		return err
	} else if inside {
		return errors.New("this folder is inside the runner's settings. Choose a project folder outside them")
	}
	for _, keys := range keyplaces.In(r.home) {
		// Also what holds the place itself, because that can be a link that leads out of the folder.
		for _, pair := range [][2]string{{keys, folder}, {folder, keys}, {folder, filepath.Dir(keys)}} {
			found, err := holds(pair[0], pair[1])
			if errors.Is(err, fs.ErrNotExist) {
				continue // most people have only a few of these places
			}
			if err != nil {
				return err
			}
			if found {
				return errors.New("this folder includes or lies inside a place for keys or passwords (" + keys + "). Choose another folder that neither contains nor sits inside that location")
			}
		}
	}
	return nil
}

// holds says whether inner is outer or lies in it. It asks the disk about every folder on the way,
// because one folder can have several spellings.
func holds(outer, inner string) (bool, error) {
	wanted, err := os.Stat(outer)
	if err != nil {
		return false, fmt.Errorf("can't check the folder: %w", err)
	}
	if inner, err = filepath.EvalSymlinks(inner); err != nil {
		return false, fmt.Errorf("can't check the folder: %w", err)
	}
	for {
		info, err := os.Stat(inner)
		if err != nil {
			return false, fmt.Errorf("can't check the folder: %w", err)
		}
		if os.SameFile(wanted, info) {
			return true, nil
		}
		above := filepath.Dir(inner)
		if above == inner {
			return false, nil
		}
		inner = above
	}
}

// stillThere refuses a folder that was moved or replaced since the yes, also by a link.
func (r *Runner) stillThere(folder place) error {
	now, err := r.look(folder.Path)
	if err != nil {
		return err
	}
	if now != folder {
		return errors.New("this isn't the folder that you allowed. It was moved or replaced. Allow it again if that is right")
	}
	return nil
}
