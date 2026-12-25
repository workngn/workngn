//go:build !windows

package copies

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"syscall"
)

const supported = true

// lockFile returns ErrBusy if another program has the lock. The system releases it when the last
// program that has this file open ends, however that happens.
func lockFile(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrBusy
	}
	return err
}

// unlockFile lets others in at once. Closing the file isn't enough: any program that we start at the
// same moment, for another run, has it open for an instant too.
func unlockFile(file *os.File) { syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }

func inode(info fs.FileInfo) uint64 { return info.Sys().(*syscall.Stat_t).Ino }

// freeRoom returns how many bytes a person can still write on the disk of a folder.
func freeRoom(folder string) (uint64, error) {
	var disk syscall.Statfs_t
	err := syscall.Statfs(folder, &disk)
	return uint64(disk.Bavail) * uint64(disk.Bsize), err
}

// disk and inode together say which file it is, whatever its names are.
type identity struct{ disk, inode uint64 }

func identityOf(info fs.FileInfo) (which identity, names int) {
	stat := info.Sys().(*syscall.Stat_t)
	return identity{uint64(stat.Dev), stat.Ino}, int(stat.Nlink)
}

// together puts a command and everything it starts into one group, so that it can end together.
func together(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func endTogether(cmd *exec.Cmd) error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
