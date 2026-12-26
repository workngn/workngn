// Package keyplaces knows where programs keep keys and passwords in a person's home folder. It is
// the only list of them. No agent may ever read there.
package keyplaces

import "path/filepath"

// local is a Workngn that runs on this computer: its database, files, backups and key.
const local = "Library/Application Support/Workngn Local"

// own is what belongs to Workngn itself.
var own = []string{local}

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
	for _, channel := range []string{"", "beta", "canary"} {
		app, settings := "ai.workngn.desktop", "workbench-runner"
		if channel != "" {
			app, settings = app+"."+channel, settings+"-"+channel
		}
		runners = append(runners, settings)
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
	return all
}

// Local is the folder of a Workngn that runs on this computer. Most computers have none.
func Local(home string) string { return filepath.Join(home, filepath.FromSlash(local)) }

// OurOwn returns what belongs to Workngn itself: the one on this computer, and the sign-in and settings of each of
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
