package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const everyJob = "go generated web browser builds image app"

// affected says which jobs on GitHub a change of these files starts.
func affected(t *testing.T, files ...string) string {
	t.Helper()
	command := exec.Command("bash", "../.github/affected.sh")
	command.Stdin = strings.NewReader(strings.Join(files, "\n") + "\n")
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var jobs []string
	for line := range strings.Lines(string(out)) {
		if job, ok := strings.CutSuffix(strings.TrimSpace(line), "=true"); ok {
			jobs = append(jobs, job)
		}
	}
	return strings.Join(jobs, " ")
}

// Every folder of the project is named here, so whoever adds one has to say what it can break.
func TestEachFolderStartsItsChecks(t *testing.T) {
	want := map[string]string{ // a file in the folder that stands for the others, and its jobs
		".github/workflows/check.yml": everyJob,
		"api/openapi.yaml":            everyJob,
		"cmd/server/main.go":          "go browser builds image",
		"deploy/notes.md":             "go",
		"desktop/src/main.rs":         "app",
		"docs/roadmap.md":             "",
		"internal/tickets/tickets.go": "go browser builds image",
		"scripts/db.sh":               everyJob,
		"web/src/App.tsx":             "web browser builds image",
	}
	folders := map[string]bool{}
	for file, jobs := range want {
		folder, _, _ := strings.Cut(file, "/")
		folders[folder] = true
		if got := affected(t, file); got != jobs {
			t.Errorf("%s starts %q, not %q", file, got, jobs)
		}
	}
	out, err := exec.Command("git", "-C", "..", "ls-files").Output()
	if err != nil {
		t.Skip("this isn't a copy from Git: ", err)
	}
	for file := range strings.Lines(string(out)) {
		if folder, _, inside := strings.Cut(file, "/"); inside && !folders[folder] {
			t.Errorf("nobody has said what a change in %s/ can break. Add it above and in .github/affected.sh", folder)
			folders[folder] = true
		}
	}

	for file, jobs := range map[string]string{
		"README.md":                           "",
		"LICENSE":                             "image app",
		"Dockerfile":                          everyJob,
		"compose.yaml":                        everyJob,
		"go.mod":                              everyJob,
		"web/package.json":                    everyJob,
		"new-folder/a":                        everyJob,
		"deploy/workngn.sh":                   "go image",
		"internal/tickets/x_test.go":          "go",
		"internal/runner/key_test.go":         "go",
		"web/src/App.test.ts":                 "web",
		"web/src/design/Button.tsx":           "web browser builds image",
		"web/e2e/files.spec.ts":               "web browser",
		"desktop/test/pretend/main.go":        "go app",
		"cmd/licenses/main.go":                "go generated web builds image app",
		"cmd/licenses/postgres.txt":           "go",
		"scripts/postgres.sh":                 "go",
		"SECURITY.md\nweb/pictures/readme.ts": "web",
	} {
		if got := affected(t, file); got != jobs {
			t.Errorf("%s starts %q, not %q", file, got, jobs)
		}
	}
}

