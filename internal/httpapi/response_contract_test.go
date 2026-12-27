package httpapi

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
)

func TestResponseContract(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/health", nil)
	reply := httptest.NewRecorder()
	server{db: fakeDB{func(context.Context) error { return nil }}, version: "test"}.handler().ServeHTTP(reply, r)
	broken := strings.Replace(reply.Body.String(), `"database"`, `"databse"`, 1)
	err := checkAnswer("GET /api/v1/health", reply.Code, reply.Header().Get("Content-Type"), []byte(broken))
	t.Log(err)
	if err == nil || !strings.Contains(err.Error(), "GET /api/v1/health") || !strings.Contains(err.Error(), "databse") {
		t.Fatalf("missed wrong field in GET /api/v1/health: %v", err)
	}
}

func TestResponseErrors(t *testing.T) {
	const health = "GET /api/v1/health"
	const live = "GET /api/v1/workspaces/{workspaceId}/live"
	for _, test := range []struct {
		pattern           string
		code              int
		media, body, want string
	}{
		{health, 201, "application/json", "{}", "status"},
		{health, 500, "application/json", `{"code":"not_found","message":"Missing"}`, "server_error"},
		{health, 200, "text/html", "{}", "Content-Type"},
		{health, 200, "application/json", `{"version":"test","source":""}`, "database"},
		{health, 200, "application/json", `{"version":false,"source":"","database":"ok"}`, "version"},
		{health, 200, "application/json", `{}{}`, "JSON"},
		{"DELETE /api/v1/session", 204, "", "{}", "empty"},
		{live, 101, "application/json", `{"kind":"ready","number":null}`, "number"},
		{live, 101, "application/json", `{"kind":"ready","number":1,"extra":true}`, "extra"},
		{"GET /api/v1/runner/live", 101, "application/json", `{}`, "kind"},
		{"GET /api/v1/workspaces", 200, "application/json", `{"workspaces":[{"extra":1}]}`, "workspaces/0"},
	} {
		err := checkAnswer(test.pattern, test.code, test.media, []byte(test.body))
		if err == nil || !strings.Contains(err.Error(), test.pattern) || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want %s, got %v", test.pattern, test.want, err)
		}
	}
}

func TestFileResponses(t *testing.T) {
	t.Parallel()
	ana, _, ws, _ := twoInAcme(t)
	file := ana.upload(ws, "plan.txt", "the plan")
	path := ws + "/files/" + file.Id
	for _, test := range []struct {
		header, value string
		status        int
		part          string
	}{
		{"Range", "bytes=4-7", 206, "plan"},
		{"If-None-Match", `"` + file.Id + `"`, 304, ""},
		{"If-Match", `"other"`, 412, ""},
		{"Range", "bytes=9-", 416, ""},
	} {
		ana.header.Set(test.header, test.value)
		ana.expect("GET", path, "", test.status, test.part)
		ana.header.Del(test.header)
	}
}

// Answers that people can get on the most used pages, and that no other test asks for.
func TestRareResponses(t *testing.T) {
	t.Parallel()
	ana, _, ws, _ := twoInAcme(t)
	for _, path := range []string{"/me/email", "/me/email/confirm", "/session", "/password-resets", "/invitations/look-up", "/invitations/accept"} {
		method := "POST"
		if path == "/me/email" {
			method = "PUT"
		}
		ana.expect(method, "/api/v1"+path, "{", 400, `"code"`)
	}
	ana.expect("POST", ws+"/deletion", "{", 400, `"code"`)
	ana.expect("POST", ws+"/tickets/named", "{", 400, `"code"`)

	const client = "/api/v1/tool-sign-in/client.json"
	ana.expect("GET", client, "", 404, `"code"`) // no service could reach this address
	ana.tools.SetUpSignIn("https://chat.example.com")
	ana.expect("GET", client, "", 200, "https://chat.example.com"+client)
}

func TestDisconnectedRunnerResponses(t *testing.T) {
	t.Parallel()
	ana, _, ws, _ := twoInAcme(t)
	computer := ana.connected(ws)
	ana.expect("DELETE", ws+"/computers/"+computer.id, "", 204, "")
	run := "runs/" + unknownID + "/"
	for _, path := range []string{"work", "claims", "copies", "answers/take", run + "confirm", run + "heard", run + "log", run + "changes", run + "pause", run + "end"} {
		computer.expect("POST", "/api/v1/runner/"+path, "{}", 403, `"computer_disconnected"`)
	}
}

// Exercise the transport without a database or a listening port.
type localHandler struct{ http.Handler }

func (h localHandler) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestResponseTransport(t *testing.T) {
	handler := server{db: fakeDB{func(context.Context) error { return nil }}, version: "test"}.handler()
	client := contractTransport{localHandler{handler}, t}
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/v1/health", 200},
		{"GET", "/api/v1/workspaces//example", 307},
		{"POST", "/api/v1/runner/runs/example/log", 401},
		{"DELETE", "/api/v1/session", 403},
	} {
		r := httptest.NewRequest(test.method, test.path, nil)
		if test.status == 403 {
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		reply, err := client.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reply.Body)
		reply.Body.Close()
		if err != nil || len(data) == 0 || reply.StatusCode != test.status {
			t.Errorf("%s: %d, %v", test.path, reply.StatusCode, err)
		}
	}
}

func TestDownloadAndRedirectResponses(t *testing.T) {
	for _, test := range []struct{ path, header, value string }{
		{"/api/v1/workspaces/example/files/file", "", ""},
		{"/api/v1/workspaces/example/files/file", "If-Match", `"other"`},
		{"/api/v1/tool-sign-in/callback", "", ""},
	} {
		r := httptest.NewRequest("GET", test.path, nil)
		w := httptest.NewRecorder()
		if strings.HasSuffix(test.path, "callback") {
			http.Redirect(w, r, "/", 303)
		} else {
			if test.header != "" {
				r.Header.Set(test.header, test.value)
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("ETag", `"file"`)
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(pngStart))
		}
		_, pattern := description().mux.Handler(r)
		if err := checkAnswer(pattern, w.Code, w.Header().Get("Content-Type"), w.Body.Bytes()); err != nil {
			t.Error(err)
		}
	}
}

// Use the real writers and readers on both sides of a pipe.
func TestLiveResponseContract(t *testing.T) {
	const runnerPath = "/api/v1/runner/live"
	sent := make(chan error, 2)
	page := pipeServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			sent <- err
			return
		}
		defer conn.CloseNow()
		if r.URL.Path == runnerPath {
			sent <- sendRunner(r.Context(), conn, api.Welcome)
		} else {
			sent <- (liveConnection{conn: conn}).send(r.Context(), api.LiveUpdate{Kind: api.Ready, Number: 1})
		}
	}))
	defer page.Close()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		here, there := net.Pipe()
		page.Listener.(*pipeListener).conns <- there
		return here, nil
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: contractTransport{transport, t}, Timeout: 5 * time.Second}
	for _, path := range []string{runnerPath, "/api/v1/workspaces/example/live"} {
		conn, _, err := websocket.Dial(t.Context(), page.URL+path, &websocket.DialOptions{HTTPClient: client})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.CloseNow()
		if path == runnerPath {
			if got := (&runnerConn{conn, t}).next(); got.Kind != api.Welcome {
				t.Error(got.Kind)
			}
		} else if got := (&livePage{t, conn}).next(); got.Kind != api.Ready {
			t.Error(got.Kind)
		}
		if err := <-sent; err != nil {
			t.Fatal(err)
		}
	}
}
