package page

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

const index = `<!doctype html><title>Workngn</title>`

func files() fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte(index)},
		"assets/index-a1.js":   {Data: []byte("run()")},
		"assets/index-b2.css":  {Data: []byte("a{}")},
		"assets/font-c3.woff2": {Data: []byte("font")},
		"assets/desk-d4.webp":  {Data: []byte("picture")},
		"assets/logo-e5.svg":   {Data: []byte("<svg/>")},
		"licenses.txt":         {Data: []byte("MIT")},
		".vite/licenses.json":  {Data: []byte("[]")},
	}
}

// api stands for the part that answers requests.
var api = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("api " + r.URL.Path)) })

func ask(t *testing.T, handler http.Handler, method, address string) *httptest.ResponseRecorder {
	t.Helper()
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, httptest.NewRequestWithContext(t.Context(), method, address, nil))
	return reply
}

func TestAddresses(t *testing.T) {
	t.Parallel()
	handler, err := Handler(files(), api)
	if err != nil {
		t.Fatal(err)
	}
	const forever = "public, max-age=31536000, immutable"
	for _, try := range []struct {
		method, address            string
		status                     int
		body, contentType, keeping string
	}{
		// The page finds out by itself what to show, so it's the answer for all of its own addresses.
		{"GET", "/", 200, index, "text/html; charset=utf-8", "no-cache"},
		{"GET", "/index.html", 200, index, "text/html; charset=utf-8", "no-cache"},
		{"GET", "/w/0197/c/0198?thread=1", 200, index, "text/html; charset=utf-8", "no-cache"},
		{"GET", "/reset-password", 200, index, "text/html; charset=utf-8", "no-cache"},
		{"GET", "/apiary", 200, index, "text/html; charset=utf-8", "no-cache"},
		{"HEAD", "/w/0197", 200, "", "text/html; charset=utf-8", "no-cache"},
		{"GET", "/assets/index-a1.js", 200, "run()", "text/javascript; charset=utf-8", forever},
		{"GET", "/assets/index-b2.css", 200, "a{}", "text/css; charset=utf-8", forever},
		{"GET", "/assets/font-c3.woff2", 200, "font", "font/woff2", forever},
		{"GET", "/assets/desk-d4.webp", 200, "picture", "image/webp", forever},
		{"GET", "/assets/logo-e5.svg", 200, "<svg/>", "image/svg+xml", forever},
		{"GET", "/licenses.txt", 200, "MIT", "text/plain; charset=utf-8", "no-cache"},
		{"GET", "/.vite/licenses.json", 200, index, "text/html; charset=utf-8", "no-cache"},
		// From an older page, after an update. The page itself would be a wrong answer here.
		{"GET", "/assets/index-old.js", 404, "This file doesn't exist.\n", "text/plain; charset=utf-8", "no-store"},
		{"GET", "/assets/", 404, "This file doesn't exist.\n", "text/plain; charset=utf-8", "no-store"},
		{"GET", "/assets/../index.html", 404, "This file doesn't exist.\n", "text/plain; charset=utf-8", "no-store"},
		{"POST", "/", 405, "This address only shows the page.\n", "text/plain; charset=utf-8", "no-store"},
		{"POST", "/assets/index-a1.js", 405, "This address only shows the page.\n", "text/plain; charset=utf-8", "no-store"},
		{"GET", "/api/v1/me", 200, "api /api/v1/me", "text/plain; charset=utf-8", ""},
		{"POST", "/api/v1/session", 200, "api /api/v1/session", "text/plain; charset=utf-8", ""},
		{"GET", "/%61pi/v1/me", 200, "api /api/v1/me", "text/plain; charset=utf-8", ""},
		{"GET", "/api", 200, "api /api", "text/plain; charset=utf-8", ""},
	} {
		reply := ask(t, handler, try.method, try.address)
		header := reply.Header()
		if reply.Code != try.status || reply.Body.String() != try.body || header.Get("Content-Type") != try.contentType || header.Get("Cache-Control") != try.keeping {
			t.Errorf("%s %s: %d %q, %q, %q", try.method, try.address, reply.Code, reply.Body, header.Get("Content-Type"), header.Get("Cache-Control"))
		}
	}
}

