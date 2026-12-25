//go:build !windows

package runner

import (
	"io/fs"
	"syscall"
)

// number is the system's own number for a folder on its disk.
func number(info fs.FileInfo) uint64 { return uint64(info.Sys().(*syscall.Stat_t).Ino) }
