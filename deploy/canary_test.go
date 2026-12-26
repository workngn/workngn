package deploy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// canary runs .github/canary.sh in a project of its own, with a gh that only writes down what it was asked.
type canary struct {
	*testBuild
	first, second string // two commits that people notice, with a text between them
}

func newCanary(t *testing.T) *canary {
	if _, err := exec.LookPath("unzip"); err != nil {
		t.Skip(err)
	}
	c := &canary{testBuild: newTestBuild(t)}
	c.script = "canary.sh"
	c.write("bin/gh", `#!/bin/bash
echo "$*" >>"$ASKED"
case "$*" in
*DELETE*) ;;
*PATCH*) cat >>"$ASKED"; echo "{\"draft\":false,\"prerelease\":${PRERELEASE:-true}}" ;;
*uploads*) echo "{\"digest\":\"${DIGEST:-sha256:$(shasum -a 256 "$7" | cut -d ' ' -f 1)}\"}" ;;
*POST*) cat >>"$ASKED"; echo '{"id":99,"draft":true}' ;;
*/zip) id=${2%/zip}; if [ -n "$ZIPS" ]; then cat "$ZIPS/${id##*/}.zip"; else cat "$LAST_ZIP"; fi ;;
*name=beta-of-main*) echo "{\"artifacts\":[$BETAS]}" ;;
*/artifacts?*) [ -z "$GITHUB_IS_DOWN" ] || exit 1; echo "{\"artifacts\":[$ARTIFACTS]}" ;;
*/nightly.yml/*) echo "{\"workflow_runs\":[{\"event\":\"schedule\",\"head_sha\":\"$NIGHT\"}${NIGHTS:+,$NIGHTS}]}" ;;
*/canary.yml/*) echo "{\"workflow_runs\":[${LAST_RUN:-}]}" ;;
*/collaborators/*) case "$2" in */Ana/*) echo '{"permission":"admin"}' ;; */Bo/*) echo '{"permission":"write","role_name":"maintain"}' ;; *) echo '{"message":"Not Found"}'; exit 1 ;; esac ;;
*/check-runs*) sha=${2#*/commits/}; sha=${sha%%/*}; [[ " $GREEN " != *" $sha "* ]] || says=success
	echo "{\"check_runs\":[{\"id\":1,\"app\":{\"id\":15368},\"conclusion\":\"success\"},{\"id\":2,\"app\":{\"id\":15368},\"conclusion\":\"${says:-failure}\"},{\"id\":3,\"app\":{\"id\":7},\"conclusion\":\"success\"}]}" ;;
*matching-refs*) echo "[$TAGS]" ;;
*) echo "[$RELEASES]" ;;
esac
`)
	t.Setenv("GITHUB_RUN_ATTEMPT", "1")
	t.Setenv("GITHUB_TRIGGERING_ACTOR", "")
	c.commit("desktop/tauri.conf.json", `{"version":"0.1.0"}`)
	c.first = c.commit("web/src/App.tsx", "The first change")
	c.commit("docs/roadmap.md", "Only a text")
	c.second = c.commit("web/src/App.tsx", "Say *hi* to @everybody <b> $(id) [a](b)")
	return c
}

// left is what a run on main has left on GitHub.
func (c *canary) left(id int) string {
	return fmt.Sprintf(`{"id":%d,"expired":false,"workflow_run":{"head_branch":"main","head_sha":%q,"repository_id":1,"head_repository_id":1}}`, id, c.first)
}

// ofATag is what a run of a tag called main has left. GitHub names it like the branch, but its code isn't on main.
func ofATag(id int) string {
	return fmt.Sprintf(`{"id":%d,"expired":false,"workflow_run":{"head_branch":"main","head_sha":%q,"repository_id":1,"head_repository_id":1}}`, id, strings.Repeat("f", 40))
}

func (c *canary) before(commit string) []string {
	c.write("last/commit", commit)
	file := filepath.Join(c.folder, "last.zip")
	os.Remove(file)
	if out, err := exec.Command("zip", "-qj", file, filepath.Join(c.folder, "last/commit")).CombinedOutput(); err != nil {
		c.t.Skipf("zip: %s", out)
	}
	return []string{"LAST_ZIP=" + file, "ARTIFACTS=" + ofATag(9) + `,{"id":8,"expired":false,"workflow_run":{"head_branch":"main","repository_id":1,"head_repository_id":2}},
		{"id":7,"expired":false,"workflow_run":{"head_branch":"other","repository_id":1,"head_repository_id":1}},` + c.left(5)}
}

