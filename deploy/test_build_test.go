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
