package runner

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

// A database outage must leave the same lines in the journal for its next tick.
func TestJournalRetriesDatabaseOutage(t *testing.T) {
	attempts := make(chan string, 3)
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		attempts <- string(body)
		if len(attempts) == 1 {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(`{"code":"server_error","message":"The server can't reach its database. Try again in a moment."}`))}, nil
		}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})}
	agent := &pretendAgent{events: make(chan tool.Event), over: make(chan tool.End, 1)}
	j := &journal{path: "/log"}
	j.add(tool.Event{Kind: tool.Said, Text: "Checking"})
	done := make(chan struct{})
	go func() {
		defer close(done)
		j.follow(t.Context(), server{address: "http://example.com", key: Key{func() string { return "" }}, client: client}, agent)
	}()
	defer func() { agent.finish(tool.Finished); <-done }()
	for limit := time.Now().Add(5 * time.Second); len(j.next()) > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(limit) {
			t.Fatal("report never arrived")
		}
	}
	var report api.NewRunLog
	if len(attempts) != 2 {
		t.Fatalf("%d attempts", len(attempts))
	}
	first := <-attempts
	if first != <-attempts || json.Unmarshal([]byte(first), &report) != nil || len(report.Lines) != 1 || report.Lines[0].Text != "Checking" {
		t.Fatal("retry changed the report")
	}
}
