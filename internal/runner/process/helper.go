//go:build darwin || linux

package process

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// How often the helper looks for new members of the family.
const lookEvery = time.Second

// The open files that the helper gets, after the usual three.
const (
	ordersFile = 3 + iota
	newsFile
	stdinFile
	stdoutFile
	stderrFile
)

const stopOrder = "stop"

// news is what the helper tells the runner, one per line.
type news struct {
	Started bool   `json:"started,omitempty"`
	Error   string `json:"error,omitempty"`
	End     *End   `json:"end,omitempty"`
}

// Helper is what the runner's program does when it was started as the helper. It returns the code to
// exit with. It gets its orders through a pipe that closes when the runner is gone, however that
// happens.
func Helper() int {
	if text := os.Getenv(launchVariable); text != "" {
		return takeOff(text)
	}
	files := map[uintptr]*os.File{}
	for fd := uintptr(ordersFile); fd <= stderrFile; fd++ {
		syscall.CloseOnExec(int(fd)) // the program must not be able to talk to the runner as we do
		files[fd] = os.NewFile(fd, "")
	}
	tell := json.NewEncoder(files[newsFile])
	reader := bufio.NewReader(files[ordersFile])
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return 1
	}
	var c Command
	if err := json.Unmarshal(line, &c); err != nil {
		return 1
	}

	// A closed terminal or a polite request to end also ends the family.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	adopt()

	self, _, err := find(os.Getpid())
	saved := record{Run: c.Run, Helper: &self, Since: self.Birth, Boot: boot()}
	for _, folder := range append([]string{c.Folder}, c.Folders...) {
		saved.Folders = append(saved.Folders, realName(folder))
	}
	if err == nil {
		err = save(c.Record, saved)
	}
	if err == nil {
		_, err = exec.LookPath(c.Path) // the launch can't tell us
	}
	var start string
	var limit, room int
	if err == nil {
		start, limit, room, err = newLaunch(c)
	}
	if err != nil {
		tell.Encode(news{Error: err.Error()})
		return 1
	}
	cmd := exec.Command(c.Helper[0], c.Helper[1:]...)
	cmd.Dir, cmd.Env = c.Folder, append(c.Env, Label+"="+c.Run, start)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = files[stdinFile], files[stdoutFile], files[stderrFile]
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, syscall.EAGAIN) {
			err = ErrTooMany
		}
		tell.Encode(news{Error: err.Error()})
		return 1
	}
	for _, fd := range []uintptr{stdinFile, stdoutFile, stderrFile} {
		files[fd].Close()
	}
	program := cmd.Process.Pid
	members := newFamily(c.Run, self)
	if p, ok, _ := find(program); ok {
		members.add(p)
	}
	write := func() {
		saved.Family = members.list()
		save(c.Record, saved) // a full disk must not stop us from watching
	}
	write()
	tell.Encode(news{Started: true})
	afterStart()

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	orders := make(chan string)
	go func() {
		defer close(orders)
		for {
			order, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			orders <- order
		}
	}()

	end, look := End{}, time.NewTicker(lookEvery)
	begin := time.Now()
	var force <-chan time.Time
	var left []Process
	for running := true; running; {
		kill := false
		select {
		case <-look.C:
			if grown, _ := members.lookEverywhere(); grown {
				write()
			}
			end.NoRoom = end.NoRoom || crowded(limit)
			if count := len(members.members); count > enough(room) {
				end.TooMany, kill = count, true
			}
			// Clocks that count for a program stand still while the computer sleeps, so the one on the wall
			// counts too.
			now := time.Now()
			if force == nil && max(now.Sub(begin), now.Round(0).Sub(begin.Round(0))) >= c.Longest {
				end.TooLong = true
				cmd.Process.Signal(os.Interrupt)
				force = time.After(c.Grace)
			}
			reap(program)
		case order, open := <-orders:
			if !open {
				kill = true
			} else if order == stopOrder+"\n" && force == nil {
				cmd.Process.Signal(os.Interrupt)
				force = time.After(c.Grace)
			}
		case <-signals:
			kill = true
		case <-force:
			kill = true
		case err := <-exited:
			end.Code, running = exitCode(err), false
		}
		if kill {
			end.Forced, running = true, false
			// The program stands still at once. Looking for all the others takes a moment.
			cmd.Process.Signal(syscall.SIGSTOP)
			members.end()
			select {
			case err := <-exited:
				end.Code = exitCode(err)
			case <-time.After(time.Second):
				end.Code = -1
			}
		}
	}
	end.NoRoom = end.NoRoom || crowded(limit) // it may have failed at once, between two looks
	// Also after a normal end, because the program may have left others behind.
	left = members.endAll(saved.Folders, saved.Since)
	reap(program)
	if len(left) == 0 {
		saved.Helper = nil // as in CleanUp
	}
	write()
	end.Left = left
	tell.Encode(news{End: &end})
	return 0
}

// A test uses this to fill the computer for the helper alone.
var afterStart = func() {}

// exitCode is -1 for a program that was ended by a signal.
func exitCode(err error) int {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	}
	return -1
}
