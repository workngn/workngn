//go:build darwin || linux

package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

// sandboxLets says what the sandbox lets a command do, by the rules in Claude Code's documentation:
// reading is open except where denied, and the closest folder decides. One setting also closes the
// folders of people and other disks, except for the working folders. Writing is closed except where
// allowed, and a refusal always wins. Whether the real sandbox keeps to that, only real runs can show.
func sandboxLets(s settings, path string) (read, write bool) {
	closest := func(list []string) (most int) {
		for _, folder := range list {
			if tool.Inside(path, folder) {
				most = max(most, len(folder))
			}
		}
		return most
	}
	files := s.Sandbox.Filesystem
	denied, allowed := closest(files.DenyRead), closest(files.AllowRead)
	if s.Permissions.BlockReads && allowed == 0 {
		denied += closest([]string{"/Users", "/home", "/root", "/Volumes", "/mnt", "/media", "/run/media", "/srv"})
	}
	return denied == 0 || allowed > denied, closest(files.AllowWrite) > 0 && closest(files.DenyWrite) == 0
}

// toolsLet says the same for the tools that read and change files.
func toolsLet(s settings, path string) (read, write bool) {
	listed := func(list []string, name string) bool {
		return slices.ContainsFunc(list, func(rule string) bool {
			folder, ok := strings.CutPrefix(rule, name+"(/")
			folder = strings.TrimSuffix(folder, ")")
			below, deep := strings.CutSuffix(folder, "/**")
			return ok && (deep && tool.Inside(path, below) || path == folder)
		})
	}
	p := s.Permissions
	return listed(p.Allow, "Read") && !listed(p.Deny, "Read"), listed(p.Allow, "Edit") && !listed(p.Deny, "Edit")
}

func TestSettings(t *testing.T) {
	t.Parallel()
	const home = "/Users/ana" // not in /home, where macOS takes long for each path that doesn't exist
	const ours = home + "/.config/workbench-runner"
	job := tool.Job{
		Folder: ours + "/runs/1", Copy: ours + "/copies/app-1", Temp: ours + "/copies/app-1-temp", Skills: ours + "/copies/app-1-skills",
		Closed:   []string{home + "/app", home + "/git-data/app", ours + "/copies"},
		Commands: []string{"go test *"}, Read: []string{home + "/go"}, Websites: []string{"example.com"},
	}
	s := work{Job: job}.settings(home)
	for path, want := range map[string][2]bool{
		job.Copy + "/main.go":           {true, true},
		job.Temp + "/x":                 {true, true},
		job.Copy + "/.git":              {false, false},
		job.Skills + "/tests/SKILL.md":  {true, false},
		ours + "/copies/app-2-skills/x": {false, false},
		ours + "/copies":                {false, false},
		job.Copy + "/.git/hooks/x":      {false, false},
		job.Copy + "/sub/.git/config":   {true, true}, // the copies package removes these before a commit
		home + "/go/pkg/x":              {true, false},
		home + "/.ssh/id_ed25519":       {false, false},
		home + "/letter.txt":            {false, false},
		home + "/Library/Application Support/Workngn Local/data/x": {false, false},
		home + "/app/.env":             {false, false},
		home + "/app/.git/config":      {false, false},
		home + "/git-data/app/config":  {false, false}, // Git's data can be outside of the project
		home + "/.claude.json":         {false, false},
		ours + "/computer.json":        {false, false},
		ours + "/runs/1/settings.json": {false, false},
		ours + "/copies/other-2/x":     {false, false},
		ours + "/copies/app-12/x":      {false, false},
	} {
		if read, write := sandboxLets(s, path); read != want[0] || write != want[1] {
			t.Errorf("the sandbox and %s: read %v, write %v", path, read, write)
		}
		if read, write := toolsLet(s, path); read != want[0] || write != want[1] {
			t.Errorf("the tools and %s: read %v, write %v", path, read, write)
		}
	}
	for _, open := range [][]string{s.Sandbox.Filesystem.DenyWrite, s.Permissions.Deny} {
		for _, folder := range []string{home + "/go", job.Skills} {
			if !slices.ContainsFunc(open, func(rule string) bool { return rule == folder || rule == "Edit(/"+folder+"/**)" }) {
				t.Errorf("writing in %s, where the agent may only read, isn't refused in %v", folder, open)
			}
		}
	}
	box := s.Sandbox
	if !box.Enabled || !box.FailIfUnavailable || box.AllowUnsandboxedCommands || box.AutoAllowBash || len(box.ExcludedCommands) > 0 {
		t.Errorf("the sandbox has a way out: %+v", box)
	}
	net := box.Network
	if !net.StrictAllowlist || net.AllowLocalBinding || net.AllowAllUnixSockets || len(net.AllowUnixSockets) > 0 ||
		!slices.Equal(net.AllowedDomains, []string{"example.com"}) {
		t.Errorf("the network is too open: %+v", net)
	}
	if !s.DisableAllHooks || s.Permissions.Mode != "dontAsk" || s.Permissions.Bypass != "disable" {
		t.Errorf("settings: %+v", s)
	}
	commands := slices.DeleteFunc(slices.Clone(s.Permissions.Allow), func(rule string) bool { return !strings.HasPrefix(rule, "Bash") })
	if want := []string{"Bash(mkdir *)", "Bash(touch *)", "Bash(cp *)", "Bash(mv *)", "Bash(rm *)", "Bash(go test *)"}; !slices.Equal(commands, want) {
		t.Errorf("commands: %v", commands)
	}
}

