package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The script may touch only its own draft. A gh that only pretends writes down what it was asked.
func TestTestBuildTouchesOnlyItsOwnDraft(t *testing.T) {
	for _, program := range []string{"bash", "jq", "shasum"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip(err)
		}
	}
	script, _ := filepath.Abs("../.github/test-build.sh")
	// Only 1 is ours. The others are a draft of a version, a public release and two that only look alike.
	const there = `[{"id":1,"draft":true,"name":"Test build","tag_name":"test-build"},
		{"id":2,"draft":true,"name":"Workngn 0.1.0","tag_name":"v0.1.0"},
		{"id":3,"draft":false,"name":"Test build","tag_name":"test-build"},
		{"id":4,"draft":true,"name":"Test build","tag_name":"v0.2.0"},
		{"id":5,"draft":true,"name":"Test build of pull request 7","tag_name":"test-build"}]`
	run := func(file, digest string) (asked, sent string, ok bool) {
		folder := t.TempDir()
		for name, text := range map[string]string{
			"gh": `#!/bin/bash
echo "$*" >>"$FOLDER/asked"
case "$*" in
*DELETE*) ;;
*uploads*) echo "{\"digest\":\"$DIGEST\"}" ;;
*POST*) cat >"$FOLDER/sent"; echo '{"id":9,"draft":true}' ;;
*) echo "$THERE" ;;
esac
`,
			file: "built",
		} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		command := exec.Command("bash", script, filepath.Join(folder, file))
		command.Env = append(os.Environ(), "PATH="+folder+":"+os.Getenv("PATH"), "FOLDER="+folder, "THERE="+there, "DIGEST="+digest,
			"GITHUB_REPOSITORY=workngn/workngn", "GITHUB_SHA=0123456789", "GH_TOKEN=pretend", "GITHUB_ACTIONS=")
		out, err := command.CombinedOutput()
		t.Logf("%s", out)
		was, _ := os.ReadFile(filepath.Join(folder, "asked"))
		body, _ := os.ReadFile(filepath.Join(folder, "sent"))
		return string(was), string(body), err == nil
	}
	sum, _ := exec.Command("bash", "-c", "printf built | shasum -a 256 | cut -d ' ' -f 1").Output()
	right := "sha256:" + strings.TrimSpace(string(sum))

	asked, sent, ok := run("workngn-trial-mac.zip", right)
	if !ok || strings.Count(asked, "DELETE") != 1 || !strings.Contains(asked, "DELETE repos/workngn/workngn/releases/1\n") {
		t.Errorf("a new build asked for: %s", asked)
	}
	if !strings.Contains(sent, `"draft": true`) || !strings.Contains(sent, `"make_latest": "false"`) {
		t.Errorf("the draft is %s", sent)
	}
	// A broken upload takes back its own draft, and the build before stays.
	asked, _, ok = run("workngn-trial-mac.zip", "sha256:other")
	if ok || strings.Count(asked, "DELETE") != 1 || !strings.Contains(asked, "DELETE repos/workngn/workngn/releases/9\n") {
		t.Errorf("a broken upload asked for: %s", asked)
	}
	if asked, _, ok = run("other.zip", right); ok || asked != "" {
		t.Errorf("another file asked for: %s", asked)
	}
}
