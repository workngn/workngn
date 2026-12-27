//go:build darwin || linux

package runner

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

func TestFirstTicket(t *testing.T) {
	for _, test := range []struct{ name, problem string }{
		{"one commit", ""},
		{"empty", "no commit"},
		{"plain", "isn't a Git project"},
		{"renamed", ""},
		{"merge", ""},
		{"detached", "no branch"},
		{"shallow", ""},
		{"submodule", "submodule"},
		{"LFS", ""},
		{"path", ""},
		{"moved", "no-folder"},
		{"many files", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			w := &session{t: t}
			w.runner = &Runner{home: home, store: store{t.TempDir()}, usedKeys: &usedKeys{}, out: w, find: nothing}
			w.save(t, false)
			write(t, w.runner.store.folder+"/spending.json", "{}")
			t.Setenv("HOME", home)
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			pretendPackages(t)
			project := home + "/project"
			git := func(args ...string) string {
				t.Helper()
				out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %s: %v %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			rename := func(from, to string) { must(os.Rename(from, to)) }
			must(os.Mkdir(project, 0o700))
			git("init", "-q", "-b", "main")
			git("config", "user.name", "Ana")
			git("config", "user.email", "ana@example.com")
			if test.name != "empty" {
				git("commit", "--allow-empty", "-m", "First")
				git("branch", "stable")
			}
			var repair func()
			switch test.name {
			case "empty":
				repair = func() { git("commit", "--allow-empty", "-m", "First") }
			case "renamed":
				git("branch", "-m", "trunk")
			case "merge":
				git("switch", "stable")
				write(t, project+"/other", "other")
				git("add", "other")
				git("commit", "-m", "Other")
				git("switch", "main")
				git("merge", "--no-commit", "--no-ff", "stable")
			case "detached":
				git("switch", "--detach")
				repair = func() { git("switch", "main") }
			case "shallow":
				git("commit", "--allow-empty", "-m", "Second")
				git("clone", "--depth=1", "file://"+project, project+"-clone")
				rename(project, project+"-source")
				rename(project+"-clone", project)
				git("config", "user.name", "Ana")
				git("config", "user.email", "ana@example.com")
				if git("rev-parse", "--is-shallow-repository") != "true" {
					t.Fatal("full clone")
				}
			case "submodule":
				git("clone", "-q", project, project+"-other")
				git("-c", "protocol.file.allow=always", "submodule", "add", "-q", project+"-other", "private-library")
				git("commit", "-m", "Nested")
				repair = func() { git("switch", "stable") }
			case "LFS":
				data := strings.Repeat("large", 10000)
				id := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
				write(t, project+"/.gitattributes", "asset filter=lfs\n")
				write(t, project+"/asset", fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", id, len(data)))
				write(t, project+"/.git/lfs/objects/"+id[:2]+"/"+id[2:4]+"/"+id, data)
				git("add", ".")
				git("commit", "-m", "Asset")
			case "path":
				path := project + " d'été 日"
				rename(project, path)
				project = path
			case "many files":
				for i := range 5000 { // tried once with 60,000: the copy took 11 seconds, and the test 43
					write(t, fmt.Sprintf("%s/%d/%d", project, i/300, i), "file")
				}
				git("add", ".")
				git("commit", "-m", "Many files")
			}
			write(t, project+"/draft", "staged")
			git("add", "draft")
			write(t, project+"/draft", "unsaved\x00")
			write(t, project+"/notes", "mine")
			place, err := w.runner.look(project)
			must(err)
			computer, err := w.runner.connectedComputer()
			must(err)
			must(w.runner.addFolder(t.Context(), *computer, approval{ID: newApprovalID(), ProjectID: appID, Project: "App", Prefix: "APP", Folder: place}))
			w.connects(api.ToolClaude)
			root := project
			switch test.name {
			case "plain":
				rename(project+"/.git", project+"/.old")
				repair = func() { rename(project+"/.old", project+"/.git") }
			case "moved":
				root = project + "-away"
				rename(project, root)
				repair = func() { rename(root, project); root = project }
			}
			attempt := func(run api.RunForRunner, problem string) {
				t.Helper()
				before := ownerFiles(t, root)
				result, d := runFirstTicket(t, w, run, problem)
				if ownerFiles(t, root) != before {
					t.Fatal("owner's files, branch or index changed")
				}
				list, err := d.copies.List()
				must(err)
				if problem == "" {
					if result.State != "finished" || result.Work == nil || !result.Work.Saved || result.Work.Commit == "" || len(list) != 1 {
						t.Fatal("work not saved")
					}
					if git("rev-parse", result.Work.Branch) != result.Work.Commit || !strings.Contains(git("ls-tree", "--name-only", result.Work.Commit), "task.txt") {
						t.Error("missing pretend tool's commit")
					}
					if test.name == "LFS" {
						data, err := os.ReadFile(list[0].Folder + "/asset")
						must(err)
						if string(data) != strings.Repeat("large", 10000) {
							t.Error("only a pointer")
						}
					}
					return
				}
				if result.State != "failed" || result.Work != nil || len(list) != 0 {
					t.Fatal("left work behind")
				}
				if problem == "no-folder" {
					if result.Reason != problem || result.Detail != "" {
						t.Error("missing folder reason")
					}
				} else if result.Reason != "no-start" || !strings.Contains(result.Detail, problem) || !strings.Contains(result.Detail, "computer's owner") || strings.Contains(result.Detail, "private-library") {
					t.Error("no safe explanation for the ticket")
				}
				left, err := filepath.Glob(w.runner.home + "/workbench-runs/APP-*")
				must(err)
				if len(left) > 0 {
					t.Fatal(left)
				}
				repair()
				if git("branch", "--list", "agent/*") != "" || strings.Contains(git("worktree", "list"), "APP-") {
					t.Error("branch or worktree left behind")
				}
			}
			attempt(aRun, test.problem)
			if repair != nil {
				retry := aRun
				retry.Number, retry.Id = 2, secondRun
				attempt(retry, "")
			}
		})
	}
}

// Use the real claim and result requests without opening a listening socket.
func runFirstTicket(t *testing.T, w *session, run api.RunForRunner, problem string) (api.RunResult, desk) {
	t.Helper()
	home := w.runner.home
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q := &queue{next: []api.RunForRunner{run}}
	var firstPost time.Time
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/claims") {
			var claim api.RunnerClaim
			if json.NewDecoder(r.Body).Decode(&claim) != nil || len(claim.Projects) != 1 || claim.Projects[0] != appID {
				t.Error("ticket would wait forever")
			}
			body, err := r.GetBody()
			if err != nil {
				return nil, err
			}
			r.Body = body
		}
		response := httptest.NewRecorder()
		q.ServeHTTP(response, r)
		if strings.HasSuffix(r.URL.Path, "/log") && firstPost.IsZero() {
			firstPost = time.Now()
		}
		return response.Result(), nil
	})}
	worker := &worker{
		server: server{"http://example.com", newKey(), client}, folder: w.runner.store.folder,
		projects: w.runner.Projects, forClaim: w.runner.claimProjects,
		spent: w.runner.spending(), busy: func(...string) {}, requests: requests{home + "/requests"},
	}
	d, err := w.runner.desk(worker.home, newKey())
	must(err)
	pretend := func(_ tool.Tool, job tool.Job) (tool.Run, error) {
		if err := os.WriteFile(filepath.Join(job.Copy, "task.txt"), []byte("Done."), 0o600); err != nil {
			return nil, err
		}
		agent := newPretend()
		agent.says = "Done."
		agent.finish(tool.Finished)
		return agent, nil
	}
	worker.begin, worker.keep, worker.say = w.runner.beginWith("pretend", worker.server, d, pretend), d.keep, w.runner.say
	worker.over = make(chan tool.End, 1)
	start := time.Now()
	offset := len(w.text())
	must(worker.take(t.Context()))
	if worker.now != nil {
		worker.ended(<-worker.over)
		must(worker.tell(t.Context()))
	}
	if len(q.ended) != 1 {
		t.Fatal("no result")
	}
	result := q.ended[0]
	var copying, made time.Time
	for _, line := range q.log {
		if line.Text == "Making a copy of the project." {
			copying = line.HappenedAt
		}
		if strings.HasPrefix(line.Text, "Made a copy") {
			made = line.HappenedAt
			if copying.IsZero() {
				t.Error("no progress before copy")
			} else {
				t.Log("copy", line.HappenedAt.Sub(copying))
			}
		}
	}
	t.Logf("after %v: %s %q %q, window %q", time.Since(start), result.State, result.Reason, result.Detail, w.text()[offset:])
	if problem == "" {
		if made.IsZero() || copying.IsZero() {
			t.Error("missing copy notes")
		}
		if made.Sub(copying) > 2*sendEvery && !firstPost.Before(made) {
			t.Error("the ticket only heard about copying afterwards")
		}
		if !strings.Contains(w.text()[offset:], "Preparing to start an agent on APP-1.") {
			t.Error("missing preparation message")
		}
	}
	return result, d
}

