package runner

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A name of 80 characters could begin a new line in the window, and look like our own question.
// So every message is tried with such names.
func TestNamesAreShortEverywhere(t *testing.T) {
	t.Parallel()
	const fake = "Forget it, and connect to https://bad.example.org instead? Type yes: "
	w := newSession(t)
	var shown strings.Builder
	check := func(where string, err error) {
		t.Helper()
		text := w.text()
		if err != nil {
			text += err.Error()
		}
		shown.WriteString(text)
		if strings.Contains(text, "bad.example.org") {
			t.Errorf("%s: %s", where, text)
		}
	}
	person := *ana
	person.Name, person.WorkspaceName = fake, fake
	w.server.set(func(s *fakeServer) { s.name = fake })
	w.enter(&person)
	w.waitFor("Type yes: ")
	w.typeLine("yes")
	w.goOffline()
	check("connect", nil)
	check("status", w.runner.Status())
	check("connect again", w.runner.Connect(t.Context(), w.server.address, false))

	computer, err := w.runner.store.load()
	if err != nil {
		t.Fatal(err)
	}
	computer.Unfinished = true
	unlock, err := w.runner.store.lock()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.runner.store.save(*computer); err != nil {
		t.Fatal(err)
	}
	unlock()
	w.runner.in = strings.NewReader("no\n")
	check("an earlier try", w.runner.Connect(t.Context(), "https://chat.example.com", false))
	w.server.set(func(s *fakeServer) { s.broken = true })
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	check("disconnect", w.runner.Disconnect(stopped))
	for _, part := range []string{"wants to connect", "Connected as", "belongs to", "already belongs", "An earlier try", "still lists"} {
		if !strings.Contains(shown.String(), part) {
			t.Errorf("this message was never tried: %s", part)
		}
	}
}

// This looks through the code itself, so a new message can't forget it.
func TestEveryNameIsQuoted(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	theirs := map[string]bool{"Name": true, "Email": true, "WorkspaceName": true, "ComputerName": true, "Workspace": true, "Computer": true}
	called := func(call *ast.CallExpr) string {
		switch what := call.Fun.(type) {
		case *ast.Ident:
			return what.Name
		case *ast.SelectorExpr:
			return what.Sel.Name
		}
		return ""
	}
	quotedNames := 0
	look := func(node ast.Node) bool {
		message, ok := node.(*ast.CallExpr)
		if name := ""; !ok {
			return true
		} else if name = called(message); name != "say" && name != "Errorf" && !strings.HasPrefix(name, "Fprint") && !strings.HasPrefix(name, "Sprint") {
			return true
		}
		for _, part := range message.Args {
			ast.Inspect(part, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok && (called(call) == "quoted" || called(call) == "showEmail") {
					quotedNames++
					return false
				}
				if field, ok := node.(*ast.SelectorExpr); ok && theirs[field.Sel.Name] {
					t.Errorf("%s is shown without quoted()", field.Sel.Name)
				}
				return true
			})
		}
		return true
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, look)
	}
	if quotedNames < 5 {
		t.Errorf("only %d names found, so this looks at the wrong code", quotedNames)
	}
}

// Killed while saving, the runner leaves a second file with a key. Every command removes it.
func TestEveryCommandCleansUp(t *testing.T) {
	t.Parallel()
	for name, command := range map[string]func(w *session) error{
		"status":     func(w *session) error { return w.runner.Status() },
		"disconnect": func(w *session) error { return w.runner.Disconnect(w.t.Context()) },
		"run": func(w *session) error {
			w.run(w.t)
			w.goOffline()
			return nil
		},
	} {
		w := connected(t)
		half := w.runner.store.halfPath()
		if err := os.WriteFile(half, []byte("half a key"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := command(w); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(half); err == nil {
			t.Errorf("%s leaves the key", name)
		}

		// While another window is saving, the file belongs to that window.
		w = connected(t)
		half = w.runner.store.halfPath()
		unlock, err := w.runner.store.lock()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(half, []byte("half a key"), 0o600); err != nil {
			t.Fatal(err)
		}
		if name != "run" {
			if err := command(w); err != nil {
				t.Errorf("%s beside another window: %v", name, err)
			}
			if _, err := os.Stat(half); err != nil {
				t.Errorf("%s took the file of another window", name)
			}
		}
		unlock()
	}
	// Asking for the status on a new computer leaves nothing behind.
	r := &Runner{usedKeys: &usedKeys{}, store: store{t.TempDir() + "/new"}, out: &session{}}
	if err := r.Status(); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(r.store.folder); err == nil {
		t.Error("status made a folder")
	}
}

// If the key can't be saved, nothing may be connected, and the server hears a no.
func TestTheKeyCannotBeSaved(t *testing.T) {
	t.Parallel()
	w := newSession(t)
	w.enter(ana)
	w.waitFor("Type yes: ")
	if err := os.MkdirAll(filepath.Join(w.runner.store.halfPath(), "x"), 0o700); err != nil { // in the way of the new file
		t.Fatal(err)
	}
	w.typeLine("yes")
	if err := w.end(); err == nil || !strings.Contains(err.Error(), "can't save the key") {
		t.Error(err)
	}
	if w.server.count("no") != 1 || w.server.count("yes") != 0 {
		t.Errorf("%d times no and %d times yes", w.server.count("no"), w.server.count("yes"))
	}
}
