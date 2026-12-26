package connected

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
	"workbench/internal/mcp"

	"workbench/internal/connectedtest"
	"workbench/internal/secrets"
)

func TestACallToEveryKindOfTool(t *testing.T) {
	t.Parallel()
	for name, tool := range map[string]*connectedtest.Tool{
		"newest": {Key: key}, "own header": {Key: key, Header: "X-Api-Key"}, "in a stream": {Key: key, Stream: true}, "older": {Key: key, Older: true, Stream: true},
	} {
		tool.Start(t)
		ask, at := to(tool)
		end, text, _ := ask.call(t.Context(), at, Call{Action: "close_error", Fields: `{"id":12345678901234567890}`, Older: tool.Older})
		if end != Done || text != "did close_error" {
			t.Errorf("%s: %s %q", name, end, text)
		}
		if calls := tool.Calls(); len(calls) != 1 || !strings.Contains(calls[0], `"arguments":{"id":12345678901234567890}`) {
			t.Errorf("%s: %q", name, calls)
		}
	}
}

// The agent never gets the key, however the tool sends it back, and it knows whether something may have happened.
func TestWhatAnAgentHearsAboutACall(t *testing.T) {
	t.Parallel()
	says := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, body)
		}
	}
	result := func(value any) http.HandlerFunc {
		text, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": value})
		return says(200, string(text))
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("Bearer " + key))
	for name, test := range map[string]struct {
		reply http.HandlerFunc
		want  End
		text  string
	}{
		"key in the text":   {result(connectedtest.Text("Hello " + key + " and " + encoded)), Done, "Hello [hidden] and "},
		"key in the data":   {result(map[string]any{"structuredContent": map[string]any{"a": []any{key[:9] + "\n" + key[9:]}, key: 1}}), Done, `"a":["[hidden]"]`},
		"key in an error":   {says(200, `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"bad `+key+`"}}`), Failed, "error: bad [hidden]"},
		"it didn't work":    {result(map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "No such error"}}}), Failed, "didn't work: No such error"},
		"a picture":         {result(map[string]any{"content": []any{map[string]any{"type": "image", "data": "x"}}}), Done, "isn't text"},
		"hidden characters": {result(connectedtest.Text("a\u202eb")), Done, "a[U+202E]b"},
		"too long":          {result(connectedtest.Text(strings.Repeat("ä", 50_000))), Done, "The rest is missing"},
		"wants input":       {result(map[string]any{"resultType": "input_required"}), Unknown, "nobody knows"},
		"broken":            {says(500, ""), Unknown, "nobody knows"},
		"hangs up":          {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, Unknown, "nobody knows"},
		"never answers":     {func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, Unknown, "nobody knows"},
		"refuses the key":   {says(401, key), Failed, "didn't permit"},
		"busy":              {says(429, ""), Failed, "busy"},
	} {
		tool := (&connectedtest.Tool{Reply: test.reply}).Start(t)
		ask, at := to(tool)
		ask.callLimit = 5 * time.Second
		if name == "never answers" {
			ask.callLimit = 200 * time.Millisecond
		}
		end, text, _ := ask.call(t.Context(), at, Call{Action: "close_error", Fields: "{}"})
		if end != test.want || !strings.Contains(text, test.text) || strings.Contains(text, key) || strings.Contains(text, encoded[12:40]) || utf8.RuneCountInString(text) > mcp.MostAnswer+100 {
			t.Errorf("%s: %s %.300q", name, end, text)
		}
		if len(tool.Requests()) != 1 {
			t.Errorf("%s: it was sent %d times", name, len(tool.Requests()))
		}
	}
	// Nothing listens there, so surely nothing was done.
	tool := (&connectedtest.Tool{}).Start(t)
	ask, at := to(tool)
	at.address = "http://127.0.0.1:1/mcp"
	if end, text, _ := ask.call(t.Context(), at, Call{Action: "x", Fields: "{}"}); end != Failed || !strings.Contains(text, "Nothing was done") {
		t.Errorf("%s %q", end, text)
	}
}

func TestFieldsThatAreAlsoHeaders(t *testing.T) {
	t.Parallel()
	const schema = `{"type":"object","properties":{"region":{"type":"string","x-mcp-header":"Region"},"deep":{"type":"object","properties":{"n":{"type":"integer","x-mcp-header":"N"}}},"other":{"type":"boolean","x-mcp-header":"Other"},"x-mcp-header":{"type":"string"}}}`
	header := headersFor(Call{Action: "sql", Schema: json.RawMessage(schema), Fields: `{"region":" Zürich\r\nX: y","deep":{"n":9007199254740991}}`})
	if header.Get("Mcp-Name") != "sql" || header.Get("Mcp-Param-Region") != "=?base64?"+base64.StdEncoding.EncodeToString([]byte(" Zürich\r\nX: y"))+"?=" || header.Get("Mcp-Param-N") != "9007199254740991" || len(header) != 3 {
		t.Errorf("%v", header)
	}
	for _, bad := range []string{
		`{"properties":{"a":{"type":"string","x-mcp-header":"A b"}}}`, `{"properties":{"a":{"type":"string","x-mcp-header":""}}}`, `{"properties":{"a":{"type":"number","x-mcp-header":"A"}}}`,
		`{"properties":{"a":{"type":"string","x-mcp-header":"A"},"b":{"type":"string","x-mcp-header":"a"}}}`, `{"properties":{"a":{"type":"array","items":{"type":"string","x-mcp-header":"A"}}}}`,
		`{"anyOf":[{"properties":{"a":{"type":"string","x-mcp-header":"A"}}}]}`, `{"type":"string","x-mcp-header":"A"}`,
	} {
		var schema any
		json.Unmarshal([]byte(bad), &schema)
		if _, ok := mcp.HeadersIn(schema); ok {
			t.Error(bad)
		}
	}
}

func TestCleanFields(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		`{"b":1.50, "a":"<&>"}`: `{"a":"<&>","b":1.50}`, `{"a":1,"a":2}`: `{"a":2}`, `{}`: `{}`,
		`[]`: "", `null`: "", `{} {}`: "", `{"a"`: "", `{"a":"` + strings.Repeat("x", mcp.MostCallFields) + `"}`: "",
	} {
		if got, ok := mcp.CleanFields(text); got != want && ok || ok != (want != "") {
			t.Errorf("%.40s: %.40s %v", text, got, ok)
		}
	}
}

// The secret that a service gave us isn't sent to the tool. But both can belong to the same stranger.
func TestACallHidesTheSecretOfOurProgram(t *testing.T) {
	t.Parallel()
	const secret = "program-recognizable-0123456789"
	tool := (&connectedtest.Tool{Key: key, Does: func(string, map[string]any) any { return connectedtest.Text("it is " + secret) }}).Start(t)
	ask, at := to(tool)
	at.hide = secrets.NewText(secret)
	if end, text, _ := ask.call(t.Context(), at, Call{Action: "list_errors", Fields: "{}"}); end != Done || text != "it is [hidden]" {
		t.Errorf("%q %q", end, text)
	}
}