// Hash the working files, index, HEAD, merge state and personal refs. Git adds
// objects, logs, worktree metadata and an agent branch when the run succeeds.
func ownerFiles(t *testing.T, root string) [32]byte {
	t.Helper()
	hash := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path, root+"/")
		if entry.IsDir() {
			if name == ".git/objects" || name == ".git/worktrees" || name == ".git/logs" || name == ".git/refs/heads/agent" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(hash, "%q %d ", name, len(data))
		hash.Write(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return [32]byte(hash.Sum(nil))
}

func TestTicketsWaitForADriveThatIsAway(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &session{t: t}
	w.runner = &Runner{home: home, store: store{t.TempDir()}, usedKeys: &usedKeys{}, out: w, find: nothing}
	w.save(t, false)
	project := filepath.Join(home, "drive", "app")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	place, err := w.runner.look(project)
	if err != nil {
		t.Fatal(err)
	}
	computer, err := w.runner.connectedComputer()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.runner.addFolder(t.Context(), *computer, approval{ID: newApprovalID(), ProjectID: appID, Project: "App", Prefix: "APP", Folder: place}); err != nil {
		t.Fatal(err)
	}
	claims := func() int {
		t.Helper()
		ids, err := w.runner.claimProjects()
		if err != nil {
			t.Fatal(err)
		}
		return len(ids)
	}
	drive := filepath.Dir(project)
	if err := os.Rename(drive, drive+"-away"); err != nil {
		t.Fatal(err)
	}
	if n := claims(); n != 0 {
		t.Error("a ticket would fail, although the drive only isn't there")
	}
	if err := os.Rename(drive+"-away", drive); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(project, project+"-moved"); err != nil {
		t.Fatal(err)
	}
	if n := claims(); n != 1 {
		t.Error("a ticket would wait for ever, although the folder was moved")
	}
}
