//go:build darwin || linux

package process

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/testenv"
)

// An agent could freeze the helper. Then the runner has to do the work.
func TestFrozenHelper(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(*Running){"stop": (*Running).Stop, "kill": (*Running).Kill} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := shell(t.TempDir(), `trap '' INT TERM; sleep 60 & echo $!; echo $$; wait; sleep 60`)
			r, lines := start(t, c)
			child, program := number(t, lines), number(t, lines)
			if err := SignalHelper(c.Record, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			begin := time.Now()
			stop(r)
			select {
			case <-r.done:
			case <-time.After(patience + 20*time.Second):
				SignalHelper(c.Record, syscall.SIGCONT)
				t.Fatal("the run can't be stopped")
			}
			if time.Since(begin) < patience {
				t.Error("the helper didn't get its time")
			}
			if end := r.Wait(); !end.HelperLost || len(end.Left) > 0 {
				t.Errorf("end: %+v", end)
			}
			gone(t, "the child", child)
			gone(t, "the program", program)
		})
	}
}

// Something could freeze the runner, which has the usual time limit. So nobody asks for the end here.
func TestHelperKeepsTheTimeLimit(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), `trap '' INT TERM; echo $$; sleep 60`)
	c.Longest = 2 * time.Second
	r, lines := start(t, c)
	program := number(t, lines)
	select {
	case <-r.done:
	case <-time.After(30 * time.Second):
		t.Fatal("it goes on for ever")
	}
	if end := r.Wait(); !end.TooLong || !end.Forced || len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
	gone(t, "the program", program)
	c.Longest = 0
	if _, err := Start(c); err == nil || errors.Is(err, ErrStartedBefore) {
		t.Errorf("without a limit: %v", err)
	}
}

func TestSignalHelperMeetsNoStranger(t *testing.T) {
	t.Parallel()
	stranger := sleeper(t, t.TempDir())
	stranger.Started = "another time"
	path := t.TempDir() + "/processes.json"
	if err := create(path, record{Run: "nobody", Helper: &stranger}); err != nil {
		t.Fatal(err)
	}
	if SignalHelper(path, syscall.SIGKILL) == nil {
		t.Error("a stranger got the signal")
	}
}

// sleeper is a program of the person, which works in the folder. It ends by itself.
func sleeper(t *testing.T, folder string) Process {
	t.Helper()
	cmd := exec.Command("/bin/sleep", "60")
	cmd.Dir = folder
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	p, ok, err := find(cmd.Process.Pid)
	if !ok || err != nil {
		t.Fatal("no sleeper", err)
	}
	return p
}

// untouched proves that nobody ended a sleeper. On a very busy computer it could end by itself, and that
// must not look like a mistake of ours.
func untouched(t *testing.T, p Process) {
	t.Helper()
	var how syscall.WaitStatus
	switch pid, err := syscall.Wait4(p.PID, &how, syscall.WNOHANG, nil); {
	case err != nil:
		t.Errorf("we don't know what happened to %+v: %v", p, err)
	case pid == p.PID && how.Signaled():
		t.Errorf("we ended a program of the person: %+v", p)
	case pid == p.PID:
		t.Error("this computer is too busy for this test: a program ended by itself, after a minute")
	}
}

// Perl belongs to macOS, so the system hides its label. It leaves its parent, group and session before
// anyone looks. We must end it or name it, and never say that nothing is left.
func TestTwoForks(t *testing.T) {
	t.Parallel()
	testenv.Need(t, "/usr/bin/perl")
	for tries, seen := 0, 0; seen < 3; tries++ {
		if tries == 15 {
			t.Fatalf("Perl got as far as its own number only %d times", seen)
		}
		c := shell(t.TempDir(), `/usr/bin/perl -MPOSIX -e 'exit if fork; POSIX::setsid(); exit if fork; $|=1; print "$$\n"; close STDOUT; sleep 30'`)
		r, lines := start(t, c)
		var away Process
		if lines.Scan() {
			pid, _ := strconv.Atoi(lines.Text())
			away, _, _ = find(pid)
		}
		end := r.Wait()
		if away.PID == 0 { // the helper was faster than us
			if len(end.Left) > 0 {
				t.Errorf("left: %+v", end.Left)
			}
			continue
		}
		seen++
		now, runs, _ := find(away.PID)
		runs = runs && now.same(away)
		named := slices.ContainsFunc(end.Left, func(p Process) bool { return p.same(away) && p.Holds != "" })
		if runs != named || !runs && len(end.Left) > 0 {
			t.Errorf("it runs: %v, and left is %+v", runs, end.Left)
		}
		if runs {
			if left, err := CleanUp(c.Record); err != nil || len(left) != 1 {
				t.Errorf("a second look: %+v, %v", left, err)
			}
			syscall.Kill(away.PID, syscall.SIGKILL) // ours, and named above by its number and start
			gone(t, "Perl", away)
		}
		if left, err := CleanUp(c.Record); err != nil || len(left) > 0 {
			t.Errorf("after its end: %+v, %v", left, err)
		}
	}
}

