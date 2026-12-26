package channels

import (
	"strings"
	"testing"
)

func TestCleanNameNormalizesBeforeCounting(t *testing.T) {
	got, err := cleanName(strings.Repeat("E\u0301", 80))
	if err != nil || got != strings.Repeat("é", 80) {
		t.Fatalf("got %q, %v, want 80 composed letters", got, err)
	}
}
