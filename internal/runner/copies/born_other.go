//go:build !linux

package copies

// born isn't needed here. On macOS, a disk never gives a folder's number to another one, and the
// time of creation could be changed.
func born(string) int64 { return 0 }
