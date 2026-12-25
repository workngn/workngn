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
