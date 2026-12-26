package backup

import (
	"bytes"
	"errors"
	"strings"
	"syscall"
	"testing"
)

func TestNoSpaceForBackup(t *testing.T) {
	old := newPlace(t)
	old.fill()
	var partial bytes.Buffer
	// Everything fits but the last entry, which has the checksum.
	left := -1
	_, err := Write(t.Context(), old.address, old.folder, writerFunc(func(p []byte) (int, error) {
		if left < 0 && bytes.HasPrefix(p, []byte(lastName+"\x00")) {
			left = 512 + 10
		}
		if left >= 0 {
			if len(p) > left {
				n, _ := partial.Write(p[:left])
				return n, syscall.ENOSPC
			}
			left -= len(p)
		}
		return partial.Write(p)
	}))
	if !errors.Is(err, syscall.ENOSPC) || !strings.Contains(err.Error(), "no space left where") {
		t.Fatalf("write: %v", err)
	}
	fresh := emptyPlace(t)
	if _, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(partial.Bytes())); !errors.Is(err, errDamaged) {
		t.Fatalf("restore: %v", err)
	}
	fresh.expectNothing("disk full")
	whole, _ := old.backUp()
	if _, err := Restore(t.Context(), fresh.address, fresh.folder, bytes.NewReader(whole)); err != nil {
		t.Fatal(err)
	}
}
