package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// testBuild runs .github/test-build.sh, or another script beside it, in a project of its own, with a gh that only writes down what it was asked.
type testBuild struct {
	t      *testing.T
	folder string
	script string
}

func newTestBuild(t *testing.T) *testBuild {
	for _, program := range []string{"git", "bash", "jq", "shasum"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip(err)
		}
	}
	b := &testBuild{t: t, folder: t.TempDir(), script: "test-build.sh"}
	b.write("bin/gh", `#!/bin/bash
echo "$*" >>"$ASKED"
case "$*" in
*DELETE*) ;;
*uploads*) echo "{\"digest\":\"$DIGEST\"}" ;;
*POST*) cat >>"$ASKED"; echo '{"id":9,"draft":true}' ;;
*/attempts/2/jobs*) [ -n "$JOBS" ] && echo "$JOBS" ;;
*/pulls/7) echo '{"state":"open","head":{"sha":"7777","repo":{"full_name":"workngn/workngn"}}}' ;;
*/pulls/8) echo '{"state":"open","head":{"sha":"8888","repo":{"full_name":"stranger/workngn"}}}' ;;
*/pulls/*) echo '{"state":"closed","head":{"sha":"6666","repo":{"full_name":"workngn/workngn"}}}' ;;
*/artifacts*) echo "{\"artifacts\":[{\"workflow_run\":{\"head_sha\":\"$LAST\"}}]}" ;;
*) echo "$DRAFTS" ;;
esac
`)
	b.git("init", "-q")
	b.commit("web/src/App.tsx", "One")
	return b
}

func (b *testBuild) write(name, text string) {
	b.t.Helper()
	path := filepath.Join(b.folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		b.t.Fatal(err)
	}
}

