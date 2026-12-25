package runner

import (
	"bytes"
	"os"
	"syscall"
	"unsafe"
)

// spelling returns the path of a folder as the disk writes it. On a Mac, capitals don't matter, and
// a second path through /System/Volumes/Data leads to the same folder.
func spelling(path string) (string, error) {
	folder, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer folder.Close()
	var found [1024]byte // the longest path that the system knows
	_, _, failed := syscall.Syscall(syscall.SYS_FCNTL, folder.Fd(), syscall.F_GETPATH, uintptr(unsafe.Pointer(&found)))
	if failed != 0 {
		return "", failed
	}
	text, _, _ := bytes.Cut(found[:], []byte{0})
	return string(text), nil
}
