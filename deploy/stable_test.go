package deploy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newStable is a project in which beta 3 is ready to become 0.1.0. It gives the settings that say so.
func newStable(t *testing.T) (c *canary, beta string, base []string) {
	c = newCanary(t)
	c.script = "stable.sh"
	if err := os.Rename(filepath.Join(c.folder, "bin/gh"), filepath.Join(c.folder, "bin/other-gh")); err != nil {
		t.Fatal(err)
	}
	c.write("bin/gh", `#!/bin/bash
case "$*" in
*POST*/issues*) echo "$*" >>"$ASKED"; cat >>"$ASKED"; echo '{"html_url":"https://example.com/9"}' ;;
*/issues?*) echo "$*" >>"$ASKED"; [ "$ISSUES" != down ] || exit 1; echo "[$ISSUES]" ;;
*/labels/*) [ -z "$NO_LABEL" ] || { echo '{"message":"Not Found"}'; exit 1; }; echo '{"name":"blocks-release"}' ;;
*) exec "$(dirname "$0")/other-gh" "$@" ;;
esac
`)
	c.commit("deploy/notes.md", "It can't do this.")
	beta = c.commit("docs/releases/0.1.0.md", "The text")
	c.commit("web/src/App.tsx", "Newer than the beta")
	c.before(beta)
	base = []string{"GITHUB_EVENT_NAME=schedule", "WORD=on", "GREEN=" + beta, "NIGHT=" + beta, "LAST_ZIP=" + filepath.Join(c.folder, "last.zip"), "TAGS=" + tagOf("beta-0.1.0-3", beta), "RELEASES=" + betaOf(3, 8*24*time.Hour),
		"BETAS=" + c.left(5)}
	return c, beta, base
}

func tagOf(tag, commit string) string {
	return fmt.Sprintf(`{"ref":"refs/tags/%s","object":{"type":"commit","sha":"%s"}}`, tag, commit)
}

func betaOf(number int, age time.Duration) string {
	return fmt.Sprintf(`{"tag_name":"beta-0.1.0-%d","name":"Workngn Beta 0.1.0-beta.%d","draft":false,"prerelease":true,"published_at":%q}`, number, number, time.Now().Add(-age).UTC().Format(time.RFC3339))
}

func TestWhichStable(t *testing.T) {
	c, beta, base := newStable(t)
	want := func(name, answer string, settings ...string) {
		t.Helper()
		said, asked, ok := c.run(append(append([]string{}, base...), settings...), "look")
		if !ok || strings.HasPrefix(answer, "commit=") != strings.Contains(said, "commit=") || !strings.Contains(said, answer) || strings.Contains(asked, "--method") {
			t.Errorf("%s: %v %s", name, ok, said)
		}
	}
	issue := func(who, title, body, label string) string {
		return fmt.Sprintf(`ISSUES={"number":41,"user":{"login":%q},"title":%q,"body":%q,"labels":[{"name":%q}]}`, who, title, body, label)
	}
	const day, waits = 24 * time.Hour, "Workngn 0.1.0 is ready to be published"
	want("ready", "commit="+beta+"\nbeta=beta-0.1.0-3\nsince="+time.Now().Add(-8*day).UTC().Format("2006-01-02")+"\nversion=0.1.0\ntag=v0.1.0\n")
	for _, word := range []string{"", "off", "public", "true"} { // a public beta doesn't turn it on
		want("the switch is "+word, "no stable version is prepared", "WORD="+word)
	}
	want("no beta", "no beta is out", "RELEASES=")
	want("only a hidden beta", "no beta is out", "RELEASES="+strings.Replace(betaOf(3, 8*day), `"draft":false`, `"draft":true`, 1))
	want("six days", "isn't seven days yet", "RELEASES="+betaOf(3, 7*day-time.Hour))
	// A newer one begins the seven days again, also while it's hidden or after it was taken back.
	want("a newer beta", "beta-0.1.0-4 is out since", "RELEASES="+betaOf(3, 15*day)+","+betaOf(4, day), "TAGS="+tagOf("beta-0.1.0-4", beta))
	want("a newer beta that isn't out", "isn't the last beta that was made", "TAGS="+tagOf("beta-0.1.0-3", c.first))
	want("a beta that no run on main made", "isn't the last beta that was made", "BETAS="+ofATag(5))
	want("no night", "the nightly check hasn't passed", "NIGHT="+c.first)
	want("not green", "isn't green", "GREEN=")
	want("a fault", "blocks-release: #41", issue("Ana", "It loses a message", "", "blocks-release"))
	want("another issue", "commit="+beta, issue("Ana", "A wish", "", "later"))
	want("no label", "there is no label blocks-release", "NO_LABEL=yes")
	want("all that is missing", "isn't green", "GREEN=", "NIGHT=")
	want("all that is missing", "the nightly check hasn't passed", "GREEN=", "NIGHT=")
	want("published", "0.1.0 is there already", "TAGS="+tagOf("beta-0.1.0-3", beta)+","+tagOf("v0.1.0", beta))
	want("it waits", "waits for a person already", issue("github-actions[bot]", waits, "from "+beta, ""))
	want("an older one waits", "is from an older beta", issue("github-actions[bot]", waits, "from "+c.first, ""))
	want("a stranger's issue", "commit="+beta, issue("Cem", waits, "from "+beta, ""))
	if said, _, ok := c.run(append(base, "ISSUES=down"), "look"); ok || strings.Contains(said, "commit=") {
		t.Errorf("without an answer from GitHub: %s", said)
	}
	for who, may := range map[string]bool{"Ana": true, "Bo": false} {
		if said, _, ok := c.run(append(base, "GITHUB_EVENT_NAME=workflow_dispatch", "GITHUB_TRIGGERING_ACTOR="+who), "look"); ok != may {
			t.Errorf("%s: %v %s", who, ok, said)
		}
	}

	// What the beta itself lacks. Only a newer beta can bring it.
	c.git("checkout", "-q", "-b", "lacks", c.second)
	lacks := c.commit("deploy/notes.md", "It can't do that. <!-- only in a trial -->")
	c.before(lacks)
	for _, missing := range []string{"made without docs/releases/0.1.0.md", "only in a trial"} {
		want("a beta that lacks something", missing, "GREEN="+lacks, "NIGHT="+lacks, "TAGS="+tagOf("beta-0.1.0-3", lacks))
	}
}

