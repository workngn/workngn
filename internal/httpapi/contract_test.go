package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
	"github.com/getkin/kin-openapi/openapi3"
)

type contract struct {
	mux        *http.ServeMux
	operations map[string]*openapi3.Operation
	problem    *openapi3.SchemaRef
}

// Keep the original document for TestOpenAPIResponses. Here a new field
// must be described even though OpenAPI allows extra properties by default.
var description = sync.OnceValue(func() *contract {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		panic(err)
	}
	for _, ref := range doc.Components.Schemas {
		schema := ref.Value
		if len(schema.Properties) > 0 && schema.AdditionalProperties.Has == nil && schema.AdditionalProperties.Schema == nil {
			schema.AdditionalProperties.Has = new(false)
		}
	}
	c := &contract{http.NewServeMux(), map[string]*openapi3.Operation{}, doc.Components.Schemas["Problem"]}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			pattern := method + " " + path
			c.mux.Handle(pattern, http.NotFoundHandler())
			c.operations[pattern] = op
		}
	}
	return c
})

func checkAnswer(pattern string, status int, contentType string, body []byte) error {
	op := description().operations[pattern]
	fail := func(reason string) error { return fmt.Errorf("%s %d: %s", pattern, status, reason) }
	if op == nil {
		return fail("unknown operation")
	}
	response := op.Responses.Status(status)
	var content openapi3.Content
	switch {
	case response != nil:
		content = response.Value.Content
	case status == 500 || status == 503: // The introduction describes server errors for all operations.
		content = openapi3.Content{"application/json": {Schema: description().problem}}
	default:
		return fail("undocumented status")
	}
	media, _, err := mime.ParseMediaType(contentType)
	if len(content) == 0 {
		// Go adds a short HTML link to redirects and keeps the file type on 412.
		if status == 303 && err == nil && media == "text/html" {
			return nil
		}
		if len(body) > 0 || (contentType != "" && (status != 412 || err != nil || !downloadType(media))) {
			return fail("expected an empty response")
		}
		return nil
	}
	if err != nil {
		return fail("missing or invalid Content-Type")
	}
	typ := content.Get(media)
	// openFile lists inline types in its description.
	if typ == nil && op.OperationID == "openFile" && status == 200 && downloadType(media) {
		typ = content["application/octet-stream"]
	}
	if typ == nil {
		return fail("unexpected Content-Type " + media)
	}
	if media != "application/json" || typ.Schema == nil {
		return nil
	}
	var value any
	if json.Unmarshal(body, &value) != nil {
		return fail("invalid JSON")
	}
	if err := typ.Schema.Value.VisitJSON(value, openapi3.VisitAsResponse()); err != nil {
		// The default error includes the full input, which can contain secrets.
		var field *openapi3.SchemaError
		if errors.As(err, &field) {
			return fail("/" + strings.Join(field.JSONPointer(), "/") + ": " + field.Reason)
		}
		return fail("invalid response")
	}
	if response == nil {
		problem, _ := value.(map[string]any)
		if problem["code"] != "server_error" {
			return fail("/code: expected server_error")
		}
	}
	return nil
}

func downloadType(media string) bool {
	switch media {
	case "application/octet-stream", "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf":
		return true
	}
	return false
}

type contractTransport struct {
	http.RoundTripper
	t *testing.T
}

// Without this, http.Client.CloseIdleConnections would do nothing.
func (c contractTransport) CloseIdleConnections() {
	if inner, ok := c.RoundTripper.(interface{ CloseIdleConnections() }); ok {
		inner.CloseIdleConnections()
	}
}

func (c contractTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	reply, err := c.RoundTripper.RoundTrip(r)
	if err != nil {
		return reply, err
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return reply, nil // the page, which the description isn't about
	}
	_, pattern := description().mux.Handler(r)
	if description().operations[pattern] == nil {
		// ServeMux redirects paths with doubled slashes or dot segments
		// before routing. The client checks the destination separately.
		if reply.StatusCode == http.StatusTemporaryRedirect && reply.Header.Get("Location") != "" {
			return reply, nil
		}
		// Tests also ask for retired and deliberately unknown routes.
		if reply.StatusCode != 404 {
			c.t.Errorf("%s: no OpenAPI operation for response %d", r.Method, reply.StatusCode)
		}
		return reply, nil
	}
	status := reply.StatusCode
	media := reply.Header.Get("Content-Type")
	// The two 101 schemas describe messages, not the upgrade itself.
	if status == 101 {
		if description().operations[pattern].Responses.Status(status) == nil {
			c.t.Errorf("%s: undocumented upgrade", pattern)
		}
	} else if status == 403 && (r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && r.Header.Get("Upgrade") != "") {
		// Cross-origin refusals precede the handler (see the API introduction).
		if kind, _, err := mime.ParseMediaType(media); err != nil || kind != "text/plain" {
			c.t.Errorf("%s 403: expected plain text", pattern)
		}
	} else {
		var body []byte
		// Leave downloads and interrupted exports streaming.
		if strings.HasPrefix(strings.ToLower(media), "application/json") || status == 204 || status == 304 || status == 412 {
			body, err = io.ReadAll(reply.Body)
			reply.Body.Close()
			if err != nil {
				return nil, err
			}
			reply.Body = io.NopCloser(bytes.NewReader(body))
			if reply.Header.Get("Content-Encoding") == "gzip" {
				reader, err := gzip.NewReader(bytes.NewReader(body))
				if err != nil {
					return nil, err
				}
				defer reader.Close()
				body, err = io.ReadAll(reader)
				if err != nil {
					return nil, err
				}
			}
		}
		if err := checkAnswer(pattern, status, media, body); err != nil {
			c.t.Error(err)
		}
	}
	compared(pattern, status)
	return reply, nil
}

var (
	coverageMu sync.Mutex
	coverage   = map[string]map[int]int{}
	newsCount  atomic.Int64
)

func compared(pattern string, status int) {
	coverageMu.Lock()
	defer coverageMu.Unlock()
	if coverage[pattern] == nil {
		coverage[pattern] = map[int]int{}
	}
	coverage[pattern][status]++
}

// Run the package with -v to see the gaps after all parallel tests finish.
func reportCoverage() {
	coverageMu.Lock()
	defer coverageMu.Unlock()
	if !testing.Verbose() || len(coverage) == 0 {
		return
	}
	total := 0
	codes := map[int]bool{}
	for _, counts := range coverage {
		for status, n := range counts {
			total += n
			codes[status] = true
		}
	}
	fmt.Printf("OpenAPI: %d responses, %d operations, %d statuses %v, %d live messages\n", total, len(coverage), len(codes), slices.Sorted(maps.Keys(codes)), newsCount.Load())
	for _, pattern := range slices.Sorted(maps.Keys(description().operations)) {
		var missing []string
		for code := range description().operations[pattern].Responses.Map() {
			status, _ := strconv.Atoi(code)
			if coverage[pattern][status] == 0 {
				missing = append(missing, code)
			}
		}
		if len(missing) > 0 {
			slices.Sort(missing)
			label := "missing"
			if coverage[pattern] == nil {
				label = "never called"
			}
			fmt.Printf("%s %s %s\n", label, pattern, strings.Join(missing, ", "))
		}
	}
}

func checkNews(t *testing.T, pattern string, kind websocket.MessageType, data []byte) {
	t.Helper()
	newsCount.Add(1)
	if kind != websocket.MessageText {
		t.Errorf("%s: expected a text message", pattern)
	}
	if err := checkAnswer(pattern, 101, "application/json", data); err != nil {
		t.Error(err)
	}
}
