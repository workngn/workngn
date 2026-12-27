package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/accounts"
	"workbench/internal/api"
	"workbench/internal/workspaces"
)

func exportRequest(reply http.ResponseWriter, path, accept string) requestWriter {
	mux := http.NewServeMux()
	api.HandlerFromMux(server{}, mux)
	r := httptest.NewRequest("GET", "/api/v1/workspaces/example/"+path, nil)
	r.Header.Set("Accept", accept)
	return requestWriter{ResponseWriter: reply, request: r, mux: mux}
}

func TestExportFailurePage(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		words  string
	}{
		{accounts.ErrNotSignedIn, 401, "Sign in"},
		{workspaces.ErrOwnersOnly, 403, "Ask an owner"},
		{workspaces.ErrNotFound, 404, "workspace"},
		{fmt.Errorf("private path: %w", syscall.ENOSPC), 500, "temporary file"},
		{syscall.EDQUOT, 500, "temporary file"},
		{&pgconn.PgError{Code: "53100"}, 500, "disk is full"},
		{pgconn.ErrConnClosed, 503, "database"},
		{io.ErrUnexpectedEOF, 500, "Try again"},
	} {
		reply := httptest.NewRecorder()
		writeProblem(exportRequest(reply, "export", "text/html,application/xhtml+xml,*/*"), tc.err)
		if reply.Code != tc.status || !strings.HasPrefix(reply.Header().Get("Content-Type"), "text/plain") ||
			reply.Header().Get("Content-Disposition") != "" || !strings.Contains(reply.Body.String(), tc.words) ||
			strings.Contains(reply.Body.String(), "private") {
			t.Errorf("%v: %d %v %s", tc.err, reply.Code, reply.Header(), reply.Body)
		}
	}
	for _, tc := range [][2]string{{"export", "application/json"}, {"export", "*/*"}, {"members", "text/html"}} {
		reply := httptest.NewRecorder()
		writeProblem(exportRequest(reply, tc[0], tc[1]), accounts.ErrNotSignedIn)
		if reply.Code != 401 || !strings.Contains(reply.Body.String(), `"not_signed_in"`) {
			t.Errorf("%v: %s", tc, reply.Body)
		}
	}
}

func TestExportReadFailure(t *testing.T) {
	for _, started := range []bool{false, true} {
		t.Run(fmt.Sprint(started), func(t *testing.T) {
			reply := httptest.NewRecorder()
			w := exportRequest(reply, "export", "text/html")
			if started {
				defer func() {
					if recover() != http.ErrAbortHandler || reply.Code != 200 || reply.Body.String() != "partial" ||
						!strings.Contains(reply.Header().Get("Content-Disposition"), "attachment") {
						t.Errorf("expected an interrupted download, got %d %v %s", reply.Code, reply.Header(), reply.Body)
					}
				}()
			}
			sendExport(w, w.request, "example.zip", func(_ context.Context, to io.Writer) error {
				if started {
					io.WriteString(to, "partial")
				}
				return io.ErrUnexpectedEOF
			})
			if reply.Code != 500 || reply.Header().Get("Content-Disposition") != "" || !strings.Contains(reply.Body.String(), "Try again") {
				t.Errorf("expected a readable error, got %d %v %s", reply.Code, reply.Header(), reply.Body)
			}
		})
	}
}

// Keep the browser from reading while the rest of the workspace changes.
func TestExportWhilePeopleWork(t *testing.T) {
	ana, bo, acme, general := twoInAcme(t)
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	temporaryFiles := func() int {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}
	cleaned := func() {
		soon(t, "temporary export still on disk", func() bool { return temporaryFiles() == 0 })
	}
	bo.expect("GET", acme+"/export", "", 403, `"owners_only"`)
	cleaned()

	channel := ana.createChannel(acme, "yesterday")
	big := ana.upload(acme, "large.txt", strings.Repeat("x", 20<<20))
	ana.expect("POST", general+"/messages", messageWith(1, "before", big.Id), 201, "")
	begin := func() io.ReadCloser {
		reply, err := ana.client.Get(ana.address + acme + "/export")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reply.Body.Close() })
		if reply.StatusCode != 200 || temporaryFiles() != 1 {
			t.Fatal("expected an export still in progress", reply.Status)
		}
		return reply.Body
	}
	body := begin()
	bo.client.Timeout = 5 * time.Second
	file := bo.upload(acme, "later.txt", "sent later")
	bo.expect("POST", general+"/messages", messageWith(2, "after", file.Id), 201, "")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if result, err := ana.pool.Exec(ctx, "DELETE FROM channels WHERE id=$1", channel); err != nil || result.RowsAffected() != 1 {
		t.Fatal("delete channel during export", err)
	}
	data, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatal(err)
	}
	all := unpacked(t, string(data))
	if all["channels/yesterday.json"] == "" || !strings.Contains(all["channels/general.json"], "large.txt") ||
		strings.Contains(all["channels/general.json"], "later.txt") {
		t.Fatal("the export didn't keep the original snapshot")
	}
	cleaned()
	begin().Close()
	cleaned()
}
