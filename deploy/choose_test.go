package deploy

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type choiceTables struct {
	Dangerous map[string]string
	Harmless  []string
	Always    [][2]string
	Uses      map[string][]string // which packages each package uses
	Gaps      struct{ Wrong []string }
}

func readTables(t *testing.T) (tables choiceTables) {
	t.Helper()
	command := exec.Command("node", ".github/choose.mjs", "tables")
	command.Dir = ".."
	out, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &tables); err != nil {
		t.Fatal(err)
	}
	return tables
}

// choice is what .github/choose.mjs says for these files, by name.
func choice(t *testing.T, event, base string, files ...string) map[string]string {
	t.Helper()
	folder := t.TempDir()
	changed, jobs := filepath.Join(folder, "changed"), filepath.Join(folder, "jobs")
	list := strings.Join(files, "\n") + "\n"
	command := exec.Command("bash", ".github/affected.sh")
	command.Dir, command.Env, command.Stdin = "..", append(os.Environ(), "GITHUB_EVENT_NAME="+event), strings.NewReader(list)
	started, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{changed: list, jobs: string(started)} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	command = exec.Command("node", ".github/choose.mjs", changed, jobs)
	command.Dir, command.Env = "..", append(os.Environ(), "GITHUB_EVENT_NAME="+event, "GITHUB_BASE_REF="+base, "GITHUB_STEP_SUMMARY=")
	out, err := command.Output()
	if err != nil {
		t.Fatalf("%v: %v", files, err)
	}
	said := map[string]string{}
	for line := range strings.Lines(string(started) + string(out)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		said[name] = value
	}
	return said
}

// Whoever adds a package says what a change of it can break: everything, or only its users. A name that is gone would
// guard nothing any more.
func TestTheChoiceKnowsEveryPackage(t *testing.T) {
	tables := readTables(t)
	command := exec.Command("go", "list", "-e", "./...")
	command.Dir = ".."
	out, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	var packages []string
	for line := range strings.Lines(string(out)) {
		packages = append(packages, strings.TrimPrefix(strings.TrimSpace(line), "workbench/"))
	}
	for _, one := range packages {
		danger := false
		for folder := range tables.Dangerous {
			danger = danger || one == folder || strings.HasPrefix(one, folder+"/")
		}
		if danger == slices.Contains(tables.Harmless, one) {
			t.Errorf("say in .github/choose.mjs whether a change of %s is dangerous or harmless, and only one of the two", one)
		}
	}
	for _, one := range tables.Harmless {
		if !slices.Contains(packages, one) {
			t.Errorf(".github/choose.mjs calls %s harmless, and there is no such package", one)
		}
	}
	if len(tables.Gaps.Wrong) > 0 {
		t.Error(".github/choose.mjs ", strings.Join(tables.Gaps.Wrong, "\n"))
	}
}

// The choice reads the Go files itself, because "go list" would need Go and a minute. It must not miss a user of a package.
func TestTheChoiceFindsEveryUserOfAPackage(t *testing.T) {
	uses := readTables(t).Uses
	seen := 0
	for _, system := range []string{"linux", "darwin", "windows"} {
		command := exec.Command("go", "list", "-e", "-f", `{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}`, "./...")
		command.Dir, command.Env = "..", append(os.Environ(), "GOOS="+system, "CGO_ENABLED=0")
		out, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(out)) {
			names := strings.Fields(line)
			for _, used := range names[1:] {
				if used, ours := strings.CutPrefix(used, "workbench/"); ours {
					seen++
					if user := strings.TrimPrefix(names[0], "workbench/"); !slices.Contains(uses[user], used) {
						t.Errorf("%s uses %s, and .github/choose.mjs doesn't see it", user, used)
					}
				}
			}
		}
	}
	if seen < 500 {
		t.Errorf("only %d uses", seen)
	}
}

