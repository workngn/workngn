package runner

import (
	"os"
	"syscall"
	"unsafe"
)

// forgetTyped throws away what was typed in a terminal and not read yet, also half a line. It
// returns false if the input isn't a terminal.
func forgetTyped(terminal *os.File) bool {
	unread := int32(syscall.O_RDONLY + 1) // FREAD in the system's own words
	_, _, failed := syscall.Syscall(syscall.SYS_IOCTL, terminal.Fd(), syscall.TIOCFLUSH, uintptr(unsafe.Pointer(&unread)))
	return failed == 0
}
