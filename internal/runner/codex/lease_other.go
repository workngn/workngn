//go:build !darwin && !linux

package codex

import "os"

// The runner can't isolate Codex on this system.
func singleFile(os.FileInfo) bool { return false }
func lockCurrent(*os.File) error  { return errProfileGone }
