package deploy

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// People keep what they had: a new build puts the one before aside, a damaged one changes nothing, and a pull
// request gets a folder of its own. GitHub and the programs in the builds only pretend.
func TestTrialUpdate(t *testing.T) {
	if _, err := exec.LookPath("ditto"); err != nil {
		t.Skip("only a Mac can run this")
	}
	place, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(text string, path ...string) {
		t.Helper()
		file := filepath.Join(append([]string{place}, path...)...)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o755); err != nil { //nolint:gosec // programs
			t.Fatal(err)
		}
	}
	read := func(path ...string) string {
		text, _ := os.ReadFile(filepath.Join(append([]string{place}, path...)...))
		return string(text)
	}
	common, err := os.ReadFile("trial/common.sh")
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("trial/update.sh")
	if err != nil {
		t.Fatal(err)
	}
	before, after := strings.Repeat("a", 40), strings.Repeat("b", 40)
	folder := func(commit string, path ...string) {
		in := func(name ...string) []string { return append(append([]string{}, path...), name...) }
		write(strings.Replace(string(common), "build=BUILD", "build="+commit, 1), in("program", "common.sh")...)
		write(commit, in("program", "server")...)
		write("app", in("Workngn.app", "app")...)
		if commit == after {
			write("app", in("Workngn Pull Request 7.app", "app")...)
		}
		write("#!/bin/bash\necho started "+commit, in("Start Workngn.command")...)
		write("#!/bin/bash\n", in("Stop Workngn.command")...)
		write(string(script), in("Update Workngn Trial.command")...)
		write(commit, in("First Runs", "first-runs")...)
	}
	folder(before, "at", "Workngn Trial")
	folder(after, "new", "Workngn Trial")
	zip := filepath.Join(place, "build.zip")
	if out, err := exec.Command("ditto", "-c", "-k", "--keepParent", filepath.Join(place, "new", "Workngn Trial"), zip).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	write("#!/bin/bash\n[ -e \"${@: -1}\" ]\n", "bin", "codesign")
	write(`#!/bin/bash
case "$*" in
*assets/7*) cat "$ZIP" ;;
*compare*) echo "A change" ;;
*) printf '2026-01-01T00:00:00Z\t%s\t6\tsha256:old\n' "$COMMIT"
	printf '2026-01-02T00:00:00Z\t%s\t7\tsha256:%s\n' "$COMMIT" "${DIGEST:-$(shasum -a 256 "$ZIP" | cut -d ' ' -f 1)}" ;;
esac
`, "bin", "gh")
	update := func(typed string, more ...string) (string, error) {
		command := exec.Command(filepath.Join(place, "at", "Workngn Trial", "Update Workngn Trial.command"))
		command.Stdin = strings.NewReader(typed + "\n")
		command.Env = append(append(os.Environ(), "PATH="+filepath.Join(place, "bin")+":"+os.Getenv("PATH"), "HOME="+place, "ZIP="+zip, "COMMIT="+after), more...)
		out, err := command.CombinedOutput()
		return string(out), err
	}

	if out, err := update("", "DIGEST=other"); err == nil || !strings.Contains(out, "damaged") || read("at", "Workngn Trial", "program", "server") != before {
		t.Errorf("a damaged file: %v, %s", err, out)
	}
	// Its app has to be the one of the pull request. The usual one would open what people have in their own.
	if out, err := update("8"); err == nil || !strings.Contains(out, "it's the usual one") || read("at", "Workngn Trial of 8", "program", "server") != "" {
		t.Errorf("a pull request with the usual app: %v, %s", err, out)
	}
	if out, err := update("7"); err != nil || read("at", "Workngn Trial of 7", "Workngn Pull Request 7.app", "app") != "app" || read("at", "Workngn Trial of 7", "program", "name") != "Workngn Trial of 7\n" ||
		read("at", "Workngn Trial", "program", "server") != before {
		t.Errorf("a pull request: %v, %s", err, out)
	}
	if out, err := update(""); err != nil || !strings.Contains(out, "started "+after) || !strings.Contains(out, "- A change") {
		t.Errorf("an update: %v, %s", err, out)
	}
	if read("at", "Workngn Trial", "program", "server") != after || read("at", "Workngn Trial", "First Runs", "first-runs") != after {
		t.Error("the new server or the new first runs aren't there")
	}
	earlier, _ := filepath.Glob(filepath.Join(place, "at", "Workngn Trial", "Earlier versions", "*", "program", "server"))
	if len(earlier) != 1 {
		t.Fatalf("versions from before: %v", earlier)
	}
	if was, _ := os.ReadFile(earlier[0]); string(was) != before {
		t.Errorf("the version from before is %s", was)
	}
}

// The start files of the first real runs find Claude Code and hand it to the program, which checks the rest and asks for
// the yes and the key. Without Claude Code, they say so and start nothing. Here all programs only pretend.
func TestFirstRunsStartFiles(t *testing.T) {
	if _, err := os.Stat("/bin/zsh"); err != nil || runtime.GOOS != "darwin" {
		t.Skip("only a Mac can run this")
	}
	place := t.TempDir()
	program := func(text string, path ...string) {
		t.Helper()
		file := filepath.Join(append([]string{place}, path...)...)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte("#!/bin/bash\n"+text+"\n"), 0o755)); err != nil { //nolint:gosec // programs
			t.Fatal(err)
		}
	}
	program(`echo "started: $*"`, "runs", "first-runs")
	start := func(name string) string {
		t.Helper()
		script, err := os.ReadFile("trial/first-runs/" + name + ".sh")
		if err != nil {
			t.Fatal(err)
		}
		// This Mac may have the real programs, so only the made-up ones may be found.
		text := strings.Replace(string(script), ":/opt/homebrew/bin:/usr/local/bin", "", 1)
		text = strings.Replace(text, `PATH="$PATH:`, `PATH="`+filepath.Join(place, "bin")+`:/usr/bin:/bin:`, 1)
		file := filepath.Join(place, "runs", name+".command")
		if err := os.WriteFile(file, []byte(text), 0o755); err != nil { //nolint:gosec // a program
			t.Fatal(err)
		}
		command := exec.Command(file)
		command.Env = []string{"HOME=" + place}
		out, err := command.CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v, %s", name, err, out)
		}
		return string(out)
	}
	says := func(name, words string, starts bool) {
		t.Helper()
		if out := start(name); !strings.Contains(out, words) || strings.Contains(out, "started: ") != starts || !strings.Contains(out, "close this window") {
			t.Errorf("%s: %s", name, out)
		}
	}
	says("ten", "Claude Code wasn't found", false)
	says("five", "Claude Code wasn't found", false)
	program("", ".local", "bin", "claude")
	claude := filepath.Join(place, ".local", "bin", "claude")
	says("ten", "started: "+claude+"\n", true)
	says("five", "started: beside "+claude+"\n", true)
	says("five", "come second", true)
}
