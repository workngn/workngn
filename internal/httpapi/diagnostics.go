package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/ai"
	"workbench/internal/database"
	"workbench/internal/mail"
	"workbench/internal/secrets"
)

type diagnosis struct{ kind, cause, next string }

// Only these messages can reach the server log. Never format an error, even
// inside another error. It may contain a path, a query or a service's reply.
var diagnoses = map[string]diagnosis{
	"nobody can connect an AI service":                 {"ai", "encryption key unavailable", "check SECRETS_KEY"},
	"nobody can upload files":                          {"upload", "FILES_FOLDER is not set", "set FILES_FOLDER"},
	"look after agents":                                {"agent", "agent check failed", "check the database and runner connections"},
	"clean up":                                         {"cleanup", "scheduled cleanup failed", "check the database and file storage"},
	"the backup wasn't opened":                         {"backup", "could not read backup", "check the backup and file permissions"},
	"no backup was saved":                              {"backup", "could not save backup", "check free space and folder permissions"},
	"the app couldn't sign in":                         {"app", "sign-in failed", "check the local database"},
	"the app couldn't help after a forgotten password": {"app", "password recovery failed", "check the local database"},
	"another start won't see that this one runs":       {"app", "could not record startup", "check folder permissions"},
	"could not remove temporary export":                {"export", "could not remove temporary file", "check temporary folder permissions"},
	"the state of an AI service was not saved":         {"ai", "could not save service state", "check the database"},
	"live connection":                                  {"live", "live updates interrupted", "check the connection and proxy"},
	"runner connection":                                {"computer", "runner connection failed", "check the runner and network"},
	"delete removed files":                             {"cleanup", "file removal failed", "check FILES_FOLDER permissions"},
	"export a workspace":                               {"export", "archive transfer interrupted", "check the download connection and file storage"},
	"database unavailable":                             {"database", "it can't be reached", "check the database logs and connection"},
	"database available again":                         {"database", "it answers again", "nothing, the server goes on by itself"},
	"forwarded visitor address ignored":                {"proxy", "the proxy is not in TRUSTED_PROXIES, so everyone behind it shares one sign-in limit", "add the address of the proxy to TRUSTED_PROXIES"},
	"write reply":                                      {"reply", "could not encode reply", "report the time and request to the maintainers"},
	"send reply":                                       {"reply", "could not send reply", "check the client connection and proxy"},
	"request failed":                                   {"request", "unexpected server error", "check the database and server logs at this time"},
	"slow request":                                     {"slow", "request took at least one second", "check server load and database activity at this time"},
	"email a link for a new address":                   delivery,
	"email the old address about a change":             delivery,
	"email a reset link":                               delivery,
	"email unavailable":                                {"mail", "email is not configured", "set MAIL_SERVER or use reset-link"},
	"invitation ended":                                 {"invitation", "invite link no longer works", "ask for a new invitation"},
	"upload incomplete":                                {"upload", "file did not arrive completely", "check the connection and retry the upload"},
	"upload storage full":                              {"upload", "file storage limit reached", "check the file storage limit"},
	"upload storage unavailable":                       {"upload", "file storage is not configured", "set FILES_FOLDER"},
	"computer offline":                                 {"computer", "no runner connection", "start the runner and check its network"},
	"AI help failed":                                   {"ai", "no answer from the AI service", "check the AI help page"},
	"tool timed out":                                   {"tool", "tool did not answer in time", "check the tool and try again"},
	"tool unreachable":                                 {"tool", "could not reach the tool", "check the tool address and network"},
}

var delivery = diagnosis{"mail", "email delivery failed", "check MAIL_SERVER and the mail server logs"}

func (d *diagnosis) explain(err error) {
	var pg *pgconn.PgError
	var connection *pgconn.ConnectError
	var refused *mail.Refusal
	switch {
	case diskIsFull(err):
		d.cause, d.next = causeOf(err), "free disk space and try again"
	case errors.Is(err, context.DeadlineExceeded):
		d.cause = "it took too long"
	case errors.Is(err, context.Canceled):
		d.cause = "operation canceled"
	case errors.Is(err, syscall.ECONNREFUSED):
		d.cause = "connection refused"
	case errors.Is(err, syscall.EPIPE), errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.ErrUnexpectedEOF):
		d.cause = "connection broke off"
	case errors.Is(err, syscall.EACCES):
		d.cause, d.next = "permission denied", "check file and folder permissions"
	case errors.Is(err, secrets.ErrNoKey):
		d.cause = "SECRETS_KEY is not set"
	case errors.As(err, &refused):
		d.cause = fmt.Sprintf("mail server refused %s with code %d", refused.Part(), refused.Code())
		switch {
		case refused.Code() == 552:
			d.next = "check the message size and mailbox space"
		case refused.Part() == "sign-in":
			d.next = "check the mail account settings"
		case refused.Part() == "the sender in MAIL_FROM":
			d.next = "check MAIL_FROM"
		}
	case errors.Is(err, mail.ErrTemporary):
		d.cause = "temporary mail delivery failure"
	case errors.As(err, &connection):
		d.cause, d.next = "database connection failed", "check the database logs and connection"
	case errors.As(err, &pg):
		d.cause, d.next = "database rejected the operation", "check the database logs at this time"
		switch pg.Code {
		case "23514":
			d.cause = "database rejected a value that failed a check"
		case "23505":
			d.cause = "database rejected a duplicate value"
		case "53300":
			d.cause = "database has no free connections"
		}
		// The names of constraints are our own.
		d.cause += " (" + strings.TrimSpace(pg.Code+" "+pg.ConstraintName) + ")"
	default:
		d.cause += " (" + causeOf(err) + ")"
	}
}

