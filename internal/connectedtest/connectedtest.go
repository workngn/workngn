// Package connectedtest plays a tool that owners connect, so that no test ever asks a real one. It can speak
// the newest version of the protocol or an older one, and misbehave in every way a test wants.
package connectedtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
)

// Tool has two actions, unless a test chooses others. Set the fields, then call Start.
type Tool struct {
	Key    string                                         // the key that works. If empty, none is needed
	Header string                                         // where the key must be. If empty, it's Authorization, after "Bearer "
	Older  bool                                           // it wants a greeting first, and gives a session
	Stream bool                                           // it answers in a stream, after other messages
	Pages  bool                                           // each action comes on a page of its own
	Before func()                                         // if set, it runs before each answer
	Reply  http.HandlerFunc                               // if set, it answers everything instead
	Does   func(action string, fields map[string]any) any // the result of a call. Without it, a short text

	SignIn *SignIn // if set, it wants a sign-in in the browser, and no key works

	Address netip.AddrPort // where it listens

	mu      sync.Mutex
	actions []map[string]any
	seen    []Request
}

// Request is what the tool was asked.
type Request struct {
	Method string // of HTTP
	Header http.Header
	Body   string
}

const session = "session-1"

// Action describes one with a single text field, called "id".
func Action(name, description string) map[string]any {
	return map[string]any{"name": name, "description": description, "inputSchema": map[string]any{
		"type": "object", "required": []string{"id"},
		"properties": map[string]any{"id": map[string]any{"type": "string", "description": "Which one"}},
	}}
}

// Text is the result of a call that worked.
func Text(text string) map[string]any {
	return map[string]any{"resultType": "complete", "content": []any{map[string]any{"type": "text", "text": text}}}
}

// Calls returns the bodies of all calls so far.
func (s *Tool) Calls() (all []string) {
	for _, one := range s.Requests() {
		if strings.Contains(one.Body, `"tools/call"`) {
			all = append(all, one.Body)
		}
	}
	return all
}

// Start listens on a free port until the test ends.
func (s *Tool) Start(t *testing.T) *Tool {
	t.Helper()
	s.Offer(Action("list_errors", "Lists the newest errors."), Action("close_error", "Closes an error."))
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.Address = netip.MustParseAddrPort(server.Listener.Addr().String())
	return s
}

// Offer changes what the tool can do.
func (s *Tool) Offer(actions ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.actions = actions
}

// CheckCall can stand in for Does when the tool has changed since the run started.
func (s *Tool) CheckCall(name string, fields map[string]any) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	refuse := func(reason string) any {
		result := Text(reason)
		result["isError"] = true
		return result
	}
	for _, action := range s.actions {
		if action["name"] != name {
			continue
		}
		schema := action["inputSchema"].(map[string]any)
		for _, field := range schema["required"].([]string) {
			if _, ok := fields[field]; !ok {
				return refuse("Missing " + field)
			}
		}
		return Text("did " + name)
	}
	return refuse("No such action")
}

// URL is its address for the protocol.
func (s *Tool) URL() string { return "http://" + s.Address.String() + "/mcp" }

// Requests returns everything it was asked so far.
func (s *Tool) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.seen...)
}

func (s *Tool) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.SignIn != nil && r.URL.Path != "/mcp" {
		s.SignIn.serve(w, r, "http://"+s.Address.String())
		return
	}
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.seen = append(s.seen, Request{r.Method, r.Header.Clone(), string(body)})
	actions := s.actions
	s.mu.Unlock()
	if s.Before != nil {
		s.Before()
	}
	if s.Reply != nil {
		s.Reply(w, r)
		return
	}
	if s.SignIn != nil && !s.SignIn.knows(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", scope="errors:read", resource_metadata="http://`+s.Address.String()+`/about"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	header, want := s.Header, s.Key
	if header == "" {
		header, want = "Authorization", "Bearer "+s.Key
	}
	if s.SignIn == nil && s.Key != "" && r.Header.Get(header) != want {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, "bad key %s", r.Header.Get(header)) // like some real ones, it repeats the key
		return
	}
	var ask struct {
		ID     *int   `json:"id"`
		Method string `json:"method"`
		Params struct {
			Cursor string         `json:"cursor"`
			Name   string         `json:"name"`
			Fields map[string]any `json:"arguments"`
			Meta   map[string]any `json:"_meta"`
		} `json:"params"`
	}
	json.Unmarshal(body, &ask)
	version := r.Header.Get("Mcp-Protocol-Version")
	switch {
	case s.Older && r.Method == "DELETE":
	case s.Older && ask.Method == "initialize" && version == "":
		w.Header().Set("Mcp-Session-Id", session)
		s.answer(w, *ask.ID, map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "x", "version": "1"}})
	case s.Older && (r.Header.Get("Mcp-Session-Id") != session || version != "2025-06-18"):
		http.Error(w, "greet me first", http.StatusBadRequest)
	case s.Older && ask.ID == nil:
		w.WriteHeader(http.StatusAccepted)
	case !s.Older && (version != "2026-07-28" || r.Header.Get("Mcp-Method") != ask.Method || ask.Params.Meta["io.modelcontextprotocol/protocolVersion"] != version || ask.Params.Meta["io.modelcontextprotocol/clientCapabilities"] == nil):
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32020,"message":"headers"}}`)
	case ask.Method == "tools/list" && s.Pages:
		at := 0
		fmt.Sscanf(ask.Params.Cursor, "page-%d", &at)
		result := map[string]any{"resultType": "complete", "tools": actions[at : at+1]}
		if at+1 < len(actions) {
			result["nextCursor"] = fmt.Sprintf("page-%d", at+1)
		}
		s.answer(w, *ask.ID, result)
	case ask.Method == "tools/list":
		s.answer(w, *ask.ID, map[string]any{"tools": actions})
	case ask.Method == "tools/call" && !s.Older && r.Header.Get("Mcp-Name") != ask.Params.Name:
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32020,"message":"headers"}}`)
	case ask.Method == "tools/call" && s.Does != nil:
		s.answer(w, *ask.ID, s.Does(ask.Params.Name, ask.Params.Fields))
	case ask.Method == "tools/call":
		s.answer(w, *ask.ID, Text("did "+ask.Params.Name))
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"error":{"code":-32601,"message":"no"}}`, *ask.ID)
	}
}

func (s *Tool) answer(w http.ResponseWriter, id int, result any) {
	text, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	if !s.Stream {
		w.Header().Set("Content-Type", "application/json")
		w.Write(text)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	fmt.Fprint(w, ": hello\n\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{}}\n\n")
	fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"roots/list\"}\r\n\r\n")
	fmt.Fprintf(w, "event: message\ndata: %s\ndata: %s\n\n", text[:len(text)-1], text[len(text)-1:])
}
