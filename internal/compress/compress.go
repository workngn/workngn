// Package compress makes answers smaller on their way to the browser. It uses gzip, which every browser
// and every proxy understands.
package compress

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// Accepts says whether the browser can unpack gzip. An answer that depends on this needs the header Vary.
func Accepts(r *http.Request) bool {
	for part := range strings.SplitSeq(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		name, details, _ := strings.Cut(part, ";")
		if name = strings.TrimSpace(name); !strings.EqualFold(name, "gzip") {
			continue
		}
		weight, found := strings.CutPrefix(strings.ReplaceAll(details, " ", ""), "q=")
		if !found {
			return true
		}
		number, err := strconv.ParseFloat(weight, 64)
		return err == nil && number > 0
	}
	return false
}

var quick = sync.Pool{New: func() any {
	writer, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed) // fails only for a level that doesn't exist
	return writer
}}

// Quickly packs something that is sent once.
func Quickly(content []byte) []byte {
	writer := quick.Get().(*gzip.Writer)
	defer quick.Put(writer)
	return pack(writer, content)
}

// Tightly packs something that is sent many times.
func Tightly(content []byte) []byte {
	writer, _ := gzip.NewWriterLevel(nil, gzip.BestCompression)
	return pack(writer, content)
}

func pack(writer *gzip.Writer, content []byte) []byte {
	var packed bytes.Buffer
	writer.Reset(&packed)
	writer.Write(content) // writing to memory never fails
	writer.Close()
	return packed.Bytes()
}
