package runner

import "testing"

// The same sizes as in web/src/sameWords.test.ts, so that one file never has two.
func TestSizesReadAsOnThePage(t *testing.T) {
	for bytes, want := range map[int64]string{
		0: "0 bytes", 1: "1 byte", 999: "999 bytes", 1000: "1 kB", 348_160: "348 kB",
		999_999: "1.0 MB", 1_250_000: "1.3 MB", 26_214_400: "26.2 MB", 999_950_000: "1.0 GB", 4_960_000_000: "5.0 GB",
	} {
		if got := sizeText(bytes); got != want {
			t.Errorf("sizeText(%d) = %q, want %q", bytes, got, want)
		}
	}
}
