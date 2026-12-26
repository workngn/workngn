package httpapi

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/accounts"
	"workbench/internal/ai"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/files"
	"workbench/internal/workspaces"
)

const marked = "MARKmessage MARKtitle MARKname MARK@example.com MARKfile.txt MARKkey MARKlink MARKcookie"

func diagnostics(t *testing.T) *bytes.Buffer {
	log := captureLog(t)
	slog.SetDefault(ServerLog(log))
	return log
}

// Replay every server call with private text in place of each argument.
func TestServerLogSites(t *testing.T) {
	seen := map[string]bool{}
	for _, root := range []string{"..", "../../cmd/server"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok || pkg.Name != "slog" {
					return true
				}
				var level slog.Level
				switch sel.Sel.Name {
				case "Info":
					level = slog.LevelInfo
				case "Error":
					level = slog.LevelError
				case "Warn":
					level = slog.LevelWarn
				default:
					return true
				}

				literal, ok := call.Args[0].(*ast.BasicLit)
				if !ok {
					t.Errorf("%s needs a fixed message", path)
					return true
				}
				msg, _ := strconv.Unquote(literal.Value)
				seen[msg] = true
				t.Run(msg, func(t *testing.T) {
					log := diagnostics(t)
					var args []any
					for i := 1; i < len(call.Args); i += 2 {
						name, ok := call.Args[i].(*ast.BasicLit)
						if !ok || i+1 >= len(call.Args) {
							t.Fatal("expected a fixed field name and value")
						}
						key, _ := strconv.Unquote(name.Value)
						args = append(args, key, errors.New(marked))
					}
					slog.With("detail", marked).Log(t.Context(), level, msg, append(args, "private", marked)...)
					line := log.String()
					if strings.Contains(line, "MARK") {
						t.Error("private text in server log")
					}
					for _, want := range []string{"time=", msg, "kind=", "cause=", "next="} {
						if !strings.Contains(line, want) {
							t.Errorf("missing %s", want)
						}
					}
				})
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for msg := range diagnoses {
		if !seen[msg] {
			t.Errorf("no log site for %q", msg)
		}
	}
}

func TestServerLogBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := diagnostics(t)
		handler := slog.Default().Handler().(*serverLog)
		snapshot := func() string {
			handler.mu.Lock()
			defer handler.mu.Unlock()
			return log.String()
		}
		for range 100 {
			go slog.Error("export a workspace", "error", errors.New(marked))
		}
		synctest.Wait()
		if strings.Count(snapshot(), "\n") != 1 {
			t.Error("expected one immediate line")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := snapshot(); strings.Count(got, "\n") != 2 || !strings.Contains(got, "repeated=99") {
			t.Error("missing repeat count")
		}
	})
}

func TestServerLogDiagnoses(t *testing.T) {
	for kind, err := range map[string]error{
		"upload":     files.ErrFull,
		"invitation": workspaces.ErrInvitationEnded,
		"computer":   computers.ErrOffline,
		"mail":       accounts.ErrMailNotSetUp,
		"ai":         &ai.NoAnswer{Service: marked, Problem: ai.TooSlow},
	} {
		t.Run(kind, func(t *testing.T) {
			log := diagnostics(t)
			w := httptest.NewRecorder()
			if kind == "ai" {
				writeAnswerProblem(w, err, ai.Summaries, false)
			} else {
				writeProblem(w, err)
			}
			if kind == "ai" && !strings.Contains(log.String(), "didn't answer in time") {
				t.Error("missing AI timeout")
			}
			if !strings.Contains(log.String(), "kind="+kind) || strings.Contains(log.String(), "MARK") || strings.Contains(log.String(), "level=ERROR") {
				t.Error("missing safe diagnosis")
			}
		})
	}
	log := diagnostics(t)
	for _, err := range []error{files.ErrTooLarge, accounts.ErrWrongPassword} {
		writeProblem(httptest.NewRecorder(), err)
	}
	if log.Len() != 0 {
		t.Error("logged a user mistake")
	}
}

func TestServerLogSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := diagnostics(t)
		s := server{db: fakeDB{func(context.Context) error { time.Sleep(1500 * time.Millisecond); return nil }}}
		r := httptest.NewRequest("GET", "/api/v1/health?name=MARK", nil)
		r.Header.Set("Cookie", "MARK")
		s.handler().ServeHTTP(httptest.NewRecorder(), r)
		if !strings.Contains(log.String(), "kind=slow") || !strings.Contains(log.String(), "pattern=/api/v1/health") || strings.Contains(log.String(), "MARK") {
			t.Error("missing safe slow request line")
		}
	})
}

func TestServerLogUpload(t *testing.T) {
	log := diagnostics(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/files", func(http.ResponseWriter, *http.Request) {})
	r := httptest.NewRequest("POST", "/api/v1/workspaces/MARKname/files?q=MARKlink", strings.NewReader(marked))
	r.Header.Set("Cookie", "MARKcookie")
	r.Header.Set("Workbench-File-Name", "MARKfile.txt")
	w := requestWriter{ResponseWriter: httptest.NewRecorder(), mux: mux, request: r}
	writeProblem(w, &pgconn.PgError{Code: "53100", ConstraintName: marked, Detail: marked, Message: marked})
	line := log.String()
	for _, want := range []string{"kind=upload", "method=POST", "pattern=/api/v1/workspaces/{workspaceId}/files", "disk is full", "free disk space"} {
		if !strings.Contains(line, want) || strings.Contains(line, "MARK") {
			t.Errorf("missing safe upload detail %s", want)
		}
	}
}

// internal/database says once that the database is away, and once that it's back. Both lines keep what they say.
func TestServerLogOutage(t *testing.T) {
	log := diagnostics(t)
	slog.Error("database unavailable", "cause", database.Cause("it doesn't answer"))
	slog.Info("database available again")
	for _, want := range []string{`msg="database unavailable" kind=database cause="it doesn't answer" next="check the database`, `msg="database available again" kind=database`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("missing %s in %s", want, log)
		}
	}
}

// Go writes the crash of a request itself. Its text can hold what people wrote, so only the place is kept.
func TestServerLogCrash(t *testing.T) {
	out := diagnostics(t)
	started := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(marked) }))
	defer started.Close()
	if reply, err := started.Client().Get(started.URL + "/MARKpath"); err == nil {
		reply.Body.Close()
	}
	started.Close() // waits for the connection, which writes the line
	line := out.String()
	if strings.Contains(line, "MARK") {
		t.Error("private text in server log")
	}
	for _, want := range []string{"level=ERROR", "kind=crash", "internal/httpapi/diagnostics_test.go:"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %s in %s", want, line)
		}
	}
}

func TestServerLogDetails(t *testing.T) {
	for want, err := range map[string]error{
		"(23505 accounts_email_key)": &pgconn.PgError{Code: "23505", ConstraintName: "accounts_email_key", Detail: marked},
		"(unexpected *fs.PathError)": &fs.PathError{Op: "open", Path: marked, Err: nil},
		"no space left on device":    syscall.ENOSPC,
	} {
		log := diagnostics(t)
		writeProblem(httptest.NewRecorder(), err)
		if line := log.String(); !strings.Contains(line, want) || strings.Contains(line, "MARK") {
			t.Errorf("want %s in %s", want, line)
		}
	}
}

// These take as long as somebody's line or another service needs. That says nothing about this server.
func TestServerLogWaitsForOthers(t *testing.T) {
	const workspace = "/api/v1/workspaces/{workspaceId}"
	for pattern, waits := range map[string]bool{
		workspace + "/files": true, workspace + "/files/{fileId}": true, workspace + "/export": true, workspace + "/live": true,
		workspace + "/channels/{channelId}/summary": true, workspace + "/channels/{channelId}/messages/{messageId}/draft": true,
		workspace + "/ai/services/{serviceId}/test": true, workspace + "/connected-tools/{toolId}/check": true,
		workspace + "/skill-imports": true, "/api/v1/tool-sign-in/callback": true, "/api/v1/runner/runs/{runId}/calls": true,
		workspace + "/channels/{channelId}/messages": false, workspace + "/search/messages": false, "/api/v1/session": false,
	} {
		if got := waitsForOthers(routePattern(pattern)); got != waits {
			t.Errorf("%s: %v", pattern, got)
		}
	}
}
