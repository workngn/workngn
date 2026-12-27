package codex

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"workbench/internal/runner/tool"
)

const loginSettings = "forced_login_method = \"chatgpt\"\ncli_auth_credentials_store = \"file\"\n"

var errProfileGone = errors.New("this Codex sign-in is no longer available. Approve the ticket again and choose Retry")

// The current profile is private to this connection. A new sign-in gets a
// different generation even when the account email hasn't changed.
func profileID(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != 64 {
		return "", errProfileGone
	}
	b, err := os.ReadFile(path)
	if err != nil || !enrollment.Match(b) {
		return "", errProfileGone
	}
	return string(b), nil
}

func profileRoot(root string) (string, error) {
	folder := filepath.Join(root, "profiles")
	if !filepath.IsAbs(root) {
		return "", errProfileGone
	}
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(folder)
	if err != nil || real != folder || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errProfileGone
	}
	return folder, nil
}

func activeProfile(root, generation, connection string) bool {
	folder, err := profileRoot(root)
	if err != nil || !enrollment.MatchString(connection) || !enrollment.MatchString(generation) {
		return false
	}
	current, err := profileID(filepath.Join(folder, "current"))
	if err != nil || current != generation {
		return false
	}
	dir := filepath.Join(folder, generation)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return false
	}
	bound, err := profileID(filepath.Join(dir, "connection"))
	if err != nil || bound != connection {
		return false
	}
	if _, err = os.Lstat(filepath.Join(dir, "forgetting")); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	_, err = os.Lstat(filepath.Join(dir, "revoked"))
	return errors.Is(err, os.ErrNotExist)
}

// ForgetProfile invalidates every reservation and session of this generation.
// A running process keeps its private files until it has stopped.
func ForgetProfile(root string) error {
	return ForgetConnection(root, "")
}

// ForgetConnection discards a sign-in only if it still belongs to the
// connection which was active when the approval started.
func ForgetConnection(root, connection string) error {
	root, err := filepath.EvalSymlinks(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errProfileGone
	}
	folder, err := profileRoot(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errProfileGone
	}
	// Invalidate unfinished browser sign-ins before checking current. Linking
	// the permit into current either happened first or can no longer succeed.
	entries, err := os.ReadDir(folder)
	if err != nil {
		return errProfileGone
	}
	for _, e := range entries {
		gen, ok := strings.CutPrefix(e.Name(), "authorizing-")
		if !ok || !enrollment.MatchString(gen) {
			continue
		}
		permit := filepath.Join(folder, e.Name())
		if connection != "" {
			dir := filepath.Join(folder, gen)
			if privateDirectory(dir) == nil {
				if _, err := os.Lstat(permit); errors.Is(err, os.ErrNotExist) {
					continue
				}
				return errProfileGone
			}
			bound, err := profileID(filepath.Join(dir, "connection"))
			if err != nil {
				if _, err := os.Lstat(permit); errors.Is(err, os.ErrNotExist) {
					continue
				}
				return errProfileGone
			}
			if bound != connection {
				continue
			}
		}
		if err := os.Remove(permit); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errProfileGone
		}
	}
	current := filepath.Join(folder, "current")
	gen, err := profileID(current)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errProfileGone
	}
	dir := filepath.Join(folder, gen)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errProfileGone
	}
	if connection != "" {
		bound, e := profileID(filepath.Join(dir, "connection"))
		if e != nil {
			return errProfileGone
		}
		if bound != connection {
			return nil
		}
	}
	// A crash releases the advisory lock. The durable marker refuses new
	// starts until a later forget finishes the interrupted revocation.
	file, err := os.Open(current)
	if err != nil {
		return errProfileGone
	}
	defer file.Close()
	if lockCurrent(file) != nil {
		return errProfileGone
	}
	if now, err := profileID(current); err != nil || now != gen {
		return errProfileGone
	}
	guard := filepath.Join(dir, "forgetting")
	if err := os.Mkdir(guard, 0700); err != nil && (!errors.Is(err, os.ErrExist) || privateDirectory(guard) == nil) {
		return errProfileGone
	}
	if err = os.Rename(current, filepath.Join(dir, "revoked")); err != nil {
		return errProfileGone
	}
	if _, err = os.Lstat(filepath.Join(dir, "busy")); errors.Is(err, os.ErrNotExist) {
		if err = os.RemoveAll(dir); err != nil {
			return errors.New("couldn't remove the private Codex profile")
		}
	} else if err != nil {
		return errProfileGone
	}
	return ClearPending(root, false)
}

