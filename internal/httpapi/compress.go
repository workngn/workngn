package httpapi

import (
	"io"
	"net/http"

	"workbench/internal/compress"
)

// ReadFrom keeps the quick way for files, which the system sends by itself.
func (p requestWriter) ReadFrom(from io.Reader) (int64, error) {
	return io.Copy(p.ResponseWriter, from)
}

const worthPacking = 1024 // in bytes. Below that, it saves nothing that anyone notices

// Only pack GET replies. Even with HTTPS, the size can reveal a secret in a POST reply.
func mayPack(r *http.Request) bool {
	return r.Method == http.MethodGet && r.Header.Get("Upgrade") == "" && compress.Accepts(r)
}
