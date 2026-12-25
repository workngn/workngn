package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// The list of approved folders has a file of its own, because another window can change it while this
// computer is online.

func (s store) foldersPath() string { return filepath.Join(s.folder, "folders.json") }

// folderFile belongs to one connection. After connecting again, an old list no longer counts.
type folderFile struct {
	Connection string     `json:"connection"` // a hash of the key, which doesn't give the key away
	Folders    []approval `json:"folders"`
}

func connectionOf(computer saved) string {
	hash := sha256.Sum256([]byte("folders of " + computer.Key.reveal()))
	return hex.EncodeToString(hash[:])
}

// loadFolders needs no lock, because the file is only ever replaced as a whole.
func (s store) loadFolders(computer saved) ([]approval, error) {
	text, err := os.ReadFile(s.foldersPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file folderFile
	if json.Unmarshal(text, &file) != nil {
		return nil, fmt.Errorf("the file %s is damaged. Delete it, and allow your folders again", s.foldersPath())
	}
	if file.Connection != connectionOf(computer) {
		return nil, nil
	}
	return file.Folders, nil
}

// saveFolders replaces the list. Call it only between lockFolders and unlock.
func (s store) saveFolders(computer saved, list []approval) error {
	text, err := json.MarshalIndent(folderFile{connectionOf(computer), list}, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(s.foldersPath(), text)
}

// lockFolders waits until no other window works on the list. The one that is online keeps the lock
// while it talks to the server, which can take a few seconds.
func (s store) lockFolders(ctx context.Context) (unlock func(), err error) {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return nil, err
	}
	for start := time.Now(); ; {
		unlock, err := lockFile(filepath.Join(s.folder, "folders-lock"))
		if !errors.Is(err, errBusy) {
			return unlock, err
		}
		if time.Since(start) > 30*time.Second {
			return nil, errors.New("another window is changing the allowed folders. Try again in a moment")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
