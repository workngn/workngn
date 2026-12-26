//go:build darwin || linux

package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

// The lines here look like those that the real Claude Code wrote in the first runs with it.

func TestRefusalWithAText(t *testing.T) {
	t.Parallel()
	var m message
	line := `{"type":"system","subtype":"permission_denied","tool_name":"Bash","tool_use_id":"1","message":"This command requires approval","uuid":"x"}`
	if err := json.Unmarshal([]byte(line), &m); err != nil || m.Type != "system" || m.Subtype != "permission_denied" || m.Message.Content != nil {
		t.Errorf("%+v, %v", m, err)
	}
	line = `{"type":"assistant","message":{"model":"m","content":[{"type":"text","text":"hello"}]}}`
	if err := json.Unmarshal([]byte(line), &m); err != nil || m.Message.Model != "m" || len(blocks(m.Message.Content)) != 1 {
		t.Errorf("%+v, %v", m, err)
	}
}

// What it answers to a refusal in the mode that it takes with scrub.
func TestRefusedWithoutAPerson(t *testing.T) {
	t.Parallel()
	var m message
	line := `{"type":"user","tool_result_meta":[{"id":"1","non_execution_kind":"user-rejected","permission_decision":{"decision":"reject","source":"config"}},{"id":"2","permission_decision":{"decision":"accept","source":"config"}}]}`
	if err := json.Unmarshal([]byte(line), &m); err != nil || !refused(m, "1") || refused(m, "2") {
		t.Errorf("%+v, %v", m, err)
	}
}

// In the forced mode, only this setting and the missing hooks make sure that nobody is waited for.
func TestForcedMode(t *testing.T) {
	t.Parallel()
	s := work{Job: tool.Job{Copy: "/copy", Temp: "/temp"}}.settings("/Users/ana")
	if !scrubbed() || !s.Permissions.DenyAsking || !s.DisableAllHooks {
		t.Errorf("scrub %v, %+v", scrubbed(), s.Permissions)
	}
}

// The short folder is in /tmp. Everything else in there stays closed.
func TestShortFolder(t *testing.T) {
	t.Parallel()
	job := work{Job: tool.Job{Folder: "/ours", Copy: "/copy", Temp: "/temp"}}
	if err := job.makeShort(); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(job.Short)
	if info, err := os.Stat(job.Short); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("%v, %v", info, err)
	}
	mine := "claude-" + strconv.Itoa(os.Getuid())
	if place := filepath.Join(job.Short, mine); len(place) > longPath {
		t.Errorf("%s is too long", place)
	}
	s, tmp := job.settings("/Users/ana"), filepath.Dir(job.Short)
	for path, want := range map[string]bool{
		filepath.Join(job.Short, mine, "cwd-0a1b"): true,
		filepath.Join(tmp, mine, "cwd-0a1b"):       false, "/tmp/" + mine + "/x": false, "/tmp/claude/x": false,
		job.Short + "2/x": false, "/tmp/x": false, tmp + "/x": false,
	} {
		read, write := sandboxLets(s, path)
		if write != want || want && !read || !want && read && strings.HasPrefix(path, tmp) {
			t.Errorf("a command and %s: read %v, write %v", path, read, write)
		}
		if read, write := toolsLet(s, path); read != want || write != want {
			t.Errorf("the tools and %s: read %v, write %v", path, read, write)
		}
	}
	for _, rule := range []string{"/tmp/claude", "/tmp/" + mine} { // it opens these two by itself
		if !strings.Contains(strings.Join(s.Sandbox.Filesystem.DenyWrite, "\n")+"\n", rule+"\n") {
			t.Errorf("%s isn't closed", rule)
		}
	}
	reads := work{Job: tool.Job{OnlyReads: true}}
	if err := reads.makeShort(); err != nil || reads.Short != "" {
		t.Errorf("an agent without commands got %q, %v", reads.Short, err)
	}
}

func TestShortFolderIsRemoved(t *testing.T) {
	t.Parallel()
	job := pretendJob(t, "show")
	play(t, job)
	text, err := os.ReadFile(filepath.Join(job.Copy, "shown.json"))
	if err != nil {
		t.Fatal(err)
	}
	var shown struct{ Env []string }
	json.Unmarshal(text, &shown)
	for _, one := range shown.Env {
		if short, ok := strings.CutPrefix(one, "CLAUDE_CODE_TMPDIR="); ok {
			if _, err := os.Stat(short); short == job.Temp || !os.IsNotExist(err) {
				t.Errorf("%s: %v", short, err)
			}
			return
		}
	}
	t.Error("it got no folder")
}
