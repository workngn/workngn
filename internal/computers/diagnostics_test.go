package computers

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestOfflineLog(t *testing.T) {
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	if err := <-w.accept(t, key); err != nil {
		t.Fatal(err)
	}
	computer, err := w.service.Find(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	details := laptop
	details.Name = "MARKcomputer"
	var out bytes.Buffer
	before := slog.Default()
	defer slog.SetDefault(before)
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	connection, err := w.service.GoOnline(t.Context(), computer, details)
	if err != nil {
		t.Fatal(err)
	}
	if err := connection.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "computer offline") || strings.Contains(out.String(), "MARK") {
		t.Error("missing safe offline notice")
	}
}
