//go:build !darwin

package runner

import (
	"errors"
	"os"
)

// No runner can keep a key yet. This is needed on Linux as soon as one can.
func hideTyped(*os.File) (more func() bool, show func(), err error) {
	return nil, nil, errors.ErrUnsupported
}
