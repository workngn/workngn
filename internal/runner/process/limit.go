//go:build darwin || linux

package process

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
)

// The system allows each person only so many programs. An agent that starts too many would use them
// all up, and then nothing else on the computer could start, not even what ends the agent. So each
// run gets a limit of its own, which everything that it starts inherits and can't raise.
//
// The system compares the limit with all programs of the person, so it depends on how many there are
// at the start. On Linux, it doesn't count for root.
const (
	mostPrograms = 500 // how many a run may add
	fewest       = 50  // with less room than this, a run doesn't start
	reserved     = 200 // what always stays for the person
)

// The helper counts the programs of its run at each look. It ends the run a little before the system's
// limit, so that people read a clear reason, and not strange errors of a build that can't go on.
var enough = func(room int) int { return room * 4 / 5 }

// ErrTooMany means that there is no room for a run.
var ErrTooMany = errors.New("too many programs are running on this computer. Close some and try again")

func programLimit(mine, allowed uint64) (uint64, error) {
	// Closing programs can't help here.
	if allowed < reserved+fewest+1 {
		return 0, fmt.Errorf("this system lets you run only %d programs at once, and an agent needs a limit of at least %d here. That is a setting of the system, for example ulimit -u", allowed, mine+reserved+fewest)
	}
	limit := min(mine+mostPrograms, allowed-reserved)
	if limit < mine+fewest {
		return 0, ErrTooMany
	}
	return limit, nil
}

// launch is what the helper hands to its own program, started a third time. That one sets the limit
// for itself, which can't be taken back, and then turns into the program of the run.
type launch struct {
	Path  string
	Args  []string
	Limit uint64
}

const launchVariable = "WORKBENCH_LAUNCH"

// roomNow returns the limit for a new run, and how many programs that leaves for it.
var roomNow = func() (limit, room int, err error) {
	_, _, mine, err := read()
	if err != nil {
		return 0, 0, err
	}
	var now syscall.Rlimit
	if err := syscall.Getrlimit(limitPrograms, &now); err != nil {
		return 0, 0, err
	}
	most, err := programLimit(uint64(mine), uint64(now.Cur))
	return int(most), int(most) - mine, err
}

// The person can start more programs during a run, until nothing is left for it. This close to the
// limit, we remember that, because the run may fail with an error that nobody understands.
var nearly = 5

func crowded(limit int) bool {
	_, _, mine, err := read()
	return err == nil && mine > limit-nearly
}

// newLaunch also returns the limit, and how many programs the run may have.
func newLaunch(c Command) (text string, limit, room int, err error) {
	limit, room, err = roomNow()
	if err != nil {
		return "", 0, 0, err
	}
	l, err := json.Marshal(launch{c.Path, c.Args, uint64(limit)})
	return launchVariable + "=" + string(l), limit, room, err
}

// takeOff returns only if something went wrong.
func takeOff(text string) int {
	var l launch
	if json.Unmarshal([]byte(text), &l) != nil {
		return 1
	}
	if err := syscall.Setrlimit(limitPrograms, &syscall.Rlimit{Cur: l.Limit, Max: l.Limit}); err != nil {
		os.Stderr.WriteString("couldn't limit the number of programs\n")
		return 1
	}
	env := slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(s, launchVariable+"=") })
	err := syscall.Exec(l.Path, append([]string{l.Path}, l.Args...), env)
	os.Stderr.WriteString("couldn't start: " + err.Error() + "\n")
	return 1
}
