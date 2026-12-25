//go:build !darwin

package runner

// spelling returns the path of a folder as the disk writes it. Here, the path without links is that.
func spelling(path string) (string, error) { return path, nil }