func TestWhichCanary(t *testing.T) {
	c := newCanary(t)
	base := []string{"GITHUB_EVENT_NAME=schedule", "WORD=on", "GITHUB_RUN_NUMBER=812", "GREEN=" + c.first + " " + c.second, "NIGHT="}
	want := func(name, commit string, settings ...string) string {
		t.Helper()
		said, _, ok := c.run(append(append([]string{}, base...), settings...), "look")
		if !ok || (commit == "") == strings.Contains(said, "commit=") || !strings.Contains(said, commit) {
			t.Errorf("%s: %v %s", name, ok, said)
		}
		return said
	}
	for _, word := range []string{"", "off", "true", "ON"} {
		want("the switch is "+word, "", "WORD="+word)
	}
	if said := want("the first one", "commit="+c.second); !strings.Contains(said, "version=0.1.0-canary.812\n") || !strings.Contains(said, "public=false\n") || !strings.Contains(said, "last=\n") {
		t.Error(said)
	}
	if said := want("for everybody", "commit="+c.second, "WORD=public"); !strings.Contains(said, "public=true\n") {
		t.Error(said)
	}
	want("the newest isn't green", "commit="+c.first, "GREEN="+c.first)
	want("nothing is green", "", "GREEN=")

	after := c.before(c.first)
	if said := want("after the first", "commit="+c.second, after...); !strings.Contains(said, "last="+c.first+"\n") {
		t.Error(said)
	}
	third := c.commit("web/src/App.tsx", "Third")
	base[3] += " " + third
	want("the night has checked an older one", "commit="+c.second, append(after, "NIGHT="+c.second)...)
	want("the last canary went well", "commit="+c.second, append(after, "NIGHT="+c.second, `LAST_RUN={"conclusion":"success"}`)...)
	want("the last canary failed", "commit="+third, append(after, "NIGHT="+c.second, `LAST_RUN={"conclusion":"failure"}`)...)
	want("the night's canary is there", "commit="+third, append(c.before(c.second), "NIGHT="+c.second)...)
	base[3] += " " + c.commit("docs/roadmap.md", "Another text")
	want("only a text is new", "", c.before(third)...)
	if said, _, ok := c.run(append(base, "GITHUB_IS_DOWN=yes"), "look"); ok || strings.Contains(said, "commit=") {
		t.Errorf("without an answer from GitHub: %s", said)
	}
}

