package kimi

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"workbench/internal/runner/area"
	"workbench/internal/runner/area/areatest"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

func init() { attack = areatest.Attack }

// Beside a Workngn on this computer, also a Beta or Canary, Kimi starts through our script, which gets the rules and the
// probe. It isn't parallel, because it changes where the home folder is.
func TestBesideLocal(t *testing.T) {
	home := areatest.Home(t, 9)
	t.Setenv("HOME", home)
	good := func(t *testing.T) (Tool, tool.Job) {
		kimi, job := aJob(t, "says Hello.")
		kimi.library = filepath.Join(kimi.Home, "index.js")
		writeFile(t, kimi.library, "")
		return kimi, job
	}
	local, err := area.Find(home)
	if err != nil || local == nil {
		t.Fatal(local, err)
	}
	kimi, job := good(t)
	if _, end := run(t, kimi, job); end.State != tool.Finished {
		t.Fatalf("%+v", end)
	}
	got, err := os.ReadFile(filepath.Join(job.Folder, "besides"))
	if want := local.PortRules() + "\n" + strings.Join(local.Probe()[4:], " "); err != nil || string(got) != want {
		t.Errorf("our script got %q, %v", got, err)
	}
	for name, change := range map[string]func(*Tool, *tool.Job){
		"no Node":    func(k *Tool, _ *tool.Job) { k.Find = find(map[string]string{"node": ""}) },
		"no library": func(k *Tool, _ *tool.Job) { k.library += "-2" },
		"a library in reach": func(k *Tool, job *tool.Job) {
			k.library = filepath.Join(job.Copy, "index.js")
			writeFile(t, k.library, "")
		},
	} {
		kimi, job := good(t)
		change(&kimi, &job)
		if started, err := tool.Start(kimi, job); err == nil {
			started.Stop()
			t.Errorf("%s: it started", name)
		}
	}
	for _, channel := range []string{"beta", "canary", "pull"} {
		home := aFolder(t)
		t.Setenv("HOME", home)
		writeFile(t, filepath.Join(keyplaces.Local(home, channel).Folder, "port"), "4711")
		kimi, job := good(t)
		if _, end := run(t, kimi, job); end.State != tool.Finished || !isThere(filepath.Join(job.Folder, "besides")) {
			t.Errorf("%s: %+v", channel, end)
		}
	}
	// Without one, it starts as always.
	t.Setenv("HOME", aFolder(t))
	kimi, job = good(t)
	if _, end := run(t, kimi, job); end.State != tool.Finished || isThere(filepath.Join(job.Folder, "besides")) {
		t.Errorf("%+v", end)
	}
}

// This is the real Sandbox Runtime with our real settings and script, but without Kimi. It isn't part of the project, so
// the test needs to know where it is:
//
//	WORKBENCH_SRT=/path/to/@anthropic-ai/sandbox-runtime/dist go test ./internal/runner/kimi -run TestSandboxRuntimeHolds
func TestSandboxRuntimeHolds(t *testing.T) {
	library := os.Getenv("WORKBENCH_SRT")
	if library == "" {
		t.Skip("WORKBENCH_SRT is not set")
	}
	library = filepath.Join(library, "index.js")
	testenv.Need(t, "node")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	around := func(t *testing.T, home, folder string, program []string) (string, []string) {
		arguments, _ := inArea(t, home, folder, library, 9)
		return node, append(arguments[:5], program...)
	}
	t.Run("its commands", func(t *testing.T) { areatest.Try(t, around) })
	t.Run("its own tools", func(t *testing.T) { areatest.TryOwn(t, around, self, "attack") })

	t.Run("what is ours", func(t *testing.T) {
		home, folder := areatest.Home(t, 9), aFolder(t)
		relay, other := areatest.Answers(t, "tcp", "127.0.0.1:0"), areatest.Answers(t, "tcp", "127.0.0.1:0")
		arguments, job := inArea(t, home, folder, library, relay)
		writeFile(t, filepath.Join(job.all, "another", sessionFile), "x")
		for script, works := range map[string]bool{
			"cat '" + filepath.Join(job.memory(), "AGENTS.md") + "'":            true,
			"echo x > '" + filepath.Join(job.memory(), "x") + "'":               true,
			"nc -w 2 127.0.0.1 " + strconv.Itoa(relay) + " | grep hello":        true,
			"nc -w 2 127.0.0.1 " + strconv.Itoa(other) + " | grep hello":        false,
			"echo x > '" + filepath.Join(job.memory(), "config.toml") + "'":     false,
			"echo x > '" + filepath.Join(job.memory(), "skills", "x") + "'":     false,
			"echo x > '" + filepath.Join(job.home(), "x") + "'":                 false,
			"cat '" + filepath.Join(job.Folder, "sandbox.json") + "'":           false,
			"echo x > '" + filepath.Join(job.Folder, "area.mjs") + "'":          false,
			"cat '" + filepath.Join(job.all, "another", sessionFile) + "'":      false,
			"cat '" + filepath.Join(folder, ".git", "config") + "' 2>/dev/null": false,
		} {
			out, err := exec.Command(node, append(slices.Clone(arguments[:5]), "/bin/sh", "-c", script)...).CombinedOutput()
			if (err == nil) != works {
				t.Errorf("%s: %v, %s", script, err, out)
			}
		}
	})

	t.Run("a probe that isn't refused", func(t *testing.T) {
		home, folder := areatest.Home(t, 9), aFolder(t)
		_, arguments := around(t, home, folder, []string{"/usr/bin/touch", filepath.Join(folder, "started")})
		arguments[4] = strings.Replace(arguments[4], keyplaces.Local(home, "").Folder, folder, 1) // as if the area had a hole
		out, err := exec.Command(node, arguments...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "didn't work when we tried it") || isThere(filepath.Join(folder, "started")) {
			t.Errorf("%v, %s", err, out)
		}
	})
}

// inArea returns the arguments for Node with the real settings of a job. The first five are ours, and then comes Kimi.
// Only this port of the relay is open.
func inArea(t *testing.T, home, writes, library string, relay int) ([]string, work) {
	t.Helper()
	own := aFolder(t)
	job := work{Job: tool.Job{Program: "/bin/sh", Folder: filepath.Join(own, "ours"), Copy: writes, Temp: writes, Websites: []string{"example.com"}},
		folders: folders{all: filepath.Join(own, "kimi"), one: filepath.Join(own, "kimi", "one")}}
	writeFile(t, filepath.Join(writes, ".git", "config"), "x")
	for name := range job.files(nil) {
		writeFile(t, filepath.Join(job.memory(), name), "x")
	}
	for _, folder := range append([]string{job.Folder, job.home()}, emptyFolders...) {
		if !filepath.IsAbs(folder) {
			folder = filepath.Join(job.memory(), folder)
		}
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	settings := filepath.Join(job.Folder, "sandbox.json")
	writeFile(t, settings, asJSON(t, job.sandbox(home, net.JoinHostPort("127.0.0.1", strconv.Itoa(relay)))))
	local, err := area.Find(home)
	if err != nil || local == nil {
		t.Fatal(local, err)
	}
	arguments, err := job.besideLocal(*local, library, settings)
	if err != nil {
		t.Fatal(err)
	}
	return arguments, job
}

func asJSON(t *testing.T, of any) string {
	t.Helper()
	text, err := json.Marshal(of)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
