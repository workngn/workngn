package local

import (
	"errors"
	"math"
	"os/exec"
)

// ErrLocked means that another program has the lock.
var ErrLocked = errors.New("another program has the lock")

var errWindows = errors.New("this doesn't work on Windows yet")

// Lock doesn't work here yet, so nothing starts.
func Lock(string) (func(), error) { return nil, errWindows }

func isFull(error) bool             { return false }
func (p *Place) space() uint64      { return math.MaxUint64 }
func apart(*exec.Cmd)               {}
func isRunning(int) bool            { return false }
func isRefused(error) bool          { return false }
func stopFast(int) error            { return errWindows }
func stopImmediately(int) error     { return errWindows }
func commandOf(int) (string, error) { return "", errWindows }
