package copies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"workbench/internal/runner/tool"
)

// record is a copy, and what else we have to remember about it.
type record struct {
	Copy
	Large      string            // where Git LFS keeps large files
	Before     string            // where the branch was before this try, or empty
	Made       identityMark      // the copy's folder that we made
	TempMade   identityMark      // the same for the temporary folder
	SkillsMade identityMark      // and for the folder with skills
	Hooks      map[string]string // what the hooks of the project looked like before the agent's work
	Format     string            // sha1 or sha256
	Author     string
	Email      string
	Settings   [][2]string // the few harmless settings that we take over
	// Hydrated remembers only until Prepare which Git LFS pointers Make filled.
	Hydrated map[string]string `json:",omitempty"`
	// MayGo means that the notes about files name exactly what may be deleted, and that we have begun.
	MayGo bool
	// GoesOn means that the folder is from an earlier run. So the ignore rules and hooks that we noted are
	// those from before the first agent's work, and stay.
	GoesOn bool
	// KeepOut are files that an earlier run left out of its commit, because they may be private.
	KeepOut []string
	// Ignored is what Git ignored before the agent's work: folders that it ignores as a whole, and files
	// with what noteOf says about them. Without it, everything ignored counts as the agent's.
	Ignored map[string]string
	// KeepSecret are files that held a known value when the earlier run was saved. Until they change, they stay
	// out of the commit, because the person may have a new key by now, and then nobody finds the old one.
	KeepSecret []string
	// Was is the stage before Removing. If the copy stays, it has that one again.
	Was Stage

	madeBranch bool
	again      bool // there was a folder for this branch before
	live       bool // we made these folders ourselves just now, or not at all
	aside      bool // the copy's folder is at its place for removing
	unasked    bool // no person wants this removal
	ended      bool // there is proof that nobody works in a copy that isn't saved
}

// closed are the folders that no agent may open: the project, its Git data and all copies.
func (r record) closed(runs string) []string {
	all := []string{r.Project, r.Common, runs}
	if large := tool.RealPath(r.Large); !isInside(large, r.Common) {
		all = append(all, large)
	}
	return all
}

// run is one copy while we work on it. Nobody else can work on it at the same time.
type run struct {
	*Copies
	record
	ctx     context.Context
	id      string // the name, also before there is a record
	lock    *os.File
	mayRead []readable
	rules   []string // files with ignore rules that Prepare found
	// holds is a second lock, for the project, or nil.
	holds *os.File
	// rulesFrom is the commit whose .gitattributes count, instead of those in the copy.
	rulesFrom string
	off       map[string][][2]string // what switchOff found
}

var copyName = regexp.MustCompile(`^[A-Z]{2,6}-[1-9][0-9]{0,8}-[1-9][0-9]*$`)

func (c *Copies) place(name string) string      { return filepath.Join(c.list, name) }
func (c *Copies) recordPath(name string) string { return filepath.Join(c.place(name), "copy.json") }
func (r *run) shadow() string                   { return filepath.Join(r.place(r.id), "git") }

// open locks a copy and reads what we know about it. Without fresh, it must be on the list.
func (c *Copies) open(ctx context.Context, name string, fresh bool) (*run, error) {
	if !copyName.MatchString(name) && !keptName.MatchString(name) {
		return nil, fmt.Errorf("%q isn't a copy's name", name)
	}
	for try := 0; ; try++ {
		if fresh {
			if err := os.MkdirAll(c.place(name), 0o700); err != nil {
				return nil, explain(err)
			}
		}
		path := filepath.Join(c.place(name), "lock")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if errors.Is(err, syscall.EINVAL) && try < 100 {
			continue // macOS says so while someone removes the folder
		}
		if errors.Is(err, fs.ErrNotExist) {
			if fresh {
				continue // someone just removed the folder
			}
			return nil, fmt.Errorf("%s isn't on our list", name)
		}
		if err != nil {
			return nil, explain(err)
		}
		if err := lockFile(file); err != nil {
			file.Close()
			return nil, err
		}
		// Whoever had the lock before may have deleted the file. Then the lock protects nothing.
		mine, _ := file.Stat()
		if now, err := os.Stat(path); err != nil || !os.SameFile(mine, now) {
			unlockFile(file)
			file.Close()
			continue
		}
		r := &run{Copies: c, ctx: ctx, id: name, lock: file, off: map[string][][2]string{}}
		known, err := c.load(name)
		if errors.Is(err, fs.ErrNotExist) && fresh {
			return r, nil
		}
		if err != nil {
			r.close()
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("%s isn't on our list", name)
			}
			return nil, err
		}
		r.record = *known
		return r, nil
	}
}

