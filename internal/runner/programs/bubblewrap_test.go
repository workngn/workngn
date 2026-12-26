package programs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBubblewrap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("there is none")
	}
	folder := t.TempDir()
	t.Setenv("PATH", folder)
	if err := Bubblewrap(); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("without it: %v", err)
	}
	for script, want := range map[string]error{"": nil, "echo 'setting up uid map: Permission denied' >&2; exit 1": ErrBlocked} {
		if err := os.WriteFile(filepath.Join(folder, "bwrap"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := Bubblewrap(); !errors.Is(err, want) {
			t.Errorf("%q: %v", script, err)
		}
	}
}
