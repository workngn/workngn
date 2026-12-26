package runner

import (
	"slices"
	"testing"

	"workbench/internal/runner/keyplaces"
)

// Our own settings and a Workngn on this computer stay closed to every agent, also without the list of places with keys.
func TestOurOwnFoldersAreClosed(t *testing.T) {
	t.Parallel()
	r := &Runner{home: "/nowhere/ana", store: store{"/nowhere/ana/settings"}}
	copies := []string{"/nowhere/ana/project"}
	if got, want := r.closedFor(copies), append([]string{copies[0], r.store.folder}, keyplaces.Local(r.home, "").Folder, keyplaces.Local(r.home, "beta").Folder, keyplaces.Local(r.home, "canary").Folder, keyplaces.Local(r.home, "pull").Folder); !slices.Equal(got, want) {
		t.Errorf("closed: %v, want %v", got, want)
	}
}
