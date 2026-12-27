//go:build darwin || linux

package runner

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

// Like aProject, with the folder already approved so no server has to listen.
func offlineProject(t *testing.T) (*session, func(...string) string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	pretendPackages(t)
	w := &session{t: t}
	w.runner = &Runner{home: home, store: store{t.TempDir()}, out: w, find: nothing, usedKeys: &usedKeys{}}
	w.save(t, false)
	computer, err := w.runner.connectedComputer()
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "project")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "--initial-branch=main")
	git("config", "user.name", "Ana")
	git("config", "user.email", "ana@example.com")
	git("commit", "-q", "--allow-empty", "-m", "First")
	folder, err := w.runner.look(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.runner.store.saveFolders(*computer, []approval{{Folder: folder, Prefix: "APP", ProjectID: appID}}); err != nil {
		t.Fatal(err)
	}
	return w, git
}

func TestFourRounds(t *testing.T) {
	w, git := offlineProject(t)
	w.connects(api.ToolClaude)
	folder := filepath.Join(w.runner.home, "workbench-runs", "APP-1-1")
	path := filepath.Join(folder, "retry.txt")
	ana, file, side := "Ana", "retry.txt", api.AgentTextPartSideNew
	description := "Try once."
	var received, parent, earlier string
	var used tool.Tokens
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	pretend := func(_ tool.Tool, job tool.Job) (tool.Run, error) {
		received = job.Task
		content := "one\ntwo\nthree\nfour\nfive\nsix\n"
		if job.GoesOn {
			content = "updated\n" + content
		}
		if strings.Contains(job.Task, "Try twice.") {
			before, err := os.ReadFile(filepath.Join(job.Copy, file))
			if err != nil {
				return nil, err
			}
			content = string(before) + "Checked.\n"
		}
		if err := os.WriteFile(filepath.Join(job.Copy, file), []byte(content), 0o600); err != nil {
			return nil, err
		}
		memory := filepath.Join(w.runner.home, ".claude", "projects", "pretend")
		if err := os.MkdirAll(memory, 0o700); err != nil {
			return nil, err
		}
		record := filepath.Join(memory, job.Session+".jsonl")
		history, err := os.ReadFile(record)
		if job.GoesOn && err != nil {
			return nil, err
		}
		if string(history) != earlier {
			t.Error("the tool did not resume with its earlier tasks")
		}
		if err := os.WriteFile(record, append(history, job.Task...), 0o600); err != nil {
			return nil, err
		}
		a := newPretend()
		before := new(tool.Tokens)
		if job.GoesOn {
			before = job.Used
		}
		used.Add(tool.Tokens{Input: 10, Cached: 2, Output: 3})
		total := used
		a.over <- tool.End{State: tool.Finished, Session: job.Session, Cost: 0.5, Spent: job.Spent + 0.5, Used: &total, Tokens: total.Since(before)}
		close(a.events)
		return a, nil
	}
	beginRun := w.runner.beginWith("pretend", server{key: newKey()}, d, pretend)
	comments := [][]string{
		nil,
		{"Keep this.", "Indent.", "Check the number.", "Shorten.", "Explain.", "Test."},
		{"Keep the rules.", "Check the ending."},
		{"Keep both attempts."},
	}
	for i, id := range []string{oneRun, secondRun, thirdRun, newUUID()} {
		run := aRun
		run.Id, run.Number = id, i+1
		begin := "Work on this ticket.\n\n"
		if i > 0 {
			run.Continues = &api.RunToContinue{Folder: "APP-1-1", Summary: "Done."}
			begin = "These rules hold now. They replace the earlier ones.\n\n" + agentRules + askingRules("", false) + "\n" +
				"People have read your earlier work on this ticket and sent it back. Do what \"commentsOnYourWork\" asks for, and keep the rest. The work is in the files, and people may have changed them since.\n\n" +
				"Use this ticket description in place of any earlier version. The comments below are new. Keep earlier requests unless the new ones replace them.\n\n"
		}
		if i == 2 {
			description = "Try twice."
		}
		run.Text.Parts = []api.AgentTextPart{{Kind: "title", Text: "Retry"}, {Kind: "description", Text: description}}
		type note struct {
			Author string `json:"author"`
			File   string `json:"file,omitempty"`
			Line   int    `json:"line,omitempty"`
			Counts string `json:"lineCountsIn,omitempty"`
			Quote  string `json:"theLine,omitempty"`
			Text   string `json:"text"`
		}
		var notes []note
		var lines []string
		if i == 1 || i == 2 {
			reviewed, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines = strings.Split(string(reviewed), "\n")
		}
		for j, text := range comments[i] {
			part := api.AgentTextPart{Kind: "comment", Author: &ana, Text: text}
			want := note{Author: ana, Text: text}
			if lines != nil {
				line := j + 1
				quote := lines[j]
				part.File, part.Side, part.Line, part.Quote = &file, &side, &line, &quote
				want.File, want.Line, want.Counts, want.Quote = file, line, "the file as reviewed", quote
			}
			run.Text.Parts = append(run.Text.Parts, part)
			notes = append(notes, want)
		}
		if i == 2 {
			write(t, path, "Ana's repair\n")
			write(t, filepath.Join(folder, "repair.txt"), "Keep me\n")
			git("-C", folder, "add", "-A")
			git("-C", folder, "commit", "-qm", "Ana's repair")
			parent = git("-C", folder, "rev-parse", "HEAD")
		}
		a, err := beginRun(t.Context(), d.home(id), run, nil)
		if err != nil {
			t.Fatal(err)
		}
		for range a.Events() {
		}
		end, work := a.End(), d.keep(id)
		if end.State != tool.Finished || end.Cost != 0.5 || end.Spent != float64(i+1)*0.5 || work == nil || !work.Saved {
			t.Fatalf("round %d: %+v %s %+v", i+1, end, w.text(), work)
		}
		if end.Tokens == nil || *end.Tokens != (tool.Tokens{Input: 10, Cached: 2, Output: 3}) {
			t.Errorf("round %d tokens: %+v", i+1, end.Tokens)
		}
		if parent != "" && git("rev-parse", work.Commit+"^") != parent {
			t.Fatal("wrong starting commit")
		}
		parent = work.Commit
		if i >= 2 && (git("show", parent+":repair.txt") != "Keep me" || git("diff", "--name-only", parent+"^", parent, "--", "repair.txt") != "") {
			t.Fatal("repair changed")
		}
		if i >= 2 && !strings.HasPrefix(git("show", parent+":"+file), "Ana's repair\n") {
			t.Fatal("missing repair")
		}
		t.Logf("Round %d:\n%s", i+1, received)
		earlier += received
		body, err := json.MarshalIndent(notes, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		want := begin + "{\n  \"ticket\": \"APP-1\",\n  \"title\": \"Retry\",\n  \"description\": \"" + description + "\",\n  \"thread\": []"
		if len(notes) > 0 {
			want += ",\n  \"commentsOnYourWork\": " + strings.ReplaceAll(string(body), "\n", "\n  ")
		}
		if received != want+"\n}\n" {
			t.Errorf("round %d: unexpected task", i+1)
		}
	}
}

func TestFourRoundsWithoutMemory(t *testing.T) {
	run := followUp()
	run.Number = 4
	run.Text.Parts = []api.AgentTextPart{{Kind: "description", Text: "Try twice."}}
	for range 4 {
		run.Text.Parts = append(run.Text.Parts, api.AgentTextPart{Kind: "comment", Text: strings.Repeat("界", 9999) + "!"})
	}
	_, task, err := forAgent(run, false, "", ruling{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(task, "Use this ticket description in place of any earlier version.") {
		t.Error("the description could conflict with the earlier summary")
	}
	_, body, _ := strings.Cut(task, "\n{")
	var got struct {
		Description, SummaryOfYourEarlierWork string
		CommentsOnYourWork                    []struct{ Text string }
	}
	if err := json.Unmarshal([]byte("{"+body), &got); err != nil {
		t.Fatal(err)
	}
	if got.SummaryOfYourEarlierWork != run.Continues.Summary || got.Description != "Try twice." || len(got.CommentsOnYourWork) != 4 {
		t.Fatal("missing summary, description or comments")
	}
	for i, c := range got.CommentsOnYourWork {
		if c.Text != run.Text.Parts[i+1].Text {
			t.Errorf("comment %d cut short", i)
		}
	}
}