func TestWhatAPullRequestRuns(t *testing.T) {
	const allGo, allBrowser = `["requests and half of the runner","everything else"]`, `["1 of 3","2 of 3","3 of 3"]`
	for _, files := range []string{
		// The approved import test in the runner uses runs, which reaches places through connected.
		"internal/places/places.go",
		"internal/accounts/accounts.go", "internal/visible/visible.go", "internal/secrets/secrets.go", "internal/prices/prices.go",
		"internal/database/migrations/00001_first.sql", "internal/runner/area/area.go", "internal/runner/work.go", "internal/files/files.go",
		"internal/new/new.go", "cmd/server/main.go", "cmd/new/main.go", "api/openapi.yaml", "go.mod", "Makefile", "scripts/e2e.sh", "new-folder/a",
		".github/workflows/check.yml", ".github/choose.mjs", ".github/affected.sh", ".github/changed.sh", ".github/actions/tools/action.yml", ".github/release.sh",
		"web/src/session.ts", "web/src/WorkspaceArea.tsx", "web/src/design/parts.css", "web/src/styles.css", "web/src/New.tsx", "web/package.json",
		"web/e2e/journey.ts", "web/e2e/claude/main.go", "web/src/inbox.ts\ninternal/tickets/rights.go", "web/src/ünusual.ts", "everything\nweb/src/inbox.ts",
	} {
		got := choice(t, "pull_request", "main", files)
		if got["everything"] != "true" || got["go_parts"] != allGo || got["browser_parts"] != allBrowser || got["go_packages"]+got["browser_tests"] != "" {
			t.Errorf("%q leaves something out: %v", files, got)
		}
	}
	// Nothing else than a pull request into main may leave something out. A pull request from main into another branch puts its
	// "All checks" on a commit of main, and a release would believe it.
	for _, one := range [][2]string{{"push", ""}, {"schedule", ""}, {"workflow_dispatch", ""}, {"pull_request", "other"}, {"pull_request", ""}} {
		if got := choice(t, one[0], one[1], "web/src/inbox.ts"); got["everything"] != "true" || got["browser_parts"] != allBrowser {
			t.Errorf("%v leaves something out: %v", one, got)
		}
	}
	// Nothing runs that could be left out.
	for _, file := range []string{"docs/roadmap.md", "docs/architecture.md", "web/src/inbox.test.ts"} {
		if got := choice(t, "pull_request", "main", file); got["everything"] != "true" {
			t.Errorf("%s: %v", file, got)
		}
	}
	always := readTables(t).Always
	for _, one := range []struct{ files, parts, runs, not string }{
		{"web/src/inbox.ts", `["chosen, 1 of 1"]`, "e2e/inbox.spec.ts e2e/questions.spec.ts", "e2e/board.spec.ts"},
		{"web/src/TicketRuns.tsx", `["chosen, 1 of 2","chosen, 2 of 2"]`, "e2e/runs.spec.ts e2e/questions.spec.ts", "e2e/files.spec.ts"},
		{"web/e2e/quick-switch.spec.ts", `["chosen, 1 of 1"]`, "e2e/quick-switch.spec.ts", "e2e/search.spec.ts"},
		{"web/e2e/connectedTool.ts", `["chosen, 1 of 1"]`, "e2e/connectedTools.spec.ts", "e2e/inbox.spec.ts"},
		{"internal/compress/compress.go", `["chosen, 1 of 1"]`, "./internal/compress ./internal/page ./internal/httpapi ./cmd/server ./cmd/runner ./deploy", "./internal/mail"},
		{"internal/tickets/links_test.go", "", "./internal/tickets ./deploy ./cmd/licenses", "./internal/httpapi"},
		{"web/src/readiness.ts", `["chosen, 1 of 1"]`, "./internal/runner/programs e2e/computers.spec.ts", "./internal/runner"},
		{"web/src/mergeExamples.json", "", "./internal/runner/copies", "./internal/runner"},
		{"deploy/notes.md", "", "./deploy", "./internal/tickets"},
		{"desktop/src/main.rs", "", "./deploy", "./internal/tickets"},
		{"docs/settings.md", "", "./internal/config ./deploy", "./internal/tickets"},
		{"CONTRIBUTING.md", "", "./deploy", "./internal/tickets"},
		{"docs/own-server.md", "", "./deploy", "./internal/tickets"},
		{"docs/guides/backup.md", "", "./deploy", "./internal/tickets"},
		{".github/workflows/canary.yml", "", "./deploy", "./internal/tickets"},
	} {
		got := choice(t, "pull_request", "main", one.files)
		runs := strings.Fields(got["go_packages"] + " " + got["browser_tests"])
		if got["everything"] != "false" || one.parts != "" && got["browser_parts"] != one.parts || got["go_parts"] != `["what the change can break"]` {
			t.Errorf("%s: %v", one.files, got)
		}
		for _, want := range strings.Fields(one.runs) {
			if !slices.Contains(runs, want) {
				t.Errorf("%s doesn't run %s: %v", one.files, want, runs)
			}
		}
		if slices.Contains(runs, one.not) {
			t.Errorf("%s runs %s", one.files, one.not)
		}
		for _, way := range always {
			if !regexp.MustCompile(` e2e/` + way[0] + `\.spec\.ts(:\d+)?( |$)`).MatchString(" " + got["browser_tests"]) {
				t.Errorf("%s leaves out %q", one.files, way[1])
			}
		}
	}
}

// The mark lets main skip what a pull request has checked. After a check that left something out, main would never run it.
func TestOnlyAWholeCheckLeavesItsMark(t *testing.T) {
	text, err := os.ReadFile("../.github/workflows/check.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, all, _ := strings.Cut(string(text), "\n  all:\n")
	marks := regexp.MustCompile(`(?m)^      - if: (.*)\n(?:.*\n)??.*(checked\.txt|upload-artifact)`).FindAllStringSubmatch(all, -1)
	if len(marks) != 2 || strings.Count(string(text), "name: checked-") != 1 {
		t.Fatalf("the mark is made in other steps: %q", marks)
	}
	for _, one := range marks {
		for _, want := range []string{"github.event_name == 'pull_request'", "head.repo.full_name == github.repository", "needs.affected.outputs.everything == 'true'"} {
			if !strings.Contains(one[1], " && "+want) && !strings.HasPrefix(one[1], want) && !strings.Contains(one[1], want+" &&") {
				t.Errorf("a step for the mark doesn't ask for %q: %s", want, one[1])
			}
		}
		if strings.Contains(one[1], "||") {
			t.Errorf("a step for the mark also runs otherwise: %s", one[1])
		}
	}
	_, outputs, _ := strings.Cut(string(text), "\n    outputs:\n")
	outputs, _, _ = strings.Cut(outputs, "    # ")
	names := slices.Sorted(maps.Keys(choice(t, "pull_request", "main", "web/src/inbox.ts")))
	for _, name := range names {
		if !strings.Contains(outputs, "      "+name+": ${{ steps.affected.outputs."+name+" }}\n") {
			t.Errorf("the first job doesn't pass on %q", name)
		}
	}
}
