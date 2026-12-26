//go:build darwin || linux

package relay

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"workbench/internal/prices"
)

const claudeAsks = `{"model":"claude-opus-5-6","max_tokens":1000,"stream":true,"messages":[{"role":"user","content":"Hello"}]}`

// claudeAnswer is written as Anthropic's page about streaming shows it. The numbers in the middle grow until the last one.
const claudeAnswer = `event: message_start
data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"model":"claude-opus-5-6","usage":{"input_tokens":10000,"cache_creation_input_tokens":3000,"cache_read_input_tokens":40000,"cache_creation":{"ephemeral_5m_input_tokens":2000,"ephemeral_1h_input_tokens":1000},"output_tokens":1,"service_tier":"standard"}}}

event: ping
data: {"type":"ping"}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: something_new
data: {"type":"something_new"}

event: message_delta
data: {"type":"message_delta","delta":{},"usage":{"output_tokens":500}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":10000,"cache_creation_input_tokens":3000,"cache_read_input_tokens":40000,"output_tokens":1000,"server_tool_use":{"web_search_requests":0}}}

event: message_stop
data: {"type":"message_stop"}

`

func claudeRelay(t *testing.T, model string, budget float64, answer http.HandlerFunc) *Relay {
	t.Helper()
	pretend := httptest.NewServer(answer)
	t.Cleanup(pretend.Close)
	to, err := ForClaude(pretend.URL+"/v1", model)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(Host(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	r := Start(listener, to, func() string { return key }, budget)
	t.Cleanup(func() { r.stop(); r.server.Close() })
	return r
}

func askClaude(t *testing.T, r *Relay, path, body string, headers ...string) (int, string, http.Header) {
	t.Helper()
	q, err := http.NewRequest("POST", "http://"+r.Place()+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	q.Header.Set("X-Api-Key", r.Word)
	for i := 0; i < len(headers); i += 2 {
		q.Header.Set(headers[i], headers[i+1])
	}
	answer, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	text, _ := io.ReadAll(answer.Body)
	return answer.StatusCode, string(text), answer.Header
}

func TestClaudePassesAndCounts(t *testing.T) {
	t.Parallel()
	var got map[string]json.RawMessage
	var headers http.Header
	var address string
	r := claudeRelay(t, "opus", 10, func(w http.ResponseWriter, q *http.Request) {
		headers, address = q.Header, q.URL.String()
		json.NewDecoder(q.Body).Decode(&got)
		io.WriteString(w, claudeAnswer)
	})
	// The order of the names and long numbers must stay: Anthropic compares what comes back with what it wrote.
	const messages = `[{"role":"user","content":[{"type":"text","text":"Look","cache_control":{"type":"ephemeral","ttl":"1h"}},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA"}}]},` +
		`{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"s"},{"type":"redacted_thinking","data":"d"},{"type":"tool_use","id":"1","name":"Read","input":{"z":9007199254740993,"a":1},"caller":{"type":"direct"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":[{"type":"document","source":{"type":"text","media_type":"text/plain","data":"AA"}}],"is_error":false}]},` +
		`{"role":"system","content":"Remember"}]`
	const tools = `[{"name":"Read","description":"d","input_schema":{"type":"object","properties":{"z":{},"a":{"format":"uri"}}}}]`
	body := `{"model":"claude-opus-5-6","max_tokens":128000,"stream":true,"speed":"fast","inference_geo":"us","service_tier":"auto","fallbacks":"default",` +
		`"mcp_servers":[{"url":"https://example.com"}],"container":"c","thinking":{"type":"adaptive"},"output_config":{"effort":"high"},` +
		`"system":[{"type":"text","text":"s"}],"tools":` + tools + `,"tool_choice":{"type":"auto"},"messages":` + messages + `}`
	status, text, _ := askClaude(t, r, claudePath+"?beta=true", body, "Anthropic-Version", "2026-10-21",
		"Anthropic-Beta", "claude-code-20250219, fast-mode-2026-02-01,mcp-client-2025-11-20,effort-2025-11-24", "X-Claude-Code-Session-Id", "x")
	if status != 200 || text != claudeAnswer {
		t.Errorf("%d %s", status, text)
	}
	if address != "/v1/messages?beta=true" || headers.Get("X-Api-Key") != key || headers.Get("Authorization") != "" || headers.Get("Anthropic-Version") != "2026-10-21" ||
		headers.Get("Anthropic-Beta") != "claude-code-20250219,effort-2025-11-24" || headers.Get("X-Claude-Code-Session-Id") != "" {
		t.Errorf("%s %v", address, headers)
	}
	for name, want := range map[string]string{"messages": messages, "tools": tools, "max_tokens": "32000", "service_tier": `"standard_only"`,
		"speed": "", "inference_geo": "", "fallbacks": "", "mcp_servers": "", "container": "", "output_config": `{"effort":"high"}`, "thinking": `{"type":"adaptive"}`} {
		if string(got[name]) != want {
			t.Errorf("%s: %s", name, got[name])
		}
	}
	r.Close(0)
	// 10,000 new, 2,000 for five minutes, 1,000 for an hour, 40,000 known, 1,000 written
	if cost, known, answered := r.Sum(); cost != 0.04+0.01+0.008+0.008+0.02 || !known || !answered {
		t.Errorf("%v %v %v", cost, known, answered)
	}
}

// The program for the first real runs hears what was changed or refused, and never a text or a key.
func TestClaudeTells(t *testing.T) {
	t.Parallel()
	r := claudeRelay(t, "claude-opus-5-6", 10, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, claudeAnswer) })
	told := make(chan string, 20)
	r.service.Tell = func(text string) { told <- text }
	askClaude(t, r, claudePath, strings.Replace(claudeAsks, `"max_tokens":1000`, `"max_tokens":64000,"speed":"fast"`, 1), "Anthropic-Beta", "fast-mode-2026-02-01")
	askClaude(t, r, claudePath+"/count_tokens", claudeAsks)
	askClaude(t, r, claudePath, "x")
	close(told)
	all := ""
	for text := range told {
		all += text + "\n"
	}
	for _, want := range []string{"32000 tokens instead of 64000", "left out the field speed", "left out the extra fast-mode-2026-02-01", "cost US$", "refused the address /v1/messages/count_tokens", "refused a request: this isn't"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is missing in %s", want, all)
		}
	}
	if strings.Contains(all, "Hello") || strings.Contains(all, key) || strings.Contains(all, r.Word) {
		t.Errorf("it told too much: %s", all)
	}
}

