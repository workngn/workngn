//go:build darwin || linux

package process

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/area"
	"workbench/internal/runner/testenv"
)

// The test program also plays the helper, a runner that gets killed, and a program that tries to
// leave its family.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "helper":
			if len(os.Args) > 2 {
				prepareHelper(os.Args[2])
			}
			os.Exit(Helper())
		case "runner":
			playRunner(os.Args[2], os.Args[3])
		case "limit":
			var limit syscall.Rlimit
			syscall.Getrlimit(limitPrograms, &limit)
			fmt.Println(limit.Cur, limit.Max, os.Getenv(launchVariable))
			os.Exit(0)
		case "full":
			fmt.Println(cleanUpWhenFull(os.Args[2]))
			os.Exit(0)
		case "leave":
			playLeaver(os.Args[2])
		}
	}
	os.Exit(testenv.Run(m))
}

// prepareHelper gives a test's helper a small limit of its own, or a full computer.
func prepareHelper(how string) {
	if how == "full" {
		afterStart = fill
	} else if how == "crowded" {
		nearly = 1 << 30
	} else if how == "no room" {
		roomNow = func() (int, int, error) { return 0, 0, ErrTooMany }
	} else if most, err := strconv.Atoi(how); err == nil {
		enough = func(int) int { return most }
	}
}

func self() string {
	path, err := os.Executable()
	if err != nil {
		panic(err)
	}
	return path
}

func shell(folder, script string) Command {
	return Command{
		Helper: []string{self(), "helper"}, Area: area.None,
		Run:    "test-" + filepath.Base(filepath.Dir(folder)) + "-" + filepath.Base(folder) + strconv.Itoa(os.Getpid()),
		Record: filepath.Join(folder, "processes.json"),
		Path:   "/bin/sh", Args: []string{"-c", script},
		Env: []string{"PATH=/usr/bin:/bin", "TEST=" + self()}, Folder: folder,
		Grace: 300 * time.Millisecond, Longest: time.Minute,
	}
}

func start(t *testing.T, c Command) (*Running, *bufio.Scanner) {
	t.Helper()
	if c.Path == "/bin/sh" {
	}
	r, err := Start(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Kill(); r.Wait() })
	return r, bufio.NewScanner(r.Stdout)
}

// number reads a line with the number of a process.
func number(t *testing.T, lines *bufio.Scanner) Process {
	t.Helper()
	if !lines.Scan() {
		t.Fatal("no line", lines.Err())
	}
	pid, err := strconv.Atoi(strings.TrimSpace(lines.Text()))
	if err != nil {
		t.Fatal(err)
	}
	p, ok, _ := find(pid)
	if !ok {
		t.Fatalf("process %d doesn't run", pid)
	}
	return p
}

// gone waits for the end of a program. The programs of our tests live a minute, which is much longer than this,
// so that none of them ends by itself meanwhile and looks as if we had ended it.
func gone(t *testing.T, what string, p Process) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if now, ok, _ := find(p.PID); !ok || !now.same(p) {
			return
		}
		if time.Now().After(deadline) {
			syscall.Kill(p.PID, syscall.SIGKILL)
			t.Fatalf("%s still runs", what)
		}
	}
}

func inRecord(t *testing.T, path string, p Process) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if r, err := load(path); err == nil {
			for _, member := range r.Family {
				if member.same(p) {
					return
				}
			}
		}
	}
	t.Fatalf("process %d never got into the record", p.PID)
}

func TestNormalEnd(t *testing.T) {
	t.Parallel()
	r, lines := start(t, shell(t.TempDir(), `read line; echo "got $line"; echo "label $WORKBENCH_RUN" >&2; exit 3`))
	fmt.Fprintln(r.Stdin, "hello")
	if !lines.Scan() || lines.Text() != "got hello" {
		t.Errorf("got %q", lines.Text())
	}
	if text, _ := io.ReadAll(r.Stderr); !strings.HasPrefix(string(text), "label test-") {
		t.Errorf("errors: %q", text)
	}
	if end := r.Wait(); end.Code != 3 || end.Forced || end.HelperLost || len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
}

