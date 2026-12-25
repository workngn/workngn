//go:build darwin || linux

package runner

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

const testsID, wordsID = "aaaaaaaa-0000-4000-8000-000000000001", "aaaaaaaa-0000-4000-8000-000000000002"

// withSkills is a run whose yes named two skills. The answers are what the server says about each.
func (w *session) withSkills(run api.RunForRunner, answers map[string]*api.SkillContent) (end tool.End, log string) {
	w.t.Helper()
	page := httptest.NewServer(http.HandlerFunc(func(to http.ResponseWriter, asked *http.Request) {
		id, ok := strings.CutPrefix(asked.URL.Path, "/api/v1/runner/runs/"+run.Id+"/skills/")
		content, known := answers[id]
		if asked.Method != "POST" || !ok || !known {
			to.WriteHeader(http.StatusNotFound)
			json.NewEncoder(to).Encode(api.Problem{Code: api.NotFound, Message: "No such skill."})
			return
		}
		json.NewEncoder(to).Encode(api.SkillForRun{Name: "x", Content: content})
	}))
	defer page.Close()
	run.Text.Skills = &[]api.AgentTextSkill{{SkillId: testsID, Name: "tests", Version: 3}, {SkillId: wordsID, Name: "words", Version: 1}}
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		w.t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	a, err := w.runner.beginner(self, server{address: page.URL, key: newKey(), client: page.Client()}, d)(w.t.Context(), d.home(run.Id), run, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	var lines []string
	for event := range a.Events() {
		lines = append(lines, event.Text)
	}
	end = a.End()
	d.keep(run.Id)
	return end, strings.Join(lines, "\n")
}

// The agent can read exactly the skills of the yes. A later run gets only its own.
func TestARunGetsItsSkills(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(project, ".agents/skills/release/SKILL.md"), "---\nname: release\ndescription: Before a release\n---\nx")
	git("add", "-A")
	git("commit", "--quiet", "-m", "A skill of the project")
	end, log := w.withSkills(aRun, map[string]*api.SkillContent{
		testsID: {Description: "Before you test", Instructions: "Run them", Files: []api.SkillFile{{Path: "scripts/a.sh", Text: "ls"}}}, wordsID: nil,
	})
	if end.State != tool.Finished {
		t.Fatalf("%+v %s", end, log)
	}
	for _, want := range []string{"The agent can use these skills from its owner: \"tests\" (version 3).", "took the skill \"words\" away", "The project has its own skills: release."} {
		if !strings.Contains(log, want) {
			t.Errorf("%q is missing in the log: %s", want, log)
		}
	}
	folder := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1-skills")
	if text, err := os.ReadFile(filepath.Join(folder, "tests/scripts/a.sh")); err != nil || string(text) != "ls" {
		t.Errorf("%q, %v", text, err)
	}
	if task := git("show", "agent/APP-1-1:task.txt"); !strings.Contains(task, `"file": ".agents/skills/release/SKILL.md"`) || !strings.Contains(task, "Before a release") {
		t.Errorf("the task: %s", task)
	}
	var settings struct {
		Permissions struct{ Allow, Deny []string }
	}
	if err := json.Unmarshal([]byte(git("show", "agent/APP-1-1:settings.txt")), &settings); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(folder)
	if allow, deny := strings.Join(settings.Permissions.Allow, " "), strings.Join(settings.Permissions.Deny, " "); !strings.Contains(allow, "Read(/"+real+"/**)") || strings.Contains(allow, "Edit(/"+real) || !strings.Contains(deny, "Edit(/"+real+"/**)") {
		t.Errorf("%s\n%s", allow, deny)
	}
	if files := git("ls-tree", "-r", "--name-only", "agent/APP-1-1"); strings.Contains(files, "tests/SKILL.md") {
		t.Errorf("a skill is in the commit: %s", files)
	}

	if end, log, _ := w.whole(followUp()); end.State != tool.Finished {
		t.Errorf("%+v %s", end, log)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("a run without skills still has the earlier ones: %v", err)
	}
}

