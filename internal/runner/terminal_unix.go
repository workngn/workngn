//go:build darwin || linux

package runner

import (
	"os"
	"syscall"
	"unsafe"
)

func columns(file *os.File) int {
	var size [4]uint16 // rows, columns, pixels across and down
	if _, _, err := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size))); err != 0 {
		return 0
	}
	if size[1] == 0 { // SSH without a window size
		return 60
	}
	return int(size[1])
}
