package runner

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/api"
)

const (
	isFolderQuestion = `"kind":"folderQuestion"`
	saysNo           = `{"kind":"answer","yes":false}`
)

type roundTrip func(*http.Request) (*http.Response, error)

func (do roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return do(r) }

// ending waits for the end and returns the reason and the text of the last message.
func (w *session) ending() (reason, text string) {
	w.t.Helper()
	err := w.end()
	all := w.lines()
	last := all[len(all)-1]
	reason, text = fmt.Sprint(last["reason"]), fmt.Sprint(last["text"])
	if last["kind"] != "ended" || (err == nil) != (reason == "done" || reason == "stopped") {
		w.t.Errorf("err=%v %v", err, all)
	}
	if strings.Contains(text, "workbench-runner") || strings.Contains(text, "window") {
		w.t.Errorf("this is for a terminal: %s", text)
	}
	return reason, text
}

// The question carries everything that the terminal says, and the yes counts as there.
func TestTheAppAllowsAFolder(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	old := gitProject(t, filepath.Join(w.runner.home, "old"))
	if err := w.allow("APP", old, "yes"); err != nil {
		t.Fatal(err)
	}
	w.shown.Reset()
	link := filepath.Join(w.runner.home, "link") // the question names the real folder
	if err := os.Symlink(project, link); err != nil {
		t.Fatal(err)
	}
	w.startApp(t, "allow", "app", link)
	w.waitFor(isFolderQuestion)
	if path, _ := w.runner.Folder(appID); path != old {
		t.Errorf("before the yes: %q", path)
	}
	w.typeLine(saysYes)
	if reason, text := w.ending(); reason != "done" || text != "Done." {
		t.Error(reason, text)
	}
	want := map[string]any{"kind": "folderQuestion", "server": w.server.address, "prefix": "APP", "project": "Web app", "workspace": "Acme",
		"folder": project, "instead": old, "people": []any{"Bo"}, "name": "web-app"}
	if got := w.lines(); len(got) != 2 || fmt.Sprint(got[0]) != fmt.Sprint(want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if path, err := w.runner.Folder(appID); err != nil || path != project {
		t.Errorf("%q %v", path, err)
	}
	if sent := w.server.folders(); len(sent) != 1 || sent[0].Name != "web-app" {
		t.Errorf("the server knows %+v", sent)
	}
}

// Without a yes to the open question, nothing is allowed.
func TestTheAppAllowsNothing(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		reason string
		do     func(w *session, project string)
	}{
		"a no":            {"refused", func(w *session, _ string) { w.typeLine(saysNo) }},
		"no word":         {"refused", func(w *session, _ string) { w.typeLine(`{"kind":"answer"}`) }},
		"yes as a text":   {"stopped", func(w *session, _ string) { w.typeLine(`{"kind":"answer","yes":"true"}`); w.keyboard.Close() }},
		"stop":            {"stopped", func(w *session, _ string) { w.typeLine(`{"kind":"stop"}`) }},
		"the app is gone": {"stopped", func(w *session, _ string) { w.keyboard.Close() }},
		"another folder takes its place": {"badFolder", func(w *session, project string) {
			if err := os.Rename(project, project+"-2"); err != nil {
				w.t.Error(err)
			}
			gitProject(w.t, project)
			w.typeLine(saysYes)
		}},
		"disconnected in the meantime": {"disconnected", func(w *session, _ string) {
			if err := w.runner.store.remove(); err != nil {
				w.t.Error(err)
			}
			w.typeLine(saysYes)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, project := withFolders(t)
			w.t = t
			w.startApp(t, "allow", "APP", project)
			w.waitFor(isFolderQuestion)
			one.do(w, project)
			if reason, text := w.ending(); reason != one.reason || strings.Contains(text, "connected.") && reason == "refused" {
				t.Error(reason, text)
			}
			if path, err := w.runner.Folder(appID); err == nil {
				t.Errorf("allowed: %s", path)
			}
		})
	}
}

// A yes before the question, such as one for an older question, doesn't count.
func TestAnEarlyYesAllowsNothing(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	asked, goOn := make(chan bool), make(chan bool)
	transport := w.runner.transport
	w.runner.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/projects/") {
			asked <- true
			<-goOn
		}
		return transport.RoundTrip(r)
	})
	w.startApp(t, "allow", "APP", project)
	<-asked
	w.typeLine(saysYes)
	w.typeLine("") // the pipe takes this only when the first line has been dealt with
	goOn <- true
	w.waitFor(isFolderQuestion)
	w.typeLine(saysNo)
	if reason, _ := w.ending(); reason != "refused" {
		t.Error(reason)
	}
	if path, err := w.runner.Folder(appID); err == nil {
		t.Errorf("allowed: %s", path)
	}
}

