package deploy

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const everyJob = "go generated web browser builds image app"

// affected says which jobs on GitHub a change of these files starts on main.
func affected(t *testing.T, files ...string) string {
	t.Helper()
	return affectedIn(t, "push", files...)
}

func affectedIn(t *testing.T, event string, files ...string) string {
	t.Helper()
	command := exec.Command("bash", "../.github/affected.sh")
	command.Env = append(os.Environ(), "GITHUB_EVENT_NAME="+event)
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
		"cmd/server/main.go":          "go web browser builds image",
		"deploy/notes.md":             "go",
		"desktop/src/main.rs":         "go web app",
		"docs/roadmap.md":             "",
		"internal/tickets/tickets.go": "go web browser builds image",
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
		"CONTRIBUTING.md":                     "go",
		"docs/guides/mac-app.md":              "web",
		"docs/guides/install.md":              "go web",
		"docs/guides/settings.md":             "go web",
		"docs/guides/backup.md":               "go web",
		"docs/guides/export.md":               "go web",
		"docs/own-server.md":                  "go",
		"docs/architecture.md":                "web",
		"docs/features.md":                    "web",
		"docs/settings.md":                    "go",
		"LICENSE":                             "image app",
		"Dockerfile":                          everyJob,
		"compose.yaml":                        everyJob,
		"go.mod":                              everyJob,
		"web/package.json":                    everyJob,
		"new-folder/a":                        everyJob,
		".github/affected.sh":                 "go",
		".github/release.sh":                  "go",
		".github/workflows/release.yml":       "go",
		".github/choose.mjs":                  everyJob,
		".github/changed.sh":                  everyJob,
		"deploy/workngn.sh":                   "go image",
		"internal/tickets/x_test.go":          "go",
		"internal/runner/key_test.go":         "go",
		"web/src/App.test.ts":                 "web",
		"web/src/design/Button.tsx":           "web browser builds image",
		"web/e2e/files.spec.ts":               "web browser",
		"desktop/test/pretend/main.go":        "go app",
		"desktop/pages/own.js":                "web app",
		"desktop/src/setup.rs":                "go web app",
		"web/src/mergeExamples.json":          "go web",
		"web/src/readiness.ts":                "go web browser builds image",
		"cmd/licenses/main.go":                "go generated web builds image app",
		"cmd/licenses/postgres.txt":           "go app",
		"scripts/postgres.sh":                 "go app",
		"SECURITY.md\nweb/pictures/readme.ts": "web",
	} {
		if got := affected(t, file); got != jobs {
			t.Errorf("%s starts %q, not %q", file, got, jobs)
		}
	}
}

// Tests of the page and of Go also compare other files with the product: the guides, the names in the desktop app, scripts.
// Whoever changes such a file must start the test in the same pull request. Otherwise only the next one fails.
func TestAFileStartsTheTestsThatReadIt(t *testing.T) {
	out, err := exec.Command("git", "-C", "..", "ls-files").Output()
	if err != nil {
		t.Skip("this isn't a copy from Git: ", err)
	}
	all := strings.Fields(string(out))
	isTest := regexp.MustCompile(`_test\.go$|\.test\.tsx?$`)
	named := regexp.MustCompile(`"((?:\.\./)+[\w.*/-]+)"`)
	read := map[[2]string]string{} // a file and the job that it needs, with the test that reads it
	for _, test := range all {
		job, from := "go", filepath.Dir(test)
		if strings.HasPrefix(test, "web/src/") {
			job, from = "web", "web" // the page's tests run there
		}
		if !isTest.MatchString(test) {
			continue
		}
		text, err := os.ReadFile(filepath.Join("..", test))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range named.FindAllStringSubmatch(string(text), -1) {
			path := filepath.Join(from, name[1])
			if path == ".github" {
				continue // only the start of a longer name
			}
			// A folder with a slash at its end gets a name added. The names stand elsewhere in the test, with or without their ending.
			start := strings.HasSuffix(name[1], "/")
			folders := map[string]bool{}
			for _, file := range all {
				fits, _ := filepath.Match(path, file)
				rest, inside := strings.CutPrefix(file, path+"/")
				if start {
					inside = inside && (strings.Contains(string(text), `"`+rest+`"`) || strings.Contains(string(text), `"`+strings.TrimSuffix(rest, filepath.Ext(rest))+`"`))
				} else {
					inside = inside && !folders[filepath.Dir(file)] // one of each folder is enough
				}
				if (fits || inside) && !isTest.MatchString(file) {
					folders[filepath.Dir(file)] = true
					read[[2]string{file, job}] = test
				}
			}
		}
	}
	if read[[2]string{"docs/settings.md", "go"}] == "" || read[[2]string{"docs/architecture.md", "web"}] == "" {
		t.Fatal("this test doesn't find what the others read any more")
	}
	for one, test := range read {
		file, job := one[0], one[1]
		if jobs := affectedIn(t, "pull_request", file); !slices.Contains(strings.Fields(jobs), job) {
			t.Errorf("%s reads %s, and a change of it starts only %q", test, file, jobs)
		}
		if job != "go" || !strings.HasPrefix(file, "docs/") && !strings.HasPrefix(file, "web/") && !strings.HasPrefix(file, "desktop/") {
			continue
		}
		if got := choice(t, "pull_request", "main", file); got["everything"] != "true" && !slices.Contains(strings.Fields(got["go_packages"]), "./"+filepath.Dir(test)) {
			t.Errorf("%s reads %s, and a change of it doesn't run that package. Add it to readers in .github/choose.mjs", test, file)
		}
	}
}

