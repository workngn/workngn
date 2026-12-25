package runner

import "io/fs"

// number isn't known here yet. So on Windows, only the place of a folder counts.
func number(fs.FileInfo) uint64 { return 0 }
