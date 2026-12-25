package httpapi

import (
	"io"
	"net/http"

	"workbench/internal/compress"
)

// packing marks an answer that writeJSON may make smaller.
//
// Only answers to GET are packed. Whoever watches a connection sees how long an answer is, also with https,
// and packing makes that depend on what repeats in it. The answers that hold a secret, such as a new
// invite link, come from a POST.
type packing struct{ http.ResponseWriter }

func (p packing) Unwrap() http.ResponseWriter { return p.ResponseWriter } // for http.ResponseController

// ReadFrom keeps the quick way for files, which the system sends by itself.
func (p packing) ReadFrom(from io.Reader) (int64, error) { return io.Copy(p.ResponseWriter, from) }

const worthPacking = 1024 // in bytes. Below that, it saves nothing that anyone notices

func mayPack(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	if r.Method != http.MethodGet || r.Header.Get("Upgrade") != "" || !compress.Accepts(r) {
		return w
	}
	return packing{w}
}
