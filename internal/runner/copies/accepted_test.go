//go:build !windows

package copies

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The page checks these same shell commands. Only the commit varies with each save.
type mergeExample struct {
	Branch, Merge, Push string
	WentOn              bool
}

func TestAcceptedCommands(t *testing.T) {
	data, err := os.ReadFile("../../../web/src/mergeExamples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]mergeExample
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{
		"unchanged", "advanced", "conflict", "dirty same", "dirty other",
		"other branch", "linked", "removed", "continued", "both", "copied before continuation",
		"quoted", "quoted continued", "spaces",
	} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			checkAccepted(t, state, examples)
		})
	}
}

func checkAccepted(t *testing.T, state string, examples map[string]mergeExample) {
	w := newWorld(t)
	if state == "linked" {
		linked := w.home + "/second"
		w.gitIn(w.project, "worktree", "add", "-qb", "second", linked)
		w.project = linked
		w.remember()
	}
	made := w.ready()
	if made.Branch != examples["normal"].Branch {
		t.Fatalf("commands no longer match the runner's branch %s", made.Branch)
	}
	w.write(made.Folder+"/README.md", "accepted\n")
	first := w.save().Commit
	w.unchanged()
	git := func(args ...string) string { return w.gitIn(w.project, args...) }
	remote := w.home + "/origin"
	git("init", "--bare", "-q", remote)
	git("remote", "add", "origin", remote)
	title := "Sam's \"été\" " + strings.Repeat("a", 200)
	const mine = "my work\n"
	other := w.project + "/src/old.go"
	readme := w.project + "/README.md"
	example := examples["normal"]
	var second string
	switch state {
	case "advanced":
		w.write(other, mine)
		w.commit(title)
	case "conflict", "dirty same":
		w.write(readme, mine)
		if state == "conflict" {
			w.commit(title)
		}
	case "dirty other":
		w.write(other, mine)
	case "other branch":
		git("switch", "-qc", "other")
	case "removed":
		w.remove()
		if w.exists(made.Folder) {
			t.Fatal("copy still present")
		}
	case "continued", "both", "quoted continued", "copied before continuation":
		next := w.goOn()
		w.write(next.Folder+"/later", "later\n")
		second = w.saveSecond().Commit
		if state != "copied before continuation" {
			example = examples["continued"]
		}
	case "quoted":
		example = examples["quoted"]
	case "spaces":
		example = examples["spaces"]
	}
	if state == "quoted continued" {
		example = examples["quotedContinued"]
	}
	if strings.HasPrefix(state, "quoted") {
		git("branch", example.Branch, made.Branch)
	}
	if state == "spaces" {
		if _, err := w.tryGit(w.project, "check-ref-format", "--branch", example.Branch); err == nil {
			t.Fatal("expected invalid branch")
		}
	}
	before := git("rev-parse", "HEAD")
	branch := git("branch", "--show-current")
	w.pushAccepted(remote, example, first)
	merge := strings.ReplaceAll(example.Merge, "COMMIT", first)
	out, err := w.terminal(merge)
	switch state {
	case "conflict", "dirty same":
		if err == nil {
			t.Fatal("expected Git to stop")
		}
		if state == "conflict" {
			if !strings.Contains(out, "CONFLICT") {
				t.Fatal(out)
			}
			git("merge", "--abort")
		} else if !strings.Contains(out, "would be overwritten") {
			t.Fatal(out)
		}
		if git("rev-parse", "HEAD") != before || w.read(readme) != mine {
			t.Fatal("lost local work")
		}
		if state == "dirty same" {
			git("stash", "push", "-u")
			if _, err := w.terminal(merge); err != nil {
				t.Fatal(err)
			}
		}
	default:
		if err != nil {
			t.Fatal(err, out)
		}
	}
	git("merge-base", "--is-ancestor", before, "HEAD")
	git("merge-base", "--is-ancestor", first, made.Branch)
	if git("branch", "--show-current") != branch {
		t.Fatal("changed branches")
	}
	if state != "conflict" {
		git("merge-base", "--is-ancestor", first, "HEAD")
		if w.read(readme) != "accepted\n" || w.exists(w.project+"/later") {
			t.Fatal("wrong result")
		}
	}
	if (state == "advanced" || state == "dirty other") && w.read(other) != mine {
		t.Fatal("lost other edit")
	}
	if (state == "other branch" || state == "linked") && git("rev-parse", "main") != made.Start {
		t.Fatal("main moved")
	}
	if state == "dirty same" {
		// Applying the stash conflicts too. Both versions must still be recoverable.
		if out, err := w.terminal("git stash apply"); err == nil || !strings.Contains(out, "CONFLICT") {
			t.Fatal(out)
		}
		if git("show", "stash:README.md") != "my work" || git("show", "HEAD:README.md") != "accepted" {
			t.Fatal("missing version after stash conflict")
		}
	}
	if state == "both" {
		w.pushAccepted(remote, examples["normal"], second)
		if _, err := w.terminal(strings.ReplaceAll(examples["normal"].Merge, "COMMIT", second)); err != nil {
			t.Fatal(err)
		}
		if git("rev-parse", "HEAD") != second || w.read(readme) != "accepted\n" || w.read(w.project+"/later") != "later\n" {
			t.Fatal("missing accepted work")
		}
		git("merge-base", "--is-ancestor", first, second)
		if w.gitIn(remote, "rev-parse", made.Branch+"-accepted") != first {
			t.Fatal("the second push replaced the first result")
		}
	}
	w.remember()
}

func (w *world) pushAccepted(remote string, example mergeExample, commit string) {
	w.Helper()
	if commit == "" {
		w.Fatal("no accepted commit")
	}
	dest := example.Branch
	if example.WentOn {
		dest += "-accepted"
	}
	if strings.Contains(dest, " ") {
		dest = "accepted-" + commit
	}
	if _, err := w.terminal(strings.ReplaceAll(example.Push, "COMMIT", commit)); err != nil {
		w.Fatal(err)
	}
	if got := w.gitIn(remote, "rev-parse", "refs/heads/"+dest); got != commit {
		w.Fatalf("pushed %s instead of %s", got, commit)
	}
}

func (w *world) terminal(line string) (string, error) {
	w.Helper()
	cmd := exec.Command("sh", "-c", line)
	cmd.Dir = w.project
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + w.home, "GIT_CONFIG_NOSYSTEM=1", "GIT_MERGE_AUTOEDIT=no", "LC_ALL=C"}
	out, err := cmd.CombinedOutput()
	w.Logf("%s\n%s", line, out)
	return string(out), err
}
