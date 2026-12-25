//go:build !darwin

package copies

import "io/fs"

// unlock does nothing: elsewhere, only an administrator can protect a file from its owner.
func unlock(string, fs.FileInfo) error { return nil }

// These are only for the access lists of macOS.
func openList(string, uint32) error { return nil }
func openLists(string) error        { return nil }