// Everybody who can write may press "Run workflow" on GitHub, but only an admin's press makes a canary or a beta.
func TestOnlyAnAdminStartsAChannel(t *testing.T) {
	c := newCanary(t)
	c.before(c.second)
	if err := os.MkdirAll(filepath.Join(c.folder, "zips"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(c.folder, "last.zip"), filepath.Join(c.folder, "zips/1.zip")); err != nil {
		t.Fatal(err)
	}
	one := c.left(1)
	for script, more := range map[string][]string{"canary.sh": nil, "beta.sh": {"ZIPS=" + filepath.Join(c.folder, "zips"), "ARTIFACTS=" + one}} {
		c.script = script
		base := append([]string{"WORD=on", "GITHUB_RUN_NUMBER=3", "GREEN=" + c.second, "NIGHT=" + c.second}, more...)
		for _, one := range []struct {
			event, attempt, who string
			may                 bool
		}{
			{"schedule", "1", "Bo", true}, // GitHub names whoever changed the clock last
			{"schedule", "2", "Bo", false}, {"schedule", "2", "Ana", true},
			{"workflow_dispatch", "1", "Ana", true}, {"workflow_dispatch", "1", "Bo", false}, {"workflow_dispatch", "2", "Bo", false},
			{"workflow_dispatch", "1", "", false}, {"workflow_dispatch", "1", "github-actions[bot]", false}, {"workflow_dispatch", "1", "Cem", false},
			{"push", "1", "Ana", false},
		} {
			said, _, ok := c.run(append(base, "GITHUB_EVENT_NAME="+one.event, "GITHUB_RUN_ATTEMPT="+one.attempt, "GITHUB_TRIGGERING_ACTOR="+one.who), "look")
			if ok != one.may || strings.Contains(said, "commit=") != one.may {
				t.Errorf("%s, %+v: %v %s", script, one, ok, said)
			}
		}
		// The same for the night that it relies on.
		for night, counts := range map[string]bool{`"workflow_dispatch","triggering_actor":{"login":"Ana"}`: true, `"workflow_dispatch","triggering_actor":{"login":"Bo"}`: false, `"push","triggering_actor":{"login":"Ana"}`: false} {
			// The newest is green too, so without the night, a canary takes that one.
			said, _, ok := c.run(append(base, "GITHUB_EVENT_NAME=schedule", "NIGHT=none", `NIGHTS={"event":`+night+`,"head_sha":"`+c.second+`"}`), "look")
			if script == "beta.sh" && (!ok || strings.Contains(said, "commit=") != counts) {
				t.Errorf("a night by %s: %v %s", night, ok, said)
			}
		}
	}
}

func TestCanaryTouchesOnlyCanaries(t *testing.T) {
	c := newCanary(t)
	c.write("signed/Workngn-Canary-0.1.0-canary.812-apple.dmg", "apple")
	c.write("signed/Workngn-Canary-0.1.0-canary.812-intel.dmg", "intel")
	sums := func() string {
		out, err := exec.Command("bash", "-c", `cd "$1" && shasum -a 256 -- *.dmg | xargs`, "-", filepath.Join(c.folder, "signed")).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}()
	one := func(id int, tag, name string, draft, pre bool) string {
		return fmt.Sprintf(`{"id":%d,"tag_name":%q,"name":%q,"draft":%v,"prerelease":%v}`, id, tag, name, draft, pre)
	}
	// 801 to 811 are there, so the two oldest go. 801 is a draft. The others only look alike.
	releases := []string{
		one(1, "v0.1.0", "Workngn 0.1.0", false, false), one(2, "v0.1.0-rc.1", "Workngn Canary 0.1.0-canary.1", false, true),
		one(3, "canary-2", "Workngn Canary 0.1.0-canary.2", false, false), one(4, "canary-3", "Something else", false, true),
		one(5, "canary-4", "Workngn Canary 0.1.0-canary.5", false, true), one(6, "beta-0.1.0-1", "Workngn Beta 0.1.0-beta.1", false, true),
	}
	for n := 801; n <= 811; n++ {
		releases = append(releases, one(n, fmt.Sprint("canary-", n), fmt.Sprint("Workngn Canary 0.1.0-canary.", n), n == 801, true))
	}
	settings := func(more ...string) []string {
		return append([]string{"VERSION=0.1.0-canary.812", "COMMIT=" + c.second, "LAST=" + c.first, "SUMS=" + sums, "PUBLIC=false", "RELEASES=" + strings.Join(releases, ",")}, more...)
	}
	deleted := func(asked string) string {
		var all []string
		for line := range strings.Lines(asked) {
			if one, ok := strings.CutPrefix(strings.TrimSpace(line), "api --method DELETE repos/workngn/workngn/"); ok {
				all = append(all, one)
			}
		}
		return strings.Join(all, " ")
	}

	said, asked, ok := c.run(settings(), "release", "signed")
	if !ok || deleted(asked) != "releases/802 git/refs/tags/canary-802 releases/801" || strings.Contains(asked, "PATCH") {
		t.Fatalf("a hidden one: %s asked for %s", said, asked)
	}
	for _, want := range []string{`"draft": true`, `"prerelease": true`, `"make_latest": "false"`, `"tag_name": "canary-812"`, `"target_commitish": "` + c.second + `"`,
		`## What is new\n\n- Say \\*hi\\* to @` + "\u200b" + `everybody \\<b\\> $(id) \\[a\\](b)\n\nSomething`, "canary-812/Workngn-Canary-0.1.0-canary.812-intel.dmg", "It's unfinished", "It has its own data", "can't go back"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the draft has no %s: %s", want, asked)
		}
	}
	if left, _ := os.ReadFile(filepath.Join(c.folder, "made/commit")); string(left) != c.second {
		t.Errorf("it left %q for the next run", left)
	}
	if said, asked, ok = c.run(settings("PUBLIC=true"), "release", "signed"); !ok || !strings.Contains(asked, "--method PATCH repos/workngn/workngn/releases/99 --input -\n{\n  \"draft\": false,\n  \"prerelease\": true,\n  \"make_latest\": \"false\"") {
		t.Errorf("a public one: %s asked for %s", said, asked)
	}

	// What fails on the way takes back only itself.
	for _, broken := range []string{"DIGEST=sha256:other", "PRERELEASE=false"} {
		if said, asked, ok = c.run(settings("PUBLIC=true", broken), "release", "signed"); ok || deleted(asked) != "releases/99" {
			t.Errorf("%s: %s asked for %s", broken, said, asked)
		}
	}
	c.git("checkout", "-q", "-b", "side", c.first)
	side := c.commit("web/src/App.tsx", "Not on main")
	c.git("checkout", "-q", "-")
	for want, wrong := range map[string]string{
		"number 811 is there already": "VERSION=0.1.0-canary.811", "isn't the number of a canary": "VERSION=0.1.0", "the tag canary-812 is there": `TAGS={"ref":"refs/tags/canary-8123"},{"ref":"refs/tags/canary-812"}`,
		"isn't a commit of main": "COMMIT=" + side, "named other files": "SUMS=", "isn't the one that was signed": "SUMS=" + strings.Replace(sums, sums[:8], "00000000", 1),
	} {
		more := []string{wrong}
		if strings.HasSuffix(wrong, ".811") {
			more = append(more, "SUMS="+strings.ReplaceAll(sums, "812", "811"))
			for _, kind := range []string{"apple", "intel"} {
				c.write("signed/Workngn-Canary-0.1.0-canary.811-"+kind+".dmg", kind)
			}
		}
		if said, asked, ok = c.run(settings(more...), "release", "signed"); ok || !strings.Contains(said, want) || strings.Contains(asked, "--method") {
			t.Errorf("%s: %s asked for %s", wrong, said, asked)
		}
	}
}
