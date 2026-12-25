//go:build !windows

package runner

import (
	"errors"
	"os"
	"syscall"
)

// lockFile returns errBusy if another program has the lock. The system releases it when the
// program ends, however that happens.
func lockFile(path string) (unlock func(), err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, err
	}
	return func() {
		// Closing alone isn't enough. A program that is being started right now has a copy of the file for a
		// moment, and would keep the lock.
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}, nil
}