// waitsForOthers says whether a request takes as long as somebody's line or another service needs.
// Being slow then says nothing about this server.
func waitsForOthers(pattern routePattern) bool {
	path := string(pattern)
	for _, end := range []string{"/live", "/files", "/files/{fileId}", "/export", "/summary", "/draft", "/skill-imports"} {
		if strings.HasSuffix(path, end) {
			return true
		}
	}
	for _, part := range []string{"/runner/", "/ai/services", "/connected-tools", "/tool-sign-in/"} {
		if strings.Contains(path, part) {
			return true
		}
	}
	return false
}

// ownPlace finds our functions in the text that Go writes about a crash, each with its file and line.
var ownPlace = regexp.MustCompile(`(?m)^workbench/([\w/]+)\.[^\n]*\n\t\S*/(\w+\.go:\d+)`)

// crash explains what Go itself says when a request ends in a panic. That text can hold what people
// wrote and where they are, so only the place in our code is kept.
func crash(message string) (diagnosis, bool) {
	if !strings.HasPrefix(message, "http: panic serving") {
		return diagnosis{}, false
	}
	d := diagnosis{"crash", "a fault in the program", "report this line to the maintainers"}
	if place := ownPlace.FindStringSubmatch(message); place != nil {
		d.cause += " at " + place[1] + "/" + place[2]
	}
	return d, true
}

type incident struct {
	diagnosis
	message, method, pattern string
	level                    slog.Level
}

type serverLog struct {
	out     *slog.TextHandler
	mu      sync.Mutex
	repeats map[incident]int
}

// ServerLog writes the first occurrence immediately. Count only safe fields,
// so different private values cannot create extra entries or stay in memory.
func ServerLog(out io.Writer) *slog.Logger {
	return slog.New(&serverLog{out: slog.NewTextHandler(out, nil), repeats: make(map[incident]int)})
}

func (l *serverLog) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelInfo }
func (l *serverLog) WithAttrs([]slog.Attr) slog.Handler               { return l }
func (l *serverLog) WithGroup(string) slog.Handler                    { return l }

func (l *serverLog) Handle(ctx context.Context, r slog.Record) error {
	d, ok := diagnoses[r.Message]
	if !ok {
		if d, ok = crash(r.Message); ok {
			r.Message, r.Level = "request crashed", slog.LevelError
		} else {
			r.Message = "server"
			d = diagnosis{"server", "unexpected server diagnostic", "check the server and proxy at this time"}
		}
	}
	event := incident{diagnosis: d, message: r.Message, level: r.Level}
	var took time.Duration
	r.Attrs(func(a slog.Attr) bool {
		switch value := a.Value.Any().(type) {
		case requestCause:
			event.explain(value.err)
		case error:
			event.explain(value)
		case routePattern:
			event.pattern = string(value)
		case string:
			if a.Key == "method" {
				switch value {
				case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
					event.method = value
				}
			}
		case time.Duration:
			took = value
		case database.Cause:
			event.cause = string(value)
		case ai.Problem:
			if words := value.Words("AI service"); words != "" {
				event.cause, event.next, _ = strings.Cut(words, ". ")
			}
		}
		return true
	})
	if event.kind == "request" {
		switch {
		case event.method == http.MethodPost && strings.HasSuffix(event.pattern, "/files"):
			event.kind = "upload"
		case strings.HasSuffix(event.pattern, "/export"):
			event.kind = "export"
		case strings.Contains(event.pattern, "/invitations/"):
			event.kind = "invitation"
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.repeats[event]; ok {
		l.repeats[event]++
		return nil
	}
	l.repeats[event] = 0
	time.AfterFunc(time.Minute, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		count := l.repeats[event]
		delete(l.repeats, event)
		if count > 0 {
			l.write(context.Background(), time.Now(), event, 0, count)
		}
	})
	return l.write(ctx, r.Time, event, took, 0)
}

func (l *serverLog) write(ctx context.Context, at time.Time, e incident, took time.Duration, count int) error {
	line := slog.NewRecord(at, e.level, e.message, 0)
	line.Add("kind", e.kind, "cause", e.cause, "next", e.next)
	if e.pattern != "" {
		line.Add("method", e.method, "pattern", e.pattern)
	}
	if took > 0 {
		line.Add("duration", took.Round(time.Millisecond))
	}
	if count > 0 {
		line.Add("repeated", count)
	}
	return l.out.Handle(ctx, line)
}