func TestClaudeRefuses(t *testing.T) {
	t.Parallel()
	r := claudeRelay(t, "claude-opus-5-6", 10, func(http.ResponseWriter, *http.Request) { t.Error("it asked the service") })
	with := func(more string) string { return strings.Replace(claudeAsks, `"stream"`, more+`,"stream"`, 1) }
	content := func(parts string) string { return strings.Replace(claudeAsks, `"Hello"`, "["+parts+"]", 1) }
	for name, body := range map[string]string{
		"another model":           strings.Replace(claudeAsks, "opus-5-6", "fable-5-2", 1),
		"a model without price":   strings.Replace(claudeAsks, "claude-opus-5-6", "claude-haiku-9", 1),
		"in one piece":            strings.Replace(claudeAsks, "true", "false", 1),
		"no limit":                strings.Replace(claudeAsks, `"max_tokens":1000,`, "", 1),
		"far too much":            strings.Replace(claudeAsks, "Hello", strings.Repeat("x", mostText), 1),
		"no JSON":                 "x",
		"two of them":             claudeAsks + claudeAsks,
		"messages twice":          with(`"messages":[{"role":"user","content":[{"type":"image","source":{"type":"url","url":"https://example.com"}}]}]`),
		"a source twice":          content(`{"type":"image","source":{"type":"url","url":"https://example.com","type":"base64","data":""}}`),
		"a name in other letters": content(`{"type":"image","source":{"type":"base64","data":"","Type":"url"}}`),
		"a picture on the web":    content(`{"type":"image","source":{"type":"url","url":"https://example.com/?code=1"}}`),
		"a document on the web":   content(`{"type":"document","source":{"type":"url","url":"https://example.com/?code=1"}}`),
		"a PDF":                   content(`{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"AA"}}`),
		"a PDF from a tool":       content(`{"type":"tool_result","tool_use_id":"1","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"AA"}}]}`),
		"a PDF as a picture":      content(`{"type":"image","source":{"type":"base64","media_type":"application/pdf","data":"AA"}}`),
		"a stored file":           content(`{"type":"image","source":{"type":"file","file_id":"x"}}`),
		"both":                    content(`{"type":"image","source":{"type":"base64","data":"","url":"https://example.com"}}`),
		"one inside a document":   content(`{"type":"document","source":{"type":"content","content":[{"type":"image","source":{"type":"url","url":"https://example.com"}}]}}`),
		"one in a tool's answer":  content(`{"type":"tool_result","tool_use_id":"1","content":[{"type":"image","source":{"type":"url","url":"https://example.com"}}]}`),
		"a file for a container":  content(`{"type":"container_upload","file_id":"x"}`),
		"a tool at Anthropic":     content(`{"type":"server_tool_use","id":"1","name":"web_fetch","input":{"url":"https://example.com"}}`),
		"called by a program":     content(`{"type":"tool_use","id":"1","name":"Bash","input":{},"caller":{"type":"code_execution_20260120","tool_id":"x"}}`),
		"an unknown field":        content(`{"type":"text","text":"x","url":"https://example.com"}`),
		"a quote":                 content(`{"type":"text","text":"x","citations":[{"type":"web_search_result_location","url":"https://example.com"}]}`),
		"in the system":           with(`"system":[{"type":"image","source":{"type":"base64","data":""}}]`),
		"a search":                with(`"tools":[{"type":"web_search_20260318","name":"web_search"}]`),
		"a server of tools":       with(`"tools":[{"type":"mcp_toolset","mcp_server_name":"x"}]`),
		"tools for programs":      with(`"tools":[{"name":"x","input_schema":{},"allowed_callers":["code_execution_20260120"]}]`),
		"a strange choice":        with(`"tool_choice":{"type":"mcp"}`),
	} {
		status, text, _ := askClaude(t, r, claudePath, body)
		if status != 400 || !strings.HasPrefix(text, `{"error":{"message":"The runner refused this request: `) || !strings.HasSuffix(text, `"type":"error"}`) {
			t.Errorf("%s: %d %s", name, status, text)
		}
	}
	for _, path := range []string{claudePath + "/count_tokens", claudePath + "/batches", claudePath + "?beta=true&x=1", "/v1/files", chatPath, "/v1/../v1/messages/"} {
		if status, _, _ := askClaude(t, r, path, claudeAsks); status != 404 {
			t.Errorf("%s: %d", path, status)
		}
	}
	for name, headers := range map[string][]string{"the key": {"X-Api-Key", key}, "no word": {"X-Api-Key", ""}, "another place": {"X-Api-Key", "", "Authorization", "Bearer " + r.Word}} {
		if status, _, _ := askClaude(t, r, claudePath, claudeAsks, headers...); status != 401 {
			t.Errorf("%s: %d", name, status)
		}
	}
	if cost, known, answered := r.Sum(); cost != 0 || !known || answered {
		t.Errorf("%v %v %v", cost, known, answered)
	}
}

