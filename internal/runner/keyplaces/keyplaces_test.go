package keyplaces

import (
	"path/filepath"
	"slices"
	"testing"
)

// Two of our apps can stand beside each other. An agent of the canary must not read the key of the real app, and the
// other way round.
func TestEveryAppIsClosedInEveryBuild(t *testing.T) {
	all := In("/home/ana")
	for _, ending := range []string{"", "-beta", "-canary", "-pull"} {
		for _, folder := range []string{".config", "Library/Application Support"} {
			for _, place := range []string{"workbench-runner" + ending, "workbench-runner" + ending + "/computer.json"} {
				if path := filepath.Join("/home/ana", folder, place); !slices.Contains(all, path) {
					t.Error("open:", path)
				}
			}
		}
	}
	for _, ending := range []string{"", ".beta", ".canary", ".pull"} {
		for _, folder := range []string{"Library/WebKit", "Library/HTTPStorages", ".local/share"} {
			if path := filepath.Join("/home/ana", folder, "ai.workngn.desktop"+ending); !slices.Contains(all, path) {
				t.Error("open:", path)
			}
		}
	}
}

// Whoever can write into an app's or a runner's settings could approve folders, also those of another of our apps.
func TestOurOwnPlacesAreThoseOfEveryApp(t *testing.T) {
	own := OurOwn("/home/ana")
	for _, ending := range []string{"", "beta", "canary", "pull"} {
		app, runner := "ai.workngn.desktop", "workbench-runner"
		if ending != "" {
			app, runner = app+"."+ending, runner+"-"+ending
		}
		for _, place := range []string{"Library/Application Support/" + app, "Library/WebKit/" + app, "Library/HTTPStorages/" + app,
			".config/" + runner, "Library/Application Support/" + runner} {
			if path := filepath.Join("/home/ana", place); !slices.Contains(own, path) || !slices.Contains(In("/home/ana"), path) {
				t.Error("open:", path)
			}
		}
	}
}

// Four apps, four folders, four ports, and every list closes all of them.
func TestAllFourAreClosed(t *testing.T) {
	t.Parallel()
	const home = "/Users/ana"
	folders, ports := map[string]bool{}, map[int]bool{}
	for _, place := range Locals(home) {
		folders[place.Folder], ports[place.Port] = true, true
		if !slices.Contains(In(home), place.Folder) || !slices.Contains(OurOwn(home), place.Folder) {
			t.Errorf("%s stays open", place.Folder)
		}
	}
	if len(folders) != 4 || len(ports) != 4 || len(locals) != 4 {
		t.Errorf("not four: %v, %v", folders, ports)
	}
	if beta := Local(home, "beta"); beta.Folder != filepath.Join(home, "Library/Application Support/Workngn Local Beta") || beta.Port != 8471 {
		t.Errorf("%v", beta)
	}
}