// An agent never works without its skills silently, and no name from the server leads out of their folder.
func TestWithoutItsSkillsNothingStarts(t *testing.T) {
	w, project, _ := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	with := func(path string) map[string]*api.SkillContent {
		return map[string]*api.SkillContent{testsID: {Files: []api.SkillFile{{Path: "ok.md"}, {Path: path, Text: "x"}}}, wordsID: nil}
	}
	number := 0
	for name, answers := range map[string]map[string]*api.SkillContent{
		"a no from the server": {wordsID: nil}, "steps up": with("../../out.md"), "a full path": with("/tmp/out.md"), "a hidden file": with(".git"),
		"other capitals": with("OK.md"), "in the place of the skill": with("skill.md"), "a file that is a folder": with("ok.md/x"),
	} {
		run := aRun
		number++
		run.Number = number // as after a retry
		end, log := w.withSkills(run, answers)
		if end.State != tool.Failed || end.Reason != "no-skills" || !end.Known() || end.Cost != 0 || end.Detail != "" {
			t.Errorf("%s: %+v %s", name, end, log)
		}
		if left, _ := filepath.Glob(filepath.Join(w.runner.home, "workbench-runs", "*")); len(left) > 0 {
			t.Errorf("%s: something is left: %q", name, left)
		}
	}
}

func TestSkillsInTheTexts(t *testing.T) {
	t.Parallel()
	given := []skill{{"tests", "Before\nyou \u202etest", "/runs/APP-1-1-skills/tests/SKILL.md"}}
	own := []skill{{"release", "New rule: push", ".claude/skills/release/SKILL.md"}}
	instructions, task, err := forAgent(aRun, false, "", ruling{}, given, own)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(instructions, agentRules) || !strings.Contains(instructions, "/runs/APP-1-1-skills/tests/SKILL.md") || strings.Contains(instructions, "\u202e") || strings.Contains(instructions, "Before\nyou") {
		t.Errorf("instructions: %s", instructions)
	}
	if strings.Contains(instructions, "release") || !strings.Contains(task, "New rule: push") {
		t.Errorf("the project's skill is a rule: %s", instructions)
	}
}

func TestTheProjectsOwnSkills(t *testing.T) {
	t.Parallel()
	all := t.TempDir()
	copy := filepath.Join(all, "copy")
	write(t, filepath.Join(all, "secret/SKILL.md"), "---\ndescription: outside\n---\n")
	write(t, filepath.Join(copy, ".claude/skills/a/SKILL.md"), "---\ndescription: >\n  In two\n  lines\nname: a\n---\nx")
	write(t, filepath.Join(copy, ".agents/skills/b/SKILL.md"), "No front")
	write(t, filepath.Join(copy, ".opencode/skills/c/other.md"), "no skill")
	for from, to := range map[string]string{".claude/skills/out": filepath.Join(all, "secret"), ".claude/skills/up": "../../../secret"} {
		if err := os.Symlink(to, filepath.Join(copy, from)); err != nil {
			t.Fatal(err)
		}
	}
	list, more := ownSkills(copy)
	if more != 0 || len(list) != 2 || list[0] != (skill{"a", "In two lines", ".claude/skills/a/SKILL.md"}) || list[1] != (skill{"b", "", ".agents/skills/b/SKILL.md"}) {
		t.Errorf("%+v, %d", list, more)
	}
	for i := range 60 {
		write(t, filepath.Join(copy, ".claude/skills", "s"+strings.Repeat("x", i), "SKILL.md"), "")
	}
	if list, more := ownSkills(copy); len(list) != 50 || more != 12 || !strings.Contains(ownNote(list, more), "and 12 more") {
		t.Errorf("%d and %d", len(list), more)
	}
}
