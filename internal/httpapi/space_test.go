package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/files"
)

func TestFullDiskLog(t *testing.T) {
	log := captureLog(t)
	w := requestWriter{lastFull: new(atomic.Int64), request: httptest.NewRequest("POST", "/", nil), mux: http.NewServeMux()}
	for range 5 {
		reply := httptest.NewRecorder()
		w.ResponseWriter = reply
		writeProblem(w, &pgconn.PgError{Code: "53100", Message: "private"})
		wantFullDisk(t, fmt.Sprint(reply.Code, " ")+reply.Body.String())
	}
	if strings.Count(log.String(), "disk is full") != 1 || strings.Count(log.String(), "request failed") != 1 || strings.Contains(log.String(), "private") {
		t.Fatal(log.String())
	}
	w.lastFull.Add(-60)
	w.ResponseWriter = httptest.NewRecorder()
	writeProblem(w, syscall.ENOSPC)
	if strings.Count(log.String(), "disk is full") != 2 {
		t.Fatal("a lasting problem should be logged again")
	}
}

func TestFullDiskDuringUpload(t *testing.T) {
	for _, err := range []error{syscall.EDQUOT, errors.Join(files.ErrIncomplete, syscall.ENOSPC)} {
		reply := httptest.NewRecorder()
		writeProblem(reply, err)
		wantFullDisk(t, fmt.Sprint(reply.Code, " ")+reply.Body.String())
	}
}

func wantFullDisk(t *testing.T, body string) {
	t.Helper()
	if !strings.HasPrefix(body, "500 ") || !strings.Contains(body, `"code":"server_error"`) || !strings.Contains(body, "disk is full") || !strings.Contains(body, "administrator") || strings.Contains(body, "private") {
		t.Errorf("answer %s", body)
	}
}

// Each browser pair has a database of its own. Fail the write at the named
// table, including writes late in a transaction, after earlier changes.
func refuseWrites(b *browser, table, operation string) func() {
	b.t.Helper()
	b.exec(`CREATE OR REPLACE FUNCTION no_space() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'could not extend /private/data' USING ERRCODE = '53100';
		END; $$`)
	b.exec("CREATE TRIGGER full_disk BEFORE " + operation + " ON " + table + " FOR EACH ROW EXECUTE FUNCTION no_space()")
	return func() { b.exec("DROP TRIGGER full_disk ON " + table) }
}

func TestNoSpaceForChanges(t *testing.T) {
	dir := t.TempDir()
	folder, err := files.OpenFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	ana, bo, acme, general := twoInAcmeWith(t, time.Second, func(s *server) {
		s.files = files.New(s.db.(*pgxpool.Pool), folder, testSpace)
	})
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Morning"}`).Id
	sent := ana.upload(acme, "old.txt", "already here")
	messages := general + "/messages"
	first := messages + "/" + messageID(1)
	ana.expect("POST", messages, messageWith(1, "treasure", sent.Id), 201, "old.txt")
	read := `{"upTo":` + ana.text("SELECT max(number)::text FROM messages") + `}`
	for _, req := range []struct {
		who                                  *browser
		table, operation, method, path, body string
		success                              int
	}{
		{bo, "read_marks", "INSERT OR UPDATE", "PUT", general + "/read", read, 204},
		{bo, "reactions", "INSERT", "PUT", first + "/reactions/" + thumbsUp, "", 204},
		{ana, "tickets", "UPDATE", "PATCH", ticket, `{"title":"Evening"}`, 200},
		{ana.another(), "sessions", "INSERT", "POST", "/api/v1/session", anaSignIn, 200},
		{ana, "files", "INSERT", "POST", acme + "/files", "a file", 201},
		{ana, "files", "UPDATE", "POST", acme + "/files", "another file", 201},
		{ana, "messages", "UPDATE", "PATCH", first, `{"text":"treasure map"}`, 200},
		{ana, "messages", "UPDATE", "DELETE", first, "", 204},
	} {
		t.Log(req.method, req.path, req.operation)
		before := ana.text("SELECT count(*)::text FROM files")
		free := refuseWrites(ana, req.table, req.operation)
		got := req.who.read(req.method, req.path, req.body)
		wantFullDisk(t, got)
		bo.expect("GET", messages, "", 200, "old.txt")
		bo.expect("POST", acme+"/search/messages", `{"words":"treasure"}`, 200, messageID(1))
		bo.expect("GET", acme+"/files/"+sent.Id, "", 200, "already here")
		contents, err := os.ReadDir(dir)
		if err != nil || fmt.Sprint(len(contents)) != before || ana.text("SELECT count(*)::text FROM files") != before {
			t.Fatalf("expected %s files and rows, found %d files: %v", before, len(contents), err)
		}
		free()
		req.who.expect(req.method, req.path, req.body, req.success, "")
	}
}

