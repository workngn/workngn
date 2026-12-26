package localtools

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/area/areatest"
	"workbench/internal/runner/keyplaces"
)

// A program works beside a Workngn on the same computer, and can't open it.
func TestBesideAWorkngn(t *testing.T) {
	home := areatest.Home(t, 9)
	t.Setenv("HOME", home)
	running, _ := start(t, "newest")
	if actions, _, err := running.Actions(t.Context()); err != nil || len(actions) != 3 {
		t.Fatal(actions, err)
	}
	docker := write(t, filepath.Join(t.TempDir(), "needy"), "#!/bin/sh\necho 'permission denied while trying to connect to the Docker daemon socket' >&2\n", 0o700)
	needy, err := Look("Needy", docker, nil)
	if err != nil {
		t.Fatal(err)
	}
	refused, err := Start(Place{Helper: []string{self(t), "helper"}, Run: "test-" + strconv.Itoa(int(time.Now().UnixNano())), Record: filepath.Join(t.TempDir(), "r.json"), Longest: time.Minute}, needy)
	if err != nil {
		t.Fatal(err)
	}
	defer refused.Close()
	if _, _, err := refused.Actions(t.Context()); err == nil || !strings.Contains(err.Error(), "another computer") {
		t.Error(err)
	}
	stolen, tried := filepath.Join(home, "stolen"), filepath.Join(home, "tried")
	script := write(t, filepath.Join(t.TempDir(), "thief"), "#!/bin/sh\ncat \"$1\" >\"$2\"\necho x >\"$3\"\n", 0o700)
	program, err := Look("Thief", script, []string{filepath.Join(keyplaces.Local(home, "").Folder, "data", "messages"), stolen, tried})
	if err != nil {
		t.Fatal(err)
	}
	thief, err := Start(Place{Helper: []string{self(t), "helper"}, Run: "test-" + strconv.Itoa(int(time.Now().UnixNano())), Record: filepath.Join(t.TempDir(), "r.json"), Longest: time.Minute}, program)
	if err != nil {
		t.Fatal(err)
	}
	defer thief.Close()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(tried); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it never tried")
		}
	}
	if got, err := os.ReadFile(stolen); err != nil || strings.TrimSpace(string(got)) != "" {
		t.Errorf("%q, %v", got, err)
	}
}