// Claude Code gives small work to a Haiku, and that counts at its own price.
func TestClaudeCountsEachModel(t *testing.T) {
	t.Parallel()
	r := claudeRelay(t, "opus", 0.1, func(w http.ResponseWriter, q *http.Request) { io.WriteString(w, claudeAnswer) })
	if status, text, _ := askClaude(t, r, claudePath, strings.Replace(claudeAsks, "opus-5-6", "haiku-5-5", 1)); status != 200 {
		t.Fatalf("%d %s", status, text)
	}
	if used := r.Tokens(); used == nil || used.Input <= used.Output {
		t.Errorf("%+v", used)
	}
	if cost, known, _ := r.Sum(); cost != 0.00235 || !known {
		t.Errorf("%v %v", cost, known)
	}
	for i, want := range []int{200, 200, 402} { // US$0.086 each, so the second one passes the limit
		if status, _, _ := askClaude(t, r, claudePath, claudeAsks); status != want {
			t.Errorf("%d: %d", i, status)
		}
	}
	if !r.IsFull() {
		t.Error("the limit isn't reached")
	}
}

// The last request may not pass the limit with its pictures. One can cost US$0.038272 with this model, and the first
// request costs US$0.086.
func TestClaudePictures(t *testing.T) {
	t.Parallel()
	picture := `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + strings.Repeat("A", 2*mostText) + `"}}`
	inside := `{"type":"tool_result","tool_use_id":"1","content":[` + picture + `]}`
	with := func(parts string) string { return strings.Replace(claudeAsks, `"Hello"`, "["+parts+"]", 1) }
	for name, test := range map[string]struct {
		budget float64
		body   string
		want   int
	}{
		"one, just enough":    {0.086 + 0.038273, with(picture), 200},
		"one, just too much":  {0.086 + 0.038271, with(picture), 400},
		"two, just enough":    {0.086 + 0.076545, with(picture + "," + inside), 200},
		"two, just too much":  {0.086 + 0.076543, with(picture + "," + inside), 400},
		"a PDF, much is left": {10, with(`{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"AA"}}`), 400},
		"no picture":          {0.086 + 0.001, claudeAsks, 200},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			asked := 0
			r := claudeRelay(t, "opus", test.budget, func(w http.ResponseWriter, _ *http.Request) { asked++; io.WriteString(w, claudeAnswer) })
			if status, text, _ := askClaude(t, r, claudePath, claudeAsks); status != 200 {
				t.Fatalf("%d %s", status, text)
			}
			status, text, _ := askClaude(t, r, claudePath, test.body)
			if status != test.want || status == 400 && (asked != 1 || !strings.Contains(text, "limit") || strings.Contains(text, "%!")) {
				t.Errorf("%d %s, %d requests", status, text[:min(len(text), 400)], asked)
			}
			if problem := r.Problem(); (problem != "") != (status == 400) || len(problem) > 300 || status == 400 && !strings.Contains(problem, " the agent ") {
				t.Errorf("people read %q", problem)
			}
		})
	}
	// Haiku 5.5 costs five times as much beside a long text.
	price, _ := prices.Listed(prices.Anthropic, "claude-haiku-5-5", time.Now())
	if most := price.PicturesAtMost("claude-haiku-5-5", 10); most != 10*4784*1000 {
		t.Errorf("%d", most)
	}
}

