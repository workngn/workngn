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
