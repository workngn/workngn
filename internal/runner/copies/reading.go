package copies

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"workbench/internal/runner/process"
)

// Reading holds the files of one commit, for an agent that answers a question and changes nothing. It has
// no branch and isn't on the list of copies. Nothing in it is worth keeping.
type Reading struct {
	From   string // the branch
	Commit string
	Folder string   // the files, without Git's data. No link is in it, so nothing leads out
	Temp   string   // an empty folder beside them
	Closed []string // as in Copy
}

var readingID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

func (c *Copies) readingPlace(id string) string { return filepath.Join(c.runs, ".answer-"+id) }

// MakeReading writes the files of a branch's last commit into a new folder. What isn't committed isn't in
// it, and neither is a file that leaveOut names. If it fails, nothing is left behind. After a crash,
// RemoveReading clears up.
func (c *Copies) MakeReading(ctx context.Context, project, from, id string, leaveOut func(name string) bool) (made Reading, err error) {
	if !readingID.MatchString(id) {
		return made, fmt.Errorf("%q isn't an answer's ID", id)
	}
	if from == "" { // the open one can be anything, also an agent's work
		return made, errors.New("choose a branch in the computer's rules first")
	}
	place := c.readingPlace(id)
	if err := errors.Join(os.MkdirAll(c.runs, 0o700), os.MkdirAll(c.list, 0o700)); err != nil { // Git starts in the second one
		return made, explain(err)
	}
	if err := os.Mkdir(place, 0o700); err != nil {
		return made, explain(err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(explain(err), wipe(place))
		}
	}()
	lock, err := os.OpenFile(filepath.Join(place, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return made, err
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil {
		return made, err
	}
	defer unlockFile(lock)
	r := &run{Copies: c, ctx: ctx, lock: lock, off: map[string][][2]string{}}
	found, err := r.look(Order{Project: project, From: from})
	if err != nil {
		return made, err
	}
	r.record = found
	made = Reading{From: found.From, Commit: found.Start, Folder: filepath.Join(place, "files"), Temp: filepath.Join(place, "temp"), Closed: found.closed(c.runs)}
	git := filepath.Join(place, "git")
	for _, folder := range []string{made.Folder, made.Temp, filepath.Join(git, "refs")} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return made, err
		}
	}
	if err := bareSettings(git, found.Format); err != nil {
		return made, err
	}
	// Without links, Git writes a small file with the target instead. So a committed link to the home folder
	// opens nothing, however carefully Claude Code follows links.
	env := append(r.quietEnv([2]string{"core.symlinks", "false"}),
		"GIT_DIR="+git, "GIT_WORK_TREE="+made.Folder, "GIT_INDEX_FILE="+filepath.Join(git, "index"), "GIT_OBJECT_DIRECTORY="+filepath.Join(found.Common, "objects"))
	if _, err := r.start(made.Folder, env, nil, "read-tree", found.Start); err != nil {
		return made, err
	}
	names, err := r.start(made.Folder, env, nil, "ls-files", "-z")
	if err != nil {
		return made, err
	}
	var wanted bytes.Buffer
	for name := range bytes.SplitSeq(names, []byte{0}) {
		if len(name) > 0 && (leaveOut == nil || !leaveOut(string(name))) {
			wanted.Write(name)
			wanted.WriteByte(0)
		}
	}
	_, err = r.start(made.Folder, env, wanted.Bytes(), "checkout-index", "-z", "--stdin")
	return made, err
}

// RemoveReading deletes what MakeReading made, also after a crash in the middle. It needs the proof that
// the agent has ended. If nothing is there, that's fine.
func (c *Copies) RemoveReading(id string, gone process.Gone) error {
	if !readingID.MatchString(id) {
		return fmt.Errorf("%q isn't an answer's ID", id)
	}
	if !gone.Of(id) {
		return ErrMayWork
	}
	place := c.readingPlace(id)
	lock, err := os.OpenFile(filepath.Join(place, "lock"), os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return wipe(place)
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil { // a Git that a killed runner left behind
		return err
	}
	defer unlockFile(lock)
	return wipe(place)
}
