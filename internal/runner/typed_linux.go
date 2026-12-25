package runner

import (
	"os"
	"syscall"
)

// tcflsh is TCFLSH in the system's own words. Go's syscall package has it on ARM, and leaves it out
// on Intel and AMD processors.
const tcflsh = 0x540B

// forgetTyped throws away what was typed in a terminal and not read yet, also half a line. It
// returns false if the input isn't a terminal.
func forgetTyped(terminal *os.File) bool {
	const unread = 0 // TCIFLUSH in the system's own words
	_, _, failed := syscall.Syscall(syscall.SYS_IOCTL, terminal.Fd(), tcflsh, unread)
	return failed == 0
}
