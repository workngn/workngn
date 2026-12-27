//go:build darwin || linux

package codex

import (
	"os"
	"syscall"
)

// A rollout or marker with another name could belong to a different ticket.
func singleFile(info os.FileInfo) bool {
	return info.Mode().IsRegular() && info.Sys().(*syscall.Stat_t).Nlink == 1
}

// Closing the descriptor (including at process exit) releases this lock.
func lockCurrent(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
