package copies

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
)

// Runs are refused on Windows for now, so New returns an error and nothing here is called.
const supported = false

type identity struct{}

func lockFile(*os.File) error                            { return errors.ErrUnsupported }
func unlockFile(*os.File)                                {}
func inode(fs.FileInfo) uint64                           { return 0 }
func identityOf(fs.FileInfo) (which identity, names int) { return identity{}, 1 }
func together(*exec.Cmd)                                 {}
func endTogether(*exec.Cmd) error                        { return errors.ErrUnsupported }
func freeRoom(string) (uint64, error)                    { return 0, errors.ErrUnsupported }
