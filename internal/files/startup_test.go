package files

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestUploadFolderAtStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing")
	folder, err := OpenFolder(path)
	if err != nil {
		t.Fatal(err)
	}
	defer folder.root.Close()
	if err := folder.CheckWritable(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o700)
	check := func(err error, reason string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "FILES_FOLDER") || !strings.Contains(err.Error(), reason) || !strings.Contains(err.Error(), "Choose a folder") || strings.Contains(err.Error(), path) {
			t.Error("expected safe folder advice for", reason)
		}
	}
	check(folder.CheckWritable(), syscall.EACCES.Error())
	// Simulate a full disk without filling the test machine.
	check(noFolder("write to", &os.PathError{Op: "write", Path: path, Err: syscall.ENOSPC}), syscall.ENOSPC.Error())
}
