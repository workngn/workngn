package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPostgresNews(t *testing.T) {
	folder := t.TempDir()
	write := func(name, text string, mode os.FileMode) {
		t.Helper()
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	script, err := os.ReadFile("../.github/postgres-news.sh")
	if err != nil {
		t.Fatal(err)
	}
	write(".github/postgres-news.sh", string(script), 0o755)
	write("bin/curl", "#!/bin/bash\n[ -n \"$PAGE\" ] || exit 22\necho \"$PAGE\"\n", 0o755)
	page := func(versions ...string) string {
		text := "<html>"
		for _, version := range versions {
			text += `<a href="v` + version + `/">v` + version + "/</a>\n"
		}
		return text
	}
	for name, c := range map[string]struct{ ours, page, want string }{
		"the newest":      {"19.0", page("18.7", "19.0", "19beta1", "19rc2", "20.1"), "::notice title=Postgres has no newer repair::"},
		"a newer one":     {"19.0", page("19.0", "19.1", "20.3"), "::warning title=Postgres 19.1 is out::"},
		"ten after nine":  {"19.8", page("19.10", "19.8", "19.9"), "::warning title=Postgres 19.10 is out::"},
		"no answer":       {"19.0", "", "didn't answer"},
		"another page":    {"19.0", "<html>We have moved", "looks different"},
		"without ours":    {"19.2", page("19.0", "19.1"), "looks different"},
		"no version here": {"", page("19.0"), "names no version"},
	} {
		write("scripts/postgres.sh", "version="+c.ours+"\n", 0o644)
		cmd := exec.Command("bash", filepath.Join(folder, ".github/postgres-news.sh"))
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(folder, "bin")+":"+os.Getenv("PATH"), "PAGE="+c.page, "GITHUB_STEP_SUMMARY=")
		out, err := cmd.CombinedOutput()
		if said := string(out); err != nil || !strings.Contains(said, c.want) || strings.Count(said, "::warning")+strings.Count(said, "::notice") != 1 {
			t.Errorf("%s: %v %s", name, err, said)
		}
	}
	// The real script still names its version in the form that this one reads.
	if real, _ := os.ReadFile("../scripts/postgres.sh"); !regexp.MustCompile(`(?m)^version=\d+\.\d+$`).Match(real) {
		t.Error("scripts/postgres.sh names its version in another way")
	}
}
