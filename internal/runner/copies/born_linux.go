package copies

import (
	"encoding/binary"
	"runtime"
	"syscall"
	"unsafe"
)

// born returns when a file was created, or 0 if the system doesn't say. Disks on Linux often give the
// number of a deleted folder to the next one, so the number alone isn't enough there. Nobody can
// change this time. Go's own library doesn't know the call, which is statx.
func born(path string) int64 {
	number, known := map[string]uintptr{"amd64": 332, "arm64": 291}[runtime.GOARCH]
	name, err := syscall.BytePtrFromString(path)
	if !known || err != nil {
		return 0
	}
	const here, notThroughLinks, wanted, size, mask, seconds = -100, 0x100, 0x800, 256, 0, 80
	var about [size]byte
	at := here
	_, _, failed := syscall.Syscall6(number, uintptr(at), uintptr(unsafe.Pointer(name)), notThroughLinks, wanted, uintptr(unsafe.Pointer(&about)), 0)
	if failed != 0 || binary.NativeEndian.Uint32(about[mask:])&wanted == 0 {
		return 0
	}
	return int64(binary.NativeEndian.Uint64(about[seconds:]))*1e9 + int64(binary.NativeEndian.Uint32(about[seconds+8:]))
}