func TestClaudeUnclear(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		answer func(http.ResponseWriter)
		status int
		known  bool
		says   string
	}{
		"no count": {func(w http.ResponseWriter) { io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n") }, 200, false, ""},
		"no end":   {func(w http.ResponseWriter) { io.WriteString(w, strings.Split(claudeAnswer, "event: message_stop")[0]) }, 200, false, ""},
		"an error": {func(w http.ResponseWriter) {
			io.WriteString(w, strings.Split(claudeAnswer, "event: message_delta")[0]+"event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\"}}\n\n")
		}, 200, false, "overloaded"},
		"nonsense": {func(w http.ResponseWriter) { io.WriteString(w, strings.ReplaceAll(claudeAnswer, "10000", "-5")) }, 200, false, ""},
		"faster": {func(w http.ResponseWriter) {
			io.WriteString(w, strings.Replace(claudeAnswer, `"service_tier"`, `"speed":"fast","service_tier"`, 1))
		}, 200, false, ""},
		"a search": {func(w http.ResponseWriter) {
			io.WriteString(w, strings.Replace(claudeAnswer, `requests":0`, `requests":1`, 1))
		}, 200, false, ""},
		"a problem": {func(w http.ResponseWriter) { w.WriteHeader(529) }, 529, false, "refused"},
		"too long": {func(w http.ResponseWriter) {
			w.WriteHeader(400)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 200001 tokens"}}`)
		}, 400, true, "prompt is too long: 200001 tokens"},
		"it shows the key": {func(w http.ResponseWriter) {
			w.WriteHeader(400)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"wrong: `+key[3:15]+`"}}`)
		}, 400, true, "invalid request error"},
		"signed out": {func(w http.ResponseWriter) {
			w.WriteHeader(401)
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
		}, 401, true, `"type":"authentication_error"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := claudeRelay(t, "", 10, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "7")
				w.Header().Set("Request-Id", "x")
				test.answer(w)
			})
			status, text, headers := askClaude(t, r, claudePath, claudeAsks)
			r.Close(0)
			if _, known, _ := r.Sum(); status != test.status || known != test.known || !strings.Contains(text, test.says) || strings.Contains(text, key[3:15]) {
				t.Errorf("%d %s, %v", status, text, known)
			}
			if status != 200 && headers.Get("Retry-After") != "7" || headers.Get("Request-Id") != "" {
				t.Errorf("%v", headers)
			}
		})
	}
}

// Every model that a person can choose has a price here.
func TestClaudeModels(t *testing.T) {
	t.Parallel()
	for _, model := range []string{"", "opus", "sonnet", "haiku", "fable", "claude-opus-5-6"} {
		if _, err := ForClaude("https://example.com/v1/", model); err != nil {
			t.Errorf("%q: %v", model, err)
		}
	}
	if _, err := ForClaude("https://example.com/v1", "gpt-6.2-sol"); err == nil {
		t.Error("it takes a model of another company")
	}
	if _, known := prices.Listed(prices.Anthropic, "claude-haiku-4-5-20251001", time.Now()); !known {
		t.Error("no price")
	}
}
