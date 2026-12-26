package main

import (
	"bytes"
	"strings"
	"testing"

	"workbench/internal/buildinfo"
)

func TestRunnerNameByChannel(t *testing.T) {
	original := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = original })
	for _, build := range []struct{ version, name string }{
		{"0.1.0-beta.1", "workbench-runner-beta"},
		{"0.1.0-canary.1", "workbench-runner-canary"},
		{"0.1.0-pull.549", "workbench-runner-pull"},
		{"0.1.0", "workbench-runner"},
	} {
		t.Run(build.version, func(t *testing.T) {
			buildinfo.Version = build.version
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("AppData", home)
			for _, check := range []struct {
				args []string
				code int
				want string
			}{
				{[]string{"version"}, 0, build.name + " " + build.version + "\n"},
				{[]string{"help"}, 0, "usage: " + build.name + " <command>"},
				{[]string{"run"}, 1, "Run: " + build.name + " connect <address>"},
				{[]string{"key", "extra"}, 2, "Run only: " + build.name + " key\n"},
				{[]string{"rules"}, 0, build.name + " rules --change\nFor what an agent may do in a project, name it: " + build.name + " rules <project>"},
			} {
				var out bytes.Buffer
				code := run(t.Context(), check.args, nil, &out, &out)
				if code != check.code || !strings.Contains(out.String(), check.want) {
					t.Errorf("%v: code %d, missing %q in %q", check.args, code, check.want, out.String())
				}
			}
		})
	}
}
