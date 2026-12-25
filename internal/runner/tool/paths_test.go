package tool

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileAndRealPath(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "project")
	outside := filepath.Join(home, "outside")
	for _, dir := range []string{project, outside} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(project, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	hide := NewHider(home)
	for _, test := range []struct{ path, file, real string }{
		{outside, "~/outside", outside},
		{link, "link", outside},
		{filepath.Join(link, "missing", "file"), "link/missing/file", filepath.Join(outside, "missing", "file")},
	} {
		if got := hide.File(project, test.path); got != test.file {
			t.Errorf("File(%q) = %q, want %q", test.path, got, test.file)
		}
		if got := RealPath(test.path); got != test.real {
			t.Errorf("RealPath(%q) = %q, want %q", test.path, got, test.real)
		}
	}
}
