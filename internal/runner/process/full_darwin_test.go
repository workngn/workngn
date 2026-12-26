package process

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/testenv"
)

// fill makes the computer full for this program alone, so nobody else notices anything.
func fill() {
	if syscall.Setrlimit(limitPrograms, &syscall.Rlimit{Cur: 1, Max: 1}) != nil || exec.Command("/usr/bin/true").Run() == nil {
		os.Exit(9) // the test sees a lost helper
	}
}

// The limit can be reached between two looks. Then the helper must end everyone without starting
// anything, also those that it has never seen.
func TestForceOnAFullComputer(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), `trap '' INT TERM; echo $$; "$TEST" leave now; sleep 60 & echo $!; wait; sleep 60`)
	c.Helper = append(c.Helper, "full")
	r, lines := start(t, c)
	all := []Process{number(t, lines), number(t, lines), number(t, lines)}
	r.Stop() // politely first, which they ignore
	if end := r.Wait(); !end.Forced || end.HelperLost || len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
	for _, p := range all {
		gone(t, "a program", p)
	}
}

// cleanUpWhenFull ends what a record names while this program can't start any other.
func cleanUpWhenFull(path string) string {
	if err := syscall.Setrlimit(limitPrograms, &syscall.Rlimit{Cur: 1, Max: 1}); err != nil {
		return err.Error()
	}
	if exec.Command("/usr/bin/true").Run() == nil {
		return "the computer isn't full"
	}
	if left, err := CleanUp(path); err != nil || len(left) > 0 {
		return "something is left"
	}
	return "clean"
}

// When a run has used up everything, our stop must still work. On Linux, a Go program needs new
// threads now and then, and they count too. There, only the limit for each run keeps room for us.
func TestCleanUpOnAFullComputer(t *testing.T) {
	t.Parallel()
	victim := exec.Command("/bin/sleep", "60")
	victim.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // never in a group with anyone else
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	p, _, err := find(victim.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "processes.json")
	if err := create(path, record{Run: "full", Family: []Process{p}}); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command(self(), "full", path).CombinedOutput()
	if strings.TrimSpace(string(out)) != "clean" {
		t.Errorf("got %q", out)
	}
	if state, _ := victim.Process.Wait(); state == nil || !strings.Contains(state.String(), "killed") {
		t.Errorf("it ended by itself, as %v", state)
	}
}

// If a new macOS describes programs in another way, we must notice, and not see an empty computer.
func TestUnknownLayout(t *testing.T) {
	t.Parallel()
	for _, raw := range [][]byte{nil, make([]byte, 10), make([]byte, 20*infoSize)} {
		if _, _, _, err := parse(raw); err != errNoTable {
			t.Errorf("%d bytes: %v", len(raw), err)
		}
	}
}

func TestLabelOnlyInTheEnvironment(t *testing.T) {
	t.Parallel()
	label := Label + "=run-1"
	for text, want := range map[string]bool{
		"\x02\x00\x00\x00/bin/grep\x00\x00\x00grep\x00" + label + "\x00HOME=/\x00":      false,
		"\x02\x00\x00\x00/bin/grep\x00\x00\x00grep\x00x\x00HOME=/\x00" + label + "\x00": true,
		"\x01\x00\x00\x00/bin/grep\x00\x00\x00grep\x00" + label + "0\x00":               false,
		"\x09\x00\x00\x00/bin/grep\x00grep\x00":                                         false,
		"\x01\x00\x00\x00":                                                              false,
	} {
		if got := hasLabel([]byte(text), "run-1"); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// A program that has just ended has no label. Any other error means that we don't know. Not parallel, as
// it replaces the question for all.
func TestLabelCantBeRead(t *testing.T) {
	real := programStart
	defer func() { programStart = real }()
	for problem, known := range map[error]bool{syscall.ESRCH: true, syscall.EPERM: true, syscall.ENOMEM: false} {
		programStart = func(int, []byte) (uintptr, error) { return 0, problem }
		if found, err := labelled([]Process{{PID: 1 << 30}}, "nobody"); (err == nil) != known || len(found) > 0 {
			t.Errorf("%v: %v, %v", problem, found, err)
		}
	}
}

// Each of these places in a new macOS could make us end programs that aren't ours.
func TestWrongPositions(t *testing.T) {
	t.Parallel()
	entry := func(change func(set func(at, value int))) []byte {
		info := make([]byte, infoSize)
		set := func(at, value int) { binary.NativeEndian.PutUint32(info[at:], uint32(value)) }
		set(atPID, os.Getpid())
		set(atParent, os.Getppid())
		set(atGroup, syscall.Getpgrp())
		set(atUser, os.Getuid())
		binary.NativeEndian.PutUint64(info[atStart:], uint64(time.Now().Unix()))
		change(set)
		return info
	}
	if all, _, _, err := parse(entry(func(func(int, int)) {})); err != nil || len(all) != 1 {
		t.Fatalf("the right one: %v, %v", all, err)
	}
	for name, at := range map[string]int{"number": atPID, "parent": atParent, "group": atGroup, "user": atUser, "start": atStart} {
		for _, value := range []int{0, 1<<31 - 1} {
			if _, _, _, err := parse(entry(func(set func(int, int)) { set(at, value) })); err != errNoTable {
				t.Errorf("a wrong %s, %d: %v", name, value, err)
			}
		}
	}
}

// The number of the first parent stays, also when that has ended.
func TestMotherStays(t *testing.T) {
	testenv.Need(t, "/usr/bin/perl")
	t.Parallel()
	c := shell(t.TempDir(), `echo $$; /usr/bin/perl -MPOSIX -e '$|=1; if (fork) { <STDIN>; exit } POSIX::setsid(); print "$$\n"; sleep 60'; sleep 60`)
	c.Folder = "/" // so that only the family can find it
	r, lines := start(t, c)
	program, away := number(t, lines), number(t, lines)
	inRecord(t, c.Record, away) // the helper has seen it with its parent, which can end now
	fmt.Fprintln(r.Stdin, "end")
	now, ok, _ := find(away.PID)
	for start := time.Now(); ok && now.Parent != 1 && time.Since(start) < 20*time.Second; now, ok, _ = find(away.PID) {
		time.Sleep(20 * time.Millisecond)
	}
	if !ok || now.Parent != 1 || now.Mother == 0 {
		t.Fatalf("it didn't lose its parent: %+v", now)
	}
	r.Kill()
	r.Wait()
	gone(t, "the program", program)
	gone(t, "the one without a parent", away)
}
