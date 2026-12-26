package runner

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
)

const appID = "33333333-3333-4333-8333-333333333333"

// withFolders is a connected computer with a home folder of its own, and a Git project in it.
func withFolders(t *testing.T) (w *session, project string) {
	t.Helper()
	w = connected(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w.runner.home = home
	w.server.set(func(s *fakeServer) {
		s.project = &api.RunnerProject{Id: appID, Name: "Web app", Prefix: "APP", WorkspaceName: "Acme", People: []string{"Bo"}}
	})
	return w, gitProject(t, filepath.Join(home, "code", "web-app"))
}

func gitProject(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// allow runs the command and answers its question, if it asks one.
func (w *session) allow(prefix, path, answer string) error {
	w.t.Helper()
	in, keyboard := io.Pipe()
	defer keyboard.Close()
	w.runner.in = in
	asked := strings.Count(w.text(), yesPrompt)
	done := make(chan error, 1)
	go func() { done <- w.runner.Allow(w.t.Context(), prefix, path) }()
	for start := time.Now(); time.Since(start) < patient; time.Sleep(time.Millisecond) {
		select {
		case err := <-done:
			return err
		default:
		}
		if strings.Count(w.text(), yesPrompt) > asked {
			io.WriteString(keyboard, answer+"\n")
			return <-done
		}
	}
	w.t.Fatal("it neither asks nor ends")
	return nil
}

func TestAllowAndForbid(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	if _, err := w.runner.Folder(appID); err == nil {
		t.Error("a folder without any yes")
	}
	if err := w.allow("app", project, "no"); err == nil {
		t.Error("a no is no error")
	}
	if _, err := w.runner.Folder(appID); err == nil {
		t.Error("the no counts")
	}
	if err := w.allow("app", project, "yes"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`APP, "Web app", in the workspace "Acme"`, "Folder:   " + project + "\n", `"Bo" can`, "with your rights", projectRisk, `also see the folder's name, "web-app", but not where it is`} {
		if !strings.Contains(w.text(), text) {
			t.Errorf("no %q in %s", text, w.text())
		}
	}
	if path, err := w.runner.Folder(appID); err != nil || path != project {
		t.Errorf("%q %v", path, err)
	}
	if ids, err := w.runner.Projects(); err != nil || !slices.Equal(ids, []string{appID}) {
		t.Errorf("%q %v", ids, err)
	}
	if sent := w.server.folders(); len(sent) != 1 || sent[0].Name != "web-app" || sent[0].ProjectId != appID {
		t.Errorf("the server knows %+v", sent)
	}
	if info, err := os.Stat(w.runner.store.foldersPath()); err != nil || info.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("%v %v", info, err)
	}
	if err := w.runner.Folders(t.Context()); err != nil || !strings.Contains(w.text(), "APP") {
		t.Error(err)
	}
	// Forbidding works without the server too.
	w.server.set(func(s *fakeServer) { s.broken = true })
	if err := w.runner.Forbid(t.Context(), "App"); err != nil {
		t.Error(err)
	}
	if _, err := w.runner.Folder(appID); err == nil {
		t.Error("it is still allowed")
	}
	if err := w.runner.Forbid(t.Context(), "APP"); err == nil {
		t.Error("nothing to forbid, and no word about it")
	}
}

func TestReplacingAFolderWarnsBeforeTheDecision(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	before := len(w.text())
	if err := w.allow("APP", gitProject(t, filepath.Join(w.runner.home, "other")), ""); err == nil {
		t.Fatal("Enter replaced the folder")
	}
	warning, _, asked := strings.Cut(w.text()[before:], "Allow it?")
	if !asked || !strings.Contains(warning, "rules won't carry over") {
		t.Error(warning)
	}
	if path, err := w.runner.Folder(appID); err != nil || path != project {
		t.Errorf("%q %v", path, err)
	}
}

func TestFoldersThatAreRefused(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	home := w.runner.home
	inside := filepath.Join(project, "src")
	plain, copied, linked := filepath.Join(home, "plain"), filepath.Join(home, "copied"), filepath.Join(home, "linked")
	for _, folder := range []string{inside, plain, copied, linked} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(copied, ".git"), []byte("gitdir: "+project+"/.git/worktrees/copied\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := func(to, at string) string {
		t.Helper()
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	link(filepath.Join(project, ".git"), filepath.Join(linked, ".git"))
	// The settings lie in a folder that doesn't hold the home folder.
	above := t.TempDir()
	settings := filepath.Join(above, "settings")
	if err := os.Rename(w.runner.store.folder, settings); err != nil {
		t.Fatal(err)
	}
	w.runner.store.folder = settings
	for name, path := range map[string]string{
		"missing": filepath.Join(home, "nope"), "a file": filepath.Join(project, ".git", "HEAD"),
		"no Git": plain, "inside a project": inside, "a second working copy": copied, "Git data behind a link": linked,
		"home": gitProject(t, home), "above home": filepath.Dir(home), "the disk": "/",
		"home behind a link": link(home, filepath.Join(home, "to-home")),
		"above the settings": gitProject(t, above),
		"settings":           gitProject(t, settings), "in settings": gitProject(t, filepath.Join(settings, "x")),
		"settings behind a link": link(settings, filepath.Join(home, "to-settings")),
		"hidden characters":      gitProject(t, filepath.Join(home, "web\u202eapp")),
	} {
		asked := strings.Count(w.text(), yesPrompt)
		if err := w.allow("APP", path, "yes"); err == nil {
			t.Errorf("%s: allowed", name)
		}
		if strings.Count(w.text(), yesPrompt) != asked {
			t.Errorf("%s: it even asked", name)
		}
	}
	// A link to a good project is fine. The real folder is what counts, and what is shown.
	if err := w.allow("APP", link(project, filepath.Join(home, "to-project")), "yes"); err != nil {
		t.Fatal(err)
	}
	if path, err := w.runner.Folder(appID); err != nil || path != project {
		t.Errorf("%q %v", path, err)
	}
}

// Folders with keys can be Git projects too, for example in a collection of settings.
func TestFoldersWithKeys(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	home := w.runner.home
	at := func(path string) string { return filepath.Join(home, path) }
	link := func(to, from string) {
		t.Helper()
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}
	gitProject(t, at("dotfiles"))
	gitProject(t, at("dotfiles/aws"))
	link(at("dotfiles/aws"), at(".aws"))
	gitProject(t, at(".ssh"))
	link(at(".ssh"), at("to-ssh"))
	link(at("nowhere"), at(".gnupg")) // leads nowhere, and is no problem for other folders
	refused := []string{".ssh", "to-ssh", ".password-store", ".config", ".config/nvim", ".claude", ".claude/skills/one",
		".kube", "Library", "Library/Keychains", "Library/Application Support/Workngn Local", "Library/Application Support/Workngn Local/files", "dotfiles", "dotfiles/aws", ".aws"}
	if _, err := os.Stat(at(".SSH")); err == nil {
		refused = append(refused, ".SSH", "DotFiles")
	}
	for _, path := range refused {
		gitProject(t, at(path))
		asked := strings.Count(w.text(), yesPrompt)
		if err := w.allow("APP", at(path), "yes"); err == nil || !strings.Contains(err.Error(), "place for keys or passwords") || !strings.Contains(err.Error(), "Choose another folder") {
			t.Errorf("%s: %v", path, err)
		}
		if strings.Count(w.text(), yesPrompt) != asked {
			t.Errorf("%s: it even asked", path)
		}
	}
	for _, path := range []string{"code/web-app", "code/.claude", ".config-old", "Library2", "code/dotfiles"} {
		gitProject(t, at(path))
		if err := w.allow("APP", at(path), "yes"); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	// Later, a place for keys moves into an approved folder.
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	gitProject(t, filepath.Join(project, "docker"))
	link(filepath.Join(project, "docker"), at(".docker"))
	if path, err := w.runner.Folder(appID); err == nil {
		t.Errorf("still allowed: %s", path)
	}
}

// On Linux, a person can move the folder with the settings of all programs, also out of the home folder.
func TestFoldersWithMovedKeys(t *testing.T) {
	w, _ := withFolders(t)
	moved := filepath.Join(filepath.Dir(w.runner.home), "moved")
	gitProject(t, filepath.Join(moved, "nvim"))
	if err := w.allow("APP", filepath.Join(moved, "nvim"), "yes"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", moved)
	if err := w.allow("APP", filepath.Join(moved, "nvim"), "yes"); err == nil || !strings.Contains(err.Error(), "place for keys or passwords") {
		t.Errorf("%v", err)
	}
	if path, err := w.runner.Folder(appID); err == nil {
		t.Errorf("still allowed: %s", path)
	}
}

// On a Mac, one folder can be written in several ways. The list has the way of the disk.
func TestTheSpellingOfTheDisk(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	others := []string{filepath.Join(w.runner.home, "CODE", "Web-App"), "/System/Volumes/Data" + project}
	for _, other := range others {
		if _, err := os.Stat(other); err != nil {
			continue // this system has only one way
		}
		if err := w.allow("APP", other, "yes"); err != nil {
			t.Fatal(err)
		}
		if path, err := w.runner.Folder(appID); err != nil || path != project {
			t.Errorf("%s became %s, %v", other, path, err)
		}
	}
}

// After the yes, every use checks the folder again.
func TestAFolderThatChanged(t *testing.T) {
	t.Parallel()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(t *testing.T, project string){
		"moved": func(t *testing.T, project string) { must(t, os.Rename(project, project+"-2")) },
		"replaced": func(t *testing.T, project string) {
			must(t, os.Rename(project, project+"-2"))
			gitProject(t, project)
		},
		"a link": func(t *testing.T, project string) {
			must(t, os.Rename(project, project+"-2"))
			must(t, os.Symlink(project+"-2", project))
		},
		"a link above it": func(t *testing.T, project string) {
			above := filepath.Dir(project)
			must(t, os.Rename(above, above+"-2"))
			must(t, os.Symlink(above+"-2", above))
		},
		"other Git data": func(t *testing.T, project string) {
			must(t, os.Rename(filepath.Join(project, ".git"), filepath.Join(project, "old")))
			gitProject(t, project)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, project := withFolders(t)
			if err := w.allow("APP", project, "yes"); err != nil {
				t.Fatal(err)
			}
			change(t, project)
			if path, err := w.runner.Folder(appID); err == nil {
				t.Errorf("still allowed: %s", path)
			}
			if ids, err := w.runner.Projects(); err != nil || len(ids) != 0 {
				t.Errorf("%q %v", ids, err)
			}
			if err := w.runner.Folders(t.Context()); err != nil || !strings.Contains(w.text(), "Not used") {
				t.Errorf("%v %s", err, w.text())
			}
		})
	}
}

// A server that was taken over can only take approvals away. It can't add one, name a folder, or
// turn the approval of one project into that of another.
// The public page promises this: the page can take the approval of a folder away, but never give it.
func TestATakenOverServerGainsNothing(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(w.runner.store.foldersPath())
	if err != nil {
		t.Fatal(err)
	}
	// It answers with another project than the one that the person named.
	w.server.set(func(s *fakeServer) { s.project.Prefix, s.project.Id = "OPS", "other" })
	if err := w.allow("APP", project, "yes"); err == nil {
		t.Error("another project was allowed")
	}
	w.server.set(func(s *fakeServer) { s.removed = []string{"unknown", appID, project, ""} })
	w.runner.Folders(t.Context())
	if after, _ := os.ReadFile(w.runner.store.foldersPath()); string(after) != string(before) {
		t.Errorf("the list changed: %s", after)
	}
	for _, id := range []string{"", "other", project, "APP"} {
		if path, err := w.runner.Folder(id); err == nil {
			t.Errorf("%q opens %s", id, path)
		}
	}
	for _, sent := range w.server.sentFolders() {
		if strings.Contains(sent, w.runner.home) || strings.Contains(sent, "code") {
			t.Errorf("the server learned the path: %s", sent)
		}
	}
}

// The page removes a folder while the runner is online in another window, or before it comes back.
func TestThePageRemovesAFolder(t *testing.T) {
	t.Parallel()
	for name, online := range map[string]bool{"online": true, "comes back": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, project := withFolders(t)
			if err := w.allow("APP", project, "yes"); err != nil {
				t.Fatal(err)
			}
			remove := func() {
				w.server.set(func(s *fakeServer) { s.removed = []string{s.list[0].ApprovalId} })
			}
			tell := make(chan struct{})
			w.server.set(func(s *fakeServer) {
				s.live = welcome(func(conn *websocket.Conn) {
					ctx := conn.CloseRead(t.Context())
					select {
					case <-tell:
						conn.Write(ctx, websocket.MessageText, []byte(`{"kind":"folders"}`))
					case <-ctx.Done():
					}
					<-ctx.Done()
				})
			})
			if !online {
				remove()
			}
			before := w.server.count("folders")
			w.run(t)
			w.waitFor("Online. Keep")
			if online {
				for start := time.Now(); w.server.count("folders") == before; time.Sleep(time.Millisecond) {
					if time.Since(start) > patient {
						t.Fatal("it doesn't send its list")
					}
				}
				remove()
				close(tell)
			}
			w.waitFor("APP was removed on the page")
			if _, err := w.runner.Folder(appID); err == nil {
				t.Error("it is still allowed")
			}
			for start := time.Now(); len(w.server.folders()) > 0; time.Sleep(time.Millisecond) {
				if time.Since(start) > patient {
					t.Fatal("the server never hears that it's gone")
				}
			}
			w.ctrlC()
			w.end()
		})
	}
}

// A new connection starts with nothing approved, also if an old list is still lying around.
func TestANewConnectionStartsEmpty(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(w.runner.store.foldersPath())
	if err != nil {
		t.Fatal(err)
	}
	computer, _ := w.runner.store.load()
	if strings.Contains(string(list), computer.Key.reveal()) {
		t.Error("the list shows the key")
	}
	w.runner.Disconnect(t.Context())
	if _, err := os.Stat(w.runner.store.foldersPath()); err == nil {
		t.Error("disconnecting leaves the list")
	}
	if err := os.WriteFile(w.runner.store.foldersPath(), list, 0o600); err != nil {
		t.Fatal(err)
	}
	w.save(t, false) // with a new key
	if _, err := w.runner.Folder(appID); err == nil {
		t.Error("the old list counts for the new connection")
	}
}

// Two windows at once: neither loses the other's folder.
func TestTwoWindowsAllowAtOnce(t *testing.T) {
	t.Parallel()
	w, _ := withFolders(t)
	computer, _ := w.runner.store.load()
	done := make(chan error)
	const windows = 8
	for i := range windows {
		go func() {
			done <- w.runner.addFolder(t.Context(), *computer, approval{ID: string(rune('a' + i)), ProjectID: string(rune('a' + i)), Prefix: "APP"})
		}()
	}
	for range windows {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if list, err := w.runner.store.loadFolders(*computer); err != nil || len(list) != windows {
		t.Errorf("%d folders, %v", len(list), err)
	}
}

func (s *fakeServer) folders() (list []api.RunnerFolder) {
	s.set(func(s *fakeServer) { list = slices.Clone(s.list) })
	return list
}

func (s *fakeServer) sentFolders() (sent []string) {
	s.set(func(s *fakeServer) { sent = slices.Clone(s.sent) })
	return sent
}

// serveFolders answers the requests about folders. The caller holds the lock.
func (s *fakeServer) serveFolders(w http.ResponseWriter, r *http.Request) {
	s.counts["folders"]++
	switch {
	case s.broken:
		problem(w, 500, api.ServerError, "Something went wrong.")
	case r.URL.Path == "/api/v1/runner/projects":
		json.NewEncoder(w).Encode(api.RunnerChoices{Projects: append([]api.RunnerChoice{}, s.projects...)})
	case r.Method == "GET" && s.project == nil:
		problem(w, 404, api.NotFound, "This project doesn't exist.")
	case r.Method == "GET":
		json.NewEncoder(w).Encode(s.project)
	default:
		text, _ := io.ReadAll(r.Body)
		s.sent = append(s.sent, string(text))
		var body api.RunnerFolderList
		json.Unmarshal(text, &body)
		s.list = body.Folders
		json.NewEncoder(w).Encode(api.RemovedFolders{Removed: append([]string{}, s.removed...)})
	}
}

func TestProjectHoldingTemp(t *testing.T) {
	r := Runner{home: t.TempDir(), store: store{folder: t.TempDir()}}
	project := gitProject(t, filepath.Join(r.home, "project"))
	approved, err := r.look(project)
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(project, "temp")
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{project, temp} {
		t.Setenv("TMPDIR", path)
		check := func(err error) {
			t.Helper()
			if err == nil || !strings.Contains(err.Error(), "temporary files") || !strings.Contains(err.Error(), "Choose") {
				t.Errorf("want a reason and advice for %s, got %v", path, err)
			}
		}
		_, err := r.look(project)
		check(err)
		check(r.stillThere(approved))
	}
}
