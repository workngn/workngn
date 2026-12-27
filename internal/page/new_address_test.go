package page

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestPageAfterMove(t *testing.T) {
	const before = "http://192.168.1.20:8080"
	const now = "https://chat.example.com"
	built := files()
	built["index.html"].Data = []byte("<html><head></head></html>")
	handler, err := AfterMove(built, api, now, before, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/join", "/w/team", "/api/v1/runner/live"} {
		reply := ask(t, handler, "GET", before+path)
		if reply.Code != http.StatusMisdirectedRequest || !strings.Contains(reply.Body.String(), now) || reply.Header().Get("Location") != "" {
			t.Error("missing safe explanation at", path)
		}
	}
	if ask(t, handler, "GET", "http://127.0.0.1:8080/api/v1/health").Code != 200 {
		t.Error("Docker health check failed")
	}
	if ask(t, handler, "GET", "http://chat.example.com/").Code != 421 {
		t.Error("accepted plain HTTP")
	}
	req := httptest.NewRequest("GET", "http://chat.example.com/w/team", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, req)
	if reply.Code != 200 || !strings.Contains(reply.Body.String(), `<meta name="previous-public-url" content="`+before+`">`) {
		t.Error("missing previous origin")
	}
}

func TestMoveWarnsOnceAboutUntrustedProxy(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	site, err := AfterMove(nil, api, "https://chat.example.com", "http://old.example.com", []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://chat.example.com/api/v1/me", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-For", "192.0.2.3")
	req.RemoteAddr = "192.0.2.1:8080"
	site.ServeHTTP(httptest.NewRecorder(), req)
	if log.Len() != 0 {
		t.Fatal("warned about a trusted proxy")
	}
	req.RemoteAddr = "192.0.2.2:8080"
	for range 2 {
		site.ServeHTTP(httptest.NewRecorder(), req)
	}
	if strings.Count(log.String(), "forwarded visitor address ignored") != 1 {
		t.Fatal("expected one proxy warning")
	}
}
