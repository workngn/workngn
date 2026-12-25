package export

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportRemovalLog(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	texts, err := os.Open(dir) // A non-empty directory can't be removed.
	if err != nil {
		t.Fatal(err)
	}
	(&Export{texts: texts}).Close()
	if !strings.Contains(log.String(), "remove temporary export") || strings.Contains(log.String(), dir) {
		t.Fatalf("log %q", log.String())
	}
}
