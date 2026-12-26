// Package keyplaces knows where programs keep keys and passwords in a person's home folder. It is
// the only list of them. No agent may ever read there.
package keyplaces

import (
	"os"
	"path/filepath"
	"strings"
)

// Place is where a Workngn for the person at this computer lives: its folder, and the port of its page.
type Place struct {
	Folder string
	Port   int
}

// locals is the only list of them, by the ending of the app's version. Each app has its own, and always the same
// folder and port, because the rules that keep agents away close all of them, whichever app is there.
// "pull" is for the test builds of pull requests. Each of those has a folder of its own inside this one.
var locals = map[string]Place{
	"":       {"Library/Application Support/Workngn Local", 8470},
	"beta":   {"Library/Application Support/Workngn Local Beta", 8471},
	"canary": {"Library/Application Support/Workngn Local Canary", 8472},
	"pull":   {"Library/Application Support/Workngn Local Pull", 8473},
}

var channels = []string{"", "beta", "canary", "pull"}

// own is what belongs to Workngn itself.
var own []string

// runners are the names of the folders where the runners of our apps keep their settings.
var runners []string

var places = []string{
	".ssh", ".gnupg", ".aws", ".azure", ".okta", ".kube", ".docker", ".netrc", ".npmrc", ".pypirc",
	".vault-token", ".terraform.d", ".terraformrc", ".git-credentials", ".password-store",
	".claude", ".claude.json", ".codex",
	// Only the files with keys, because agents may need the packages next to them.
	".cargo/credentials", ".cargo/credentials.toml", ".gradle/gradle.properties", ".m2/settings.xml", ".m2/settings-security.xml",
	".local/share/keyrings",
	// Browsers keep passwords and sign-ins. On Linux, most of them are in .config.
	".mozilla", "Library/Safari", "Library/Application Support/Google/Chrome", "Library/Application Support/Chromium", "Library/Application Support/Firefox",
	"Library/Application Support/BraveSoftware", "Library/Application Support/Microsoft Edge", "Library/Application Support/Arc",
	// All of .config, because many programs keep keys there. Some places in it can be links that lead
	// somewhere else, so they are in the list too.
	".config", ".config/gcloud", ".config/gh", ".config/git", ".config/op",
	"Library/Keychains", "Library/Cookies", "Library/Mail", "Library/Messages",
}

func init() {
	// Our own apps and their runners. An agent of one must not reach the others either, so every build knows them all.
	for _, channel := range channels {
		app, settings := "ai.workngn.desktop", "workbench-runner"
		if channel != "" {
			app, settings = app+"."+channel, settings+"-"+channel
		}
		runners = append(runners, settings)
		// The database, files, backups and key of a Workngn on this computer.
		own = append(own, locals[channel].Folder)
		// The app's settings and its sign-in, and the runner's settings.
		own = append(own, "Library/Application Support/"+app, "Library/WebKit/"+app, "Library/HTTPStorages/"+app,
			".config/"+settings, "Library/Application Support/"+settings)
		// On Linux, the app keeps its sign-in elsewhere. The copies may be next to the runner's settings, so the file
		// with the key has its own line.
		places = append(places, ".local/share/"+app, ".config/"+settings+"/computer.json", "Library/Application Support/"+settings+"/computer.json")
	}
	places = append(places, own...)
}

// In returns the full path of every place in this home folder. Many of them don't exist.
func In(home string) (all []string) {
	for _, place := range places {
		all = append(all, filepath.Join(home, filepath.FromSlash(place)))
	}
	return append(all, moved(home)...)
}

// moved returns the places in .config and .local/share again where this person has moved those folders, as many do on
// Linux. The usual ones stay in the list, because older programs still use them.
func moved(home string) (all []string) {
	for name, usual := range map[string]string{"XDG_CONFIG_HOME": ".config", "XDG_DATA_HOME": ".local/share"} {
		folder := filepath.Clean(os.Getenv(name))
		if !filepath.IsAbs(folder) || folder == filepath.Join(home, usual) { // programs ignore any other one too
			continue
		}
		for _, place := range places {
			// A folder with the home folder in it can't be closed as a whole. The places in it can.
			if inside, found := strings.CutPrefix(place, usual+"/"); found {
				all = append(all, filepath.Join(folder, filepath.FromSlash(inside)))
			} else if way, err := filepath.Rel(folder, home); place == usual && (err != nil || !filepath.IsLocal(way)) {
				all = append(all, folder)
			}
		}
	}
	return all
}

// Local is where the Workngn on this computer lives that belongs to this app: "", "beta", "canary" or "pull". Most
// computers have none.
func Local(home, channel string) Place {
	place := locals[channel]
	return Place{filepath.Join(home, filepath.FromSlash(place.Folder)), place.Port}
}

// Locals are all of them, whether they exist or not.
func Locals(home string) (all []Place) {
	for _, channel := range channels {
		all = append(all, Local(home, channel))
	}
	return all
}

// OurOwn returns what belongs to Workngn itself: those on this computer, and the sign-in and settings of each of
// our desktop apps and their runners. Whoever can write there could approve folders.
func OurOwn(home string) (all []string) {
	for _, place := range own {
		all = append(all, filepath.Join(home, filepath.FromSlash(place)))
	}
	return all
}

// Runners returns where the runners of this person keep their settings. settings is the person's folder for that.
func Runners(settings string) (all []string) {
	for _, name := range runners {
		all = append(all, filepath.Join(settings, name))
	}
	return all
}
