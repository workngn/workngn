//go:build darwin || linux

package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

// A ticket is only a text. The pretend Claude Code treats "@" and "/" as the documentation says, so
// without our protection it would put the file into the text, or run a command instead of the task.
func TestATicketIsOnlyText(t *testing.T) {
	t.Parallel()
	for _, task := range []string{"repeat look at @%s please", "/repeat look at @%s please"} {
		job := pretendJob(t, "")
		file := filepath.Join(filepath.Dir(job.Folder), "letter.txt")
		if err := os.WriteFile(file, []byte("walrus"), 0o600); err != nil {
			t.Fatal(err)
		}
		job.Task = fmt.Sprintf(task, file)
		events, end := play(t, job)
		if end.State != tool.Finished || len(events) != 1 || !strings.Contains(events[0].Text, "letter.txt please") {
			t.Errorf("%q: events %+v, end %+v", task, events, end)
		}
	}
}

// Each of the two protections works alone.
func TestBothProtectionsOfATicket(t *testing.T) {
	t.Parallel()
	if !slices.Contains(environment(os.Getenv, "/temp", "/short"), "GOCACHE=/temp/go-build") {
		t.Error("go test has no folder for its builds")
	}
	if !slices.Contains(environment(os.Getenv, "/temp", "/short"), "CLAUDE_CODE_DISABLE_FILE_MENTIONS=1") {
		t.Error("the setting against file mentions is missing")
	}
	text, err := json.Marshal(ticket("a task"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"client_composed":true,"message":{"content":"a task","role":"user"},"parent_tool_use_id":null,"type":"user"}`; string(text) != want {
		t.Errorf("got  %s\nwant %s", text, want)
	}
}

func TestWhatCommandsCanReadOutside(t *testing.T) {
	t.Parallel()
	tmp, err := filepath.EvalSymlinks("/tmp") // a job's paths hold no links
	if err != nil {
		t.Fatal(err)
	}
	job := work{Job: tool.Job{Folder: "/ours", Copy: "/Volumes/work/copies/one", Temp: "/Volumes/work/copies/one-temp", Read: []string{"/Volumes/work/go", tmp + "/library"}}}
	s := job.settings("/Users/ana")
	for path, want := range map[string]bool{
		"/Volumes/work/copies/one/x": true, "/Volumes/work/copies/one-temp/x": true, "/Volumes/work/go/x": true, tmp + "/library/x": true, "/usr/bin/x": true,
		"/Volumes/backup/x": false, "/Volumes/work/x": false, "/Users/bo/x": false, "/Users/Shared/x": false, "/home/bo/x": false, "/mnt/x": false,
		"/tmp/x": false, "/private/tmp/x": runtime.GOOS != "darwin", "/var/tmp/x": false, filepath.Join(os.TempDir(), "x"): false,
	} {
		if read, _ := sandboxLets(s, path); read != want {
			t.Errorf("a command and %s: %v", path, read)
		}
	}
	if !slices.Contains(s.Sandbox.Filesystem.DenyRead, tmp) || !slices.Contains(s.Sandbox.Filesystem.DenyRead, "/tmp") {
		t.Error("/tmp needs both spellings")
	}
	if read, _ := toolsLet(s, tmp+"/library/x"); !read {
		t.Error("the tools can't read a folder from the rules")
	}
	for _, path := range []string{tmp + "/library/x", "/Volumes/work/go/x"} {
		if _, write := sandboxLets(s, path); write {
			t.Errorf("a command can write to %s", path)
		}
		if _, write := toolsLet(s, path); write {
			t.Errorf("the tools can write to %s", path)
		}
	}
	if s = (work{Job: tool.Job{Copy: "/copy", Temp: "/temp"}}).settings("/Users/ana"); !slices.Contains(s.Permissions.Deny, "Edit(//tmp/**)") || !slices.Contains(s.Sandbox.Filesystem.DenyWrite, "/tmp") {
		t.Error("writing to /tmp isn't refused")
	}
}

// The files that Claude Code itself may open are only those in its working folders.
func TestMoreFoldersAreNamed(t *testing.T) {
	t.Parallel()
	job := pretendJob(t, "result {}")
	library := folder(t)
	job.Read = []string{library}
	arguments, err := work{Job: job}.write("/Users/ana")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(arguments, "\n")
	if !strings.Contains(args, "--add-dir\n"+job.Temp+"\n--add-dir\n"+library) {
		t.Errorf("arguments: %q", args)
	}
	if _, end := play(t, job); end.State != tool.Finished {
		t.Errorf("end: %+v", end)
	}
	job = pretendJob(t, "")
	job.Read, job.Task = []string{library}, fmt.Sprintf(`first {"additional_directories":[%q,"/"]}`, library)
	if _, end := play(t, job); end.Reason != tool.WrongStart {
		t.Errorf("another folder: %+v", end)
	}
}

func TestOtherSpellings(t *testing.T) {
	t.Parallel()
	all := folder(t)
	at := func(name string) string { return filepath.Join(all, name) }
	for _, name := range []string{"caf\u00e9/deep", "work/copy", "temp", "ours", "home", "library"} {
		if err := os.MkdirAll(at(name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	good := work{Job: tool.Job{Run: "r", Session: "s", Task: "t", Time: 1, Budget: 1, Folder: at("ours"), Copy: at("work/copy"), Temp: at("temp"), Closed: []string{at("caf\u00e9")}}}
	if err := good.check(at("home")); err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]string{"two letters for one": at("cafe\u0301/deep"), "around the copy": at("work"), "around it in capitals": at("WORK")} {
		if _, err := os.Stat(read); err != nil {
			t.Logf("%s: this disk tells them apart", name)
			continue
		}
		job := good
		job.Read = []string{read}
		if job.check(at("home")) == nil {
			t.Errorf("accepted: %s", name)
		}
	}
	if runtime.GOOS != "darwin" {
		return
	}
	for _, read := range []string{"/System", "/System/Volumes", "/System/Volumes/Data", "/System/Volumes/Data" + at("home"), "/System/Volumes/Data" + at("library")} {
		job := good
		job.Read = []string{read}
		if job.check(at("home")) == nil {
			t.Errorf("accepted: %s", read)
		}
	}
	if !tool.Inside("/System/Volumes/Data"+at("caf\u00e9/deep"), at("caf\u00e9")) || !tool.Inside(at("home"), "/System") || tool.Inside(at("home"), "/System/Library") {
		t.Error("the second path to the same disk is wrong")
	}
}

// Rules may be compared letter by letter, so they need the names as the system writes them.
func TestSpellingOfTheSystem(t *testing.T) {
	t.Parallel()
	all := folder(t)
	real := filepath.Join(all, "Caf\u00e9")
	if err := os.MkdirAll(filepath.Join(real, "Go"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(all, "link")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"Caf\u00e9/Go": "Caf\u00e9/Go", "CAFE\u0301/go": "Caf\u00e9/Go", "cafe\u0301/Missing/x": "Caf\u00e9/Missing/x", "link/go": "Caf\u00e9/Go",
	} {
		if _, err := os.Stat(filepath.Join(all, "caf\u00e9")); err != nil && path != want {
			continue // this disk tells them apart
		}
		if got := tool.Spelled(filepath.Join(all, path)); got != filepath.Join(all, want) {
			t.Errorf("%s is %s", path, got)
		}
	}
	job := work{Job: tool.Job{Folder: "/ours", Copy: "/copy", Temp: "/temp", Closed: []string{filepath.Join(all, "link")}}}
	s := job.settings("/Users/ana")
	for _, path := range []string{filepath.Join(all, "link"), tool.Spelled(filepath.Join(all, "link"))} {
		if !slices.Contains(s.Sandbox.Filesystem.DenyRead, path) || !slices.Contains(s.Permissions.Deny, "Read(/"+path+"/**)") {
			t.Errorf("%s isn't closed", path)
		}
	}
}

func TestAJobInCapitals(t *testing.T) {
	t.Parallel()
	job := pretendJob(t, "good")
	capitals := filepath.Join(filepath.Dir(job.Copy), "ONE")
	if _, err := os.Stat(capitals); err != nil {
		t.Skip("this disk tells them apart")
	}
	job.Copy = capitals
	if events, end := play(t, job); end.State != tool.Finished || events[1].File != "colour.txt" {
		t.Errorf("events: %+v, end: %+v", events, end)
	}
}

// Many people keep such folders elsewhere, and only link to them.
func TestKeysBehindALink(t *testing.T) {
	t.Parallel()
	all := folder(t)
	at := func(name string) string { return filepath.Join(all, name) }
	for _, name := range []string{"home/dotfiles/aws", "home/Library", "ours", "copy", "temp"} {
		if err := os.MkdirAll(at(name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(at("home/dotfiles/aws"), at("home/.aws")); err != nil {
		t.Fatal(err)
	}
	job := work{Job: tool.Job{Run: "r", Session: "s", Task: "t", Time: 1, Budget: 1, Folder: at("ours"), Copy: at("copy"), Temp: at("temp"), Read: []string{at("home/dotfiles")}}}
	if err := job.check(at("home")); err != nil {
		t.Fatal(err)
	}
	s, real := job.settings(at("home")), at("home/dotfiles/aws")
	if !slices.Contains(s.Sandbox.Filesystem.DenyRead, real) || !slices.Contains(s.Permissions.Deny, "Read(/"+real+"/**)") {
		t.Error("the rules open the keys")
	}
	// The refusals say ~/Library/Keychains, and nobody knows if capitals count there.
	job.Read = []string{at("home/library")}
	if _, err := os.Stat(job.Read[0]); err != nil {
		return // this disk tells them apart
	}
	if err := job.check(at("home")); err == nil || !strings.Contains(err.Error(), "home/Library") {
		t.Errorf("in other capitals: %v", err)
	}
}
