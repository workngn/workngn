package export

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
)

// Feed the real text writer the rows a database would return, in query order.
type archiveRows struct {
	pgx.Rows
	data [][]any
}

func (r *archiveRows) Next() bool                    { return len(r.data) > 0 }
func (r *archiveRows) Close()                        {}
func (r *archiveRows) Err() error                    { return nil }
func (r *archiveRows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }
func (r *archiveRows) Scan(dest ...any) error {
	row := r.data[0]
	r.data = r.data[1:]
	if len(row) != len(dest) {
		return fmt.Errorf("got %d columns, expected %d", len(row), len(dest))
	}
	for i, v := range row {
		if v != nil {
			d := reflect.ValueOf(dest[i]).Elem()
			d.Set(reflect.ValueOf(v).Convert(d.Type()))
		}
	}
	return nil
}

type archiveTx struct {
	pgx.Tx
	queries [][][]any
}

func (tx *archiveTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	rows := tx.queries[0]
	tx.queries = tx.queries[1:]
	return &archiveRows{data: rows}, nil
}
func (tx *archiveTx) QueryRow(ctx context.Context, q string, args ...any) pgx.Row {
	rows, _ := tx.Query(ctx, q, args...)
	return rows
}

const readerID = "10000000-0000-0000-0000-000000000001"

