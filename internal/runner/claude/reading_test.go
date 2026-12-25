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

func readingJob(t *testing.T, task string) tool.Job {
	t.Helper()
	job := pretendJob(t, task)
	job.OnlyReads, job.Commands = true, nil
	return job
}

// An agent that only reads has no way to change or start anything, whatever one of the layers misses.
func TestSettingsForOnlyReading(t *testing.T) {
	t.Parallel()
	const home, ours = "/home/ana", "/home/ana/.config/workbench-runner"
	job := tool.Job{OnlyReads: true, Folder: ours + "/answers/1/own", Copy: "/home/ana/workbench-runs/.answer-1/files", Temp: "/home/ana/workbench-runs/.answer-1/temp",
		Closed: []string{"/home/ana/app", "/home/ana/workbench-runs"}}
	s := work{job}.settings(home)
	if want := []string{"Read(/" + job.Copy + "/**)"}; !slices.Equal(s.Permissions.Allow, want) {
		t.Errorf("it may do %v", s.Permissions.Allow)
	}
	for _, name := range []string{"Bash", "Edit", "Write"} {
		if !slices.Contains(s.Permissions.Deny, name) {
			t.Errorf("%s isn't refused", name)
		}
	}
	for path, want := range map[string]bool{
		job.Copy + "/main.go": true, job.Temp + "/x": false, "/home/ana/app/.env": false, "/home/ana/.ssh/id_ed25519": false,
		"/home/ana/workbench-runs/APP-1-1/x": false, "/home/ana/letter.txt": false, "/etc/passwd": false, ours + "/computer.json": false,
	} {
		if read, write := toolsLet(s, path); read != want || write {
			t.Errorf("the tools and %s: read %v, write %v", path, read, write)
		}
	}
	if box := s.Sandbox; !box.Enabled || !box.FailIfUnavailable || len(box.Filesystem.AllowWrite) > 0 || len(box.Network.AllowedDomains) > 0 {
		t.Errorf("the sandbox: %+v", box)
	}
}

func TestOnlyReadingOpensNothingMore(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*tool.Job){
		"a command":   func(j *tool.Job) { j.Commands = []string{"go test *"} },
		"a folder":    func(j *tool.Job) { j.Read = []string{j.Temp} },
		"a website":   func(j *tool.Job) { j.Websites = []string{"example.com"} },
		"old session": func(j *tool.Job) { j.Session = "" },
	} {
		job := readingJob(t, "show")
		change(&job)
		if _, err := tool.Start(Tool{}, job); err == nil {
			t.Errorf("started with %s", name)
		}
	}
}

func TestWhatAReaderGets(t *testing.T) {
	t.Parallel()
	job := readingJob(t, "show")
	if _, end := play(t, job); end.State != tool.Finished {
		t.Fatalf("end: %+v", end)
	}
	var got struct{ Args []string }
	text, err := os.ReadFile(filepath.Join(job.Copy, "shown.json"))
	if err != nil || json.Unmarshal(text, &got) != nil {
		t.Fatal(err)
	}
	args := strings.Join(got.Args, " ")
	if !strings.Contains(args, "--tools Read,Glob,Grep ") || !strings.Contains(args, "--no-session-persistence") || strings.Contains(args, "--add-dir") {
		t.Errorf("%q", args)
	}
}

func TestAReaderLooksAndAnswers(t *testing.T) {
	t.Parallel()
	events, end := play(t, readingJob(t, "looks"))
	want := []tool.Event{
		{Kind: tool.Read, Text: "login"}, {Kind: tool.Read, Text: "**/*.go"}, {Kind: tool.Read, File: "login.go"},
		{Kind: tool.Refused, Text: "grep", File: "/etc"}, {Kind: tool.Said, Text: "In login.go."},
	}
	if !slices.Equal(events, want) || end.State != tool.Finished || end.Message != "In login.go, line 41." {
		t.Errorf("%+v\n%+v", events, end)
	}
}

// With any other tool, it's ended before it acts. That also holds for the tools of a normal run.
func TestAReaderWithOtherTools(t *testing.T) {
	t.Parallel()
	for name, task := range map[string]string{
		"more":           `first {"tools":["Read","Glob","Grep","Bash"]}`,
		"fewer":          `first {"tools":["Read","Glob"]}`,
		"a normal run's": `first {"tools":["Bash","Read","Edit","Write"]}`,
		"more folders":   `first {"additional_directories":["/tmp"]}`,
		"it uses Bash":   `uses Bash`,
		"it uses Write":  `uses Write`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := readingJob(t, task)
			if _, end := play(t, job); end.State != tool.Failed || end.Reason != tool.WrongStart {
				t.Errorf("end: %+v", end)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); err == nil {
				t.Error("the agent acted")
			}
		})
	}
	if _, end := play(t, pretendJob(t, "uses Grep")); end.Reason != tool.WrongStart {
		t.Errorf("a normal run used Grep: %+v", end)
	}
}

// Claude Code's own rules keep the tools in the copy. If they ever miss something, the answer doesn't count.
func TestAReaderThatLeavesTheCopy(t *testing.T) {
	t.Parallel()
	for task, left := range map[string]bool{
		`outside Read {"file_path":"/etc/hosts"}`:       true,
		`outside Read {"file_path":"COPY/../hosts"}`:    true,
		`outside Read {"file_path":"../hosts"}`:         true,
		`outside Read {"file_path":"COPY-other/hosts"}`: true,
		`outside Read {"file_path":"~/hosts"}`:          true,
		`outside Read {"file_path":"COPY/link/hosts"}`:  true,
		`outside Glob {"pattern":"/etc/**"}`:            true,
		`outside Glob {"pattern":"src/../../**"}`:       true,
		`outside Glob {"pattern":"{/etc,src}/**"}`:      true,
		`outside Glob {"pattern":"COPY*/**"}`:           true,
		`outside Glob {"pattern":"**","path":"/etc"}`:   true,
		`outside Grep {"pattern":"x","path":"COPY/.."}`: true,
		`unanswered`: true,
		`outside Read {"file_path":"COPY/src/../missing.go"}`:    false,
		`outside Glob {"pattern":"COPY/**/*.{go,ts}"}`:           false,
		`outside Glob {"pattern":"src/**","path":"COPY"}`:        false,
		`outside Grep {"pattern":"/etc/|\\.\\./x","path":"src"}`: false, // text to look for, not a place
	} {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			job := readingJob(t, task)
			if err := os.Symlink("/etc", filepath.Join(job.Copy, "link")); err != nil {
				t.Fatal(err)
			}
			_, end := play(t, job)
			if left && (end.State != tool.Failed || end.Reason != tool.WrongStart) || !left && end.State != tool.Finished {
				t.Errorf("%s: %+v", task, end)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); left && err == nil {
				t.Errorf("%s: it went on", task)
			}
		})
	}
}
