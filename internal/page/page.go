// Package page delivers the built page beside the requests, so that one program is enough.
package page

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"workbench/internal/compress"
)

// Policy tells the browser what the page may do: load things from our own address, and nothing else.
// Only pictures may also come from the page's own memory (blob:), to show one before it is uploaded.
// If someone finds a way to slip a script into the page, the browser refuses to run it. Nothing may
// put our page into a frame, where it could trick people into clicking.
//
// If the page needs something new, such as another address, change it here and think about what else
// that allows. Never allow 'unsafe-inline' or 'unsafe-eval' for scripts.
const Policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; font-src 'self'; connect-src 'self'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// The types are listed here, because the ones that Go finds depend on the computer. Browsers are told
// not to guess, so a wrong one would break the page.
var types = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".svg":   "image/svg+xml",
	".webp":  "image/webp",
	".png":   "image/png",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
}

const (
	home   = "/index.html"
	assets = "/assets/"      // files with a hash of their content in the name
	others = "/licenses.txt" // of the software of others inside the program, from cmd/licenses
)

type file struct {
	kind    string
	content []byte
	packed  []byte // the same with gzip, or nil if that isn't smaller
}

// Handler answers everything below /api with api, and everything else with the page in built. built is
// nil if the program was built without the page.
func Handler(built fs.FS, api http.Handler) (http.Handler, error) {
	return withPrevious(built, api, "")
}

func withPrevious(built fs.FS, api http.Handler, previous string) (http.Handler, error) {
	files, err := read(built, previous)
	if err != nil {
		return nil, fmt.Errorf("read the built page: %w", err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		header.Set("Content-Security-Policy", Policy)
		header.Set("Referrer-Policy", "same-origin") // other websites don't learn which channel a link was in
		refuse := func(status int, message string) {
			header.Set("Cache-Control", "no-store")
			http.Error(w, message, status)
		}
		name, keep := home, "no-cache" // the browser asks each time, so an update shows at once
		if strings.HasPrefix(r.URL.Path, assets) {
			name, keep = r.URL.Path, "public, max-age=31536000, immutable" // another content has another name
		}
		if r.URL.Path == others {
			name = others
		}
		found, ok := files[name]
		switch {
		case files == nil:
			refuse(http.StatusNotFound, "This server was built without the page. To build it with the page: make build")
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			header.Set("Allow", "GET, HEAD")
			refuse(http.StatusMethodNotAllowed, "This address only shows the page.")
		case !ok:
			refuse(http.StatusNotFound, "This file doesn't exist.")
		default:
			header.Set("Content-Type", found.kind)
			header.Set("Cache-Control", keep)
			if found.packed != nil {
				header.Set("Vary", "Accept-Encoding")
				if compress.Accepts(r) {
					header.Set("Content-Encoding", "gzip")
					header.Set("Content-Length", strconv.Itoa(len(found.packed)))
					w.Write(found.packed) // if the browser is gone, nobody misses it. HEAD sends only the headers
					return
				}
			}
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(found.content))
		}
	}), nil
}

// read collects the files by their address. Only these can ever be sent.
func read(built fs.FS, previous string) (map[string]file, error) {
	if built == nil {
		return nil, nil
	}
	files := map[string]file{}
	err := fs.WalkDir(built, ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && name == ".vite" {
			return fs.SkipDir // what Vite says about its work, for other programs
		}
		if err != nil || entry.IsDir() {
			return err
		}
		kind, known := types[path.Ext(name)]
		if !known {
			return fmt.Errorf("%s has an unknown type. Add it to the list in internal/page", name)
		}
		content, err := fs.ReadFile(built, name)
		if name == "index.html" && previous != "" {
			meta := `<meta name="previous-public-url" content="` + html.EscapeString(previous) + `">`
			content = bytes.Replace(content, []byte("</head>"), []byte(meta+"</head>"), 1)
		}
		found := file{kind: kind, content: content}
		if packed := compress.Tightly(content); len(packed) < len(content)*9/10 { // pictures and fonts are packed already
			found.packed = packed
		}
		files["/"+name] = found
		return err
	})
	if err != nil {
		return nil, err
	}
	if _, ok := files[home]; !ok {
		return nil, errors.New("it has no index.html")
	}
	return files, nil
}
