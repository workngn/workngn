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

// Somebody hears of a red run by the clock, and nothing ever stops a pull request.
func TestLastRuns(t *testing.T) {
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(`#!/bin/bash
case "$*" in */nightly.yml/*) one=$NIGHTLY ;; */canary.yml/*) one=$CANARY ;; */beta.yml/*) one=$BETA ;; */stable.yml/*) one=$STABLE ;; */browsers.yml/*) one=$BROWSERS ;; esac
[ "$one" != down ] || { echo "no answer"; exit 1; }
echo "{\"workflow_runs\":[$one]}"
`), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(ended string, ago time.Duration) string {
		return fmt.Sprintf(`{"conclusion":%q,"updated_at":%q,"html_url":"https://example.com/%s"}`, ended, time.Now().Add(-ago).UTC().Format(time.RFC3339), ended)
	}
	good, late, bad := run("success", 30*time.Hour), run("success", 50*time.Hour), run("failure", time.Hour)
	for name, test := range map[string]struct{ nightly, canary, beta, browsers, stable, want string }{
		"all is well":               {good, good, late, good, late, ""},
		"the channels never ran":    {good, "", "", "", "", ""},
		"the night was red":         {bad, "", "", good, "", "The nightly check of main is not green"},
		"the clock stopped":         {late, late, "", good, "", "The nightly check of main hasn't run for two days"},
		"a canary was red":          {good, bad, "", good, "", "The last canary is not green"},
		"Safari was red":            {good, "", "", bad, "", "The nightly run in WebKit and Firefox is not green"},
		"only one clock stopped":    {good, "", "", late, "", "The nightly run in WebKit and Firefox hasn't run for two days"},
		"a stable version was red":  {good, "", good, good, bad, "The last look for a stable version is not green"},
		"GitHub says only one part": {"down", "down", bad, "down", "down", "The last beta is not green"},
	} {
		cmd := exec.Command("bash", "../.github/last-runs.sh")
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "GITHUB_REPOSITORY=workngn/workngn", "GH_TOKEN=x", "NIGHTLY="+test.nightly, "CANARY="+test.canary, "BETA="+test.beta, "BROWSERS="+test.browsers, "STABLE="+test.stable)
		out, err := cmd.CombinedOutput()
		said := string(out)
		if err != nil || strings.Count(said, "::warning ") != min(len(test.want), 1) || test.want != "" && !strings.Contains(said, "title="+test.want+"::") {
			t.Errorf("%s: %v %s", name, err, said)
		}
	}
}
