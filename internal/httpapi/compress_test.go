package httpapi

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"workbench/internal/api"
)

func TestLongAnswersArePacked(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	long := strings.Repeat("a long message ", 200)
	ana.expect("POST", general+"/messages", newMessage(1, long), 201, "")
	file := ana.upload(acme, "long.txt", long)
	ana.header.Set("Accept-Encoding", "gzip") // now Go's client leaves the unpacking to us
	ask := func(method, path, body string) (*http.Response, []byte) {
		request, err := http.NewRequestWithContext(t.Context(), method, ana.address+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header = ana.header.Clone()
		reply, err := ana.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer reply.Body.Close()
		got, err := io.ReadAll(reply.Body)
		if err != nil {
			t.Fatal(err)
		}
		return reply, got
	}

	reply, got := ask("GET", general+"/messages", "")
	if reply.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(reply.Header.Get("Vary"), "Accept-Encoding") || reply.Header.Get("Content-Type") != "application/json" || len(got) > 1000 {
		t.Fatalf("%d bytes, %v", len(got), reply.Header)
	}
	reader, err := gzip.NewReader(strings.NewReader(string(got)))
	if err != nil {
		t.Fatal(err)
	}
	var page api.MessagePage
	if err := json.NewDecoder(reader).Decode(&page); err != nil || !strings.HasSuffix(page.Messages[len(page.Messages)-1].Text, strings.TrimSpace(long)) {
		t.Errorf("%v: %.300s", err, fmt.Sprint(page))
	}
	for name, try := range map[string][3]string{
		"a short answer":      {"GET", "/api/v1/me", ""},
		"an answer to a POST": {"POST", general + "/messages", newMessage(2, long)},
		"a file":              {"GET", acme + "/files/" + file.Id, ""},
	} {
		if reply, got := ask(try[0], try[1], try[2]); reply.Header.Get("Content-Encoding") != "" || reply.StatusCode > 201 || len(got) == 0 {
			t.Errorf("%s: %d, %v", name, reply.StatusCode, reply.Header)
		}
	}
}
