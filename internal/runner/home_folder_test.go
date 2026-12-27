//go:build darwin || linux

package runner

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/codex"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

func TestSessionInLiteralHomeFolder(t *testing.T) {
	for _, name := range []string{"a*b", "a[b]"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			c := codex.Tool{Home: filepath.Join(root, name)}
			record := filepath.Join("run", "sessions", "2026", "12", "01", "rollout-test-"+oneRun+".jsonl")
			write(t, filepath.Join(root, "ab", record), "other")
			if c.Remembers(oneRun) {
				t.Error("found a session in a different folder")
			}
			write(t, filepath.Join(c.Home, record), "ours")
			if !c.Remembers(oneRun) {
				t.Error("missed the session in the named folder")
			}
		})
	}
}

func TestHomeFolderRun(t *testing.T) {
	for _, name := range []string{`Mary Ann O'Neil "$HOME" #1`, "José", "Jose\u0301", "مشروع", "🌻"} {
		t.Run(name, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			must(err)
			home := filepath.Join(root, name)
			project := filepath.Join(home, "code", name)
			must(os.MkdirAll(project, 0700))
			t.Setenv("HOME", home)
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			pretendPackages(t)
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", args...)
				cmd.Dir = project
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "-q", "-b", "main")
			git("config", "user.name", "Ana")
			git("config", "user.email", "ana@example.com")
			git("commit", "--allow-empty", "-m", "First")

			w := &session{t: t, server: &fakeServer{
				counts: map[string]int{}, address: "http://127.0.0.1", person: ana,
				project: &api.RunnerProject{Id: appID, Prefix: "APP", Name: "App", WorkspaceName: "Acme"},
			}}
			w.runner, err = New(nil, w)
			must(err)
			w.runner.find, w.runner.every = nothing, time.Millisecond
			// Pair in memory and go offline as soon as the connection is saved.
			w.runner.transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/api/v1/runner/live" {
					w.ctrlC()
					return nil, req.Context().Err()
				}
				out := httptest.NewRecorder()
				w.server.ServeHTTP(out, req)
				return out.Result(), nil
			})
			w.connect(t)
			w.waitFor(yesPrompt)
			w.typeLine("yes")
			must(w.end())
			w.connects(api.ToolClaude)
			must(w.allow("APP", project, "yes"))
			sent := w.server.folders()
			label := filepath.Base(tool.Spelled(project))
			if name == "🌻" {
				label = "[U+1F33B]"
			}
			if len(sent) != 1 || sent[0].Name != label || visible.Text(label) != label || !strings.Contains(w.text(), "name, "+quoted(label)) {
				t.Error("folder label missing, rejected by the server or different from the approval")
			}
			if name == "José" {
				other := filepath.Join(root, "Jose\u0301", "code", "Jose\u0301")
				again, err := w.runner.look(other)
				if _, statErr := os.Stat(other); os.IsNotExist(statErr) {
					if err != errMissingFolder {
						t.Errorf("missing folder advice: %v", err)
					}
				} else {
					must(err)
					approved, err := w.runner.Folder(appID)
					must(err)
					if again.Path != approved {
						t.Error("two paths for one folder")
					}
				}
			}
			_, err = w.rules(true, "main", `printf '%s\n' "$HOME" >> prepared.txt`, "", "", "", "no", "", "yes")
			must(err)
			folder := filepath.Join(home, "workbench-runs", "APP-1-1")
			next := followUp()
			author := "Ana"
			const comment = "Please revise the heading."
			next.Text.Parts = []api.AgentTextPart{{Kind: api.AgentTextPartKindComment, Author: &author, Text: comment}}
			for _, run := range []api.RunForRunner{aRun, next} {
				end, log, work := w.whole(run)
				if end.State != tool.Finished || work == nil || !work.Saved || work.Folder != "APP-1-1" || git("rev-parse", work.Branch) != work.Commit {
					t.Fatalf("run %d: %v %s", run.Number, end, log)
				}
				if git("show", work.Commit+":prepared.txt") != home {
					t.Error("wrong home or repeated prepare command")
				}
				if git("-C", folder, "rev-parse", "HEAD") != work.Commit {
					t.Error("the listed copy doesn't point at the saved work")
				}
				var settings struct {
					Sandbox struct{ Filesystem struct{ AllowWrite []string } }
				}
				must(json.Unmarshal([]byte(git("show", work.Commit+":settings.txt")), &settings))
				if !slices.Contains(settings.Sandbox.Filesystem.AllowWrite, tool.Spelled(folder)) {
					t.Error("wrong copy in settings")
				}
				if run.Continues != nil && (end.Spent != 1 || !strings.Contains(git("show", work.Commit+":task.txt"), comment)) {
					t.Error("lost session or comment")
				}
			}
			before := len(w.text())
			must(w.runner.Copies())
			if !strings.Contains(w.text()[before:], "    "+folder+"\n") {
				t.Errorf("copies: %s", w.text()[before:])
			}
			branch := git("-C", folder, "branch", "--show-current")
			must(w.runner.RemoveCopy(t.Context(), "APP-1-1"))
			if _, err := os.Stat(folder); !os.IsNotExist(err) {
				t.Errorf("the removed copy is still there: %v", err)
			}
			if list := git("worktree", "list", "--porcelain"); strings.Count(list, "worktree ") != 1 {
				t.Errorf("Git still knows the removed copy: %s", list)
			}
			git("rev-parse", "--verify", branch) // the work stays
		})
	}
}

func TestTerminalHomeFolder(t *testing.T) {
	const path = `/home/Mary Ann O'Neil/"$HOME"/#🌻[a]*`
	message := TerminalProblem(&os.PathError{Op: "open", Path: path, Err: os.ErrPermission})
	word := strings.TrimSuffix(strings.TrimPrefix(message, "The runner can't use "), ". Check that you can read and write there.")
	out, err := exec.Command("/bin/sh", "-c", "printf '%s' "+word).Output()
	if err != nil || string(out) != path {
		t.Errorf("pasted path gave %q, %v", out, err)
	}
}
