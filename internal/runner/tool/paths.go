package tool

import "path/filepath"

// File names a file relative to the copy when possible and hides private details.
func (h *Hider) File(copy, path string) string {
	if name, err := filepath.Rel(copy, path); err == nil && filepath.IsLocal(name) {
		path = name
	}
	return Short(h.Clean(path))
}

// RealPath follows links, also if the end of the path doesn't exist.
func RealPath(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	if parent := filepath.Dir(path); parent != path {
		return filepath.Join(RealPath(parent), filepath.Base(path))
	}
	return path
}