// TestReleaseRights looks at every workflow. So a pull request that changes only one of them must start it, also a new one.
func TestEveryWorkflowStartsTheTestOfItsRights(t *testing.T) {
	all, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	for _, name := range append(all, "../.github/workflows/new.yml") {
		if jobs := affectedIn(t, "pull_request", strings.TrimPrefix(name, "../")); !slices.Contains(strings.Fields(jobs), "go") {
			t.Errorf("%s starts only %q", name, jobs)
		}
	}
}

// GitHub gives us few Macs. A pull request builds the app only if the app itself changes, and main also for
// what it has inside, except the server and its page, which almost every change touches.
func TestPullRequestsSpareTheMacs(t *testing.T) {
	const withoutApp = "go generated web browser builds image"
	for files, jobs := range map[string]string{
		"desktop/src/main.rs":                          "go web app",
		"desktop/src/windows.rs":                       "go web app windows",
		"desktop/installer.sh":                         "go mac",
		"desktop/eject.sh":                             "go mac",
		"internal/runner/keychain/keychain_test.go":    "go mac",
		".github/workflows/desktop-mac.yml":            "go mac",
		".github/workflows/desktop-linux.yml":          "go app",
		"desktop/sign.sh\ndesktop/src/main.rs":         "go web app mac",
		"desktop/tauri.windows.conf.json":              "go app windows",
		"desktop/test/install.ps1":                     "go app windows",
		"desktop/test/attack.mjs":                      "go",
		"desktop/test/clicks.js":                       "go",
		"desktop/test/packed-server.sh":                "go app",
		".github/workflows/desktop-windows.yml":        "go windows",
		"internal/runner/work.go":                      "go web browser builds image",
		"internal/api/api.gen.go":                      "go generated web browser builds image",
		"web/src/design/parts.css":                     "web browser builds image",
		"LICENSE":                                      "image",
		"go.sum":                                       withoutApp,
		".github/actions/tools/action.yml":             everyJob,
		"scripts/db.sh":                                withoutApp,
		"Makefile":                                     withoutApp,
		".github/workflows/check.yml":                  withoutApp,
		"new-folder/a":                                 withoutApp,
		"scripts/db.sh\ndesktop/src/main.rs":           everyJob,
		"internal/tickets/tickets.go\nweb/src/App.tsx": "go web browser builds image",
	} {
		if got := affectedIn(t, "pull_request", files); got != jobs {
			t.Errorf("in a pull request, %q starts %q, not %q", files, got, jobs)
		}
	}
	// After the merge, main builds the app that the pull request left out, and nothing twice.
	for files, jobs := range map[string]string{
		"checked\nscripts/db.sh":               "app",
		"checked\ndesktop/src/main.rs":         "",
		"checked\ndesktop/src/windows.rs":      "",
		"checked\ndesktop/installer.sh":        "",
		"checked\ndesktop/test/attack.mjs":     "app",
		"checked\ngo.mod\ndesktop/sign.sh":     "app",
		"checked\ninternal/runner/work.go":     "app",
		"checked\ngo.mod\ndesktop/src/main.rs": "",
		"checked\ndocs/roadmap.md":             "",
	} {
		if got := affected(t, files); got != jobs {
			t.Errorf("on main, %q starts %q, not %q", files, got, jobs)
		}
	}
	if got := affectedIn(t, "schedule", "everything"); got != everyJob {
		t.Errorf("a night starts only %q", got)
	}
}

