package deploy

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	aJob    = regexp.MustCompile(`(?m)^  [\w-]+:\n`)
	aCall   = regexp.MustCompile(`(?m)^    uses: \./(\.github/workflows/[\w-]+\.yml)`)
	aBlock  = regexp.MustCompile(`(?m)^ *permissions:\n((?: +[\w-]+: \w+.*\n)+)`)
	aRight  = regexp.MustCompile(`(?m)^ +([\w-]+: (?:read|write))`)
	wholeOf = regexp.MustCompile(`(?m)^permissions:\n(?:  [\w-]+: \w+.*\n)+`)
)

// If a workflow calls another one that wants more rights than the calling job has, GitHub starts nothing at all, and
// no check of a pull request shows it.
func TestEveryCallerPassesOnTheRights(t *testing.T) {
	files, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatal("no workflows", err)
	}
	calls := 0
	for _, file := range files {
		text := workflow(t, file)
		_, jobs, _ := strings.Cut(text, "\njobs:\n")
		starts := aJob.FindAllStringIndex(jobs, -1)
		for i, start := range starts {
			end := len(jobs)
			if i+1 < len(starts) {
				end = starts[i+1][0]
			}
			job := jobs[start[0]:end]
			call := aCall.FindStringSubmatch(job)
			if call == nil {
				continue
			}
			calls++
			has := rights(job)
			if !strings.Contains(job, "\n    permissions:") {
				has = rights(wholeOf.FindString(text))
			}
			for _, right := range wanted(t, "../"+call[1]) {
				name, _, _ := strings.Cut(right, ":")
				if !slices.Contains(has, right) && !slices.Contains(has, name+": write") {
					t.Errorf("%s: the job %s calls %s, but doesn't pass on %q", filepath.Base(file),
						strings.TrimSpace(strings.SplitN(job, "\n", 2)[0]), call[1], right)
				}
			}
		}
	}
	if calls == 0 {
		t.Error("found no workflow that calls another")
	}
}

// wanted is every right that a workflow asks for, also through those that it calls.
func wanted(t *testing.T, file string) []string {
	text := workflow(t, file)
	all := rights(text)
	for _, call := range aCall.FindAllStringSubmatch(text, -1) {
		all = append(all, wanted(t, "../"+call[1])...)
	}
	return all
}

func rights(text string) (all []string) {
	for _, block := range aBlock.FindAllStringSubmatch(text, -1) {
		for _, right := range aRight.FindAllStringSubmatch(block[1], -1) {
			all = append(all, right[1])
		}
	}
	return all
}

func workflow(t *testing.T, file string) string {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