// A separate profile never inherits personal settings or tool connections.
// Only Codex creates, reads and refreshes its own credentials.
func (t Tool) Approve(ctx context.Context, id, connection string) error {
	return t.prepareApproval(ctx, id, connection, login)
}

// ApproveFromApp keeps browser sign-in output off the runner's app channel.
func (t Tool) ApproveFromApp(ctx context.Context, id, connection string) error {
	return t.prepareApproval(ctx, id, connection, func(ctx context.Context, path, home string) error {
		return browserLogin(ctx, path, home, false)
	})
}

func (t Tool) prepareApproval(ctx context.Context, id, connection string, first signInFunc) error {
	if !tool.IsReal() || !enrollment.MatchString(id) || !enrollment.MatchString(connection) {
		return errProfileGone
	}
	path, err := t.Program(ctx)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(t.Home, 0700); err != nil {
		return err
	}
	if t.Home, err = filepath.EvalSymlinks(t.Home); err != nil {
		return err
	}
	return t.approve(ctx, path, id, connection, first)
}

type signInFunc func(context.Context, string, string) error

func (t Tool) approve(ctx context.Context, path, id, connection string, first signInFunc) error {
	if !enrollment.MatchString(id) || !enrollment.MatchString(connection) {
		return errProfileGone
	}
	pending := filepath.Join(t.Home, "pending")
	if err := os.MkdirAll(pending, 0700); err != nil {
		return err
	}
	if err := ClearPending(t.Home, false); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(pending, id)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("cancel the existing sign-in before preparing another one")
	}
	if err := os.MkdirAll(filepath.Join(t.Home, "profiles"), 0700); err != nil {
		return err
	}
	profiles, err := profileRoot(t.Home)
	if err != nil {
		return errProfileGone
	}
	gen, err := profileID(filepath.Join(profiles, "current"))
	if errors.Is(err, os.ErrNotExist) {
		gen, err = t.createProfile(ctx, path, profiles, connection, first)
	}
	if err != nil {
		return err
	}
	if !activeProfile(t.Home, gen, connection) {
		return errProfileGone
	}
	unlock, err := lockProfile(t.Home, gen)
	if err != nil {
		return err
	}
	dir := filepath.Join(profiles, gen)
	home := filepath.Join(dir, "home")
	var mark string
	if err = checkSystemSettings(t.system); err == nil && activeProfile(t.Home, gen, connection) {
		if err = os.WriteFile(filepath.Join(home, "config.toml"), []byte(loginSettings), 0600); err == nil {
			mark = identify(ctx, path, home, gen)
			owner, readErr := profileID(filepath.Join(dir, "owner"))
			if readErr != nil || owner != mark {
				mark = ""
			}
		}
	}
	if finish := unlock(); finish != nil {
		return finish
	}
	if mark == "" || err != nil || !activeProfile(t.Home, gen, connection) {
		return errors.New("Codex couldn't confirm the account. Use codex-forget before signing in again")
	}
	tmp, err := os.MkdirTemp(pending, "sign-in-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for name, value := range map[string]string{"ticket": id, "account": mark, "profile": gen} {
		if err = os.WriteFile(filepath.Join(tmp, name), []byte(value), 0600); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(tmp, filepath.Join(pending, id)); err != nil {
		return errors.New("couldn't reserve this ticket")
	}
	if !activeProfile(t.Home, gen, connection) {
		return errors.Join(errProfileGone, CancelPending(t.Home, id))
	}
	return nil
}