// The person may look at the copy with an editor. We name it, but never end it.
func TestThePersonsOwnProgram(t *testing.T) {
	t.Parallel()
	folder, extra := t.TempDir(), t.TempDir()
	older := sleeper(t, folder)
	// Wait until a new process has a distinct start time, even on a coarse clock.
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		probe := exec.Command("/bin/sleep", "60")
		if err := probe.Start(); err != nil {
			t.Fatal(err)
		}
		p, ok, err := find(probe.Process.Pid)
		probe.Process.Kill()
		probe.Wait()
		if err != nil || !ok {
			t.Fatal("no start time for the probe", err)
		}
		if p.Birth > older.Birth {
			break
		}
		if time.Since(start) > 20*time.Second {
			t.Fatal("process start time did not advance")
		}
	}
	c := shell(folder, "echo $$; sleep 60")
	c.Folders = []string{extra}
	r, lines := start(t, c)
	program := number(t, lines)
	editor, temp := sleeper(t, folder), sleeper(t, extra)
	elsewhere := sleeper(t, t.TempDir())
	r.Kill()
	end := r.Wait()
	gone(t, "the program", program)
	if len(end.Left) != 2 || !slices.ContainsFunc(end.Left, editor.same) || !slices.ContainsFunc(end.Left, temp.same) {
		t.Errorf("left: %+v", end.Left)
	}
	// The record must not make it a member of the family, or the next look would end it.
	if saved, err := load(c.Record); err != nil || len(saved.Family) > 0 {
		t.Errorf("record: %+v, %v", saved, err)
	}
	for _, look := range []string{"second", "third"} {
		if left, _ := CleanUp(c.Record); len(left) != 2 {
			t.Errorf("a %s look: %+v", look, left)
		}
	}
	for _, p := range []Process{older, editor, temp, elsewhere} {
		untouched(t, p)
	}
}

func TestInside(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{"/a/copy": true, "/a/copy/x": true, "/a/copy2": false, "/a": false, "": false} {
		if inside(path, []string{"/z", "/a/copy"}) != want {
			t.Errorf("%q", path)
		}
	}
}

// A search that fails once must be done again. Not parallel, as it replaces the search for all.
func TestSearchFailsOnce(t *testing.T) {
	real := withLabel
	defer func() { withLabel = real }()
	cmd := exec.Command(self(), "leave", "away")
	run := "search-" + strconv.Itoa(os.Getpid()) // other copies of this test may run now
	cmd.Env = []string{Label + "=" + run}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	// The first search comes too early to see it, and the last one fails once.
	searches := 0
	withLabel = func(all []Process, run string) ([]Process, error) {
		switch searches++; searches {
		case 1:
			return nil, nil
		case 2:
			return nil, syscall.ENOMEM
		}
		return real(all, run)
	}
	if left := newFamily(run, Process{}).end(); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
	if state, _ := cmd.Process.Wait(); state == nil || !strings.Contains(state.String(), "killed") {
		t.Errorf("it wasn't ended: %v", state)
	}
	withLabel = func([]Process, string) ([]Process, error) { return nil, syscall.ENOMEM }
	if left := newFamily(run, Process{}).end(); len(left) != 1 {
		t.Errorf("not knowing looks like nothing: %v", left)
	}
}

// Everyone stands still before anyone is ended. Otherwise a new one can appear in between. Not
// parallel, as it replaces the list and the signals for all.
func TestStandStillFirst(t *testing.T) {
	realTable, realKill, realLabel := table, kill, withLabel
	defer func() { table, kill, withLabel = realTable, realKill, realLabel }()
	alive := map[int]Process{}
	for pid := 1 << 30; pid < 1<<30+3; pid++ {
		alive[pid] = Process{PID: pid, Parent: 1, Group: 1 << 30, Session: 1 << 30, Started: "x"}
	}
	withLabel = func([]Process, string) ([]Process, error) { return nil, nil }
	table = func() (all []Process, err error) {
		for _, p := range alive {
			all = append(all, p)
		}
		return all, nil
	}
	stopped := map[int]bool{}
	kill = func(pid int, signal syscall.Signal) error {
		if signal == syscall.SIGSTOP {
			stopped[pid] = true
		} else if len(stopped) != 3 {
			t.Errorf("signal %v for %d, while only %d stand still", signal, pid, len(stopped))
			delete(alive, pid)
		} else {
			delete(alive, pid)
		}
		return nil
	}
	if left := newFamily("nobody", Process{}, alive[1<<30]).end(); len(left) > 0 || len(alive) > 0 {
		t.Errorf("left %v", left)
	}
}