// close lets others work on the copy. If nothing is known about it, its place on the list goes too.
func (r *run) close() {
	if r.lock == nil {
		return // already done
	}
	if _, err := os.Lstat(r.recordPath(r.id)); errors.Is(err, fs.ErrNotExist) {
		wipe(r.shadow())
		wipe(r.rulesFolder())
		wipe(r.notesPath())
		os.Remove(r.notesPath() + ".tmp")
		os.Remove(r.recordPath(r.id) + ".tmp")
		os.Remove(r.lock.Name())
		os.Remove(r.place(r.id))
	}
	unlockFile(r.lock)
	r.lock.Close()
	r.lock = nil
}

func (c *Copies) load(name string) (*record, error) {
	text, err := os.ReadFile(c.recordPath(name))
	if err != nil {
		return nil, err
	}
	var known record
	// The list says what we may delete, so nothing in it may lead elsewhere.
	if json.Unmarshal(text, &known) != nil || !known.belongs(name) || known.Branch != "agent/"+known.Name || filepath.Base(known.Folder) != known.Entry() ||
		!filepath.IsAbs(known.Folder) || known.Temp != known.Folder+tempEnd || !filepath.IsAbs(known.Common) || known.Start == "" || known.Stage == "" {
		return nil, fmt.Errorf("the file %s is damaged. Look at the copy yourself, then delete both", c.recordPath(name))
	}
	if known.First == "" { // from before there were follow-up runs
		known.First = known.Start
	}
	if known.Began == "" { // from before a run had stretches
		known.Began = known.Start
	}
	if len(known.Runs) == 0 { // from before we noted them
		known.Runs = []string{known.RunID}
	}
	return &known, nil
}

// write saves what we know with a second file and a rename, so a crash can't leave half a file.
func (r *run) write() error {
	text, err := json.MarshalIndent(r.record, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(r.recordPath(r.id), text, 0o600)
}

func replaceFile(path string, text []byte, mode fs.FileMode) error {
	half := path + ".tmp"
	file, err := os.OpenFile(half, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = file.Write(text)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		os.Remove(half)
		return err
	}
	return os.Rename(half, path)
}

// drop takes the copy off the list. close removes the rest.
func (r *run) drop() error {
	r.at("drop: list")
	if err := os.Remove(r.recordPath(r.id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	r.at("drop: rest")
	return nil
}

// List returns every copy but those of ListKept, also those that a killed runner left behind. If it can't read one,
// it returns the others together with an error.
func (c *Copies) List() ([]Copy, error) { return c.all(false) }

func (c *Copies) all(kept bool) ([]Copy, error) {
	entries, err := os.ReadDir(c.list)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var copies []Copy
	var problems []error
	for _, entry := range entries {
		known, err := c.load(entry.Name())
		switch {
		case err == nil:
			if known.Kept != "" && entry.Name() != known.Kept { // we were killed while it got its other name
				if r, err := c.open(context.Background(), entry.Name(), false); err == nil {
					problems = append(problems, r.finishAside())
					r.close()
				}
			}
			if kept == (known.Kept != "") {
				copies = append(copies, known.Copy)
			}
		case !errors.Is(err, fs.ErrNotExist):
			problems = append(problems, err)
		default:
			// We were killed after taking it off the list. Opening and closing it removes the rest.
			if r, err := c.open(context.Background(), entry.Name(), false); err == nil {
				r.close()
			}
		}
	}
	return copies, errors.Join(problems...)
}