func TestNothingStaysAfterANormalEnd(t *testing.T) {
	t.Parallel()
	r, lines := start(t, shell(t.TempDir(), `sleep 60 & echo $!; read line; exit 0`))
	child := number(t, lines)
	fmt.Fprintln(r.Stdin, "end")
	if end := r.Wait(); end.Code != 0 || end.Forced {
		t.Errorf("end: %+v", end)
	}
	gone(t, "the program left behind", child)
}

// A command in a group of its own, whose parent ends before we ever looked. Claude Code starts its
// commands like this.
func TestNothingStaysThatWeNeverSaw(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), "leave")
	c.Path, c.Args = self(), []string{"leave", "group"}
	r, lines := start(t, c)
	child := number(t, lines)
	if child.Group != child.PID {
		t.Fatal("the test program didn't get a group of its own")
	}
	fmt.Fprintln(r.Stdin, "end")
	if end := r.Wait(); end.Code != 0 {
		t.Errorf("end: %+v", end)
	}
	gone(t, "the command", child)
}

func TestStop(t *testing.T) {
	t.Parallel()
	t.Run("politely", func(t *testing.T) {
		t.Parallel()
		c := shell(t.TempDir(), `trap 'echo bye; exit 7' INT; echo $$; while :; do sleep 0.05; done`)
		c.Grace = 10 * time.Second
		r, lines := start(t, c)
		number(t, lines)
		r.Stop()
		r.Stop()
		if !lines.Scan() || lines.Text() != "bye" {
			t.Errorf("got %q", lines.Text())
		}
		if end := r.Wait(); end.Code != 7 || end.Forced {
			t.Errorf("end: %+v", end)
		}
	})
	t.Run("by force, for a whole family that ignores it", func(t *testing.T) {
		t.Parallel()
		r, lines := start(t, shell(t.TempDir(),
			`trap '' INT TERM HUP; sh -c 'echo $$; sleep 60 & echo $!; wait' & echo $$; wait; wait`))
		var all []Process
		for range 3 {
			all = append(all, number(t, lines))
		}
		r.Stop()
		if end := r.Wait(); !end.Forced || len(end.Left) > 0 {
			t.Errorf("end: %+v", end)
		}
		for _, p := range all {
			gone(t, p.Name, p)
		}
	})
}

// Someone who starts new programs all the time must not win against us. The two loops count: together
// they start 40 programs, never more, and each ends by itself after five seconds. So a mistake of
// ours can't fill the computer, also when this test is killed.
func TestForceAgainstManyNewPrograms(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	script := `trap '' INT TERM
	echo $$
	again() {
		i=0
		while [ "$i" -lt 20 ]; do
			sleep 5 &
			i=$((i+1))
			if [ "$i" = 7 ]; then echo ready; fi
			sleep 0.03
		done
	}
	again & again & wait; sleep 5`
	r, lines := start(t, shell(folder, script))
	root := number(t, lines)
	ready := make(chan bool, 1)
	go func() { ready <- lines.Scan() && lines.Text() == "ready" && lines.Scan() && lines.Text() == "ready" }()
	select {
	case ok := <-ready:
		if !ok {
			t.Fatal("both loops did not start children")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("waiting for both loops to start children")
	}
	r.Kill()
	if end := r.Wait(); !end.Forced || len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
	gone(t, "the program", root)
	all, err := table()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.Group == root.PID {
			t.Errorf("%+v still runs", p)
		}
	}
}

// A program in a session of its own, without a parent, and without the usual ways to find it.
func TestLeavingTheFamily(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	c := shell(folder, `"$TEST" leave now; sleep 60`)
	r, lines := start(t, c)
	away := number(t, lines)
	if away.Group != away.PID {
		t.Fatal("the test program didn't get a group of its own")
	}
	r.Kill()
	if end := r.Wait(); len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
	gone(t, "the program that left", away)
}