func (b *testBuild) git(args ...string) string {
	b.t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
	command.Dir = b.folder
	out, err := command.CombinedOutput()
	if err != nil {
		b.t.Fatalf("%v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func (b *testBuild) commit(file, title string) string {
	b.write(file, title)
	b.git("add", file)
	b.git("commit", "-q", "-m", title)
	return b.git("rev-parse", "HEAD")
}

func (b *testBuild) run(settings []string, args ...string) (said, asked string, ok bool) {
	script, _ := filepath.Abs(filepath.Join("../.github", b.script))
	record := filepath.Join(b.t.TempDir(), "asked")
	command := exec.Command("bash", append([]string{script}, args...)...)
	command.Dir = b.folder
	command.Env = append(os.Environ(), "PATH="+filepath.Join(b.folder, "bin")+":"+os.Getenv("PATH"), "ASKED="+record,
		"GITHUB_REPOSITORY=workngn/workngn", "GITHUB_SHA="+b.git("rev-parse", "HEAD"), "GH_TOKEN=pretend", "GITHUB_ACTIONS=", "GITHUB_EVENT_NAME=", "PULL=", "DRAFTS=[]")
	command.Env = append(command.Env, settings...)
	out, err := command.CombinedOutput()
	was, _ := os.ReadFile(record)
	return string(out), string(was), err == nil
}

func TestWhichTestBuild(t *testing.T) {
	b := newTestBuild(t)
	last := b.git("rev-parse", "HEAD")
	b.commit("docs/roadmap.md", "Only a text")
	timed := []string{"GITHUB_EVENT_NAME=schedule", "LAST=" + last}
	if said, _, ok := b.run(timed, "look"); !ok || strings.Contains(said, "commit=") {
		t.Errorf("a new text starts a build: %s", said)
	}
	if said, _, ok := b.run(nil, "look"); !ok || said != "commit="+b.git("rev-parse", "HEAD")+"\n" {
		t.Errorf("by hand: %s", said)
	}
	newest := b.commit("web/src/App.tsx", "A change of the page")
	if said, _, ok := b.run(timed, "look"); !ok || said != "commit="+newest+"\n" {
		t.Errorf("a changed page: %s", said)
	}
	for pull, want := range map[string]string{"7": "commit=7777\n", "8": "another repository", "6": "isn't open", "7;id": "isn't the number"} {
		if said, _, ok := b.run([]string{"PULL=" + pull}, "look"); ok != (pull == "7") || !strings.Contains(said, want) {
			t.Errorf("pull request %s: %s", pull, said)
		}
	}
}

const (
	onApple = `{"name":"Build on a Mac with an Apple chip",`
	onIntel = `{"name":"Build on a Mac with Intel, for Apple chips",`
	waits   = `"status":"queued","conclusion":null,"runner_id":0}`
	runs    = `"status":"in_progress","conclusion":null,"runner_id":5}`
	built   = `"status":"completed","conclusion":"success","runner_id":5}`
	red     = `"status":"completed","conclusion":"failure","runner_id":5}`
	never   = `"status":"completed","conclusion":"cancelled","runner_id":0}`
	skipped = `"status":"completed","conclusion":"skipped","runner_id":null}`
)

func jobs(all ...string) []string {
	return []string{`JOBS={"jobs":[` + strings.Join(all, ",") + `]}`, "GITHUB_RUN_ID=1", "GITHUB_RUN_ATTEMPT=2", "PATIENCE=0", "PAUSE=0"}
}

// Only a job that really waits may lose its place to the Mac with Intel.
func TestTestBuildWaitsForAMac(t *testing.T) {
	b := newTestBuild(t)
	for state, want := range map[string]string{runs: "came=yes\n", built: "came=yes\n", red: "came=yes\n", waits: "came=no\n", never: "came=no\n"} {
		if said, _, ok := b.run(jobs(onApple+state), "wait"); !ok || said != want {
			t.Errorf("%s: %s", state, said)
		}
	}
	if said, _, ok := b.run(append(jobs(), "JOBS="), "wait"); ok || strings.Contains(said, "came=") {
		t.Errorf("GitHub gave no answer: %s", said)
	}
}

// Whoever started a build reads whether there is one, where it is, and whether only a Mac was missing.
func TestReportOfATestBuild(t *testing.T) {
	b := newTestBuild(t)
	newest := b.git("rev-parse", "HEAD")
	const there, none, broken = "**Where it is:**", "because GitHub had no Mac free", "**The build failed.**"
	for name, one := range map[string]struct {
		jobs       []string
		draft      string
		want, lack []string
	}{
		"Apple":             {jobs(onApple+built, onIntel+skipped), "success", []string{there, "`main`", ": One"}, []string{"Intel", none, broken}},
		"Intel":             {jobs(onApple+never, onIntel+built), "success", []string{there, "one with Intel built it"}, []string{none, broken}},
		"no Mac":            {jobs(onApple+never, onIntel+never), "skipped", []string{none}, []string{there, broken}},
		"a fault":           {jobs(onApple+red, onIntel+skipped), "skipped", []string{broken}, []string{there, none}},
		"a fault on Intel":  {jobs(onApple+never, onIntel+red), "skipped", []string{broken}, []string{there, none}},
		"a broken upload":   {jobs(onApple+built, onIntel+skipped), "failure", []string{broken}, []string{there, none}},
		"no answer":         {append(jobs(), "JOBS="), "success", []string{there}, []string{none, broken}},
		"nothing was new":   {append(jobs(), "COMMIT="), "skipped", []string{"nothing changed"}, []string{there, none, broken}},
		"the first job red": {append(jobs(), "LOOKED=failure"), "skipped", []string{"What to build"}, []string{there, none, broken}},
	} {
		said, _, ok := b.run(append([]string{"LOOKED=success", "COMMIT=" + newest, "DRAFTED=" + one.draft}, one.jobs...), "report")
		for _, want := range one.want {
			ok = ok && strings.Contains(said, want)
		}
		for _, lack := range one.lack {
			ok = ok && !strings.Contains(said, lack)
		}
		if !ok {
			t.Errorf("%s: %s", name, said)
		}
	}
	settings := append(jobs(onApple+built), "LOOKED=success", "COMMIT="+newest, "DRAFTED=success", "PULL=7")
	if said, _, ok := b.run(settings, "report"); !ok || !strings.Contains(said, "[pull request 7](https://github.com/workngn/workngn/pull/7)") || !strings.Contains(said, `"Test build of #7"`) {
		t.Errorf("a pull request: %s", said)
	}
}

// The script asks for the two jobs by their names.
func TestNamesOfTheMacJobs(t *testing.T) {
	workflow, err := os.ReadFile("../.github/workflows/test-build.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range []string{onApple, onIntel} {
		name := strings.TrimSuffix(strings.TrimPrefix(job, `{"name":"`), `",`)
		if strings.Count(string(workflow), "\n    name: "+name+"\n") != 1 {
			t.Errorf("no job is called %q", name)
		}
	}
}

// The script may touch only its own drafts.
func TestTestBuildTouchesOnlyItsOwnDraft(t *testing.T) {
	b := newTestBuild(t)
	last := b.git("rev-parse", "HEAD")
	newest := b.commit("web/src/App.tsx", "A change of the page")
	b.write("workngn-trial-mac.zip", "built")
	b.write("other.zip", "built")
	sum, _ := exec.Command("bash", "-c", "printf built | shasum -a 256 | cut -d ' ' -f 1").Output()
	// 1 is the one of main, 6 and 7 are of a closed and of an open pull request. The others only look alike.
	drafts := `DRAFTS=[{"id":1,"draft":true,"name":"Test build","tag_name":"test-build","body":"Commit: ` + last + `\r\nBuilt"},
		{"id":2,"draft":true,"name":"Workngn 0.1.0","tag_name":"v0.1.0","body":""},
		{"id":3,"draft":false,"name":"Test build","tag_name":"test-build","body":""},
		{"id":4,"draft":true,"name":"Test build","tag_name":"v0.2.0","body":""},
		{"id":5,"draft":true,"name":"Test build of #6","tag_name":"v0.3.0","body":""},
		{"id":6,"draft":true,"name":"Test build of #6","tag_name":"test-build-6","body":""},
		{"id":7,"draft":true,"name":"Test build of #7","tag_name":"test-build-7","body":""},
		{"id":8,"draft":true,"name":null,"tag_name":"v0.4.0","body":null}]`
	settings := func(more ...string) []string {
		return append([]string{drafts, "DIGEST=sha256:" + strings.TrimSpace(string(sum)), "COMMIT=" + newest}, more...)
	}
	deleted := func(asked string) string {
		var all []string
		for line := range strings.Lines(asked) {
			if one, ok := strings.CutPrefix(strings.TrimSpace(line), "api --method DELETE repos/workngn/workngn/releases/"); ok {
				all = append(all, one)
			}
		}
		if len(all) != strings.Count(asked, "DELETE") {
			t.Errorf("it deleted something else: %s", asked)
		}
		return strings.Join(all, " ")
	}

	said, asked, ok := b.run(settings(), "draft", "workngn-trial-mac.zip")
	if !ok || deleted(asked) != "1 6" {
		t.Errorf("a new build: %s asked for %s", said, asked)
	}
	for _, want := range []string{`"draft": true`, `"make_latest": "false"`, `"tag_name": "test-build"`, `build before\n\n- A change of the page"`} {
		if !strings.Contains(asked, want) {
			t.Errorf("the draft has no %s: %s", want, asked)
		}
	}
	if said, asked, ok = b.run(settings("PULL=7"), "draft", "workngn-trial-mac.zip"); !ok || deleted(asked) != "7 6" || !strings.Contains(asked, `"tag_name": "test-build-7"`) {
		t.Errorf("a pull request: %s asked for %s", said, asked)
	}
	// A broken upload takes back its own draft, and the build before stays.
	if said, asked, ok = b.run(settings("DIGEST=sha256:other"), "draft", "workngn-trial-mac.zip"); ok || deleted(asked) != "9" {
		t.Errorf("a broken upload: %s asked for %s", said, asked)
	}
	for _, wrong := range [][]string{{"draft", "other.zip"}, {"draft"}, {"publish", "workngn-trial-mac.zip"}, {}} {
		if said, asked, ok = b.run(settings(), wrong...); ok || asked != "" {
			t.Errorf("%v: %s asked for %s", wrong, said, asked)
		}
	}
}