// A change of these is built only on a Mac, so nothing that builds for another system may use them.
func TestOnlyTheMacUsesItsScripts(t *testing.T) {
	names := regexp.MustCompile(`desktop/([\w-]+\.sh)`)
	text, err := os.ReadFile("../.github/affected.sh")
	if err != nil {
		t.Fatal(err)
	}
	var ours []string
	for line := range strings.Lines(string(text)) {
		if strings.Contains(line, "mac=true") {
			for _, name := range names.FindAllStringSubmatch(line, -1) {
				ours = append(ours, name[1])
			}
		}
	}
	if len(ours) < 5 {
		t.Fatal(ours)
	}
	for _, file := range []string{"../.github/workflows/desktop-linux.yml", "../.github/workflows/desktop-windows.yml", "../desktop/tauri.linux.conf.json", "../desktop/tauri.windows.conf.json"} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range ours {
			if strings.Contains(string(text), "/"+name) {
				t.Errorf("%s uses %s", file, name)
			}
		}
	}
}

// Each change of the app is built for Windows too, once, and "All checks" waits for it. The workflow must not begin by itself.
func TestWindowsIsBuiltOnce(t *testing.T) {
	read := func(name string) string {
		text, err := os.ReadFile("../.github/workflows/" + name + ".yml")
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	if !strings.Contains(read("check"), "    if: needs.affected.outputs.app == 'true' || needs.affected.outputs.windows == 'true'\n    uses: ./.github/workflows/desktop-windows.yml\n") {
		t.Error("check.yml doesn't build the app for Windows")
	}
	starts, _, _ := strings.Cut(read("desktop-windows"), "\njobs:\n")
	if found := regexp.MustCompile(`(?m)^  (pull_request|pull_request_target|push|schedule):`).FindString(starts); found != "" {
		t.Errorf("desktop-windows.yml begins by itself with %q, beside the one that check.yml starts", found)
	}
}

// Nobody gets Workngn Beta or Workngn Canary for Windows yet, because it isn't signed. So both workflows only build it: no other
// job waits for it or takes its file, and a fault there stops nothing.
func TestWindowsIsOnlyBuiltForAChannel(t *testing.T) {
	for _, name := range []string{"canary", "beta"} {
		text, err := os.ReadFile("../.github/workflows/" + name + ".yml")
		if err != nil {
			t.Fatal(err)
		}
		all := string(text)
		_, job, _ := strings.Cut(all, "\n  windows:\n")
		job, _, _ = strings.Cut(job, "\n\n")
		for _, want := range []string{"    permissions:\n      contents: read\n    uses: ./.github/workflows/desktop-windows.yml\n", "      commit: ${{ needs.number.outputs.commit }}\n", "      may-fail: true"} {
			if !strings.Contains(job, want) {
				t.Errorf("%s.yml doesn't build the app for Windows with %q", name, want)
			}
		}
		if found := regexp.MustCompile(`needs:.*windows|needs\.windows`).FindString(all); found != "" {
			t.Errorf("in %s.yml, a job waits for Windows: %s", name, found)
		}
		downloads := strings.Split(all, "uses: actions/download-artifact@")[1:]
		if len(downloads) == 0 {
			t.Fatalf("%s.yml takes no files at all", name)
		}
		for _, one := range downloads {
			one, _, _ = strings.Cut(one, "\n      - ")
			if !regexp.MustCompile(`(?m)^          (name|pattern): `).MatchString(one) || strings.Contains(one, "windows") || regexp.MustCompile(`pattern: "?(app-)?\*`).MatchString(one) {
				t.Errorf("a job of %s.yml could take the installer for Windows: %s", name, one)
			}
		}
	}
}

// What a program is made of must start its build. A pull request may leave out only the app.
func TestNoBuildIsLeftOut(t *testing.T) {
	needs := func(file string, jobs ...string) {
		t.Helper()
		got := append(strings.Fields(affectedIn(t, "pull_request", file)), "app")
		if !strings.Contains(affected(t, file), "app") {
			got = got[:len(got)-1]
		}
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
*/pulls/7) [ "$LABEL" != broken ] || exit 1; echo "${LABEL:-false}" ;;
*/workflows/check.yml/runs*) [ "$GREEN" != broken ] || exit 1; echo "$GREEN" ;;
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
	green := "" // the commits of main with a green check, the newest first
	ref, base, label, output := "refs/heads/main", "main", "", filepath.Join(t.TempDir(), "output")
	changed := func(event string, checked ...string) string {
		var trees []string
		for _, one := range checked {
			trees = append(trees, git("rev-parse", one+"^{tree}"))
		}
		return strings.ReplaceAll(run([]string{
			"PATH=" + filepath.Join(folder, "bin") + ":" + os.Getenv("PATH"), "GITHUB_REPOSITORY=a/b",
			"GITHUB_EVENT_NAME=" + event, "GITHUB_REF=" + ref, "GITHUB_BASE_REF=" + base, "GREEN=" + green, "GITHUB_STEP_SUMMARY=", "GITHUB_OUTPUT=" + output, "LABEL=" + label, "CHECKED=" + strings.Join(trees, " "),
		}, "bash", script), "\n", " ")
	}

	one := commit("one")
	if got := changed("push"); got != "everything" {
		t.Errorf("the first commit checks %q", got)
	}
	green = one
	commit("two")
	for _, c := range []struct{ why, got, want string }{
		{"at night, everything", changed("schedule", "HEAD"), "everything"},
		{"by hand, everything", changed("workflow_dispatch", "HEAD"), "everything"},
		{"main checks its newest commit", changed("push"), "two"},
		{"a pull request has checked other files", changed("push", one), "two"},
		{"a pull request has checked these files", changed("push", one, "HEAD"), "checked two"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, not %q", c.why, c.got, c.want)
		}
	}
	ref = "refs/pull/7/merge"
	for said, want := range map[string]string{"": "two", "true": "everything two", "broken": "everything two"} {
		label = said
		if got := changed("pull_request", "HEAD"); got != want {
			t.Errorf("a pull request whose label \"full-check\" is %q: %q, not %q", said, got, want)
		}
	}
	label, base = "", "old"
	if got := changed("pull_request", "HEAD"); got != "everything two" {
		t.Errorf("a pull request into another branch than main: %q", got)
	}
	ref, base = "refs/heads/main", "main"
	two := git("rev-parse", "HEAD")
	three := commit("three")
	for _, c := range []struct{ why, green, want string }{
		{"the merge before had no check", one, "three two"},
		{"it had one that isn't green, and an older one is", "\n" + one, "three two"},
		{"it was green", two + "\n" + one, "three"},
		{"an older check became green later", one + "\n" + two, "three"},
		{"this commit was green already, and somebody starts it again", three + "\n" + one, "three two"},
		{"a green commit that isn't here", strings.Repeat("a", 40), "everything"},
		{"nothing was ever green", "", "everything"},
		{"GitHub doesn't answer", "broken", "everything"},
	} {
		green = c.green
		if got := changed("push"); got != c.want {
			t.Errorf("%s: %q, not %q", c.why, got, c.want)
		}
	}
	// If main turns red, the run says which merges it covered.
	if err := os.Remove(output); err != nil {
		t.Fatal(err)
	}
	green = two
	git("commit", "-q", "--allow-empty", "-m", "Say (#5) more (#12)")
	changed("push")
	if got, err := os.ReadFile(output); err != nil || string(got) != "since="+two+"\ncovers=#12 "+git("rev-parse", "--short", three)+"\n" {
		t.Errorf("the run says %q: %v", got, err)
	}
	git("reset", "-q", "--hard", three)
	green = one
	if got := changed("push", "HEAD"); got != "three two" {
		t.Errorf("a pull request has checked these files, but nobody the merge before: %q", got)
	}
	ref = "refs/tags/v0.1.0"
	if got := changed("push", "HEAD"); got != "everything" {
		t.Errorf("a tag: %q", got)
	}
	ref = "refs/heads/main"

	green = three
	git("rm", "-q", "one")
	git("commit", "-q", "-m", "without one")
	if got := changed("push"); got != "one" {
		t.Errorf("a file that is gone: %q", got)
	}
	green = git("rev-parse", "HEAD")
	commit(".github/five")
	if got := changed("push", "HEAD"); got != ".github/five" {
		t.Errorf("a change to the checks themselves: %q", got)
	}
}

