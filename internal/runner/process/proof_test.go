//go:build darwin || linux

package process

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// onlyWrite is a file. If the tests are built with one, we end nobody, and only write down whom we
// would have ended: go test -ldflags "-X workbench/internal/runner/process.onlyWrite=/a/file"
var onlyWrite string

func init() {
	if onlyWrite == "" {
		return
	}
	kill = func(pid int, signal syscall.Signal) error {
		p, _, _ := find(pid)
		line, _ := json.Marshal(map[string]any{"by": os.Getpid(), "group": syscall.Getpgrp(), "signal": signal.String(), "program": p, "pid": pid})
		file, err := os.OpenFile(onlyWrite, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			panic(err)
		}
		defer file.Close()
		_, err = file.Write(append(line, '\n'))
		return err
	}
}

func runs(p Process) bool { now, ok, _ := find(p.PID); return ok && now.same(p) }

// nobody is a Birth that no program has. Never invent a small one: 1 is the system's first program, and
// everyone whom that started would count as the run's.
const nobody = 1 << 62

// orphan is a program whose group and session have the number of a program that has ended.
func orphan(t *testing.T) Process {
	t.Helper()
	first := exec.Command("/bin/sh", "-c", "/bin/sleep 60 >/dev/null 2>&1 & echo $!")
	first.Dir = "/"
	first.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := first.Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	p, ok, _ := find(pid)
	if !ok || p.Group != first.Process.Pid || p.Session != first.Process.Pid {
		t.Fatalf("the wrong program: %+v", p)
	}
	t.Cleanup(func() {
		if runs(p) {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return p
}

func recordOf(t *testing.T, r record) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "processes.json")
	me, _, err := find(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	r.Run, r.Boot, r.Since = "proof-"+strconv.Itoa(os.Getpid()), boot(), me.Birth
	if err := create(path, r); err != nil {
		t.Fatal(err)
	}
	return path
}

// An old record names numbers that a stranger's group and session have now. We may name the stranger,
// but never end it.
func TestOldNumbersProveNothing(t *testing.T) {
	t.Parallel()
	stranger := orphan(t)
	old := Process{PID: stranger.Session, Group: stranger.Session, Session: stranger.Session, Started: "long ago", Birth: nobody}
	for name, r := range map[string]record{"session": {Helper: &old}, "group": {Family: []Process{old}}} {
		path := recordOf(t, r)
		for _, look := range []string{"first", "second"} {
			if left, err := CleanUp(path); err != nil || len(left) != 1 || !left[0].same(stranger) {
				t.Errorf("%s, %s look: %+v, %v", name, look, left, err)
			}
			if !runs(stranger) {
				t.Fatalf("%s: a stranger was ended", name)
			}
		}
	}
}

// Someone we know still lives there, so the numbers can't have been given out again.
func TestAliveMemberProvesItsSession(t *testing.T) {
	t.Parallel()
	helper := Process{PID: 1 << 30, Group: 1 << 30, Session: 1 << 30, Started: "x"}
	in := func(pid, group, session int) Process {
		return Process{PID: 1<<30 + pid, Parent: 1, Group: 1<<30 + group, Session: 1<<30 + session, Started: "x"}
	}
	known, sameGroup, sameSession, stranger := in(1, 1, 0), in(2, 1, 0), in(3, 3, 0), in(4, 4, 4)
	f := newFamily("nobody", helper, known)
	f.look([]Process{known, sameGroup, sameSession, stranger})
	if got := f.list(); len(got) != 3 || got[0].loose || !got[1].loose || !got[2].loose {
		t.Errorf("members: %+v", got)
	}
	f = newFamily("nobody", helper, known)
	f.look([]Process{sameGroup, sameSession, stranger})
	if got := f.list(); len(got) > 0 {
		t.Errorf("without anyone we know: %+v", got)
	}
}

// On Linux, everyone who loses a parent becomes the helper's child. But its number can belong to the
// person's shell later. Not parallel, as it switches to the rule of Linux for all.
func TestChildrenOfAStrangerWithTheHelpersNumber(t *testing.T) {
	real := adopts
	defer func() { adopts = real }()
	adopts = true
	helper := Process{PID: 1 << 30, Group: 1 << 30, Session: 1 << 30, Started: "x"}
	child := Process{PID: 1<<30 + 1, Parent: 1 << 30, Group: 1<<30 + 1, Session: 1<<30 + 1, Started: "x"}
	f := newFamily("nobody", helper)
	if f.look([]Process{helper, child}); len(f.members) != 1 {
		t.Errorf("the helper's child: %+v", f.list())
	}
	shell := helper
	shell.Started = "later"
	f = newFamily("nobody", helper)
	if f.look([]Process{shell, child}); len(f.members) != 0 {
		t.Errorf("a stranger's child: %+v", f.list())
	}
}

// The list can't be read during one look. The next one must still know the helper. Not parallel, as it
// replaces the list for all.
func TestHelperStaysInTheRecord(t *testing.T) {
	real := table
	defer func() { table = real }()
	left := orphan(t)
	helper := Process{PID: left.Session, Group: left.Session, Session: left.Session, Started: "long ago", Birth: nobody}
	path := recordOf(t, record{Helper: &helper})
	calls := 0
	table = func() ([]Process, error) {
		if calls++; calls > 1 { // the search for the helper itself still works
			return nil, errNoTable
		}
		return real()
	}
	if left, err := CleanUp(path); err == nil && len(left) == 0 {
		t.Error("not knowing looks like nothing")
	}
	table = real
	if got, err := CleanUp(path); err != nil || len(got) != 1 || !got[0].same(left) {
		t.Errorf("the second look: %+v, %v", got, err)
	}
	syscall.Kill(left.PID, syscall.SIGKILL) // ours, with its number and start from above
	gone(t, "the program", left)
	if got, err := CleanUp(path); err != nil || len(got) > 0 {
		t.Errorf("after its end: %+v, %v", got, err)
	}
	if saved, err := load(path); err != nil || saved.Helper != nil || len(saved.Family) > 0 {
		t.Errorf("a finished run still names numbers: %+v, %v", saved, err)
	}
}

// The search by label can fail for ever. Whoever we know must be ended all the same. Not parallel, as
// it replaces the search for all.
func TestSearchAlwaysFails(t *testing.T) {
	real := withLabel
	defer func() { withLabel = real }()
	withLabel = func([]Process, string) ([]Process, error) { return nil, syscall.ENOMEM }
	known := sleeper(t, "/")
	if left := newFamily("nobody", Process{}, known).end(); len(left) != 1 || left[0].Name != unknown {
		t.Errorf("left: %+v", left)
	}
	if runs(known) {
		t.Error("a program that we know works on")
	}
}

// The family is gone, but then nobody can say who has the folders open. Not parallel, as it replaces
// the list for all.
func TestListFailsAtTheEnd(t *testing.T) {
	real := table
	defer func() { table = real }()
	calls := 0
	table = func() ([]Process, error) {
		if calls++; calls > 1 {
			return nil, errNoTable
		}
		return real()
	}
	if left := newFamily("nobody", Process{}).endAll([]string{t.TempDir()}, 1); len(left) != 1 || left[0].Name != unknown {
		t.Errorf("left: %+v", left)
	}
}

// A damaged record could name the system's first program, which started nearly everyone.
func TestTheSystemsChildrenAreNotOurs(t *testing.T) {
	t.Parallel()
	f := newFamily("nobody", Process{Birth: 100}, Process{PID: 1 << 30, Started: "x", Birth: 1}, Process{PID: 1<<30 + 1, Started: "x", Birth: 50})
	f.look([]Process{{PID: 1<<30 + 2, Parent: 1, Started: "y", Birth: 200, Mother: 1}, {PID: 1<<30 + 3, Parent: 1, Started: "y", Birth: 60, Mother: 50}})
	if got := f.list(); len(got) > 0 {
		t.Errorf("members: %+v", got)
	}
}

func TestRecordWithoutARun(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "processes.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CleanUp(path); err == nil {
		t.Error("it counts as a clean end")
	}
}

// Even if look is wrong one day, some programs are never ended. Not parallel, as it replaces the
// signals for all. Nothing here can end anyone.
func TestWhomWeNeverEnd(t *testing.T) {
	real := kill
	defer func() { kill = real }()
	var got []int
	kill = func(pid int, _ syscall.Signal) error { got = append(got, pid); return nil }
	me := Process{PID: os.Getpid(), Parent: os.Getppid(), Group: syscall.Getpgrp(), Session: ownSession()}
	parent := Process{PID: os.Getppid(), Parent: 1 << 29, Group: 1 << 29, Session: 1 << 29}
	above := Process{PID: 1 << 29, Parent: 1, Group: 1 << 29, Session: 1 << 29}
	in := func(pid, group, session int, loose bool) Process {
		return Process{PID: pid, Parent: 1, Group: group, Session: session, loose: loose}
	}
	older := in(1<<30+4, 7, 7, false)
	older.Birth = 99
	never := []Process{older, me, parent, above, {PID: 1}, {PID: 0}, {PID: -5},
		in(1<<30, me.Group, 7, true), in(1<<30+1, 7, me.Session, true)}
	fine := []Process{in(1<<30+2, me.Group, me.Session, false), in(1<<30+3, 7, 7, true)}
	now := byNumber(append(append([]Process{}, never...), fine...))
	f := newFamily("nobody", Process{Birth: 100})
	for _, p := range never {
		if f.signal(p, now, syscall.SIGKILL); len(got) > 0 {
			t.Errorf("%+v got a signal", p)
			got = nil
		}
	}
	for _, p := range fine {
		f.signal(p, now, syscall.SIGKILL)
	}
	if len(got) != 2 {
		t.Errorf("ended %v", got)
	}
}
