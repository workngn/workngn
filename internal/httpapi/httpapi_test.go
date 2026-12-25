package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeDB lets each test decide how the database behaves.
type fakeDB struct{ ping func(context.Context) error }

func (f fakeDB) Ping(ctx context.Context) error { return f.ping(ctx) }

func TestHealth(t *testing.T) {
	tests := map[string]struct {
		ping func(context.Context) error
		code int
		body string
		log  string
	}{
		"working": {
			ping: func(context.Context) error { return nil },
			code: 200,
			body: `{"database":"ok","version":"1.2.3"}`,
		},
		"down": {
			ping: func(context.Context) error { return errors.New("secret detail") },
			code: 503,
			body: `{"database":"unavailable","version":"1.2.3"}`, // no detail for the browser
			log:  "secret detail",                                // but we can find it in the log
		},
		"never answers": {
			ping: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
			code: 503,
			body: `{"database":"unavailable","version":"1.2.3"}`,
			log:  "deadline exceeded",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			rec := httptest.NewRecorder()
			// Without its own limit, "never answers" would end here after 3 seconds, and fail.
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			start := time.Now()
			New(fakeDB{tt.ping}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "1.2.3", nil).ServeHTTP(rec,
				httptest.NewRequestWithContext(ctx, "GET", "/api/v1/health", nil))

			if took := time.Since(start); took >= 3*time.Second {
				t.Errorf("took %v", took)
			}
			if rec.Code != tt.code || strings.TrimSpace(rec.Body.String()) != tt.body {
				t.Errorf("code=%d body=%s", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("content type %q", got)
			}
			if (tt.log == "" && log.Len() > 0) || !strings.Contains(log.String(), tt.log) {
				t.Errorf("log=%q, want %q", log, tt.log)
			}
		})
	}
}

// captureLog collects what is logged during one test.
func captureLog(t *testing.T) *bytes.Buffer {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &log
}