func TestStableDraft(t *testing.T) {
	c, beta, _ := newStable(t)
	s := newReleaseSteps(t)
	apps := filepath.Join(s.folder, "apps")
	for _, kind := range []string{"apple", "intel"} {
		s.write("apps/Workngn-0.1.0-"+kind+".dmg", "signed")
	}
	for _, processor := range []string{"amd64", "arm64"} {
		s.write("apps/workngn-runner-0.1.0-macos-"+processor+".tar.gz", "signed")
	}
	sums, err := exec.Command("bash", "-c", `cd "$1" && shasum -a 256 -- Workngn-0.1.0-{apple,intel}.dmg workngn-runner-*.tar.gz | xargs`, "-", apps).Output()
	if err != nil {
		t.Fatal(err)
	}
	if said, _, ok := s.run([]string{"SIGN_MAC=on", "SUMS=" + strings.TrimSpace(string(sums))}, "together", "v0.1.0", s.files, apps); !ok {
		t.Fatal(said)
	}
	settings := func(more ...string) []string {
		return append([]string{"VERSION=0.1.0", "COMMIT=" + beta, "BETA=beta-0.1.0-3", "SINCE=2027-01-01", "GITHUB_RUN_ID=77", "RELEASES=" + betaOf(3, 200*time.Hour)}, more...)
	}
	all, err := os.ReadDir(s.files)
	if err != nil || len(all) == 0 {
		t.Fatal("there are no files: ", err)
	}
	// Even the word for a public beta changes nothing here.
	said, asked, ok := c.run(settings("PUBLIC=true", "WORD=public"), "draft", s.files)
	if !ok || strings.Contains(asked, "PATCH") || strings.Contains(asked, "DELETE") || strings.Count(asked, "POST") != len(all)+1 || strings.Count(asked, "uploads.github.com") != len(all) {
		t.Fatalf("%s asked for %s", said, asked)
	}
	for _, want := range []string{`"draft": true`, `"prerelease": false`, `"tag_name": "v0.1.0"`, `"target_commitish": "` + beta + `"`, `"name": "Workngn 0.1.0"`, "## Get it", "## What isn't signed", "## How it was checked", "beta-0.1.0-3), out since 2027-01-01"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the draft has no %s: %s", want, asked)
		}
	}
	for _, never := range []string{"Internal.", "The app for the Mac:** macOS blocks", "-unsigned", "make_latest"} {
		if strings.Contains(asked, never) {
			t.Errorf("the draft has %s", never)
		}
	}
	if said, asked, ok = c.run(settings("DIGEST=sha256:other"), "draft", s.files); ok || strings.Count(asked, "DELETE") != 1 || !strings.Contains(asked, "DELETE repos/workngn/workngn/releases/99\n") {
		t.Errorf("a file that didn't arrive: %s asked for %s", said, asked)
	}
	for wrong, want := range map[string]string{
		`RELEASES={"tag_name":"v0.1.0","draft":true}`: "already has a release or a draft", "TAGS=" + tagOf("v0.1.0", beta): "the tag v0.1.0 is there already", "VERSION=0.1.0-beta.3": "isn't the number of a stable version",
		"VERSION=0.2.0": "isn't a beta of 0.2.0", "COMMIT=" + strings.Repeat("a", 40): "isn't a commit of main", "SINCE=$(id)": "isn't a day",
	} {
		if said, asked, ok = c.run(settings(wrong), "draft", s.files); ok || !strings.Contains(said, want) || strings.Contains(asked, "--method") {
			t.Errorf("%s: %s asked for %s", wrong, said, asked)
		}
	}
	os.Remove(filepath.Join(s.files, "Workngn-0.1.0-apple.dmg"))
	if said, asked, ok = c.run(settings(), "draft", s.files); ok || strings.Contains(asked, "--method") {
		t.Errorf("without an app: %s asked for %s", said, asked)
	}

	said, asked, ok = c.run(settings(), "issue")
	if !ok || strings.Count(asked, "--method") != 1 || !strings.Contains(asked, "--method POST repos/workngn/workngn/issues --input -") {
		t.Fatalf("%s asked for %s", said, asked)
	}
	for _, want := range []string{"Workngn 0.1.0 is ready to be published", beta, "Nothing is public until an admin", "actions/runs/77", "## What was checked"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the issue has no %s: %s", want, asked)
		}
	}
}
