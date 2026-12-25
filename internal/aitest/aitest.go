// Package aitest plays the AI companies, so that no test ever asks a real one. It costs nothing,
// and it can fail in every way a test wants.
package aitest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
)

// Server speaks the formats of Anthropic, OpenAI and Google. Set the fields, then call Start.
type Server struct {
	Key    string           // the key that works. If empty, no key is needed
	Models []string         // what the list of models holds. Without them, it's one called "small"
	Text   string           // what a model answers. Without it, it's "OK"
	Read   func()           // if set, it runs after each question to a model arrived, and before the answer
	Before func()           // if set, a test's prices call it. That is before the server connects to this one
	Reply  http.HandlerFunc // if set, it answers everything instead

	Address netip.AddrPort // where it listens

	mu   sync.Mutex
	seen []Request
}

// Request is what the server was asked.
type Request struct {
	Method, Path string
	Header       http.Header
	Body         string
}

// Start listens on a free port until the test ends.
func (s *Server) Start(t *testing.T) *Server {
	t.Helper()
	if s.Models == nil {
		s.Models = []string{"small"}
	}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.Address = netip.MustParseAddrPort(server.Listener.Addr().String())
	return s
}

// URL is the address with http:// in front.
func (s *Server) URL() string { return "http://" + s.Address.String() }

// Requests returns everything it was asked so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.seen...)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.seen = append(s.seen, Request{r.Method, r.URL.RequestURI(), r.Header.Clone(), string(body)})
	s.mu.Unlock()
	if s.Read != nil && r.Method == "POST" {
		s.Read()
	}
	if s.Reply != nil {
		s.Reply(w, r)
		return
	}
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	for _, name := range []string{"X-Api-Key", "X-Goog-Api-Key"} {
		if value := r.Header.Get(name); value != "" {
			key = value
		}
	}
	google := strings.HasPrefix(r.URL.Path, "/v1beta/") || strings.HasSuffix(r.URL.Path, "/interactions")
	if s.Key != "" && key != s.Key {
		// Like some real ones, it repeats the key.
		if google {
			answer(w, 400, `{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"Bad key `+key+`","details":[{"reason":"API_KEY_INVALID"}]}}`)
			return
		}
		answer(w, 401, `{"error":{"type":"authentication_error","code":"invalid_api_key","message":"Bad key `+key+`"}}`)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/v1beta/models":
		var list []any
		for _, model := range s.Models {
			list = append(list, map[string]any{"name": "models/" + model, "supportedGenerationMethods": []string{"generateContent"}})
		}
		list = append(list, map[string]any{"name": "models/only-numbers", "supportedGenerationMethods": []string{"embedContent"}})
		send(w, map[string]any{"models": list})
	case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/models"):
		var list []any
		for _, model := range s.Models {
			list = append(list, map[string]any{"id": model})
		}
		send(w, map[string]any{"data": list})
	case r.Method == "POST":
		var question struct{ Model string }
		json.Unmarshal(body, &question)
		text := `"OK"`
		if s.Text != "" {
			quoted, _ := json.Marshal(s.Text)
			text = string(quoted)
		}
		known := false
		for _, model := range s.Models {
			known = known || model == question.Model
		}
		switch {
		case !known:
			answer(w, 404, `{"error":{"type":"not_found_error","code":"model_not_found"}}`)
		case strings.HasSuffix(r.URL.Path, "/v1/messages"):
			answer(w, 200, `{"type":"message","content":[{"type":"thinking","thinking":"{}"},{"type":"text","text":`+text+`}],"usage":{"input_tokens":9,"output_tokens":1}}`)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			answer(w, 200, `{"choices":[{"message":{"role":"assistant","content":`+text+`}}],"usage":{"prompt_tokens":9,"completion_tokens":1}}`)
		case strings.HasSuffix(r.URL.Path, "/v1/interactions"):
			answer(w, 200, `{"id":"1","status":"completed","steps":[{"type":"thought","summary":[{"type":"text","text":"{}"}]},{"type":"model_output","content":[{"type":"text","text":`+text+`}]}],"usage":{"total_input_tokens":9,"total_output_tokens":1,"total_thought_tokens":4}}`)
		default:
			answer(w, 404, `{}`)
		}
	default:
		answer(w, 404, `{}`)
	}
}

func send(w http.ResponseWriter, body any) {
	text, _ := json.Marshal(body)
	answer(w, 200, string(text))
}

func answer(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}