func (t Tool) createProfile(ctx context.Context, path, profiles, connection string, first signInFunc) (string, error) {
	var random [32]byte
	rand.Read(random[:])
	gen := fmt.Sprintf("%x", random)
	dir := filepath.Join(profiles, gen)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(loginSettings), 0600); err != nil {
		return "", err
	}
	if err := checkSystemSettings(t.system); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "connection"), []byte(connection), 0600); err != nil {
		return "", err
	}
	marker := filepath.Join(profiles, "authorizing-"+gen)
	if err := os.WriteFile(marker, []byte(gen), 0600); err != nil {
		return "", err
	}
	defer os.Remove(marker)
	if err := first(ctx, path, home); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !privateHome(home) || checkSystemSettings(t.system) != nil {
		return "", errProfileGone
	}
	owner := identify(ctx, path, home, gen)
	if owner == "" {
		return "", errProfileGone
	}
	if err := os.WriteFile(filepath.Join(dir, "owner"), []byte(owner), 0600); err != nil {
		return "", err
	}
	if err := resetProfileHome(home); err != nil {
		return "", err
	}
	// Publish a complete generation once. Only this random identifier is linked.
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Link(marker, filepath.Join(profiles, "current")); err != nil {
		return "", errors.New("the Codex sign-in was canceled or replaced. Try again")
	}
	keep = true
	return gen, nil
}

type profileRun struct {
	tool.Run
	release func() error
	once    sync.Once
	result  tool.End
}

func (r *profileRun) End() tool.End {
	r.once.Do(func() {
		r.result = r.Run.End()
		// Never give another ticket access while a process might still be running.
		if r.result.Reason == tool.LeftBehind || len(r.result.Left) > 0 {
			return
		}
		if err := r.release(); err != nil {
			r.result.Session = ""
			r.result.Detail = "Codex couldn't close the private session. Check the runner before starting another ticket."
		}
	})
	return r.result
}

func profileTicket(dir, id string) bool {
	gen, err := profileID(filepath.Join(dir, "profile"))
	if err != nil {
		return false
	}
	marks, ok := leaseMarkers(dir, gen, true)
	return ok && marks[1] == id
}

func (t Tool) generation(dir string) (string, error) {
	gen, err := profileID(filepath.Join(dir, "profile"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil || !profileTicket(dir, t.LoginID) || !activeProfile(t.Home, gen, t.Connection) {
		return "", errProfileGone
	}
	return gen, nil
}

func (job work) active() bool {
	return job.generation == "" || activeProfile(job.all, job.generation, job.connection)
}

// An uncertain launch can leave the CLI alive. Quarantine its home just as
// we would after a run that couldn't stop its children.
func holdProfile(started tool.Run, err error, release func() error) (tool.Run, error) {
	if release == nil || tool.PerhapsStarted(err) {
		return started, err
	}
	if err != nil {
		return nil, errors.Join(err, release())
	}
	return &profileRun{Run: started, release: release}, nil
}

func revokedTicket(root, dir string) bool {
	if !enrollment.MatchString(filepath.Base(dir)) {
		return false
	}
	gen, err := profileID(filepath.Join(dir, "profile"))
	if err != nil {
		return false
	}
	current, err := profileID(filepath.Join(root, "profiles", "current"))
	return errors.Is(err, os.ErrNotExist) || err == nil && gen != current
}

// RemainingProfiles lists revoked or unpublished homes for local inspection
// after a crash. A missing runner does not prove that the CLI stopped.
func RemainingProfiles(root string) ([]string, error) {
	root, err := filepath.EvalSymlinks(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errProfileGone
	}
	folder, err := profileRoot(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errProfileGone
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, errProfileGone
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() || !enrollment.MatchString(entry.Name()) {
			continue
		}
		current, err := profileID(filepath.Join(folder, "current"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, errProfileGone
		}
		if entry.Name() == current {
			continue
		}
		if _, err := os.Lstat(filepath.Join(folder, "authorizing-"+entry.Name())); errors.Is(err, os.ErrNotExist) {
			paths = append(paths, filepath.Join(folder, entry.Name()))
		}
	}
	return paths, nil
}
