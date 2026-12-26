package kimi

import (
	"errors"
	"path/filepath"
	"testing"

	"workbench/internal/runner/area"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/tool"
)

// Nothing has tried yet whether Kimi's area holds beside a Workngn on the same computer, also a Beta or Canary.
func TestNeverBesideALocalWorkngn(t *testing.T) {
	for _, channel := range []string{"", "beta", "canary", "pull"} {
		kimi, job := aJob(t, "says Hello.")
		home := aFolder(t)
		t.Setenv("HOME", home)
		writeFile(t, filepath.Join(keyplaces.Local(home, channel).Folder, "port"), "4711")
		if _, err := tool.Start(kimi, job); !errors.Is(err, area.ErrOpen) {
			t.Errorf("%q: %v", channel, err)
		}
	}
}
