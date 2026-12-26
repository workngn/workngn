package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/ai"
	"workbench/internal/runs"
	"workbench/internal/skills"
	"workbench/internal/tickets"
)

func TestProblemsGiveANextStep(t *testing.T) {
	check := func(reply *httptest.ResponseRecorder, want string) {
		t.Helper()
		if !strings.Contains(reply.Body.String(), `"message":"`+want+`"`) {
			t.Errorf("got %s, want %q", reply.Body, want)
		}
	}
	reply := httptest.NewRecorder()
	writeRunProblem(reply, runs.ErrOver)
	check(reply, "This action isn't available for this run. Check the ticket to see what happened.")

	reply = httptest.NewRecorder()
	writeTicketProblem(reply, tickets.ErrOtherPeople)
	check(reply, "You can't link this thread to that project. For a public channel, choose a public project. For a private channel, choose a project that uses this channel as its home.")

	reply = httptest.NewRecorder()
	writeTicketProblem(reply, runs.ErrNeedsYes)
	check(reply, "This change would start an agent. Open the ticket to confirm it.")

	reply = httptest.NewRecorder()
	writeProblem(reply, skills.ErrNoSkillThere)
	check(reply, "We couldn't find a usable SKILL.md in this folder on GitHub. Choose the folder that contains the file.")

	reply = httptest.NewRecorder()
	writeAnswerProblem(reply, ai.ErrNoPrice, ai.Drafts, false)
	check(reply, "We have no price for this model, so nothing was sent. Ask an owner to enter the price.")
}

// fakeDB lets each test decide how the database behaves.
type fakeDB struct{ ping func(context.Context) error }

func (f fakeDB) Ping(ctx context.Context) error { return f.ping(ctx) }

func TestHealth(t *testing.T) {
	tests := map[string]struct {
		ping func(context.Context) error
		code int
		body string
	}{
		"working": {
			ping: func(context.Context) error { return nil },
			code: 200,
			body: `{"database":"ok","source":"https://example.com/source","version":"1.2.3"}`,
		},
		"down": {
			ping: func(context.Context) error { return errors.New("secret detail") },
			code: 503,
			body: `{"database":"unavailable","source":"https://example.com/source","version":"1.2.3"}`, // no detail for the browser
		},
		"never answers": {
			ping: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
			code: 503,
			body: `{"database":"unavailable","source":"https://example.com/source","version":"1.2.3"}`,
		},
	}
	for name, tt := range tests {
		check := func(t *testing.T) {
			log := captureLog(t)
			rec := httptest.NewRecorder()
			// Without its own limit, "never answers" would end here after 3 seconds, and fail.
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			start := time.Now()
			New(fakeDB{tt.ping}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "1.2.3", "https://example.com/source", nil).ServeHTTP(rec,
				httptest.NewRequestWithContext(ctx, "GET", "/api/v1/health", nil))

			if err := checkAnswer("GET /api/v1/health", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()); err != nil {
				t.Error(err)
			}
			compared("GET /api/v1/health", rec.Code)
			if took := time.Since(start); took >= 3*time.Second {
				t.Errorf("took %v", took)
			}
			if rec.Code != tt.code || strings.TrimSpace(rec.Body.String()) != tt.body {
				t.Errorf("code=%d body=%s", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("content type %q", got)
			}
			// Docker asks every few seconds. The log has one line for each outage, see internal/database.
			if log.Len() > 0 {
				t.Errorf("log=%q, want nothing", log)
			}
		}
		t.Run(name, func(t *testing.T) { synctest.Test(t, check) })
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

func TestRequestFailureLog(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), "postgres://localhost/test")
	if err != nil {
		t.Fatal(err)
	}
	pool.Close() // Fail the session check before the final route runs.
	people := accounts.New(pool, false)
	defer people.StopMail()
	log := captureLog(t)
	r := httptest.NewRequest("GET", "/api/v1/workspaces/private-name/members?q=private-message", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	reply := httptest.NewRecorder()
	server{accounts: people}.handler().ServeHTTP(reply, r)
	got := log.String()
	if reply.Code != 500 || !strings.Contains(got, "request failed") || !strings.Contains(got, "method=GET") ||
		!strings.Contains(got, "pattern=/api/v1/workspaces/{workspaceId}/members") ||
		strings.Contains(got, "private") {
		t.Fatalf("status %d, log %q", reply.Code, got)
	}
}

// Whoever runs the server learns the reason, but nothing that people wrote, and no path.
func TestRequestFailureSaysWhy(t *testing.T) {
	for want, err := range map[string]error{
		"database error 23514 messages_text_check": &pgconn.PgError{Code: "23514", ConstraintName: "messages_text_check", Message: "private message", Detail: "private detail"},
		"no space left on device":                  &fs.PathError{Op: "write", Path: "/home/private/file", Err: syscall.ENOSPC},
		"it took too long":                         context.DeadlineExceeded,
		"unexpected *errors.errorString":           errors.New("private text"),
	} {
		log := captureLog(t)
		writeProblem(httptest.NewRecorder(), fmt.Errorf("send message: %w", err))
		if !strings.Contains(log.String(), want) || strings.Contains(log.String(), "private") {
			t.Errorf("log %q, want %q", log.String(), want)
		}
	}
}

// People can do something about a full disk, so they learn of it. Everything else stays in the log.
func TestAFullDiskIsNamed(t *testing.T) {
	captureLog(t)
	for _, tt := range []struct {
		err   error
		named bool
	}{
		{&pgconn.PgError{Code: "53100", Message: "could not extend file"}, true},
		{&fs.PathError{Op: "write", Path: "/home/private/file", Err: syscall.ENOSPC}, true},
		{&pgconn.PgError{Code: "53200"}, false},
		{errors.New("private text"), false},
	} {
		reply := httptest.NewRecorder()
		writeProblem(reply, fmt.Errorf("send message: %w", tt.err))
		if said := reply.Body.String(); reply.Code != 500 || strings.Contains(said, "disk is full") != tt.named || strings.Contains(said, "private") {
			t.Errorf("%v: %d %s", tt.err, reply.Code, said)
		}
	}
}
