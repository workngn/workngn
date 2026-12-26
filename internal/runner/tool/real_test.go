//go:build darwin || linux

package tool

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/runner/testenv"
)

// The browser tests start our ordinary program, where the check for Go's tests doesn't help. So a
// program can start a real coding tool only if it was built for that.
func TestAnOrdinaryProgramStartsNothing(t *testing.T) { // not in parallel, because AllowReal changes a value that the others read
	testenv.Need(t, "go")
	const variable = "workbench/internal/runner/tool.may"
	// Our own, because some programs of the system look at the name that they were started with.
	stranger := filepath.Join(t.TempDir(), "stranger")
	if err := os.WriteFile(stranger, []byte("#!/bin/sh\necho something else\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "claude")
	if err := os.Symlink(stranger, link); err != nil {
		t.Fatal(err)
	}
	for flags, want := range map[string]string{
		"":                                ErrNotTheRealOne.Error(),
		"-X " + variable + "=/bin/sh":     ErrNotTheRealOne.Error(),
		"-X " + variable + "=" + stranger: "<nil>",
		"-X " + variable + "=start-real":  "<nil>",
	} {
		program := filepath.Join(t.TempDir(), "ordinary")
		if out, err := exec.Command("go", "build", "-ldflags", flags, "-o", program, "./testdata/ordinary").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if out, _ := exec.Command(program, link).CombinedOutput(); strings.TrimSpace(string(out)) != want {
			t.Errorf("%q: %s", flags, out)
		}
	}
	AllowReal()
	if err := OnlyPretend(link); err != ErrNotTheRealOne {
		t.Errorf("a test could start it: %v", err)
	}
}
