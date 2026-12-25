package runner

import (
	"os"
	"syscall"
	"time"
	"unsafe"
)

// hideTyped makes a terminal stop showing what is typed, and throws away what was typed before. The
// function "more" waits 0.3 seconds, and says whether anything came after the line that was read, also
// without Enter. "show" makes typing visible again. Input that isn't a terminal gives an error.
func hideTyped(terminal *os.File) (more func() bool, show func(), err error) {
	var before syscall.Termios
	control := func(request uintptr, state *syscall.Termios) error {
		if _, _, code := syscall.Syscall(syscall.SYS_IOCTL, terminal.Fd(), request, uintptr(unsafe.Pointer(state))); code != 0 {
			return code
		}
		return nil
	}
	if err := control(syscall.TIOCGETA, &before); err != nil {
		return nil, nil, err
	}
	hidden := before
	hidden.Lflag &^= syscall.ECHO
	// At once. The usual way waits until the terminal has shown everything, and that may take forever.
	if err := control(syscall.TIOCSETA, &hidden); err != nil {
		return nil, nil, err
	}
	forgetTyped(terminal)
	more = func() bool {
		atOnce := hidden
		atOnce.Lflag &^= syscall.ICANON // without waiting for Enter
		atOnce.Cc[syscall.VMIN], atOnce.Cc[syscall.VTIME] = 0, 3
		if control(syscall.TIOCSETA, &atOnce) != nil {
			return true // we can't tell, so the key doesn't count
		}
		n, _ := terminal.Read(make([]byte, 1))
		return n > 0
	}
	show = func() {
		// The rest of a paste, perhaps still on its way. Otherwise the shell would run it as a command.
		time.Sleep(settle)
		forgetTyped(terminal)
		control(syscall.TIOCSETA, &before)
	}
	return more, show, nil
}
