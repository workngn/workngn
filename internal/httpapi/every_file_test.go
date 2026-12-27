package httpapi

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/api"
	"workbench/internal/files"
)

// A one-page PDF with its own cross-reference table.
func blankPDF() string {
	var pdf strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	offsets := []int{}
	for i, body := range []string{
		"/Type /Catalog /Pages 2 0 R",
		"/Type /Pages /Kids [3 0 R] /Count 1",
		"/Type /Page /Parent 2 0 R /MediaBox [0 0 50 50] /Resources << >>",
	} {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n<< %s >>\nendobj\n", i+1, body)
	}
	start := pdf.Len()
	pdf.WriteString("xref\n0 4\n0000000000 65535 f \n")
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", start)
	return pdf.String()
}

func TestEveryFile(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	reopen := func(pool *pgxpool.Pool) *files.Service {
		folder, err := files.OpenFolder(dir)
		if err != nil {
			t.Fatal(err)
		}
		return files.New(pool, folder, testSpace)
	}
	ana, bo, space, _ := twoInAcmeWith(t, time.Second, func(s *server) { s.files = reopen(s.db.(*pgxpool.Pool)) })
	channel := space + "/channels/" + ana.newChannel(space, `{"name":"plans"}`).Id
	messages := channel + "/messages"
	path := space + "/files/"
	want := map[string]string{}
	// Compare identities as well as counts. Two equally long files can be swapped.
	check := func() {
		t.Helper()
		rows, err := ana.pool.Query(ctx, "SELECT id::text, size FROM files")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		lines := map[string]int64{}
		for rows.Next() {
			var id string
			var size int64
			if err := rows.Scan(&id, &size); err != nil {
				t.Fatal(err)
			}
			lines[id] = size
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(lines) != len(want) || len(entries) != len(want) {
			t.Fatalf("%d rows, %d files, want %d", len(lines), len(entries), len(want))
		}
		for _, entry := range entries {
			id := entry.Name()
			size, found := lines[id]
			content, expected := want[id]
			got, err := os.ReadFile(filepath.Join(dir, id))
			if !found || !expected || err != nil || size != int64(len(content)) || string(got) != content {
				t.Fatalf("row or content mismatch for %s: %v", id, err)
			}
		}
	}
	upload := func(name, content string) api.File {
		t.Helper()
		// A strings.Reader lets the HTTP client announce zero bytes for an empty file.
		ana.header.Set("Workbench-File-Name", url.PathEscape(name))
		f := decode[api.File](t, ana.read("POST", space+"/files", content))
		ana.header.Del("Workbench-File-Name")
		want[f.Id] = content
		check()
		return f
	}
	check()
	service := reopen(ana.pool)
	people := ana.members(space)
	workspace := strings.TrimPrefix(space, "/api/v1/workspaces/")
	if _, err := service.Upload(ctx, workspace, people["Ana"].Id, "short", 900, strings.NewReader(strings.Repeat("x", 600))); !errors.Is(err, files.ErrIncomplete) {
		t.Fatal(err)
	}
	check()
	removed := upload("take back", "draft")
	bo.expect("DELETE", path+removed.Id, "", 204, "")
	ana.expect("GET", path+removed.Id, "", 200, "draft")
	check()
	ana.expect("DELETE", path+removed.Id, "", 204, "")
	delete(want, removed.Id)
	check()
	ana.expect("DELETE", path+removed.Id, "", 204, "")
	ana.expect("GET", path+removed.Id, "", 404, "")
	check()

	var jpg, moving bytes.Buffer
	dot := image.NewGray(image.Rect(0, 0, 1, 1))
	if err := jpeg.Encode(&jpg, dot, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&moving, dot, nil); err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("界", 255)
	var ids []string
	for _, one := range []struct{ name, clean, body, kind string }{
		{long, long, "", files.Unknown},
		{"icon.txt", "icon.txt", pngStart, "image/png"},
		{"📷.jpg", "📷.jpg", jpg.String(), "image/jpeg"},
		{"تقرير", "تقرير", moving.String(), "image/gif"},
		{"a.b.webp", "a.b.webp", string(webp), "image/webp"},
		{"dir/plan.pdf", "plan.pdf", blankPDF(), "application/pdf"},
		{"...", "file", "a,b\n1,2\n", files.Unknown},
		{"same.png", "same.png", "plain text", files.Unknown},
		{"same.png", "same.png", "<!doctype html><title>Plan</title>", files.Unknown},
		{"line.svg", "line.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`, files.Unknown},
		{"data.json", "data.json", `{"ok":true}`, files.Unknown},
		{"list.xml", "list.xml", "<list/>", files.Unknown},
	} {
		f := upload(one.name, one.body)
		if f.Name != one.clean || f.Type != one.kind || f.Size != int64(len(one.body)) {
			t.Fatalf("%q: %+v", one.name, f)
		}
		picture := strings.HasPrefix(one.kind, "image/")
		if picture != (f.Width != nil && f.Height != nil) {
			t.Fatalf("dimensions for %q", f.Name)
		}
		bo.expect("GET", path+f.Id, "", 404, "")
		reply := ana.expect("GET", path+f.Id, "", 200, one.body)
		if reply.ContentLength != f.Size {
			t.Fatalf("%s: downloaded %d bytes, want %d", f.Name, reply.ContentLength, f.Size)
		}
		how, params, err := mime.ParseMediaType(reply.Header.Get("Content-Disposition"))
		disposition := "inline"
		if one.kind == files.Unknown {
			disposition = "attachment"
		}
		if err != nil || how != disposition || params["filename"] != one.clean || reply.Header.Get("Content-Type") != one.kind {
			t.Fatalf("%q: %v, %v", one.name, reply.Header, err)
		}
		ids = append(ids, f.Id)
		check()
	}
	// A new service uses the same folder and database, including unsent files.
	checkOpen := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			_, file, err := service.Open(ctx, workspace, people["Ana"].Id, id)
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(file)
			file.Close()
			if err != nil || string(got) != want[id] {
				t.Fatalf("reopening %s: %v", id, err)
			}
		}
		check()
	}
	service = reopen(ana.pool)
	checkOpen(ids...)
	ana.expect("POST", messages, messageWith(1, "", ids[0], removed.Id), 409, "file_gone")
	check()
	ana.expect("POST", messages, messageWith(1, "", ids...), 400, "at most 10")
	check()
	for i, batch := range [][]string{ids[:10], ids[10:]} {
		for range 2 {
			sent := decode[api.Message](t, ana.read("POST", messages, messageWith(i+1, "", batch...)))
			var order []string
			if sent.Files != nil {
				for _, f := range *sent.Files {
					order = append(order, f.Id)
				}
			}
			if !reflect.DeepEqual(order, batch) {
				t.Fatalf("order %v, want %v", order, batch)
			}
			check()
		}
	}
	first := messages + "/" + messageID(1)
	ana.expect("DELETE", path+ids[0], "", 204, "")
	check()
	ana.expect("POST", messages, messageWith(3, "", ids[0]), 409, "file_gone")
	check()
	ana.expect("PATCH", first, `{"text":"updated"}`, 200, "same.png")
	check()
	// Each block is different so a repeated range cannot pass the byte check.
	var blocks strings.Builder
	for i := range 65536 {
		fmt.Fprintf(&blocks, "%016x", i)
	}
	large := blocks.String()
	big := upload("pages", large)
	ana.expect("PUT", channel+"/archive", "", 200, "")
	check()
	ana.expect("POST", messages, messageWith(3, "", big.Id), 409, "channel_archived")
	check()
	for _, id := range ids {
		bo.expect("GET", path+id, "", 200, want[id])
		check()
	}
	ana.expect("DELETE", channel+"/archive", "", 200, "")
	check()

	ana.expect("POST", messages, messageWith(3, "", big.Id), 201, "pages")
	check()
	checkFileRanges(t, bo, path+big.Id, large, check)
	// Restart with a pending removal, a sent file and an unsent file.
	pending := upload("pending", "discard")
	waiting := upload("waiting", "not yet")
	if err := service.Delete(ctx, workspace, people["Ana"].Id, pending.Id); err != nil {
		t.Fatal(err)
	}
	ana.expect("GET", path+pending.Id, "", 404, "")
	check()
	service = reopen(ana.pool)
	if err := service.CleanUp(ctx); err != nil {
		t.Fatal(err)
	}
	delete(want, pending.Id)
	check()
	checkOpen(big.Id, waiting.Id)
	ana.expect("DELETE", path+waiting.Id, "", 204, "")
	delete(want, waiting.Id)
	check()
	ana.expect("PUT", channel+"/private", "", 200, "")
	bo.expect("GET", path+big.Id, "", 404, "")
	check()

	// At the limit, an older upload gives way before the next sweep.
	var drafts []string
	for i := range files.UnsentLimit {
		body := fmt.Sprint(i)
		f := bo.upload(space, "draft", body)
		want[f.Id] = body
		drafts = append(drafts, f.Id)
		check()
	}
	bo.expect("POST", space+"/files", "extra", 409, "too_many_unsent_files")
	check()
	if _, err := ana.pool.Exec(ctx, "UPDATE files SET created_at=now()-interval '61 minutes' WHERE id=$1", drafts[0]); err != nil {
		t.Fatal(err)
	}
	extra := bo.upload(space, "extra", "extra")
	want[extra.Id] = "extra"
	bo.expect("GET", path+drafts[0], "", 404, "")
	check()
	if err := reopen(ana.pool).CleanUp(ctx); err != nil {
		t.Fatal(err)
	}
	delete(want, drafts[0])
	check()
	ana.expect("DELETE", space+"/members/"+people["Bo"].Id, "", 204, "")
	for _, id := range drafts[1:] {
		delete(want, id)
	}
	delete(want, extra.Id)
	check()

	old := upload("old", "expired")
	fresh := upload("fresh", "waiting")
	if _, err := ana.pool.Exec(ctx, "UPDATE files SET created_at=now()-interval '25 hours' WHERE id<>$1", fresh.Id); err != nil {
		t.Fatal(err)
	}
	if err := service.CleanUp(ctx); err != nil {
		t.Fatal(err)
	}
	delete(want, old.Id)
	check()
	ana.expect("POST", messages, messageWith(4, "", old.Id), 409, "file_gone")
	check()
	for i, batch := range [][]string{ids[:10], ids[10:], {big.Id}} {
		ana.expect("DELETE", messages+"/"+messageID(i+1), "", 204, "")
		for _, id := range batch {
			delete(want, id)
			ana.expect("GET", path+id, "", 404, "")
		}
		check()
	}
	ana.expect("DELETE", "/api/v1/session", "", 204, "")
	ana.expect("GET", path+fresh.Id, "", 401, "")
	check()
	if _, err := ana.pool.Exec(ctx, "UPDATE files SET created_at=now()-interval '25 hours'"); err != nil {
		t.Fatal(err)
	}
	if err := reopen(ana.pool).CleanUp(ctx); err != nil {
		t.Fatal(err)
	}
	delete(want, fresh.Id)
	check()
}

func checkFileRanges(t *testing.T, b *browser, path, whole string, check func()) {
	t.Helper()
	get := func(span, tag string, status int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "GET", b.address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if span != "" {
			req.Header.Set("Range", "bytes="+span)
			req.Header.Set("If-Range", tag)
		}
		r, err := b.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if r.StatusCode != status {
			r.Body.Close()
			t.Fatalf("range %s: %d", span, r.StatusCode)
		}
		return r
	}
	r := get("", "", 200)
	tag := r.Header.Get("ETag")
	prefix := make([]byte, 12345)
	_, err := io.ReadFull(r.Body, prefix)
	r.Body.Close()
	if err != nil || tag == "" {
		t.Fatalf("interrupted download: %v, tag %q", err, tag)
	}
	check()
	part := func(span string) string {
		r := get(span, tag, 206)
		defer r.Body.Close()
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Header.Get("ETag") != tag {
			t.Fatalf("range %s: %v", span, err)
		}
		check()
		return string(data)
	}
	if string(prefix)+part("12345-") != whole {
		t.Fatal("resumed download differs")
	}
	if part("0-23")+part("24-30000")+part("30001-") != whole {
		t.Fatal("parts differ")
	}
}
