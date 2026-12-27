package codex

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var errProfileBusy = errors.New("this Codex sign-in is busy. Let the current run finish before trying again")

func privateDirectory(path string) os.FileInfo {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil
	}
	return info
}

// The CLI alone owns auth.json. Only inspect its metadata, even during cleanup.
func privateHome(home string) bool {
	if !privateLogin(home) {
		return false
	}
	info, err := os.Lstat(filepath.Join(home, "auth.json"))
	return err == nil && singleFile(info)
}

func cleanHome(home string) bool {
	files, err := os.ReadDir(home)
	return err == nil && len(files) == 1 && files[0].Name() == "auth.json" && privateHome(home)
}

// resetProfileHome is only for an unpublished generation or an exclusive
// lease after the CLI has stopped. Never erase a ticket's session history.
func resetProfileHome(home string) error {
	dir := filepath.Dir(home)
	gen := filepath.Base(dir)
	profiles, err := profileRoot(filepath.Dir(filepath.Dir(dir)))
	if err != nil || !enrollment.MatchString(gen) || filepath.Join(profiles, gen, "home") != home ||
		privateDirectory(dir) == nil || !privateHome(home) {
		return errProfileGone
	}
	base, err := os.OpenRoot(home)
	if err != nil {
		return errProfileGone
	}
	defer base.Close()
	entries, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return errProfileGone
	}
	for _, entry := range entries {
		switch name := entry.Name(); {
		case name == "auth.json":
			continue
		case strings.EqualFold(name, "auth.json"):
			return errProfileGone
		case strings.EqualFold(name, "sessions"):
			if !entry.IsDir() || base.Remove(name) != nil { // only an empty folder
				return errProfileGone
			}
		case base.RemoveAll(name) != nil:
			return errProfileGone
		}
	}
	if !cleanHome(home) {
		return errProfileGone
	}
	return nil
}

// A crash deliberately leaves busy in place. Another ticket must never
// inherit files from a process that may still be using them.
type profileLease struct {
	root, dir, home, busy string
	folder, login, lock   os.FileInfo
}

func (p profileLease) held() bool {
	_, err := profileRoot(p.root)
	return err == nil && os.SameFile(p.folder, privateDirectory(p.dir)) &&
		os.SameFile(p.login, privateDirectory(p.home)) && os.SameFile(p.lock, privateDirectory(p.busy))
}

// drop also completes a forget request that arrived during the lease.
// Check after removing busy to cover a revocation just before the removal.
func (p profileLease) drop() error {
	if !p.held() || os.Remove(p.busy) != nil {
		return errProfileGone
	}
	marker, err := os.Lstat(filepath.Join(p.dir, "revoked"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !marker.Mode().IsRegular() {
		return errProfileGone
	}
	if _, err := os.Lstat(p.busy); errors.Is(err, os.ErrNotExist) {
		if _, err := profileRoot(p.root); err != nil || !os.SameFile(p.folder, privateDirectory(p.dir)) || os.RemoveAll(p.dir) != nil {
			return errProfileGone
		}
	}
	return nil
}

func (p profileLease) unlock() error {
	if !p.held() || resetProfileHome(p.home) != nil {
		return errProfileGone
	}
	return p.drop()
}

func takeProfile(root, generation string) (profileLease, error) {
	var p profileLease
	profiles, err := profileRoot(root)
	if err != nil || filepath.Clean(root) != root || privateDirectory(root) == nil || !enrollment.MatchString(generation) {
		return p, errProfileGone
	}
	p.root, p.dir = root, filepath.Join(profiles, generation)
	p.home, p.busy = filepath.Join(p.dir, "home"), filepath.Join(p.dir, "busy")
	p.folder = privateDirectory(p.dir)
	if p.folder == nil {
		return p, errProfileGone
	}
	if err := os.Mkdir(p.busy, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return p, errProfileBusy
		}
		return p, errProfileGone
	}
	p.lock, p.login = privateDirectory(p.busy), privateDirectory(p.home)
	// The owner may have revoked this generation just before we acquired it.
	if _, err := os.Lstat(filepath.Join(p.dir, "revoked")); !errors.Is(err, os.ErrNotExist) || !p.held() || !cleanHome(p.home) {
		_ = p.drop() // don't tidy up unexpected state
		return p, errProfileGone
	}
	return p, nil
}

// lockProfile gives the account check the same exclusive access as a run.
func lockProfile(root, generation string) (func() error, error) {
	p, err := takeProfile(root, generation)
	if err != nil {
		return nil, err
	}
	return sync.OnceValue(p.unlock), nil
}

// Only the three reservation markers and the ticket's own rollouts may be
// in the session folder. The markers stay outside the shared home.
func leaseMarkers(session, generation string, before bool) (marks [3]string, ok bool) {
	if real, err := filepath.EvalSymlinks(session); err != nil || real != session || privateDirectory(session) == nil {
		return marks, false
	}
	files, err := os.ReadDir(session)
	if err != nil {
		return marks, false
	}
	for _, entry := range files {
		switch entry.Name() {
		case "profile", "ticket", "account":
		case "sessions":
			if !before || !entry.IsDir() {
				return marks, false
			}
		default:
			return marks, false
		}
	}
	for i, name := range []string{"profile", "ticket", "account"} {
		path := filepath.Join(session, name)
		info, err := os.Lstat(path)
		if err != nil || !singleFile(info) {
			return marks, false
		}
		marks[i], err = profileID(path)
		if err != nil {
			return marks, false
		}
	}
	return marks, marks[0] == generation
}

// moveHistory never follows a link, replaces a folder, or carries another
// name for a file outside the ticket.
func moveHistory(from, to string, original os.FileInfo) (os.FileInfo, error) {
	src, dst := filepath.Join(from, "sessions"), filepath.Join(to, "sessions")
	if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		return nil, errProfileGone
	}
	info, err := os.Lstat(src)
	if errors.Is(err, os.ErrNotExist) && original == nil {
		return nil, nil // a new ticket, or the CLI stopped before it started a session
	}
	if err != nil || !info.IsDir() || original != nil && !os.SameFile(original, info) {
		return nil, errProfileGone
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || strings.EqualFold(d.Name(), "auth.json") {
			return errProfileGone
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil || !singleFile(info) {
				return errProfileGone
			}
		}
		return nil
	})
	if err != nil || os.Rename(src, dst) != nil {
		return nil, errProfileGone
	}
	return info, nil
}

func borrowProfile(root, generation, session string) (string, func() error, error) {
	name := filepath.Base(session)
	if filepath.Dir(session) != root || filepath.Clean(session) != session ||
		strings.EqualFold(name, "profiles") || strings.EqualFold(name, "pending") {
		return "", nil, errProfileGone
	}
	p, err := takeProfile(root, generation)
	if err != nil {
		return "", nil, err
	}
	folder := privateDirectory(session)
	marks, ok := leaseMarkers(session, generation, true)
	if folder == nil || !ok {
		_ = p.drop()
		return "", nil, errProfileGone
	}
	original, err := moveHistory(session, p.home, nil)
	if err != nil {
		_ = p.drop()
		return "", nil, errProfileGone
	}
	release := sync.OnceValue(func() error {
		// Leave busy in place on any uncertainty. Never give the next
		// ticket a session that we couldn't safely return to this one.
		if !p.held() || !os.SameFile(folder, privateDirectory(session)) {
			return errProfileGone
		}
		now, ok := leaseMarkers(session, generation, false)
		if !ok || now != marks {
			return errProfileGone
		}
		if _, err := moveHistory(p.home, session, original); err != nil {
			return err
		}
		return p.unlock()
	})
	return p.home, release, nil
}
