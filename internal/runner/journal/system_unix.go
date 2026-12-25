//go:build !windows

package journal

import (
	"errors"
	"os"
	"syscall"
)

const supported = true

// openFile doesn't follow a link, and doesn't wait if the name belongs to a pipe.
func openFile(path string, how int) (*os.File, error) {
	return os.OpenFile(path, how|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
}

// lockFile returns ErrBusy if someone else has the lock. The system releases it when the program
// ends, however that happens.
func lockFile(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrBusy
	}
	return err
}

// unlockFile lets others in at once. Closing the file isn't enough: any program that the runner
// starts at the same moment has it open for an instant too.
func unlockFile(file *os.File) { syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