// If the runner can't clean up after a lost helper, it has to say so.
func TestCleanUpFails(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), `echo $$; sleep 60`)
	r, lines := start(t, c)
	program := number(t, lines)
	SignalHelper(c.Record, syscall.SIGSTOP) // so that it can't write the record again
	saved, err := load(c.Record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Record, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	syscall.Kill(saved.Helper.PID, syscall.SIGKILL)
	if end := r.Wait(); !end.HelperLost || len(end.Left) != 1 || !strings.Contains(end.Left[0].Name, "unknown") {
		t.Errorf("end: %+v", end)
	}
	if err := save(c.Record, saved); err != nil {
		t.Fatal(err)
	}
	if left, err := CleanUp(c.Record); err != nil || len(left) > 0 {
		t.Errorf("left %v, %v", left, err)
	}
	gone(t, "the program", program)
}

// "Close some and try again" must work, so a run that never started leaves no record. Not parallel,
// as it replaces the room for all.
func TestTryAgainWithMoreRoom(t *testing.T) {
	real := roomNow
	defer func() { roomNow = real }()
	c := shell(t.TempDir(), "exit 0")
	try := func(where string) {
		t.Helper()
		if _, err := Start(c); !errors.Is(err, ErrTooMany) {
			t.Errorf("%s: %v", where, err)
		}
		if _, err := os.Stat(c.Record); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: the record stays", where)
		}
	}
	roomNow = func() (int, int, error) { return 0, 0, ErrTooMany }
	try("the runner notices")
	roomNow = real
	c.Helper = append(c.Helper, "no room")
	try("the helper notices")
	c.Helper = c.Helper[:2]
	r, _ := start(t, c)
	if end := r.Wait(); end.Code != 0 || end.NoRoom {
		t.Errorf("end: %+v", end)
	}
	if _, err := Start(c); !errors.Is(err, ErrStartedBefore) {
		t.Errorf("a run that did start: %v", err)
	}
}

// The person's own programs can use up the room during a run. Then we have to give the reason.
func TestCrowded(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), "exit 3")
	c.Helper = append(c.Helper, "crowded")
	r, _ := start(t, c)
	if end := r.Wait(); !end.NoRoom || end.Code != 3 {
		t.Errorf("end: %+v", end)
	}
}

// On macOS, a program keeps the number of its first parent. That is a proof, also when nobody saw the
// two together.
func TestFirstParent(t *testing.T) {
	t.Parallel()
	first := Process{PID: 1 << 30, Parent: 5, Group: 1 << 30, Session: 9, Started: "a", Birth: 70, Mother: 60}
	f := newFamily("nobody", Process{}, first)
	late := Process{PID: 1<<30 + 1, Parent: 1, Group: 1<<30 + 1, Session: 1<<30 + 1, Started: "b", Birth: 80, Mother: 70}
	stranger := Process{PID: 1<<30 + 2, Parent: 1, Group: 1<<30 + 2, Session: 1<<30 + 2, Started: "c", Birth: 81, Mother: 0}
	f.look([]Process{late, stranger})
	if got := f.list(); len(got) != 1 || !got[0].same(late) {
		t.Errorf("members: %+v", got)
	}
}

// After a restart of the computer, the numbers of first parents belong to other programs.
func TestNumbersAfterARestart(t *testing.T) {
	t.Parallel()
	me, _, err := find(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if me.Birth == 0 || boot() == "" {
		t.Fatal("no birth, or no name for this start of the computer")
	}
	if p := sleeper(t, "/"); p.Mother == 0 {
		t.Skip("only macOS tells the first parent")
	}
	for name, test := range map[string]struct {
		boot  string
		alive bool
	}{"this start": {boot(), false}, "an earlier one": {"another", true}, "unknown": {"", true}} {
		// A program whose parent, group and session prove nothing. Only its first parent does, which has
		// ended and had no other child.
		out, err := exec.Command(self(), "leave", "group").Output()
		if err != nil {
			t.Fatal(err)
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
		p, ok, _ := find(pid)
		if !ok || p.Mother == 0 || p.Mother == me.Birth {
			t.Fatalf("the wrong program: %+v", p)
		}
		member := Process{PID: 1 << 30, Group: 1 << 30, Session: 1 << 30, Started: "x", Birth: p.Mother}
		path := t.TempDir() + "/processes.json"
		if err := create(path, record{Run: "nobody", Boot: test.boot, Family: []Process{member}}); err != nil {
			t.Fatal(err)
		}
		if _, err := CleanUp(path); err != nil {
			t.Error(err)
		}
		now, runs, _ := find(pid)
		if runs = runs && now.same(p); runs != test.alive {
			t.Errorf("%s: it runs: %v", name, runs)
		}
		if runs {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

// A helper that ends without a word leaves open whether the program has started.
func TestAHelperThatSaysNothing(t *testing.T) {
	t.Parallel()
	nothing, err := exec.LookPath("true")
	if err != nil {
		testenv.Missing(t, "true", err)
	}
	c := shell(t.TempDir(), "exit 0")
	c.Helper = []string{nothing}
	if _, err := Start(c); !errors.Is(err, ErrHelperLost) {
		t.Errorf("it says %v", err)
	}
	if _, err := Start(c); !errors.Is(err, ErrStartedBefore) { // the record stays
		t.Errorf("the second time, it says %v", err)
	}
}
