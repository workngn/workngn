// Package keyplaces knows where programs keep keys and passwords in a person's home folder. It is
// the only list of them. No agent may ever read there.
package keyplaces

import "path/filepath"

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
	"Library/Keychains", "Library/Cookies", "Library/WebKit/ai.workngn.desktop", "Library/HTTPStorages/ai.workngn.desktop", "Library/Mail", "Library/Messages",
	// A Workngn that runs on this computer: its database, files, backups and key.
	"Library/Application Support/Workngn Local",
	// Our own settings. The copies may be in there too, so the file with the key has its own line.
	".config/workbench-runner", "Library/Application Support/workbench-runner",
	".config/workbench-runner/computer.json", "Library/Application Support/workbench-runner/computer.json",
}

// In returns the full path of every place in this home folder. Many of them don't exist.
func In(home string) (all []string) {
	for _, place := range places {
		all = append(all, filepath.Join(home, filepath.FromSlash(place)))
	}
	return all
}
