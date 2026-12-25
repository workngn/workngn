package compress

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAccepts(t *testing.T) {
	for header, want := range map[string]bool{
		"gzip, deflate, br, zstd": true, "br, gzip": true, "GZIP": true, "br;q=1.0, gzip;q=0.8": true,
		"": false, "br": false, "gzip;q=0": false, "gzip; q=0.0": false, "x-gzipped": false, "identity": false,
	} {
		if got := Accepts(&http.Request{Header: http.Header{"Accept-Encoding": {header}}}); got != want {
			t.Errorf("%q: %v", header, got)
		}
	}
	if Accepts(&http.Request{}) {
		t.Error("without the header")
	}
}

func TestPacking(t *testing.T) {
	content := []byte(strings.Repeat("a ticket, ", 1000))
	for name, pack := range map[string]func([]byte) []byte{"quickly": Quickly, "quickly again": Quickly, "tightly": Tightly} {
		packed := pack(content)
		reader, err := gzip.NewReader(bytes.NewReader(packed))
		if err != nil {
			t.Fatal(name, err)
		}
		if got, err := io.ReadAll(reader); err != nil || !bytes.Equal(got, content) || len(packed) > len(content)/10 {
			t.Errorf("%s: %d bytes, %v", name, len(packed), err)
		}
	}
}
