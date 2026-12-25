package runner

import (
	"os"
	"syscall"
)

var flushConsole = syscall.NewLazyDLL("kernel32.dll").NewProc("FlushConsoleInputBuffer")

// forgetTyped throws away what was typed in a terminal and not read yet. It returns false if
// the input isn't a terminal.
func forgetTyped(terminal *os.File) bool {
	worked, _, _ := flushConsole.Call(terminal.Fd())
	return worked != 0
}