// Programs that left their parent, their group and their session count too. The test starts eight,
// and its helper allows five.
func TestTooManyPrograms(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), `echo $$; for i in 1 2 3 4 5 6 7 8; do "$TEST" leave now; done; sleep 60`)
	c.Helper = append(c.Helper, "5")
	r, lines := start(t, c)
	all := []Process{number(t, lines)}
	for range 8 {
		if !lines.Scan() {
			break // the helper was faster than us
		}
		if pid, err := strconv.Atoi(lines.Text()); err == nil {
			if p, ok, _ := find(pid); ok {
				all = append(all, p)
			}
		}
	}
	if end := r.Wait(); end.TooMany <= 5 || !end.Forced || len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
	for _, p := range all {
		gone(t, "a program", p)
	}
	if got := enough(mostPrograms); got != 400 {
		t.Errorf("a run is ended above %d", got)
	}
}

func playLeaver(step string) {
	if step == "group" {
		cmd := exec.Command("/bin/sleep", "60") // a part of the system, so macOS hides its environment
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		fmt.Println(cmd.Process.Pid)
		bufio.NewReader(os.Stdin).ReadString('\n') // the test has looked at it, but the helper hardly ever has
		os.Exit(0)
	}
	if step == "now" {
		cmd := exec.Command(self(), "leave", "away")
		cmd.Stdout = os.Stdout
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		os.Exit(0)
	}
	fmt.Println(os.Getpid())
	time.Sleep(time.Minute)
	os.Exit(0)
}

func TestKilledRunner(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	runner := exec.Command(self(), "runner", folder, `trap '' INT TERM HUP; sleep 60 & echo $!; echo $$; wait; sleep 60`)
	out, err := runner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	child, program := number(t, lines), number(t, lines)
	saved, err := load(filepath.Join(folder, "processes.json"))
	if err != nil {
		t.Fatal(err)
	}
	runner.Process.Kill()
	runner.Wait()
	gone(t, "the child", child)
	gone(t, "the program", program)
	gone(t, "the helper", *saved.Helper)
}

func playRunner(folder, script string) {
	r, err := Start(shell(folder, script))
	if err != nil {
		panic(err)
	}
	io.Copy(os.Stdout, r.Stdout)
	os.Exit(0)
}

func TestKilledHelper(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), `trap '' INT TERM; sleep 60 & echo $!; echo $$; wait; sleep 60`)
	r, lines := start(t, c)
	child, program := number(t, lines), number(t, lines)
	saved, err := load(c.Record)
	if err != nil {
		t.Fatal(err)
	}
	syscall.Kill(saved.Helper.PID, syscall.SIGKILL)
	if end := r.Wait(); !end.HelperLost || end.Code != -1 || len(end.Left) > 0 {
		t.Errorf("end: %+v", end)
	}
	gone(t, "the child", child)
	gone(t, "the program", program)
}

// Runner and helper are both gone, so only the record knows what is left.
func TestCleanUp(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	script := `trap '' INT TERM HUP; sleep 60 & echo $!; echo $$; wait; sleep 60`
	runner := exec.Command(self(), "runner", folder, script)
	out, err := runner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	child, program := number(t, lines), number(t, lines)
	path := filepath.Join(folder, "processes.json")
	inRecord(t, path, child)
	saved, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	syscall.Kill(runner.Process.Pid, syscall.SIGSTOP) // so that it can't clean up itself
	syscall.Kill(saved.Helper.PID, syscall.SIGKILL)
	runner.Process.Kill()
	runner.Wait()
	if _, ok, _ := find(program.PID); !ok {
		t.Fatal("nothing was left to clean up")
	}
	if left, err := CleanUp(path); err != nil || len(left) > 0 {
		t.Errorf("left %v, %v", left, err)
	}
	gone(t, "the child", child)
	gone(t, "the program", program)
	if left, err := CleanUp(path); err != nil || len(left) > 0 {
		t.Errorf("a second time: left %v, %v", left, err)
	}
	if _, err := Start(shell(folder, "exit 0")); !errors.Is(err, ErrStartedBefore) {
		t.Errorf("the same run started again: %v", err)
	}
}

