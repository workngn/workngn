package runner

import (
	"os"
	"syscall"
)

func columns(file *os.File) int {
	var mode uint32
	if syscall.GetConsoleMode(syscall.Handle(file.Fd()), &mode) != nil {
		return 0
	}
	return 60
}
