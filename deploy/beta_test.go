package deploy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWhichBeta(t *testing.T) {
	c := newCanary(t)
	c.script = "beta.sh"
	third := c.commit("web/src/App.tsx", "Third")
	text := c.commit("docs/roadmap.md", "Another text")
	c.git("checkout", "-q", "-b", "side", c.first)
	side := c.commit("web/src/App.tsx", "Not on main")
	c.git("checkout", "-q", "-")
	// What each run has left: 1 to 5 are canaries, and the same numbers can be betas.
	for id, commit := range map[int]string{1: c.first, 2: c.second, 3: third, 4: text, 5: side} {
		c.before(commit)
		if err := os.MkdirAll(filepath.Join(c.folder, "zips"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(c.folder, "last.zip"), filepath.Join(c.folder, "zips", fmt.Sprint(id, ".zip"))); err != nil {
			t.Fatal(err)
		}
	}
	left := func(ids ...int) string {
		var all []string
		for _, id := range ids {
			all = append(all, fmt.Sprintf(`{"id":%d,"expired":false,"workflow_run":{"head_branch":"main","repository_id":1,"head_repository_id":1}}`, id))
		}
		return strings.Join(all, ",")
	}
	base := []string{"GITHUB_EVENT_NAME=schedule", "WORD=on", "GITHUB_RUN_NUMBER=3", "ZIPS=" + filepath.Join(c.folder, "zips"), "ARTIFACTS=" + left(3, 2, 1), "GREEN=" + c.first + " " + c.second + " " + third + " " + text + " " + side,
		"NIGHT=" + c.second, `NIGHTS={"event":"schedule","head_sha":"` + c.first + `"}`}
	want := func(name, answer string, settings ...string) {
		t.Helper()
		said, _, ok := c.run(append(append([]string{}, base...), settings...), "look")
		if !ok || strings.HasPrefix(answer, "commit=") != strings.Contains(said, "commit=") || !strings.Contains(said, answer) {
			t.Errorf("%s: %v %s", name, ok, said)
		}
	}
	want("the newest that passed a night", "commit="+c.second+"\nlast=\npublic=false\nversion=0.1.0-beta.3\ntag=beta-0.1.0-3\n")
	want("for everybody", "commit="+c.second+"\nlast=\npublic=true\n", "WORD=public")
	want("switched off", "nothing is made", "WORD=off")
	want("no canary passed a night", "no canary has passed", "NIGHT=", "NIGHTS=")
	want("no canary at all", "no canary has passed", "ARTIFACTS=")
	want("after the first", "commit="+c.second+"\nlast="+c.first+"\n", "BETAS="+left(1))
	want("the same again", "is already one", "BETAS="+left(2))
	want("an older one", "is already one", "BETAS="+left(3))
	want("only a text is new", "nothing has changed", "BETAS="+left(3), "ARTIFACTS="+left(4), "NIGHT="+text)
	want("not on main", "isn't on main", "ARTIFACTS="+left(5), "NIGHT="+side)
	want("not green", "isn't green", "GREEN="+c.first)
}

func TestBetaRelease(t *testing.T) {
	c := newCanary(t)
	c.script = "beta.sh"
	s := newReleaseSteps(t)
	const version, tag = "0.1.0-beta.3", "beta-0.1.0-3"
	// The files of 0.1.0 become those of a beta. Its apps are signed and have a name of their own.
	for _, folder := range []string{"files", "apps"} {
		all, _ := os.ReadDir(filepath.Join(s.folder, folder))
		for _, file := range all {
			name := strings.NewReplacer("0.1.0", version, "Workngn-", "Workngn-Beta-", "Workngn_", "Workngn-Beta_", "-unsigned", "").Replace(file.Name())
			if err := os.Rename(filepath.Join(s.folder, folder, file.Name()), filepath.Join(s.folder, folder, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.sums()
	for _, processor := range []string{"amd64", "arm64"} {
		s.write("apps/workngn-runner-"+version+"-macos-"+processor+".tar.gz", "signed")
	}
	out, err := exec.Command("bash", "-c", `cd "$1/apps" && shasum -a 256 -- *.dmg workngn-runner-*.tar.gz | xargs`, "-", s.folder).Output()
	if err != nil {
		t.Fatal(err)
	}
	sums, apps := strings.TrimSpace(string(out)), filepath.Join(s.folder, "apps")
	for _, wrong := range []string{"SUMS=", "SUMS=" + strings.Replace(sums, sums[:8], "00000000", 1)} {
		if said, _, ok := s.run([]string{wrong}, "together", tag, s.files, apps); ok || !strings.Contains(said, "error: ") {
			t.Errorf("%s: %s", wrong, said)
		}
	}
	if said, _, ok := s.run([]string{"SUMS=" + sums}, "together", tag, s.files, apps); !ok {
		t.Fatal(said)
	}
	for _, step := range []string{"check", "draft"} {
		if said, _, ok := s.run(nil, step, tag, s.files); ok || !strings.Contains(said, "must look like v0.1.0") {
			t.Errorf("%s takes a beta for a version: %s", step, said)
		}
	}
	if said, asked, ok := s.run(nil, "image", tag, s.files); !ok || strings.Contains(asked, "gh ") || !strings.Contains(asked, "docker://ghcr.io/workngn/workngn:0.1.0-beta.3\n") || strings.Contains(asked, "latest") {
		t.Errorf("the image: %s asked for %s", said, asked)
	}

	other := `{"id":1,"tag_name":"v0.1.0","name":"Workngn 0.1.0","draft":false,"prerelease":false},{"id":2,"tag_name":"beta-0.1.0-2","name":"Workngn Beta 0.1.0-beta.2","draft":false,"prerelease":true},
		{"id":3,"tag_name":"canary-812","name":"Workngn Canary 0.1.0-canary.812","draft":false,"prerelease":true}`
	settings := func(more ...string) []string {
		return append([]string{"VERSION=" + version, "COMMIT=" + c.second, "LAST=" + c.first, "PUBLIC=false", "RELEASES=" + other}, more...)
	}
	all, err := os.ReadDir(s.files)
	if err != nil || len(all) == 0 {
		t.Fatal("there are no files: ", err)
	}
	said, asked, ok := c.run(settings(), "release", s.files)
	if !ok || strings.Contains(asked, "DELETE") || strings.Contains(asked, "PATCH") || strings.Count(asked, "uploads.github.com") != len(all) {
		t.Fatalf("a hidden one: %s asked for %s", said, asked)
	}
	for _, want := range []string{`"draft": true`, `"prerelease": true`, `"make_latest": "false"`, `"tag_name": "beta-0.1.0-3"`, `"target_commitish": "` + c.second + `"`, "It's unfinished", "It has its own data", "can't go back",
		"Tell us", "## Get it\\n\\nHere.", `## What is new\n\n- Say \\*hi`, "SHA256SUMS", "Workngn-Beta-0.1.0-beta.3-apple.dmg", "Workngn-Beta_0.1.0-beta.3_arm64.deb"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the draft has no %s: %s", want, asked)
		}
	}
	if strings.Contains(asked, "The runner for macOS") {
		t.Error("the page says that the runner isn't signed")
	}
	if strings.Contains(asked, "Internal.") {
		t.Error("the page shows the lines for the website")
	}
	if said, asked, ok = c.run(settings("PUBLIC=true"), "release", s.files); !ok || !strings.Contains(asked, "PATCH") {
		t.Errorf("a public one: %s asked for %s", said, asked)
	}
	for want, wrong := range map[string]string{
		"number 4 is there already": `RELEASES={"tag_name":"beta-0.2.0-4","name":"Workngn Beta 0.2.0-beta.4","prerelease":true}`, "the tag beta-0.1.0-3 is there": `TAGS={"ref":"refs/tags/beta-0.1.0-3"}`,
		"isn't the number of a beta": "VERSION=0.1.0-canary.3", "aren't exactly those": "VERSION=0.1.0-beta.4",
	} {
		if said, asked, ok = c.run(settings(wrong), "release", s.files); ok || !strings.Contains(said, want) || strings.Contains(asked, "--method") {
			t.Errorf("%s: %s asked for %s", wrong, said, asked)
		}
	}
	s.write("files/SHA256SUMS", "")
	if said, asked, ok = c.run(settings(), "release", s.files); ok || strings.Contains(asked, "--method") {
		t.Errorf("without checksums: %s asked for %s", said, asked)
	}
}