func sampleZip(t *testing.T, channels []string, full bool) []byte {
	now := time.Date(2026, 1, 2, 3, 4, 5, 123000000, time.UTC)
	tx := archiveTx{queries: [][][]any{
		{{"owner"}}, {{"w", "أرشيف 📚", now}},
		{{readerID, "Sam", "owner", now, false}},
		nil, nil, nil,
	}}
	for i, name := range channels {
		tx.queries[4] = append(tx.queries[4], []any{fmt.Sprint(i), name, now, false})
		tx.queries = append(tx.queries, nil)
	}
	tx.queries = append(tx.queries, nil) // links
	if full {
		sam := person{ID: readerID, Name: "Sam"}
		bot := person{ID: "bot", Name: "Helper"}
		cost := 0.12
		mark := "<@person:" + readerID + ">"
		tx.queries[2] = append(tx.queries[2], []any{"old", "Pat", "member", now, true})
		tx.queries[3] = [][]any{{"bot", "Helper"}}
		tx.queries[5] = [][]any{{"p", "Design", "CON", channels[0], now}}
		tx.queries[6] = [][]any{
			{"a", "", false, readerID, "Sam", false, now, &now, false, false, "Hi " + mark, []reaction{{"👍", []person{sam}}}, []attached{{ID: "f", Name: "NUL.png", Size: 4, Type: "image/png", Width: 2, Height: 3}}, &asked{bot, "failed", "off"}, nil},
			{"b", "a", true, "bot", "Helper", true, now, nil, false, false, "OK", nil, nil, nil, &answer{bot, readerID, "Design", "main", "abc", 2, &cost, true}},
			{"c", "", false, readerID, "Sam", false, now, nil, true, true, "", nil, nil, nil, nil},
			{"d", "c", false, readerID, "Sam", false, now, nil, false, false, "Still here", nil, nil, nil, nil},
		}
		tx.queries[7] = [][]any{{"blocks", "1", "CON-1", "2", "CON-2"}}
		tx.queries = append(tx.queries, [][]any{
			{"CON-1", "1", "Draw", mark, "done", "low", readerID, "Sam", now, &now, &bot, &assignee{person{ID: "old", Name: "Pat"}, "person", true}, nil, []label{{"l", "Art", "blue"}}, channels[0], "a", "A"},
			{"CON-2", "2", "Print", "", "todo", "none", readerID, "Sam", now, nil, nil, nil, nil, nil, channels[0], "c", "B"},
		})
	}
	var buf bytes.Buffer
	e := Export{archive: zip.NewWriter(&buf), made: now}
	if err := e.write(t.Context(), &tx); err != nil {
		t.Fatal(err)
	}
	// Supply the bytes directly. Sending live files requires a fresh access check.
	for _, f := range e.files {
		w, err := e.create(f.Path, zip.Store)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("data")); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type object = map[string]any

// Read only the ZIP. Follow the field types in README.txt, tracking every
// field seen across all records so optional fields count too.
func readArchive(t *testing.T, data []byte, full bool) map[string]object {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, f := range z.File {
		key := strings.ToLower(norm.NFD.String(f.Name))
		if paths[key] || !fs.ValidPath(f.Name) || !utf8.ValidString(f.Name) ||
			strings.ContainsAny(f.Name, `<>:"\|?*`) || strings.Contains(key, "/nul.") || strings.Contains(key, "/con.") {
			t.Fatalf("unsafe or duplicate path %q", f.Name)
		}
		paths[key] = true
	}
	read := func(path string) []byte {
		b, err := fs.ReadFile(z, path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	guide := string(read("README.txt"))
	if !strings.Contains(guide, "\nFormat 1\n") {
		t.Fatal("README.txt lacks Format 1")
	}
	fields := map[string]string{}
	for line := range strings.SplitSeq(guide, "\n") {
		if strings.HasPrefix(line, "  ") {
			parts := strings.Fields(line)
			if len(parts) < 3 || fields[parts[0]] != "" {
				t.Fatalf("bad field line %q", line)
			}
			fields[parts[0]] = parts[1]
		}
	}
	seen := map[string]bool{}
	var check func(string, any)
	check = func(kind string, v any) {
		if elem, ok := strings.CutSuffix(kind, "[]"); ok {
			for _, item := range v.([]any) {
				check(elem, item)
			}
			return
		}
		switch kind {
		case "string":
			_ = v.(string)
		case "time":
			if _, err := time.Parse(time.RFC3339Nano, v.(string)); err != nil {
				t.Fatal(err)
			}
		case "number":
			_ = v.(float64)
		case "boolean":
			_ = v.(bool)
		default:
			for k, x := range v.(object) {
				key := kind + "." + k
				if fields[key] == "" {
					t.Fatalf("undocumented %s", key)
				}
				seen[key] = true
				check(fields[key], x)
			}
			if kind == "File" {
				file := v.(object)
				file["content"] = string(read(file["path"].(string)))
			}
		}
	}
	load := func(path, kind string) object {
		var doc object
		if err := json.Unmarshal(read(path), &doc); err != nil {
			t.Fatal(err)
		}
		check(kind, doc)
		return doc
	}
	index := load("workspace.json", "Index")
	if index["format"] != float64(1) || index["workspace"].(object)["name"] != "أرشيف 📚" {
		t.Fatal(index)
	}
	result := map[string]object{}
	for _, part := range []struct{ key, kind string }{{"channels", "Channel"}, {"projects", "Project"}} {
		for _, item := range index[part.key].([]any) {
			ref := item.(object)
			doc := load(ref["file"].(string), part.kind)
			if doc["id"] != ref["id"] || doc["name"] != ref["name"] {
				t.Fatal(ref, doc)
			}
			result[part.kind+"/"+doc["name"].(string)] = doc
		}
	}
	if full {
		for key := range fields {
			if !seen[key] {
				t.Errorf("README.txt lists unused %s", key)
			}
		}
	}
	return result
}

func TestReadExport(t *testing.T) {
	names := make([]string, 300)
	for i := range names {
		names[i] = fmt.Sprintf("room-%03d", i)
	}
	for _, channels := range [][]string{nil, names, {"CON", "News", "news", "عام 🌍"}} {
		docs := readArchive(t, sampleZip(t, channels, false), false)
		if len(docs) != len(channels) {
			t.Fatal(len(docs))
		}
		for _, name := range channels {
			if docs["Channel/"+name] == nil {
				t.Fatal(name)
			}
		}
	}
}

func TestReadThreadsAndTickets(t *testing.T) {
	docs := readArchive(t, sampleZip(t, []string{"عام 🌍"}, true), true)
	threads := map[string][]object{}
	for _, item := range docs["Channel/عام 🌍"]["messages"].([]any) {
		m := item.(object)
		root, reply := m["threadId"].(string)
		if !reply {
			root = m["id"].(string)
		}
		threads[root] = append(threads[root], m)
	}
	a, c := threads["a"], threads["c"]
	if len(threads) != 2 || len(a) != 2 || len(c) != 2 ||
		a[1]["id"] != "b" || a[1]["text"] != "OK" || a[1]["alsoInChannel"] != true ||
		c[0]["deleted"] != true || c[1]["id"] != "d" || c[1]["text"] != "Still here" {
		t.Fatal(threads)
	}
	m := a[0]
	sam := object{"id": readerID, "name": "Sam"}
	if m["text"] != "Hi @Sam" || m["original"] != "Hi <@person:"+readerID+">" ||
		!reflect.DeepEqual(m["mentions"], []any{sam}) ||
		!reflect.DeepEqual(m["reactions"], []any{object{"emoji": "👍", "people": []any{sam}}}) {
		t.Fatal(m)
	}
	f := m["files"].([]any)[0].(object)
	if f["name"] != "NUL.png" || f["content"] != "data" || f["size"] != float64(4) {
		t.Fatal(f)
	}
	p := docs["Project/Design"]
	tickets := p["tickets"].([]any)
	if p["homeChannel"] != "عام 🌍" || len(tickets) != 2 ||
		!reflect.DeepEqual(tickets[0].(object)["mentions"], []any{sam}) {
		t.Fatal(p)
	}
	for i, item := range tickets {
		ticket := item.(object)
		other := tickets[1-i].(object)
		wantLinks := []any{object{"ticket": other["name"], "kind": []string{"blocks", "blocked_by"}[i]}}
		if ticket["name"] != fmt.Sprintf("CON-%d", i+1) || ticket["title"] != []string{"Draw", "Print"}[i] ||
			ticket["channel"] != "عام 🌍" || ticket["threadId"] != []string{"a", "c"}[i] ||
			!reflect.DeepEqual(ticket["links"], wantLinks) {
			t.Fatal(ticket)
		}
	}
}