// main is checked one at a time, and nothing stops a check of main that has begun. GitHub starts only the newest of those
// that wait, so the way a run finds its line must not change by chance.
func TestMainIsCheckedInTurn(t *testing.T) {
	for name, want := range map[string]string{
		"check.yml":  "${{ github.event.pull_request.number || (github.event_name == 'push' && github.ref == 'refs/heads/main' && github.run_attempt == 1 && 'main') || github.run_id }}",
		"codeql.yml": "${{ github.event.pull_request.number || (github.event_name == 'push' && github.run_attempt == 1 && 'main') || github.run_id }}",
	} {
		text, err := os.ReadFile("../.github/workflows/" + name)
		if err != nil {
			t.Fatal(err)
		}
		line := "\nconcurrency:\n  group: " + strings.TrimSuffix(name, ".yml") + "-" + want + "\n  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
		if strings.Count(string(text), line) != 1 || strings.Count(string(text), "cancel-in-progress") != 1 {
			t.Errorf("%s waits in another line, or something can stop a check of main", name)
		}
	}
}

// "All checks" must wait for every other job, or a red one doesn't count.
func TestAllChecksWaitsForEveryJob(t *testing.T) {
	text, err := os.ReadFile("../.github/workflows/check.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, jobs, _ := strings.Cut(string(text), "\njobs:\n")
	var names []string
	for _, job := range regexp.MustCompile(`(?m)^  ([\w-]+):$`).FindAllStringSubmatch(jobs, -1) {
		if job[1] != "all" {
			names = append(names, job[1])
		}
	}
	if want := "\n    needs: [" + strings.Join(names, ", ") + "]\n    if: always()\n"; len(names) < 5 || !strings.Contains(jobs, want) {
		t.Errorf("\"All checks\" doesn't wait for exactly %v", names)
	}
}

// Some jobs have several computers, and each does a part. Together the parts must be everything.
func TestThePartsAreEverything(t *testing.T) {
	text, err := os.ReadFile("../.github/workflows/check.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, goTests, _ := strings.Cut(string(text), "\n  go-tests:\n")
	goTests, browser, _ := strings.Cut(goTests, "\n  browser:\n")
	browser, _, _ = strings.Cut(browser, "\n  mac:\n")

	parts := choice(t, "push", "", "Makefile")
	list := func(name string) (all []string) {
		if err := json.Unmarshal([]byte(parts[name]), &all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	// step runs the lines of a step with a "make" that only repeats its words.
	step := func(job, name, part, chosen string) string {
		_, lines, _ := strings.Cut(job, "- name: "+name+"\n        run: |\n")
		lines, _, _ = strings.Cut(lines, "        env:\n")
		command := exec.Command("bash", "-e", "-o", "pipefail", "-c", "make() { for word; do echo \"${word#*=}\"; done; }\n"+lines)
		command.Dir, command.Env = "..", append(os.Environ(), "PART="+part, "CHOSEN="+chosen)
		out, err := command.Output()
		if err != nil {
			return "failed"
		}
		return strings.TrimSpace(string(out))
	}
	for _, job := range [][2]string{{goTests, "go"}, {browser, "browser"}} {
		if !strings.Contains(job[0], "\n        part: ${{ fromJSON(needs.affected.outputs."+job[1]+"_parts) }}\n") {
			t.Errorf("another file than choose.mjs says the parts of %s", job[1])
		}
	}
	for i, part := range list("browser_parts") {
		if got, want := step(browser, "make check-browser", part, ""), fmt.Sprintf("check-browser\n--shard=%d/%d", i+1, len(list("browser_parts"))); got != want {
			t.Errorf("the browser tests %q run with %q, not %q", part, got, want)
		}
	}
	if got := step(browser, "make check-browser", "chosen, 2 of 2", "e2e/a.spec.ts e2e/b.spec.ts:3"); got != "check-browser\n--shard=2/2 e2e/a.spec.ts e2e/b.spec.ts:3" {
		t.Errorf("the chosen browser tests run with %q", got)
	}
	if got := step(browser, "make check-browser", "chosen, 1 of 1", ""); got != "failed" {
		t.Errorf("without a choice, the chosen browser tests run with %q", got)
	}
	if got := step(goTests, "make check-go-tests", "what the change can break", "./deploy"); !strings.HasSuffix(got, "\n./deploy") {
		t.Errorf("the chosen Go tests run with %q", got)
	}
	for _, one := range [][2]string{{"what the change can break", ""}, {"a new part", "./deploy"}} {
		if got := step(goTests, "make check-go-tests", one[0], one[1]); got != "failed" {
			t.Errorf("the Go tests %q run with %q", one, got)
		}
	}

	// The runner's package is in both, and check_test.go there takes one half or the other.
	halves := "WORKBENCH_RUNNER_TESTS: ${{ matrix.part == 'everything else' && 'second half' || 'first half' }}\n"
	if !slices.Equal(list("go_parts"), []string{"requests and half of the runner", "everything else"}) || !strings.Contains(goTests, halves) {
		t.Error("the Go tests don't have two parts with one half of the runner each")
	}
	var got []string
	for _, part := range list("go_parts") {
		lines := strings.Split(step(goTests, "make check-go-tests", part, ""), "\n")
		got = append(got, strings.Fields(strings.ReplaceAll(lines[len(lines)-1], "./", "workbench/"))...)
	}
	command := exec.Command("go", "list", "./...")
	command.Dir = ".."
	out, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := append(strings.Fields(string(out)), "workbench/internal/runner")
	slices.Sort(got)
	slices.Sort(want)
	if len(want) < 20 || !slices.Equal(got, want) {
		t.Errorf("GitHub tests\n%v, want\n%v", got, want)
	}
}

// It runs the step's own lines. Only "success" and "skipped" are good, whatever other words GitHub may use.
func TestAllChecksIsOnlyGreenIfAllWentWell(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip(err)
	}
	text, err := os.ReadFile("../.github/workflows/check.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, all, _ := strings.Cut(string(text), "\n  all:\n")
	_, step, _ := strings.Cut(all, "\n      - run: |\n")
	step, _, found := strings.Cut(step, "\n        env:\n          RESULTS: ${{ toJSON(needs) }}\n")
	if !found {
		t.Fatal("the step that looks at the results isn't there")
	}
	green := func(results string) bool {
		command := exec.Command("bash", "-e", "-c", step) // as GitHub starts it
		command.Env = append(os.Environ(), "RESULTS="+results)
		return command.Run() == nil
	}
	const nothing = `"outputs": {"go": "false", "generated": "false", "web": "false", "builds": "false", "image": "false", "browser": "false", "app": "false", "mac": "false", "windows": "false"}`
	const others = `{"affected": {"result": "success", ` + nothing + `}, "quick": {"result": "skipped"}, "mac": {"result": `
	for result, want := range map[string]bool{
		`"success"`: true, `"skipped"`: true,
		`"failure"`: false, `"cancelled"`: false, `"abandoned"`: false, `"a word of tomorrow"`: false, `""`: false, `null`: false,
	} {
		if got := green(others + result + "}}"); got != want {
			t.Errorf("the result %s: green is %v", result, got)
		}
	}
	// Only a Mac that never came may be made up for, and only by a second try that went well.
	for _, one := range []struct {
		mac, again string
		want       bool
	}{
		{"success", "skipped", true}, {"abandoned", "success", true},
		{"abandoned", "skipped", false}, {"abandoned", "failure", false}, {"abandoned", "abandoned", false}, {"abandoned", "cancelled", false},
		{"failure", "success", false}, {"cancelled", "success", false}, {"success", "failure", false},
	} {
		if got := green(others + `"` + one.mac + `"}, "mac-again": {"result": "` + one.again + `"}}`); got != one.want {
			t.Errorf("%+v: green is %v", one, got)
		}
	}
	if green(others + `"success"}, "mac-again": {"result": "skipped"}, "linux": {"result": "abandoned"}}`) {
		t.Error("another job without a computer is green")
	}
	// A job that the first one asked for has to run. GitHub skips it without a word if somebody breaks its condition.
	for output, job := range map[string]string{"go": "go-tests", "web": "quick", "image": "quick", "browser": "browser", "app": "linux", "mac": "mac", "windows": "windows"} {
		asked := strings.Replace(nothing, `"`+output+`": "false"`, `"`+output+`": "true"`, 1)
		for _, result := range []string{"skipped", "success"} {
			all := map[string]string{"quick": "success", "go-tests": "success", "browser": "success", "mac": "success", "linux": "success", "windows": "success"}
			all[job] = result
			results := `{"affected": {"result": "success", ` + asked + `}`
			for name, how := range all {
				results += `, "` + name + `": {"result": "` + how + `"}`
			}
			if got := green(results + "}"); got != (result == "success") {
				t.Errorf("%s was asked for and %s is %s: green is %v", output, job, result, got)
			}
		}
	}
	if green(strings.Replace(others, `"go": "false", `, "", 1) + `"skipped"}}`) {
		t.Error("nobody said whether the Go tests should run, and it's green")
	}
	for _, results := range []string{"", "{}", `{"affected": {"result": "skipped"}, "mac": {"result": "skipped"}}`} {
		if green(results) {
			t.Errorf("%q is green", results)
		}
	}
}

// A Mac that never comes makes the whole run red, also if another one takes over. So a pull request asks for the kind that is free,
// and the second try for the other one. The night builds both.
func TestWhichMacChecks(t *testing.T) {
	text, err := os.ReadFile("../.github/workflows/check.yml")
	if err != nil {
		t.Fatal(err)
	}
	for job, want := range map[string]string{
		"mac":       `github.event_name == 'pull_request' && '["intel"]' || github.event_name == 'push' && '["apple"]' || '["apple","intel"]'`,
		"mac-again": `github.event_name == 'pull_request' && '["apple"]' || '["intel"]'`,
	} {
		_, lines, _ := strings.Cut(string(text), "\n  "+job+":\n")
		lines, _, _ = strings.Cut(lines, "\n\n")
		if !strings.Contains(lines, "\n      kinds: ${{ "+want+" }}\n") {
			t.Errorf("the job %q builds for other Macs: %s", job, lines)
		}
		if !strings.Contains(lines, "\n      quick: ${{ github.event_name == 'pull_request' }} #") {
			t.Errorf("the job %q builds quickly for something else than a pull request: %s", job, lines)
		}
	}
	// A version for people, a canary and a test build are built as they should be.
	all, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range all {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{"check.yml": 2, "desktop-mac.yml": 2}[filepath.Base(name)]
		if found := regexp.MustCompile(`(?m)^\s+(quick:.*(pull_request|only for)|WORKNGN_QUICK:)`).FindAll(text, -1); len(found) != want {
			t.Errorf("%s names a quick build %d times", name, len(found))
		}
	}
}

// Whoever judges other jobs must name what is good. A list of what is bad misses the words that nobody has thought of.
func TestNoJobListsWhatIsBad(t *testing.T) {
	all, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	for _, name := range all {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if line := regexp.MustCompile(`(?m)^[^#\n]*(!\s*failure\(\)|(conclusion|result) == ['"](failure|cancelled|timed_out)).*$`).Find(text); line != nil {
			t.Errorf("%s: %s", name, line)
		}
	}
}
