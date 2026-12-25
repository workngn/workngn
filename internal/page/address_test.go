package page

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOnlyAt(t *testing.T) {
	t.Parallel()
	for address, hosts := range map[string]map[string]bool{
		"http://127.0.0.1:8080": {
			"127.0.0.1:8080": true, "127.0.0.1": false, "127.0.0.1:8081": false, "localhost:8080": false, "[::1]:8080": false,
			"other.example:8080": false, "127.0.0.1:8080.other.example": false, "127.0.0.1.other.example:8080": false,
			"other.example@127.0.0.1:8080": false, "": false,
		},
		"https://chat.example.com": {
			"chat.example.com": true, "Chat.Example.com": true, "chat.example.com:443": true, "chat.example.com:80": false, "example.com": false,
		},
		"http://[::1]:8080": {"[::1]:8080": true, "127.0.0.1:8080": false},
	} {
		reached := false
		handler, err := OnlyAt(address, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
		if err != nil {
			t.Fatal(err)
		}
		for host, want := range hosts {
			reached = false
			request, reply := httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder()
			request.Host = host
			handler.ServeHTTP(reply, request)
			if reached != want || !want && reply.Code != http.StatusMisdirectedRequest {
				t.Errorf("%s asked as %q: reached %v, status %d", address, host, reached, reply.Code)
			}
		}
	}
	if _, err := OnlyAt("", nil); err == nil {
		t.Error("it took no address")
	}
}
