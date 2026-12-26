// Package buildinfo holds facts about the program that are set when it is built.
package buildinfo

import (
	"runtime/debug"
	"strings"
)

// Version is "dev" unless a release build replaces it:
//
//	go build -ldflags "-X workbench/internal/buildinfo.Version=1.2.3" ./cmd/runner
var Version = "dev"

const project = "https://github.com/workngn/workngn"

// Source is where people find the source of exactly this program. The license asks for that. Whoever changes the
// program and lets others use it sets SOURCE_URL instead: docs/settings.md.
func Source() string {
	if Version == "dev" {
		if commit := commit(debug.ReadBuildInfo()); commit != "" {
			return project + "/tree/" + commit
		}
	}
	return SourceOf(Version)
}

// SourceOf is the same for a released version. Without one, it's the whole project.
func SourceOf(version string) string {
	if version == "dev" {
		return project
	}
	if number := PullOf(version); number != "" {
		return project + "/pull/" + number
	}
	if _, count, ok := strings.Cut(version, "-canary."); ok {
		return project + "/tree/canary-" + count
	}
	if number, count, ok := strings.Cut(version, "-beta."); ok {
		return project + "/tree/beta-" + number + "-" + count
	}
	return project + "/tree/v" + version
}

// Channel is the one of this program: "beta", "canary", "pull" or empty.
func Channel() string { return ChannelOf(Version) }

// ChannelOf is "beta" for a version such as 0.1.0-beta.3, "canary" for one such as 0.1.0-canary.812, "pull" for the test
// build of a pull request, such as 0.1.0-pull.549, and otherwise empty.
func ChannelOf(version string) string {
	for _, channel := range []string{"beta", "canary", "pull"} {
		if strings.Contains(version, "-"+channel+".") {
			return channel
		}
	}
	return ""
}

// PullOf is the number of the pull request that a test build was made from, and otherwise empty.
func PullOf(version string) string {
	_, number, _ := strings.Cut(version, "-pull.")
	if strings.Trim(number, "0123456789") != "" {
		return "" // it becomes the name of a folder
	}
	return number
}

// commit is empty if the program wasn't built from exactly one, for example with changes that aren't committed.
func commit(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return ""
	}
	found := map[string]string{}
	for _, setting := range info.Settings {
		found[setting.Key] = setting.Value
	}
	if found["vcs.modified"] != "false" {
		return ""
	}
	return found["vcs.revision"]
}
