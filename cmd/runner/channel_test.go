package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/buildinfo"
)

func TestRunnerNameByChannel(t *testing.T) {
	original := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = original })
	for _, build := range []struct{ version, name, folder string }{
		{"0.1.0-beta.1", "workngn-runner-beta", "workbench-runner-beta"},
		{"0.1.0-canary.1", "workngn-runner-canary", "workbench-runner-canary"},
		{"0.1.0-pull.549", "workngn-runner-pull", "workbench-runner-pull"},
		{"0.1.0", "workngn-runner", "workbench-runner"},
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
			// Computers were connected before the command had this name. They stay connected, so the folder keeps its older one.
			settings, err := os.UserConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(settings, build.folder)
			before := `{"server":"https://chat.example.com","computer":"Laptop","workspace":"Acme","key":"abcdefghijklmnopqrstuvwxyz"}`
			if err := errors.Join(os.MkdirAll(folder, 0o700), os.WriteFile(filepath.Join(folder, "computer.json"), []byte(before), 0o600)); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if code := run(t.Context(), []string{"status"}, nil, &out, &out); code != 0 || !strings.Contains(out.String(), "belongs to the workspace") {
				t.Errorf("status: code %d: %s", code, out.String())
			}
		})
	}
}
