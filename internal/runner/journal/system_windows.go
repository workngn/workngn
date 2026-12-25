package journal

import (
	"errors"
	"os"
)

// Runs are refused on Windows for now, so nothing here is called.
const supported = false

func openFile(string, int) (*os.File, error) { return nil, errors.ErrUnsupported }
func lockFile(*os.File) error                { return errors.ErrUnsupported }
func unlockFile(*os.File)                    {}
func isDiskFull(error) bool                  { return false }
