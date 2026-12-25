//go:build page

// Package web holds the built page, if the program is built with -tags page. "make build" does that,
// after it has built the page into dist.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Built returns the files of the built page.
func Built() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // can't happen, because "dist" is a valid name
	}
	return files
}
