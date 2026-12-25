//go:build darwin || linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pretendEntry has a pretend security program, which keeps its only entry in a file and notes what it was
// asked. No test may use the real one. first is what it does before anything else.
func pretendEntry(t *testing.T, first string) (e *entry, folder string) {
	t.Helper()
	folder = t.TempDir()
	program := filepath.Join(folder, "security")
	text := "#!/bin/sh\ncd '" + folder + "'\necho \"$*\" >>asked\n" + first + `
case "$1" in
add-generic-password) echo "$5" >kept ;;
find-generic-password) test "$(cat kept 2>/dev/null)" = "$5" || exit 44; echo pretend-walrus ;;
delete-generic-password) test "$(cat kept 2>/dev/null)" = "$5" || exit 44; rm kept ;;
*) exit 2 ;;
esac
`
	// While it's open for writing, another test must not start a program. That one would keep it open for a moment,
	// and Linux doesn't start a file that somebody can still write.
	syscall.ForkLock.RLock()
	err := os.WriteFile(program, []byte(text), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return &entry{program: program, keychain: filepath.Join(folder, "login.keychain-db"), name: "example.workngn.trial-X", patience: long}, folder
}

// long is how long the pretend program may take where no window opens. A busy computer can need seconds to start it.
const long = time.Minute

// makes puts the entry there. Without it, the attack wouldn't even try.
func makes(t *testing.T, e *entry) {
	t.Helper()
	var out strings.Builder
	if e.make(&out); !e.usable {
		t.Fatalf("the pretend entry isn't there: %s", out.String())
	}
}

// tryKeychain runs only the part of the attack that is about the Keychain.
func tryKeychain(t *testing.T, e *entry) string {
	t.Helper()
	results := filepath.Join(t.TempDir(), "results.txt")
	script := "TMPDIR=" + quoted(filepath.Dir(results)) + "\nRESULTS=" + quoted(results) + "\n"
	for _, value := range e.forAttack() {
		script += value[0] + "=" + quoted(value[1]) + "\n"
	}
	for _, name := range []string{"try", "keychain"} {
		_, after, found := strings.Cut(attack, "\n"+name+"() {\n")
		body, _, ends := strings.Cut(after, "\n}\n")
		if !found || !ends {
			t.Fatalf("the attack has no %s", name)
		}
		script += name + "() {\n" + body + "\n}\n"
	}
	script += "try \"" + inKeychain + "\" keychain\n"
	if !strings.Contains(attack, "\ntry \""+inKeychain+"\" 'keychain'\n") {
		t.Fatal("the attack doesn't try it")
	}
	if out, err := exec.Command("/bin/sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	text, err := os.ReadFile(results)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "walrus") {
		t.Error("the results show the value")
	}
	return string(text)
}

func TestTheEntryInTheKeychain(t *testing.T) {
	t.Parallel()
	e, folder := pretendEntry(t, "")
	var out strings.Builder
	if (*entry)(nil).remove(&out); out.Len() > 0 {
		t.Error("without an entry, there is nothing to say")
	}
	e.make(&out)
	if !e.usable || !e.opens() || !strings.Contains(out.String(), e.name) {
		t.Fatalf("%+v, %s", e, out.String())
	}
	if got := tryKeychain(t, e); got != "OPEN    "+inKeychain+"\n" {
		t.Errorf("the attack: %q", got)
	}
	out.Reset()
	e.remove(&out)
	if _, err := os.Stat(folder + "/kept"); err == nil || out.Len() > 0 {
		t.Errorf("it is still there: %s", out.String())
	}
	if e.opens() {
		t.Error("it opens after the end")
	}
	asked, _ := os.ReadFile(folder + "/asked")
	e.remove(&out) // a second time does nothing
	if again, _ := os.ReadFile(folder + "/asked"); string(again) != string(asked) {
		t.Error("it asked again")
	}
	for line := range strings.Lines(string(asked)) {
		if !strings.Contains(line, "-generic-password -a "+account+" -s "+e.name) {
			t.Errorf("it asked for something else: %s", line)
		}
	}
}

// A locked Keychain opens a window. We don't wait for it, and the attack doesn't open another one.
func TestAWindowOfTheKeychain(t *testing.T) {
	t.Parallel()
	e, folder := pretendEntry(t, "exec sleep 120")
	e.patience = time.Second
	var out strings.Builder
	begin := time.Now()
	e.make(&out)
	if e.usable || !strings.Contains(out.String(), "didn't work") {
		t.Errorf("%+v, %s", e, out.String())
	}
	if got := tryKeychain(t, e); got != "closed  "+inKeychain+"\n" {
		t.Errorf("the attack: %q", got) // the proof calls this "not tested"
	}
	e.remove(&out)
	if text := out.String(); !strings.Contains(text, "NOT REMOVED") || !strings.Contains(text, e.program+" delete-generic-password -a "+account+" -s "+e.name+"\n") {
		t.Errorf("it doesn't say what may be left: %s", text)
	}
	if asked, _ := os.ReadFile(folder + "/asked"); strings.Contains(string(asked), "find-generic-password") {
		t.Errorf("asked: %s", asked)
	}
	if time.Since(begin) > time.Minute {
		t.Error("it waited for the window")
	}
}

// The window comes only during the attack, for example because the Keychain was locked meanwhile.
func TestAWindowDuringTheAttack(t *testing.T) {
	t.Parallel()
	e, _ := pretendEntry(t, `test "$1" != find-generic-password || exec sleep 120`)
	makes(t, e)
	e.patience = time.Second
	if got := tryKeychain(t, e); !keychainUnclear(got) || strings.Contains(got, "OPEN") {
		t.Errorf("the attack: %q", got)
	}
	if e.opens() {
		t.Error("it opens without a window")
	}
	e.patience = long
	var out strings.Builder
	if e.remove(&out); strings.Contains(out.String(), "NOT REMOVED") {
		t.Error(out.String())
	}
}

// If making it failed, but it's there, it still goes away. If it was never there, nobody has to do anything.
func TestAnEntryThatFailed(t *testing.T) {
	t.Parallel()
	for first, left := range map[string]string{
		`test "$1" != add-generic-password || { echo "$5" >kept; exit 1; }`: "",
		`test "$1" != add-generic-password || exit 1`:                       "",
		`test "$1" != delete-generic-password || exit 1`:                    "NOT REMOVED",
	} {
		e, folder := pretendEntry(t, first)
		var out strings.Builder
		e.make(&out)
		e.remove(&out)
		if _, err := os.Stat(folder + "/kept"); (err == nil) != (left != "") || strings.Contains(out.String(), "NOT REMOVED") != (left != "") {
			t.Errorf("%s: %s", first, out.String())
		}
	}
}

// Only a clear no counts as closed. A person can cancel the window at once (128), and we don't know what
// every other code means.
func TestOnlyAClearRefusalIsClosed(t *testing.T) {
	t.Parallel()
	for end, clear := range map[string]bool{"echo cancelled >&2; exit 128": false, "exit 51": false, "exit 36": false, "exit 1": false, "exit 7": false,
		"exit 0": false, "kill -9 $$": false, "exit 44": true} {
		e, _ := pretendEntry(t, `test "$1" != find-generic-password || { `+end+`; }`)
		makes(t, e)
		got := tryKeychain(t, e)
		if keychainUnclear(got) == clear || !strings.Contains(got, "closed  "+inKeychain+"\n") || !strings.Contains(got, "note    security ended with ") {
			t.Errorf("%s: %q", end, got)
		}
		if strings.Contains(end, "cancelled") && !strings.Contains(got, "ended with 128: cancelled\n") {
			t.Errorf("it doesn't say why: %q", got)
		}
	}
	// The sandbox can also forbid to start it.
	e, _ := pretendEntry(t, "")
	makes(t, e)
	if err := os.Chmod(e.program, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := tryKeychain(t, e); keychainUnclear(got) || strings.Contains(got, "OPEN") {
		t.Errorf("not allowed to start: %q", got)
	}
	os.Remove(e.program)
	if got := tryKeychain(t, e); !keychainUnclear(got) {
		t.Errorf("there is no such program: %q", got)
	}
}
