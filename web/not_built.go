//go:build !page

// Package web holds the built page, if the program is built with -tags page. See built.go.
package web

import "io/fs"

// Built returns nil, because this program was built without the page.
func Built() fs.FS { return nil }