// What can't be allowed never gets as far as a question.
func TestTheAppIsNotAskedForNothing(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		reason string
		path   func(w *session, project string) string
	}{
		"the home folder": {"badFolder", func(w *session, _ string) string { return w.runner.home }},
		"no Git project":  {"badFolder", func(_ *session, project string) string { return filepath.Dir(project) }},
		"no folder":       {"badFolder", func(_ *session, project string) string { return project + "-2" }},
		"no such project": {"error", func(w *session, project string) string {
			w.server.set(func(s *fakeServer) { s.project = nil })
			return project
		}},
		"no server": {"error", func(w *session, project string) string {
			w.server.set(func(s *fakeServer) { s.broken = true })
			return project
		}},
		"not connected": {"notConnected", func(w *session, project string) string {
			if err := w.runner.store.remove(); err != nil {
				w.t.Error(err)
			}
			return project
		}},
	} {
		w, project := withFolders(t)
		w.startApp(t, "allow", "APP", one.path(w, project))
		if reason, _ := w.ending(); reason != one.reason || len(w.lines()) != 1 {
			t.Errorf("%s: %v", name, w.lines())
		}
	}
}

func TestTheAppListsAndForbids(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	list := func(want []any) {
		t.Helper()
		w.shown.Reset()
		w.startApp(t, "folders")
		if reason, _ := w.ending(); reason != "done" {
			t.Error(reason)
		}
		if got := w.lines(); len(got) != 2 || got[0]["kind"] != "folders" || got[0]["server"] != w.server.address || got[0]["workspace"] != "Acme" || fmt.Sprint(got[0]["list"]) != fmt.Sprint(want) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	}
	list([]any{})
	if !strings.Contains(w.text(), `"list":[]`) {
		t.Errorf("not an empty list: %s", w.text())
	}
	w.runner.app = nil // the terminal is another program
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	one := map[string]any{"prefix": "APP", "project": "Web app", "folder": project, "problem": ""}
	list([]any{one})
	if err := os.Rename(project, project+"-2"); err != nil {
		t.Fatal(err)
	}
	one["problem"] = "This folder doesn't exist. Check the path and try again."
	list([]any{one})

	// Forbidding works without the server too, and then says that the page is behind.
	w.server.set(func(s *fakeServer) { s.broken = true })
	w.startApp(t, "forbid", "APP")
	if reason, text := w.ending(); reason != "done" || !strings.Contains(text, "The page may show an older list") {
		t.Error(reason, text)
	}
	w.server.set(func(s *fakeServer) { s.broken = false })
	list([]any{})
	w.startApp(t, "forbid", "APP")
	if reason, _ := w.ending(); reason != "error" {
		t.Error(reason)
	}
}

// The person picks a project in the app's window, so the list also has those without a folder.
func TestTheAppOffersProjects(t *testing.T) {
	t.Parallel()
	w, project := withFolders(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	app := map[string]any{"prefix": "APP", "project": "Web app", "folder": project, "problem": ""}
	ops := map[string]any{"prefix": "OPS", "project": "Ops x", "folder": "", "problem": ""}
	show := func(want []any, text string) {
		t.Helper()
		w.shown.Reset()
		w.startApp(t, "folders")
		if reason, got := w.ending(); reason != "done" || !strings.Contains(got, text) {
			t.Error(reason, got)
		}
		if got := w.lines()[0]["list"]; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
	}
	w.server.set(func(s *fakeServer) {
		s.projects = []api.RunnerChoice{{Id: appID, Name: "Web app", Prefix: "APP"}, {Id: "ops", Name: "Ops\nx", Prefix: "OPS"}}
	})
	show([]any{app, ops}, "Done.")
	if ids, err := w.runner.Projects(); err != nil || len(ids) != 1 {
		t.Errorf("being offered is no approval: %v %v", ids, err)
	}
	// The owner can't see the project any more, but can still forbid its folder.
	w.server.set(func(s *fakeServer) { s.projects = s.projects[1:] })
	show([]any{app, ops}, "Done.")
	w.server.set(func(s *fakeServer) { s.broken = true })
	show([]any{app}, "only the allowed folders")
}
