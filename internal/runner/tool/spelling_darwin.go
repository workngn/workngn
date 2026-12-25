package tool

import (
	"bytes"
	"syscall"
	"unsafe"
)

// realName asks for the path of an open file. It opens only to ask, so it never waits or reads.
func realName(path string) (string, bool) {
	const getPath, onlyAsk = 50, 0x8000 // F_GETPATH and O_EVTONLY
	file, err := syscall.Open(path, onlyAsk|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", false
	}
	defer syscall.Close(file)
	var raw [1024]byte
	if _, _, failed := syscall.Syscall(syscall.SYS_FCNTL, uintptr(file), getPath, uintptr(unsafe.Pointer(&raw[0]))); failed != 0 {
		return "", false
	}
	name, _, _ := bytes.Cut(raw[:], []byte{0})
	return string(name), len(name) > 0
}
