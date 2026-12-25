package runner

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Key is this computer's secret key. The text is inside a function, so printing a Key can't show
// it, not even as part of something larger. Only the file and the request header call reveal.
type Key struct{ reveal func() string }

func newKey() Key { return keyFrom(rand.Text()) }

func keyFrom(text string) Key { return Key{func() string { return text }} }

func (Key) Format(state fmt.State, _ rune) { fmt.Fprint(state, "[hidden]") }

// saved is what this computer remembers.
type saved struct {
	Server, Computer, Workspace string
	Key                         Key
	// Unfinished means that the yes was sent, but no reply came. The server knows how it ended.
	Unfinished bool
}

// onDisk is how it looks in the file.
type onDisk struct {
	Server     string `json:"server"`
	Computer   string `json:"computer"`
	Workspace  string `json:"workspace"`
	Key        string `json:"key"`
	Unfinished bool   `json:"unfinished,omitempty"`
}

// store keeps one file, which only this person can read.
type store struct{ folder string }

func (s store) path() string { return filepath.Join(s.folder, "computer.json") }

var errBusy = ending{"alreadyOpen", "the runner is already open in another window. Use that one, or press Ctrl+C in it and try again"}

// lock makes sure that only one runner changes the file. It returns errBusy if there is another.
func (s store) lock() (unlock func(), err error) {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return nil, err
	}
	if unlock, err = lockFile(filepath.Join(s.folder, "lock")); err != nil {
		return nil, err
	}
	// A runner that was killed while saving leaves a second file, with a key in it.
	if err := os.Remove(s.halfPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		unlock()
		return nil, err
	}
	return unlock, nil
}

// cleanUp removes such a second file, for commands that don't need the lock. If another runner has
// the lock, it may be saving right now, so the file stays.
func (s store) cleanUp() error {
	if _, err := os.Lstat(s.halfPath()); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := s.lock()
	if errors.Is(err, errBusy) {
		return nil
	}
	if err == nil {
		unlock()
	}
	return err
}

func (s store) halfPath() string { return s.path() + ".tmp" }

// load returns nil if this computer isn't connected.
func (s store) load() (*saved, error) {
	text, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file onDisk
	if json.Unmarshal(text, &file) != nil || file.Key == "" || file.Server == "" {
		return nil, fmt.Errorf("the file %s is damaged. Delete it to connect again", s.path())
	}
	return &saved{file.Server, file.Computer, file.Workspace, keyFrom(file.Key), file.Unfinished}, nil
}

// save writes a second file and then renames it, so a crash can't leave half a file. Call it only
// between lock and unlock.
func (s store) save(computer saved) error {
	text, err := json.MarshalIndent(onDisk{computer.Server, computer.Computer, computer.Workspace, computer.Key.reveal(), computer.Unfinished}, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(s.path(), text)
}

// replaceFile writes a file that only this person can read. A crash leaves the old one or the new
// one, and perhaps a second file with .tmp at the end. Only one caller at a time may write a path.
func replaceFile(path string, text []byte) error {
	half := path + ".tmp"
	if err := os.Remove(half); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(half, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // only for this person
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // does nothing after the rename
	_, err = file.Write(text)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// remove forgets the connection, and with it the approved folders. If their file stays because of a
// problem, it still doesn't count, because it belongs to this key.
func (s store) remove() error {
	os.Remove(s.foldersPath())
	if err := os.Remove(s.path()); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// forget removes the file if it still holds this key. disconnect works without the lock, so
// another window may have connected again in the meantime.
func (s store) forget(key Key) error {
	now, err := s.load()
	if err != nil || now == nil || now.Key.reveal() != key.reveal() {
		return err
	}
	return s.remove()
}
