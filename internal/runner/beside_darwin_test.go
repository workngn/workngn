package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/tool"
)

// besideLocal puts a made-up Workngn into this home folder, with one message.
func besideLocal(t *testing.T, home string) (message string) {
	t.Helper()
	message = filepath.Join(keyplaces.Local(home, "").Folder, "data", "messages")
	write(t, message, "a private message")
	write(t, filepath.Join(keyplaces.Local(home, "").Folder, "port"), "9")
	return message
}

// The prepare command does its work, and can't open the Workngn on the same computer.
func TestPrepareBesideAWorkngn(t *testing.T) {
	w, project, _ := aProject(t)
	message := besideLocal(t, w.runner.home)
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	prepare := func(run, command string, number int) (string, error) {
		if err := os.MkdirAll(filepath.Dir(d.prepareRecord(run)), 0o700); err != nil {
			t.Fatal(err)
		}
		made, err := d.prepare(t.Context(), project, api.RunForRunner{Id: run, Ticket: "APP-1", Number: number}, rules{From: "main", Prepare: command}, func(tool.Event) {})
		return made.Folder, err
	}
	folder, err := prepare(oneRun, `cat "`+message+`" >stolen; echo done >"$HOME/outside" && echo done >made`, 1)
	if err != nil {
		t.Fatal(err, w.text())
	}
	for path, want := range map[string]string{filepath.Join(folder, "stolen"): "", filepath.Join(folder, "made"): "done\n", filepath.Join(w.runner.home, "outside"): "done\n"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", filepath.Base(path), got, err)
		}
	}
	// As swift build does.
	if _, err := prepare(secondRun, "/usr/bin/sandbox-exec -p '(version 1)(allow default)' /usr/bin/true", 2); err == nil || !strings.Contains(w.text(), "swift build --disable-sandbox") {
		t.Errorf("%v: %s", err, w.text())
	}
}
