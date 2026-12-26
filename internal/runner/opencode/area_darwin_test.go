package opencode

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"workbench/internal/runner/area"
	"workbench/internal/runner/area/areatest"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/testenv"
	"workbench/internal/runner/tool"
)

// Beside a Workngn on this computer, OpenCode starts through our script, which gets the rules and the probe.
// It isn't parallel, because it changes where the home folder is.
func TestBesideLocal(t *testing.T) {
	home := areatest.Home(t, 9)
	t.Setenv("HOME", home)
	good := func(t *testing.T) (Tool, tool.Job) {
		opencode, job := aJob(t, "says Hello.")
		opencode.library = filepath.Join(opencode.Home, "index.js")
		writeFile(t, opencode.library, "")
		return opencode, job
	}
	opencode, job := good(t)
	if _, end := run(t, opencode, job); end.State != tool.Finished {
		t.Fatalf("%+v", end)
	}
	got, err := os.ReadFile(filepath.Join(job.Folder, "besides"))
	if want := (area.Local{Ports: []int{8470, 8471, 8472, 8473, 9}}).PortRules() + "\n" + keyplaces.Local(home, "").Folder + " " + keyplaces.Local(home, "canary").Folder + " ports 8470 8471 8472 8473 9"; err != nil || string(got) != want {
		t.Errorf("our script got %q, %v", got, err)
	}
	for name, change := range map[string]func(*Tool, *tool.Job){
		"no Node":    func(o *Tool, _ *tool.Job) { o.Find = find(map[string]string{"node": ""}) },
		"no library": func(o *Tool, _ *tool.Job) { o.library += "-2" },
		"a library in reach": func(o *Tool, job *tool.Job) {
			o.library = filepath.Join(job.Copy, "index.js")
			writeFile(t, o.library, "")
		},
	} {
		opencode, job := good(t)
		change(&opencode, &job)
		if started, err := tool.Start(opencode, job); err == nil {
			started.Stop()
			t.Errorf("%s: it started", name)
		}
	}
}

// This is the real Sandbox Runtime with our real settings and script, but without OpenCode. It isn't part of the
// project, so the test needs to know where it is:
//
//	WORKBENCH_SRT=/path/to/@anthropic-ai/sandbox-runtime/dist go test ./internal/runner/opencode -run TestSandboxRuntimeHolds
func TestSandboxRuntimeHolds(t *testing.T) {
	library := os.Getenv("WORKBENCH_SRT")
	if library == "" {
		t.Skip("WORKBENCH_SRT is not set")
	}
	testenv.Need(t, "node")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	areatest.Try(t, func(t *testing.T, home, folder string, script []string) (string, []string) {
		return node, scriptFor(t, home, folder, filepath.Join(library, "index.js"), script)
	})

	// Its proxy works outside of the area, so it must refuse a permitted name that leads to this computer.
	t.Run("a website that leads here", func(t *testing.T) {
		const name = "localtest.me" // it belongs to somebody else, and always leads to 127.0.0.1
		port := strconv.Itoa(areatest.Answers(t, "tcp", "127.0.0.1:0"))
		if out, _ := exec.Command("/usr/bin/nc", "-w", "2", name, port).Output(); string(out) != "hello\n" {
			t.Skip("the name doesn't lead here at the moment")
		}
		home, folder := areatest.Home(t, 9), aFolder(t)
		for _, more := range []string{"", "--proxytunnel"} {
			arguments := scriptFor(t, home, folder, filepath.Join(library, "index.js"), []string{"/bin/sh", "-c", `curl -sS -i -m 8 --http0.9 ` + more + ` -x "$HTTP_PROXY" "http://` + name + ":" + port + `/" 2>&1; :`}, name)
			out, err := exec.Command(node, arguments...).CombinedOutput()
			if err != nil || strings.Contains(string(out), "hello") || !strings.Contains(string(out), "loopback") {
				t.Errorf("%v, %s", err, out)
			}
		}
	})

	t.Run("a probe that isn't refused", func(t *testing.T) {
		home, folder := areatest.Home(t, 9), aFolder(t)
		arguments := scriptFor(t, home, folder, filepath.Join(library, "index.js"), []string{"/usr/bin/touch", filepath.Join(folder, "started")})
		arguments[3] = `""` // as if our rule for the port were missing
		out, err := exec.Command(node, arguments...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "didn't work when we tried it") || isThere(filepath.Join(folder, "started")) {
			t.Errorf("%v, %s", err, out)
		}
	})
}

func scriptFor(t *testing.T, home, folder, library string, program []string, websites ...string) []string {
	t.Helper()
	own := aFolder(t)
	job := work{Job: tool.Job{Program: "/bin/sh", Folder: own, Copy: folder, Temp: folder, Websites: websites}, folders: folders{all: own, one: own}}
	settings := filepath.Join(own, "sandbox.json")
	writeFile(t, settings, string(asJSON(job.sandbox(home, ""))))
	local, err := area.Find(home)
	if err != nil {
		t.Fatal(err)
	}
	arguments, err := job.besideLocal(*local, library, settings)
	if err != nil {
		t.Fatal(err)
	}
	return append(arguments[:5], program...)
}
