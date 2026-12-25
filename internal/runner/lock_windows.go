package runner

import (
	"errors"
	"syscall"
)

// lockFile returns errBusy if another program has the lock. It opens the file without sharing it,
// so nobody else can open it. The system closes it when the program ends, however that happens.
func lockFile(path string) (unlock func(), err error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	const alone, sharingViolation = 0, syscall.Errno(32)
	file, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, alone, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(err, sharingViolation) {
		return nil, errBusy
	}
	if err != nil {
		return nil, err
	}
	return func() { syscall.CloseHandle(file) }, nil
}
