package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestSource(t *testing.T) {
	if got := SourceOf("1.2.3"); got != "https://github.com/workngn/workngn/tree/v1.2.3" {
		t.Error(got)
	}
	if got := SourceOf("dev"); got != "https://github.com/workngn/workngn" {
		t.Error(got)
	}
	built := func(modified string) *debug.BuildInfo {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}, {Key: "vcs.modified", Value: modified}}}
	}
	if got := commit(built("false"), true); got != "abc" {
		t.Error(got)
	}
	if got := commit(built("true"), true); got != "" {
		t.Error("a changed copy isn't that commit")
	}
}

func TestChannel(t *testing.T) {
	before := Version
	defer func() { Version = before }()
	for version, want := range map[string][2]string{
		"dev":              {"", "https://github.com/workngn/workngn"},
		"0.1.0":            {"", "https://github.com/workngn/workngn/tree/v0.1.0"},
		"0.1.0-rc.1":       {"", "https://github.com/workngn/workngn/tree/v0.1.0-rc.1"},
		"0.1.0-beta.3":     {"beta", "https://github.com/workngn/workngn/tree/beta-0.1.0-3"},
		"0.1.0-pull.549":   {"pull", "https://github.com/workngn/workngn/pull/549"},
		"0.1.0-canary.812": {"canary", "https://github.com/workngn/workngn/tree/canary-812"},
	} {
		Version = version
		if want[0] == "pull" && PullOf(version) != "549" {
			t.Errorf("%s: %q", version, PullOf(version))
		}
		if Channel() != want[0] || ChannelOf(version) != want[0] || SourceOf(version) != want[1] {
			t.Errorf("%s: %q, %s", version, Channel(), SourceOf(version))
		}
	}
}

func TestPullOf(t *testing.T) {
	for _, version := range []string{"dev", "0.1.0", "0.1.0-canary.812", "0.1.0-pull.", "0.1.0-pull.x", "0.1.0-pull.1/../2", "0.1.0-pull.1.2"} {
		if number := PullOf(version); number != "" {
			t.Errorf("%s: %q", version, number)
		}
	}
}