// The system gives the numbers of ended programs to new ones. Those must never be touched.
func TestReusedNumbers(t *testing.T) {
	t.Parallel()
	stranger := exec.Command("sleep", "60")
	stranger.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := stranger.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stranger.Process.Kill(); stranger.Wait() }()
	p, _, _ := find(stranger.Process.Pid)
	old := p
	old.Started = "Mon Jan 1 00:00:00 2024"
	member := Process{PID: 1 << 30, Group: p.Group, Started: old.Started} // its group had the number too
	path := filepath.Join(t.TempDir(), "processes.json")
	if err := create(path, record{Run: "nobody", Helper: &old, Family: []Process{old, member}}); err != nil {
		t.Fatal(err)
	}
	if left, err := CleanUp(path); err != nil || len(left) > 0 {
		t.Errorf("left %v, %v", left, err)
	}
	if now, ok, _ := find(p.PID); !ok || !now.same(p) {
		t.Fatal("a stranger was ended")
	}
}

func TestFamily(t *testing.T) {
	t.Parallel()
	p := func(pid, parent, group int) Process {
		return Process{PID: pid, Parent: parent, Group: group, Started: "s"}
	}
	in := func(session int, p Process) Process { p.Session = session; return p }
	stranger := in(10, p(10, 1, 10))
	stranger.Started = "later"
	f := newFamily("r", p(10, 1, 10), p(11, 10, 11))
	numbers := func() (all []int) {
		for _, m := range f.list() {
			all = append(all, m.PID)
		}
		return all
	}
	for _, step := range []struct {
		name string
		now  []Process
		want []int
	}{
		{"children of children, but not the helper or strangers",
			[]Process{p(1, 0, 1), p(10, 1, 10), p(11, 10, 11), p(12, 11, 12), p(13, 12, 12), p(20, 1, 20), p(21, 20, 20)}, []int{11, 12, 13}},
		{"a parent ends, and its group stays",
			[]Process{p(1, 0, 1), p(10, 1, 10), p(11, 10, 11), p(13, 1, 12), p(14, 1, 12), p(20, 1, 20)}, []int{11, 13, 14}},
		{"the group ends, and a stranger gets its number",
			[]Process{p(1, 0, 1), p(10, 1, 10), p(11, 10, 11), p(12, 20, 12), p(15, 12, 12), p(20, 1, 20)}, []int{11}},
		{"someone without a parent, in the helper's session",
			[]Process{in(10, p(10, 1, 10)), p(11, 10, 11), in(10, p(16, 1, 16)), in(20, p(20, 1, 20))}, []int{11, 16}},
		{"the helper is gone, and its session stays",
			[]Process{p(11, 1, 11), in(10, p(17, 1, 17))}, []int{11, 17}},
		{"a stranger gets the number of the session",
			[]Process{p(11, 1, 11), stranger, in(10, p(18, 10, 18))}, []int{11}},
	} {
		f.look(step.now)
		if got := numbers(); fmt.Sprint(got) != fmt.Sprint(step.want) {
			t.Errorf("%s: %v, want %v", step.name, got, step.want)
		}
	}
}