// A slow line shows the page much sooner if its files are packed.
func TestPacked(t *testing.T) {
	t.Parallel()
	built := files()
	script := strings.Repeat("run(); ", 1000)
	built["assets/big-f6.js"] = &fstest.MapFile{Data: []byte(script)}
	handler, err := Handler(built, api)
	if err != nil {
		t.Fatal(err)
	}
	get := func(method, address, accepts string) *httptest.ResponseRecorder {
		reply, request := httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), method, address, nil)
		request.Header.Set("Accept-Encoding", accepts)
		handler.ServeHTTP(reply, request)
		return reply
	}
	reply := get("GET", "/assets/big-f6.js", "gzip, br")
	if reply.Header().Get("Content-Encoding") != "gzip" || reply.Header().Get("Vary") != "Accept-Encoding" || reply.Body.Len() > 1000 ||
		reply.Header().Get("Content-Length") != strconv.Itoa(reply.Body.Len()) || reply.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("%d bytes, %v", reply.Body.Len(), reply.Header())
	}
	reader, err := gzip.NewReader(reply.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(reader); err != nil || string(got) != script {
		t.Errorf("it isn't the same after unpacking: %v", err)
	}
	if reply := get("GET", "/assets/big-f6.js", "br"); reply.Body.String() != script || reply.Header().Get("Content-Encoding") != "" || reply.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("a browser without gzip got %v", reply.Header())
	}
	if reply := get("GET", "/assets/desk-d4.webp", "gzip"); reply.Body.String() != "picture" || reply.Header().Get("Content-Encoding") != "" {
		t.Errorf("a picture: %v", reply.Header())
	}
}

// Every answer forbids guessing. Everything but the requests has the policy too, also an error.
func TestHeaders(t *testing.T) {
	t.Parallel()
	handler, err := Handler(files(), api)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"/", "/w/0197", "/assets/index-a1.js", "/assets/logo-e5.svg", "/assets/missing.js", "/api/v1/me"} {
		header := ask(t, handler, "GET", address).Header()
		if header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: the browser may guess the type", address)
		}
		if policy := header.Get("Content-Security-Policy"); address != "/api/v1/me" && policy != Policy {
			t.Errorf("%s: policy %q", address, policy)
		}
	}
	others := strings.Replace(Policy, "img-src 'self' blob:;", "", 1) // only pictures may come from memory
	for _, loose := range []string{"unsafe", "*", "data:", "blob:", "https:"} {
		if strings.Contains(others, loose) {
			t.Errorf("the policy allows %s", loose)
		}
	}
	for _, strict := range []string{"default-src 'none'", "script-src 'self'", "img-src 'self' blob:", "frame-ancestors 'none'", "base-uri 'none'"} {
		if !strings.Contains(Policy, strict) {
			t.Errorf("the policy misses %s", strict)
		}
	}
}

// Without the page, as in development, the requests still work.
func TestWithoutThePage(t *testing.T) {
	t.Parallel()
	handler, err := Handler(nil, api)
	if err != nil {
		t.Fatal(err)
	}
	if reply := ask(t, handler, "GET", "/"); reply.Code != 404 || !strings.Contains(reply.Body.String(), "make build") {
		t.Errorf("%d %s", reply.Code, reply.Body)
	}
	if reply := ask(t, handler, "GET", "/api/v1/me"); reply.Code != 200 {
		t.Errorf("%d %s", reply.Code, reply.Body)
	}
}

// A mistake in the build must show when the server starts, not as a broken page later.
func TestAWrongBuild(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(fstest.MapFS){
		"no page":         func(files fstest.MapFS) { delete(files, "index.html") },
		"an unknown type": func(files fstest.MapFS) { files["assets/film.mov"] = &fstest.MapFile{} },
	} {
		wrong := files()
		change(wrong)
		if _, err := Handler(wrong, api); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
