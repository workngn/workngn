//go:build !darwin

package tool

import "path/filepath"

func realName(path string) (string, bool) {
	real, err := filepath.EvalSymlinks(path)
	return real, err == nil
}
