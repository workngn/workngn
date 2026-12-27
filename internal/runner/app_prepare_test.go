//go:build darwin || linux

package runner

import (
	"encoding/json"
	"strings"
	"testing"

	"workbench/internal/runner/copies"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
)

func TestAppPreparation(t *testing.T) {
	for _, command := range []string{"echo ready", "echo private; echo registry >&2; exit 3"} {
		w, project, _ := aProject(t)
		if err := w.allow("APP", project, "yes"); err != nil {
			t.Fatal(err)
		}
		if _, err := w.rules(true, "main", command, "go test *", "", "", "", "", "yes"); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		w.runner.app, w.runner.out = &app{}, &out
		a, _ := w.begin(aRun)
		for event := range a.Events() {
			if strings.Contains(event.Text, "private") || strings.Contains(event.Text, "registry") {
				t.Fatal("the ticket got local output")
			}
		}
		end := a.End()
		messages := json.NewDecoder(strings.NewReader(out.String()))
		var first, next struct {
			Kind, Text string
			Tickets    []string
			Preparing  bool
		}
		if messages.Decode(&first) != nil || first.Kind != "work" || !first.Preparing || strings.Join(first.Tickets, ",") != "APP-1" {
			t.Fatalf("missing preparation status: %q", out.String())
		}
		if messages.Decode(&next) != nil || messages.More() {
			t.Fatalf("unexpected app messages: %q", out.String())
		}
		if command == "echo ready" {
			if end.State != tool.Finished || next.Kind != "work" || next.Preparing || strings.Join(next.Tickets, ",") != "APP-1" {
				t.Fatalf("missing agent status: %+v", next)
			}
			continue
		}
		const public = "It didn't start, because the command that prepares the project didn't work. The computer's owner can try it in the project, and change it in the project's rules. Then retry."
		if end.State != tool.Failed || end.Reason != "no-start" || end.Detail != public || end.Cost != 0 {
			t.Fatalf("wrong public reason for the failed run: %+v", end)
		}
		if next.Kind != "prepareFailed" || !strings.Contains(next.Text, command) || !strings.Contains(next.Text, "error 3") || strings.Count(next.Text, "private") != 2 || strings.Count(next.Text, "registry") != 2 {
			t.Fatalf("wrong preparation failure: %+v, %+v", end, next)
		}
	}
}

func TestAppWhenPrepareCannotStart(t *testing.T) {
	var out strings.Builder
	r := &Runner{home: t.TempDir(), store: store{t.TempDir()}, app: &app{}, out: &out}
	d, err := r.desk(ownFolder(r.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	d.helper = []string{r.home + "/missing"}
	err = d.install(t.Context(), copies.Copy{Name: "APP-1-1", Folder: t.TempDir(), Temp: t.TempDir()}, oneRun, "echo ready")
	if err == nil || !strings.Contains(out.String(), "echo ready") || !strings.Contains(out.String(), "prepareFailed") {
		t.Fatalf("the app got %q for %v", out.String(), err)
	}
}

func TestAppGetsOnlyTheLastLinesOfPreparation(t *testing.T) {
	var out strings.Builder
	r := &Runner{app: &app{}, out: &out}
	var last tail
	last.Write([]byte("first line\n" + strings.Repeat("another line\n", 14) + "cannot reach the registry\n"))
	err := prepared(process.End{Code: 3})
	r.tellPrepareFailure("APP-1-1", "make install", err, &last)
	var message struct{ Kind, Text string }
	if json.Unmarshal([]byte(out.String()), &message) != nil || message.Kind != "prepareFailed" {
		t.Fatalf("missing failure: %q", out.String())
	}
	for _, want := range []string{"APP-1-1", "make install", "error 3", "cannot reach the registry"} {
		if !strings.Contains(message.Text, want) {
			t.Errorf("missing %q in %q", want, message.Text)
		}
	}
	if strings.Contains(message.Text, "first line") || strings.Count(message.Text, "another line") != 14 {
		t.Error("the app should show the last 15 lines")
	}
	if end := notStarted(noCopy{err}, false); end.Detail != "" || end.Reason != "no-copy" {
		t.Errorf("unexpected ticket details: %+v", end)
	}
}