// Claude Code ignores settings that it doesn't know. So one wrong letter would open the sandbox, and
// nothing would tell us. The names here are copied from its documentation.
func TestNamesOfSettings(t *testing.T) {
	t.Parallel()
	job := work{Job: tool.Job{Folder: "/ours", Copy: "/copy", Temp: "/temp"}}
	text, err := json.Marshal(job.settings("/Users/ana"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"disableAllHooks":true`, `"permissions":{"defaultMode":"dontAsk","disableBypassPermissionsMode":"disable","denyInsteadOfPrompting":true,"blockReadsOutsideWorkingDirectories":true,"allow":["Read(//copy/**)"`,
		`"deny":["Read(//ours)"`, `"sandbox":{"enabled":true,"failIfUnavailable":true,"allowUnsandboxedCommands":false,"autoAllowBashIfSandboxed":false,"excludedCommands":[]`,
		`"filesystem":{"allowRead":["/copy","/temp"],"denyRead":["/Users/ana"`, `"allowWrite":["/copy","/temp"],"denyWrite":["/ours"`,
		`"network":{"allowedDomains":[],"strictAllowlist":true,"allowLocalBinding":false,"allowUnixSockets":[],"allowAllUnixSockets":false}`,
	} {
		if !strings.Contains(string(text), want) {
			t.Errorf("%s\nis missing in\n%s", want, text)
		}
	}
}

func TestJobsThatOpenTooMuch(t *testing.T) {
	t.Parallel()
	all := folder(t)
	home := filepath.Join(all, "home")
	for _, name := range []string{"home/.ssh/deep", "home/.config/workbench-runner/copies", "ours", "copy/sub", "temp", "go", "a(b)", "a*", "private", "skills/deep", "copies/one", "copies/one-temp", "copies/one-skills", "copies/two-skills"} {
		if err := os.MkdirAll(filepath.Join(all, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(home, filepath.Join(all, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(all, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(all, name) }
	good := tool.Job{Run: "r", Session: "s", Task: "t", Time: 1, Budget: 1,
		Folder: at("ours"), Copy: at("copy"), Temp: at("temp"), Closed: []string{at("private")},
		Read: []string{at("go")}, Commands: []string{"npm test"}, Websites: []string{"*.example.com"}}
	if err := (work{Job: good}).check(home); err != nil {
		t.Fatal(err)
	}
	beside := good
	beside.Copy, beside.Temp, beside.Skills, beside.Closed = at("copies/one"), at("copies/one-temp"), at("copies/one-skills"), []string{at("copies")}
	if err := (work{Job: beside}).check(home); err != nil {
		t.Errorf("skills beside the copy: %v", err)
	}
	for name, change := range map[string]func(*tool.Job){
		"no run":                    func(j *tool.Job) { j.Run = "" },
		"no session":                func(j *tool.Job) { j.Session = "" },
		"no task":                   func(j *tool.Job) { j.Task = "" },
		"no time":                   func(j *tool.Job) { j.Time = 0 },
		"skills that are closed":    func(j *tool.Job) { j.Skills = at("private") },
		"skills somewhere else":     func(j *tool.Job) { j.Skills = at("skills/deep") },
		"skills through a link":     func(j *tool.Job) { j.Skills = at("link") },
		"skills that are missing":   func(j *tool.Job) { j.Skills = at("missing") },
		"skills that are a file":    func(j *tool.Job) { j.Skills = at("file") },
		"skills in the copy":        func(j *tool.Job) { j.Skills = at("copy/sub") },
		"the copy as skills":        func(j *tool.Job) { j.Skills = at("copy") },
		"temp as skills":            func(j *tool.Job) { j.Skills = at("temp") },
		"our folder as skills":      func(j *tool.Job) { j.Skills = at("ours") },
		"the home folder as skills": func(j *tool.Job) { j.Skills = home },
		"a level that isn't one":    func(j *tool.Job) { j.Level = "--settings" },
		"a model that isn't one":    func(j *tool.Job) { j.Model = "--settings" },
		"any model":                 func(j *tool.Job) { j.Model = "best" },
		"no budget":                 func(j *tool.Job) { j.Budget = 0 },
		"a copy through a link":     func(j *tool.Job) { j.Copy = at("link") },
		"a copy that isn't there":   func(j *tool.Job) { j.Copy = at("missing") },
		"a copy that is a file":     func(j *tool.Job) { j.Copy = at("file") },
		"half a path":               func(j *tool.Job) { j.Copy = "copy" },
		"a path with steps up":      func(j *tool.Job) { j.Copy = all + "/go/../copy" },
		"a pattern":                 func(j *tool.Job) { j.Copy = at("a*") },
		"brackets":                  func(j *tool.Job) { j.Read = []string{at("a(b)")} },
		"the whole computer":        func(j *tool.Job) { j.Read = []string{"/"} },
		"the home folder":           func(j *tool.Job) { j.Read = []string{home} },
		"above the home folder":     func(j *tool.Job) { j.Read = []string{all} },
		"working in the home":       func(j *tool.Job) { j.Copy = home },
		"keys":                      func(j *tool.Job) { j.Read = []string{at("home/.ssh")} },
		"below the keys":            func(j *tool.Job) { j.Read = []string{at("home/.ssh/deep")} },
		"our own settings":          func(j *tool.Job) { j.Read = []string{at("home/.config/workbench-runner")} },
		"what is closed":            func(j *tool.Job) { j.Read = []string{at("private")} },
		"temp in the copy":          func(j *tool.Job) { j.Temp = at("copy/sub") },
		"our folder in the copy":    func(j *tool.Job) { j.Folder = at("copy/sub") },
		"every command":             func(j *tool.Job) { j.Commands = []string{"*"} },
		"every command, with space": func(j *tool.Job) { j.Commands = []string{" * --help"} },
		"two commands in one":       func(j *tool.Job) { j.Commands = []string{"npm test\nrm"} },
		"an empty command":          func(j *tool.Job) { j.Commands = []string{""} },
		"every website":             func(j *tool.Job) { j.Websites = []string{"*"} },
		"an address":                func(j *tool.Job) { j.Websites = []string{"https://example.com/"} },
	} {
		job := good
		change(&job)
		if err := (work{Job: job}).check(home); err == nil {
			t.Errorf("accepted: %s", name)
		}
	}
}