func TestNoSpaceForLiveNews(t *testing.T) {
	ana, bo, acme, general := twoInAcme(t)
	file := ana.upload(acme, "map.txt", "the map")
	page := bo.watch(acme, "")
	seen := page.next().Number
	path := general + "/messages"
	body := messageWith(1, "treasure", file.Id)
	for _, failure := range [][2]string{{"events", "INSERT"}, {"messages", "INSERT"}, {"files", "UPDATE OF message_id"}} {
		free := refuseWrites(ana, failure[0], failure[1])
		got := ana.read("POST", path, body)
		wantFullDisk(t, got)
		if strings.Contains(bo.read("GET", path, ""), messageID(1)) || ana.text("SELECT count(*)::text FROM files WHERE message_id IS NULL") != "1" {
			t.Fatal("part of the message was saved")
		}
		ana.expect("GET", acme+"/files/"+file.Id, "", 200, "the map")
		bo.expect("GET", acme+"/files/"+file.Id, "", 404, "")
		free()
	}
	ana.expect("POST", path, body, 201, "map.txt")
	if update := page.next(); update.Number != seen+1 || update.Message == nil || update.Message.Id != messageID(1) || update.Message.Files == nil || len(*update.Message.Files) != 1 {
		t.Fatalf("live update: %+v", update)
	}
	bo.expect("GET", acme+"/files/"+file.Id, "", 200, "the map")
}

func TestNoSpaceForHourlyCleanup(t *testing.T) {
	ana, _, acme, _ := twoInAcme(t)
	f := ana.upload(acme, "old.txt", "still here")
	ana.exec("UPDATE files SET created_at = now() - interval '2 days'")
	free := refuseWrites(ana, "files", "UPDATE")
	if err := ana.files.CleanUp(t.Context()); !diskIsFull(err) {
		t.Fatalf("clean up: %v", err)
	}
	ana.expect("GET", acme+"/files/"+f.Id, "", 200, "still here")
	free()
	if err := ana.files.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	ana.expect("GET", acme+"/files/"+f.Id, "", 404, "")
}

func TestNoSpaceForAgentReport(t *testing.T) {
	c := newCallers(t)
	c.starts(c.bo)
	const result = `{"state":"finished","reason":"","detail":"","version":"1","model":"pretend","cost":0.25,"costKnown":true}`
	free := refuseWrites(c.ana, "runs", "UPDATE OF state")
	got := c.laptop.read("POST", c.path("/end"), result)
	wantFullDisk(t, got)
	if run := c.ana.runs(c.ticket)[0]; run.State != "working" || run.Cost != nil {
		t.Fatal("part of the report was saved")
	}
	free()
	c.laptop.expect("POST", c.path("/end"), result, 204, "")
	if run := c.ana.runs(c.ticket)[0]; run.State != "finished" || run.Cost == nil || *run.Cost != 0.25 {
		t.Fatal("the report did not arrive")
	}
}

// A session is renewed once a day, with whatever the person asks for first.
func TestNoSpaceToRenewASession(t *testing.T) {
	ana, bo, _, general := twoInAcme(t)
	ana.expect("POST", general+"/messages", newMessage(1, "treasure"), 201, "")
	const renewed = "SELECT (min(last_used_at) > now() - interval '1 hour')::text FROM sessions"
	bo.exec("UPDATE sessions SET last_used_at = now() - interval '2 days'")
	free := refuseWrites(bo, "sessions", "UPDATE")
	bo.expect("GET", general+"/messages", "", 200, "treasure")
	free()
	bo.expect("GET", general+"/messages", "", 200, "treasure")
	ana.expect("GET", general+"/messages", "", 200, "treasure")
	if got := bo.text(renewed); got != "true" {
		t.Error("the sessions weren't renewed once there was room again")
	}
}