// The program gets only the usual three files, and only the environment that we chose.
func TestWhatTheProgramGets(t *testing.T) {
	t.Setenv("SECRET_OF_THE_RUNNER", "do-not-pass")
	r, _ := start(t, shell(t.TempDir(),
		`for fd in 3 4 5 6 7 8 9; do if { true >&$fd; } 2>/dev/null || { true <&$fd; } 2>/dev/null; then echo "open $fd"; fi; done; env; (true </dev/tty) 2>/dev/null && echo terminal`))
	text, _ := io.ReadAll(r.Stdout)
	r.Wait()
	for _, bad := range []string{"open", "do-not-pass", "terminal"} {
		if strings.Contains(string(text), bad) {
			t.Errorf("found %q in:\n%s", bad, text)
		}
	}
	if !strings.Contains(string(text), Label+"=test-") {
		t.Errorf("no label in:\n%s", text)
	}
}

// A program in the runner's session could read what the person types there.
func TestAwayFromTheTerminal(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), "echo $$; sleep 60")
	_, lines := start(t, c)
	program := number(t, lines)
	saved, err := load(c.Record)
	if err != nil {
		t.Fatal(err)
	}
	session, _, _ := syscall.Syscall(syscall.SYS_GETSID, uintptr(program.PID), 0, 0)
	if int(session) != saved.Helper.PID {
		t.Errorf("session %d, want the helper's, %d", session, saved.Helper.PID)
	}
}

// The program can't use up everything that the computer allows, and can't raise its limit.
func TestLimitOfPrograms(t *testing.T) {
	t.Parallel()
	var ours syscall.Rlimit
	if err := syscall.Getrlimit(limitPrograms, &ours); err != nil {
		t.Fatal(err)
	}
	c := shell(t.TempDir(), "")
	c.Path, c.Args = self(), []string{"limit"}
	r, _ := start(t, c)
	text, _ := io.ReadAll(r.Stdout)
	r.Wait()
	var soft, hard uint64
	if n, _ := fmt.Sscan(string(text), &soft, &hard); n != 2 || soft != hard || soft < fewest || soft > uint64(ours.Cur)-reserved || len(strings.Fields(string(text))) != 2 {
		t.Errorf("got %q, and we have %d", text, ours.Cur)
	}
	for _, test := range []struct{ mine, allowed, want uint64 }{
		{1000, 2666, 1500}, {2000, 2666, 2466}, {2416, 2666, 2466}, {2417, 2666, 0}, {5000, 2666, 0}, {10, 100, 0},
		{300, math.MaxUint64, 800},
	} {
		if got, err := programLimit(test.mine, test.allowed); got != test.want || (err != nil) != (test.want == 0) {
			t.Errorf("%+v: %d, %v", test, got, err)
		}
	}
}

// On a full computer, the list may be impossible to read. That must never look like a good end. Not
// parallel, because it replaces the list for all.
func TestUnreadableList(t *testing.T) {
	real := table
	defer func() { table = real }()
	table = func() ([]Process, error) { return nil, errNoTable }
	path := filepath.Join(t.TempDir(), "processes.json")
	if err := create(path, record{Run: "nobody", Family: []Process{{PID: 1 << 30, Started: "x"}}}); err != nil {
		t.Fatal(err)
	}
	if left, err := CleanUp(path); err == nil && len(left) != 2 {
		t.Errorf("left %v, %v", left, err)
	}
	if left := newFamily("nobody", Process{}).end(); len(left) != 1 {
		t.Errorf("an empty family: %v", left)
	}
}

func TestTable(t *testing.T) {
	t.Parallel()
	me, ok, err := find(os.Getpid())
	if err != nil || !ok || me.Parent != os.Getppid() || me.Started == "" || !strings.HasPrefix(me.Name, "process") {
		t.Errorf("we see ourselves as %+v, %v", me, err)
	}
	if again, _, _ := find(os.Getpid()); again != me {
		t.Errorf("the second time as %+v", again)
	}
	if _, _, mine, _ := read(); mine < 2 {
		t.Errorf("only %d programs are ours", mine)
	}
}