// What a program is made of must start its build.
func TestNoBuildIsLeftOut(t *testing.T) {
	needs := func(file string, jobs ...string) {
		t.Helper()
		got := strings.Fields(affected(t, file))
		for _, job := range jobs {
			if !slices.Contains(got, job) {
				t.Errorf("a change of %s doesn't start the job %q", file, job)
			}
		}
	}
	for program, jobs := range map[string][]string{
		"./cmd/server": {"builds", "image"},
		"./cmd/runner": {"builds", "app"},
	} {
		// For each system, because some folders are only for one.
		for _, system := range []string{"linux", "darwin"} {
			// "-e", because the page may not be built here.
			command := exec.Command("go", "list", "-e", "-deps", "-tags", "page", program)
			command.Dir = ".."
			command.Env = append(os.Environ(), "GOOS="+system, "CGO_ENABLED=0")
			out, err := command.Output()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), "workbench/internal/api\n") {
				t.Fatalf("%s is made of: %s", program, out)
			}
			for folder := range strings.Lines(string(out)) {
				if folder, ours := strings.CutPrefix(strings.TrimSpace(folder), "workbench/"); ours {
					needs(folder+"/a.go", jobs...)
				}
			}
		}
	}

	read := func(name string) string {
		content, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	copied := regexp.MustCompile(`(?m)^COPY ([^-].*) \S+$`).FindAllStringSubmatch(read("Dockerfile"), -1)
	if len(copied) < 5 {
		t.Fatalf("the Dockerfile copies only %v", copied)
	}
	for _, line := range copied {
		for _, name := range strings.Fields(line[1]) {
			name = strings.ReplaceAll(name, "*", "a")
			if info, err := os.Stat(filepath.Join("..", name)); err == nil && info.IsDir() {
				name += "/a.go"
			}
			if name == "web/a.go" {
				name = "web/index.html" // a Go file there is something else than the page
			}
			needs(name, "image")
		}
	}

	design := regexp.MustCompile(`(?s)\(design, &\[(.*?)\]`).FindStringSubmatch(read("desktop/build.rs"))
	if design == nil {
		t.Fatal("desktop/build.rs takes nothing from web/src/design any more")
	}
	for _, name := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(design[1], -1) {
		needs("web/src/design/"+name[1], "app")
	}
}

// The files that main checks after a merge, with a gh that knows which files a pull request has checked.
func TestMainChecksWhatNobodyHas(t *testing.T) {
	folder := t.TempDir()
	run := func(env []string, name string, args ...string) string {
		t.Helper()
		command := exec.Command(name, args...)
		command.Dir = folder
		command.Env = append(os.Environ(), env...)
		var problems strings.Builder
		command.Stderr = &problems
		out, err := command.Output()
		if err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, problems.String())
		}
		return strings.TrimSpace(string(out))
	}
	git := func(args ...string) string {
		return run(nil, "git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
	}
	write := func(name, content string) {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("bin/gh", `#!/bin/bash
case "$2" in
*name=checked-*) for tree in $CHECKED; do [ "$tree" != "${2##*checked-}" ] || { echo 1; exit; }; done; echo 0 ;;
esac
`)
	write(".gitignore", "bin\n")
	script, err := filepath.Abs("../.github/changed.sh")
	if err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	commit := func(name string) string {
		write(name, name)
		git("add", "-A")
		git("commit", "-q", "-m", name)
		return git("rev-parse", "HEAD")
	}
	changed := func(event string, checked ...string) string {
		var trees []string
		for _, one := range checked {
			trees = append(trees, git("rev-parse", one+"^{tree}"))
		}
		return strings.ReplaceAll(run([]string{
			"PATH=" + filepath.Join(folder, "bin") + ":" + os.Getenv("PATH"), "GITHUB_REPOSITORY=a/b",
			"GITHUB_EVENT_NAME=" + event, "GITHUB_STEP_SUMMARY=", "CHECKED=" + strings.Join(trees, " "),
		}, "bash", script), "\n", " ")
	}

	one := commit("one")
	if got := changed("push"); got != "everything" {
		t.Errorf("the first commit checks %q", got)
	}
	commit("two")
	for _, c := range []struct{ why, got, want string }{
		{"a pull request checks what it changes", changed("pull_request", "HEAD"), "two"},
		{"at night, everything", changed("schedule", "HEAD"), "everything"},
		{"by hand, everything", changed("workflow_dispatch", "HEAD"), "everything"},
		{"main checks its newest commit", changed("push"), "two"},
		{"a pull request has checked other files", changed("push", one), "two"},
		{"a pull request has checked these files", changed("push", one, "HEAD"), ""},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, not %q", c.why, c.got, c.want)
		}
	}
	git("rm", "-q", "one")
	git("commit", "-q", "-m", "without one")
	if got := changed("push"); got != "one" {
		t.Errorf("a file that is gone: %q", got)
	}
	commit(".github/five")
	if got := changed("push", "HEAD"); got != ".github/five" {
		t.Errorf("a change to the checks themselves: %q", got)
	}
}
