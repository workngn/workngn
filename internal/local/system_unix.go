//go:build !windows

package local

import (
	"errors"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrLocked means that another program has the lock.
var ErrLocked = errors.New("another program has the lock")

// Lock takes a lock that the system releases when this program ends, however that happens.
func Lock(path string) (unlock func(), err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN) // a program that starts right now may have a copy of the file
		file.Close()
	}, nil
}

func isFull(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }

// space returns the free bytes on the disk. If the system doesn't say, there is enough.
func (p *Place) space() uint64 {
	var disk syscall.Statfs_t
	if syscall.Statfs(p.Folder, &disk) != nil {
		return math.MaxUint64
	}
	return uint64(disk.Bavail) * uint64(disk.Bsize)
}

// apart gives a program a group of its own. Otherwise Ctrl+C would also end Postgres, while the server still
// finishes its requests.
func apart(program *exec.Cmd) {
	program.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// A kill would leave some of the system's shared memory taken, and a Mac has room for only 32 databases.
	program.Cancel = func() error { return syscall.Kill(-program.Process.Pid, syscall.SIGTERM) }
	program.WaitDelay = 10 * time.Second
}

// isRefused says that a socket file is there, but nobody listens.
func isRefused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }

func isRunning(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// Postgres's own signals: "fast" ends its connections and saves everything. "Immediate" leaves the saving to
// the next start, as after a power cut.
func stopFast(pid int) error        { return syscall.Kill(pid, syscall.SIGINT) }
func stopImmediately(pid int) error { return syscall.Kill(pid, syscall.SIGQUIT) }

// commandOf says how a program was started, or "" if there is none.
func commandOf(pid int) (string, error) {
	ps := exec.Command("/bin/ps", "-ww", "-o", "command=", "-p", strconv.Itoa(pid))
	ps.Env = []string{"LC_ALL=en_US.UTF-8"} // otherwise it writes letters such as é in another way
	out, err := ps.Output()
	if _, ended := errors.AsType[*exec.ExitError](err); ended && len(out) == 0 {
		return "", nil
	}
	return strings.TrimSpace(string(out)), err
}