func TestCantStart(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), "")
	c.Path = "/nowhere/program"
	if _, err := Start(c); err == nil || !strings.Contains(err.Error(), "couldn't start program") {
		t.Errorf("a missing program: %v", err)
	}
	c = shell(t.TempDir(), "")
	c.Helper = []string{"/usr/bin/false"}
	if _, err := Start(c); err == nil {
		t.Error("a helper that ends at once wasn't noticed")
	}
	c = shell(t.TempDir(), "")
	c.Path = "sh"
	if _, err := Start(c); err == nil {
		t.Error("a name without a path was accepted")
	}
}

func TestDamagedRecord(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "processes.json")
	if err := os.WriteFile(path, []byte(`{"family":[{"pid":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CleanUp(path); err == nil {
		t.Error("half a record was accepted")
	}
	if left, err := CleanUp(path + "-missing"); err != nil || left != nil {
		t.Errorf("a missing record: %v, %v", left, err)
	}
}

// Everything that the program wrote arrives, also if we read late.
func TestLateReader(t *testing.T) {
	t.Parallel()
	r, _ := start(t, shell(t.TempDir(), `i=0; while [ $i -lt 1000 ]; do echo "line $i"; i=$((i+1)); done`))
	select {
	case <-r.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the writer did not finish before the late read")
	}
	text, _ := io.ReadAll(r.Stdout)
	if n := strings.Count(string(text), "\n"); n != 1000 {
		t.Errorf("%d of 1000 lines", n)
	}
}

// Someone who got away and keeps the pipe open must not keep us waiting.
func TestOpenPipe(t *testing.T) {
	t.Parallel()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer write.Close()
	write.WriteString("last words")
	o := &output{file: read}
	// Wake a read in progress. The timer supplies the event under test.
	time.AfterFunc(100*time.Millisecond, o.ended)
	done := make(chan string, 1)
	go func() { text, _ := io.ReadAll(o); done <- string(text) }()
	select {
	case text := <-done:
		if text != "last words" {
			t.Errorf("got %q", text)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("still waiting")
	}
}

// The wake-up can come just before we look. What is waiting must still arrive.
func TestWokenTooEarly(t *testing.T) {
	t.Parallel()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer write.Close()
	write.WriteString("last words")
	o := &output{file: read}
	read.SetReadDeadline(time.Now().Add(-time.Second))
	// Let Read encounter the expired deadline before sending the real wake-up.
	time.AfterFunc(50*time.Millisecond, o.ended)
	done := make(chan string, 1)
	go func() { text, _ := io.ReadAll(o); done <- string(text) }()
	select {
	case text := <-done:
		if text != "last words" {
			t.Errorf("got %q", text)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the reader stayed blocked after the early wake-up")
	}
}

func TestRecordIsPrivate(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), "echo $$; sleep 60")
	c.Env = append(c.Env, "KEY=in-the-environment")
	_, lines := start(t, c)
	inRecord(t, c.Record, number(t, lines))
	info, err := os.Stat(c.Record)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	text, _ := os.ReadFile(c.Record)
	if strings.Contains(string(text), "in-the-environment") || !json.Valid(text) {
		t.Errorf("the record: %s", text)
	}
}

func TestProgramLimitMessages(t *testing.T) {
	for _, allowed := range []uint64{200, 250} {
		_, err := programLimit(10, allowed)
		want := fmt.Sprintf("only %d programs at once, and an agent needs a limit of at least 260", allowed)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("limit %d: got %v, want %q", allowed, err, want)
		}
	}
	_, err := programLimit(10, 251)
	if !errors.Is(err, ErrTooMany) {
		t.Errorf("busy computer: %v", err)
	}
}

// Nobody can forget to say what keeps a program away from a Workngn on this computer.
func TestNoArea(t *testing.T) {
	t.Parallel()
	c := shell(t.TempDir(), "true")
	c.Area = 0
	if r, err := Start(c); err == nil {
		r.Wait()
		t.Error("it started")
	}
	if _, err := os.Stat(c.Record); err == nil {
		t.Error("there is a record of something that never started")
	}
}
