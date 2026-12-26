//go:build !windows

package local

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyThePersonReadsTheKey(t *testing.T) {
	t.Parallel()
	p := &Place{Folder: t.TempDir()}
	path, err := p.KeyFile()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	for _, rights := range []os.FileMode{0o600, 0o644, 0o666} {
		if err := os.Chmod(path, rights); err != nil {
			t.Fatal(err)
		}
		if _, err := p.KeyFile(); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("from %o it became %v, %v", rights, info, err)
		}
	}
	if after, _ := os.ReadFile(path); len(before) < 40 || string(before) != string(after) {
		t.Error("the key has changed")
	}
	os.Remove(path)
	if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), path); err != nil {
		t.Fatal(err)
	}
	if _, err := p.KeyFile(); err == nil {
		t.Error("a link counts as the file")
	}
}
