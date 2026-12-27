//go:build darwin || linux

package tooltest

import (
	"os"
	"path/filepath"
	"testing"

	"workbench/internal/runner/tool"
)

// Update replaces the program's link during a run. Its new target is missing until
// the installation finishes. A retry is always a new job.
func Update(t *testing.T, one tool.Tool, first, broken, retry tool.Job) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(first.Folder), "bin")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, string(one.Name()))
	install := func(target string) {
		t.Helper()
		if err := os.Symlink(target, program+".new"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(program+".new", program); err != nil {
			t.Fatal(err)
		}
	}
	original := first.Program
	install(original)
	first.Program, broken.Program, retry.Program = program, program, program
	s := set{tool: one}
	run := s.start(t, first)
	// The reader waits for us to take each event before it can see the result.
	if _, ok := <-run.Events(); !ok {
		t.Fatalf("no events: %+v", run.End())
	}
	target := filepath.Join(dir, "next")
	install(target)
	for range run.Events() {
	}
	if end := run.End(); end.State != tool.Finished {
		t.Fatalf("replacement interrupted work: %+v", end)
	}
	if started, err := tool.Start(one, broken); err == nil {
		started.Stop()
		for range started.Events() {
		}
		started.End()
		t.Fatal("started with the program missing")
	}
	if err := os.Symlink(original, target); err != nil {
		t.Fatal(err)
	}
	if _, end := s.play(t, retry); end.State != tool.Finished {
		t.Errorf("after update: %+v", end)
	}
}
