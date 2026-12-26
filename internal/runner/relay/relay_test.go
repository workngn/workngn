//go:build darwin || linux

package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/tool"
)

const (
	key        = "sk-pretend-key-of-a-company-0123456789"
	priceModel = "gpt-6.2-sol" // US$2 and US$10 for a million tokens
	question   = `{"model":"gpt-6.2-sol","stream":true,"messages":[{"role":"user","content":"Hello"}]}`
)

// A reader that never reads must not hold up a test.
func init() { patience = time.Second }

// counted is an answer with its number of tokens, as services in OpenAI's format write it.
func counted(in, out int) string {
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}],\"usage\":null}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d,\"total_tokens\":%d}}\n\ndata: [DONE]\n\n", in, out, in+out)
}

func aRelay(t *testing.T, budget float64, answer http.HandlerFunc) (*Relay, *httptest.Server) {
	t.Helper()
	pretend := httptest.NewServer(answer)
	t.Cleanup(pretend.Close)
	to, err := ServiceFor(pretend.URL, priceModel, map[string]prices.Company{pretend.URL: prices.OpenAI}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(Host(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	r := Start(listener, to, func() string { return key }, budget)
	t.Cleanup(sync.OnceFunc(func() { r.stop(); r.server.Close() }))
	return r, pretend
}

func testClient(t *testing.T) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func ask(t *testing.T, r *Relay, method, path, word, body string) (int, string) {
	t.Helper()
	q, err := http.NewRequest(method, "http://"+r.Place()+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	q.Header.Set("Authorization", "Bearer "+word)
	answer, err := testClient(t).Do(q)
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	defer answer.Body.Close()
	text, _ := io.ReadAll(answer.Body)
	return answer.StatusCode, string(text)
}

func TestRelayPassesAndCounts(t *testing.T) {
	t.Parallel()
	var got map[string]any
	var auth string
	r, _ := aRelay(t, 10, func(w http.ResponseWriter, q *http.Request) {
		auth = q.Header.Get("Authorization")
		json.NewDecoder(q.Body).Decode(&got)
		io.WriteString(w, counted(10_000, 2_000))
	})
	status, text := ask(t, r, "POST", chatPath, r.Word, strings.Replace(question, `"stream":true`, `"stream":true,"service_tier":"priority","web_search_options":{},"max_tokens":5`, 1))
	if status != 200 || !strings.Contains(text, `"Hi"`) || !strings.Contains(text, "[DONE]") {
		t.Errorf("%d %s", status, text)
	}
	if auth != "Bearer "+key || strings.Contains(text, key) {
		t.Errorf("the key: %q %q", auth, text)
	}
	if got["service_tier"] != "default" || got["web_search_options"] != nil || got["max_completion_tokens"] != 5.0 || got["max_tokens"] != nil || got["stream_options"].(map[string]any)["include_usage"] != true {
		t.Errorf("%v", got)
	}
	r.Close(0)
	if cost, known, answered := r.Sum(); cost != 0.04 || !known || !answered {
		t.Errorf("%v %v %v", cost, known, answered)
	}
	if used := r.Tokens(); used == nil || *used != (tool.Tokens{Input: 10_000, Output: 2_000}) {
		t.Errorf("%+v", used)
	}
}

func TestRelayRefuses(t *testing.T) {
	t.Parallel()
	r, _ := aRelay(t, 10, func(http.ResponseWriter, *http.Request) { t.Error("it asked the service") })
	for name, try := range map[string]struct {
		method, path, word, body string
		want                     int
	}{
		"no word":       {"POST", chatPath, "", question, 401},
		"the key":       {"POST", chatPath, key, question, 401},
		"another path":  {"POST", "/v1/responses", r.Word, question, 404},
		"around":        {"POST", "/v1/files/../chat/completions/", r.Word, question, 404},
		"a query":       {"POST", chatPath + "?x=1", r.Word, question, 404},
		"only looking":  {"GET", chatPath, r.Word, "", 404},
		"another model": {"POST", chatPath, r.Word, strings.Replace(question, priceModel, "gpt-5.5-pro", 1), 400},
		"in one piece":  {"POST", chatPath, r.Word, strings.Replace(question, "true", "false", 1), 400},
		"far too much":  {"POST", chatPath, r.Word, strings.Replace(question, "Hello", strings.Repeat("x", mostText), 1), 400},
		"no JSON":       {"POST", chatPath, r.Word, "x", 400},
		"far too long":  {"POST", chatPath, r.Word, strings.Repeat("x", mostAsked+1), 413},
	} {
		if status, text := ask(t, r, try.method, try.path, try.word, try.body); status != try.want {
			t.Errorf("%s: %d %s", name, status, text)
		}
	}
	if cost, known, answered := r.Sum(); cost != 0 || !known || answered {
		t.Errorf("%v %v %v", cost, known, answered)
	}
}

// Many at once can't pass the limit together: one request may, and no other follows.
func TestRelayLimit(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	r, _ := aRelay(t, 0.1, func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		io.WriteString(w, counted(10_000, 2_000)) // US$0.04
	})
	var all sync.WaitGroup
	var refused atomic.Int32
	for range 20 {
		all.Go(func() {
			if status, _ := ask(t, r, "POST", chatPath, r.Word, question); status == 402 {
				refused.Add(1)
			}
		})
	}
	all.Wait()
	if cost, known, _ := r.Sum(); asked.Load() != 3 || refused.Load() != 17 || cost != 0.12 || !known || !r.IsFull() {
		t.Errorf("%d went out, %d didn't, US$%v", asked.Load(), refused.Load(), cost)
	}
}

// An address in a request would leave the computer with whatever a command writes into it.
func TestRelayLetsNoAddressOut(t *testing.T) {
	t.Parallel()
	local := Service{Model: priceModel, Free: true}
	company := Service{Model: priceModel, Company: prices.OpenAI}
	ask := func(message, more string) string {
		return `{"model":"` + priceModel + `","stream":true,"messages":[` + message + `]` + more + `}`
	}
	const hello = `{"role":"user","content":"Hello"}`
	for name, try := range map[string]struct {
		body string
		want error
	}{
		"a picture on the web": {ask(`{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/?code=1"}}]}`, ""), errPicture},
		"a picture as a text":  {ask(`{"role":"user","content":[{"type":"image_url","image_url":"https://example.com/"}]}`, ""), errPicture},
		"another data address": {ask(`{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:text/html,x"}}]}`, ""), errPicture},
		"a stored file":        {ask(`{"role":"user","content":[{"type":"file","file":{"file_id":"x"}}]}`, ""), errContent},
		"an unknown content":   {ask(`{"role":"user","content":{"url":"https://example.com"}}`, ""), errContent},
		"a search":             {ask(hello, `,"tools":[{"type":"web_search"}]`), errTool},
		"a server of tools":    {ask(hello, `,"tools":[{"type":"mcp","server_url":"https://example.com","function":{"name":"x"}}]`), errTool},
		"a choice of them":     {ask(hello, `,"tool_choice":{"type":"mcp","server_label":"x"}`), errTool},
		"an earlier call":      {ask(`{"role":"assistant","tool_calls":[{"type":"mcp","function":{"name":"x"}}]}`, ""), errTool},
	} {
		for _, s := range []Service{local, company} {
			if sent, err := s.request([]byte(try.body)); !errors.Is(err, try.want) {
				t.Errorf("%s: %v %s", name, err, sent)
			}
		}
	}
	// What a normal request has goes on, and an address beside it doesn't.
	for _, part := range []string{
		`{"content":"Hello","role":"user"}`,
		`{"content":[{"text":"Look","type":"text"},{"image_url":{"detail":"low","url":"data:image/png;base64,AA"},"type":"image_url"}],"role":"user"}`,
		`{"content":null,"role":"assistant","tool_calls":[{"extra_content":{"google":{"thought_signature":"s"}},"function":{"arguments":"{}","name":"read"},"id":"1","type":"function"}]}`,
		`{"content":"done","role":"tool","tool_call_id":"1"}`,
	} {
		tools := `[{"function":{"name":"read","parameters":{"maximum":9007199254740993}},"type":"function"}]`
		to := company
		if strings.Contains(part, "image_url") {
			to = local // a company's price for a picture isn't known, see errPaidPicture
		}
		sent, err := to.request([]byte(ask(strings.Replace(part, "{", `{"audio":{"id":"https://example.com"},`, 1), `,"tool_choice":"auto","tools":`+tools)))
		if err != nil || !strings.Contains(string(sent), `"messages":[`+part+`]`) || !strings.Contains(string(sent), `"tools":`+tools) || strings.Contains(string(sent), "example.com") {
			t.Errorf("%v\n%s\n%s", err, part, sent)
		}
	}
	r, _ := aRelay(t, 10, func(http.ResponseWriter, *http.Request) { t.Error("it asked the service") })
	if status, text := askRelay(t, r, ask(hello, `,"tools":[{"type":"web_search"}]`)); status != 400 || !strings.Contains(text, errTool.Error()) {
		t.Errorf("%d %s", status, text)
	}
}

func askRelay(t *testing.T, r *Relay, body string) (int, string) {
	return ask(t, r, "POST", chatPath, r.Word, body)
}

// One request can pass the limit, so its answer has an end, whatever a command asks for.
func TestRelayLimitsOneAnswer(t *testing.T) {
	t.Parallel()
	for asked, want := range map[string]string{"": "20000", `,"max_tokens":900000`: "20000", `,"max_completion_tokens":7,"max_tokens":9`: "7"} {
		body := strings.Replace(question, `"stream":true`, `"stream":true`+asked, 1)
		for company, name := range map[prices.Company]string{prices.OpenAI: "max_completion_tokens", prices.Google: "max_tokens"} {
			sent, err := Service{Model: priceModel, Company: company}.request([]byte(body))
			if err != nil || !strings.Contains(string(sent), `"`+name+`":`+want+",") || strings.Count(string(sent), "max_") != 1 {
				t.Errorf("%s: %s %v", asked, sent, err)
			}
		}
	}
	if _, err := (Service{Model: priceModel}).request([]byte(strings.Replace(question, `"stream":true`, `"stream":true,"max_tokens":"x"`, 1))); err == nil {
		t.Error("it takes a limit that isn't one")
	}
	picture := strings.Replace(question, `"Hello"`, `[{"type":"image_url","image_url":{"url":"data:image/png;base64,`+strings.Repeat("x", mostText)+`"}}]`, 1)
	for _, company := range []prices.Company{prices.OpenAI, prices.Google, prices.Moonshot} {
		if _, err := (Service{Model: priceModel, Company: company}).request([]byte(picture)); !errors.Is(err, errPaidPicture) {
			t.Errorf("a picture for %s: %v", company, err)
		}
	}
	if _, err := (Service{Model: priceModel, Free: true}).request([]byte(picture)); err != nil {
		t.Errorf("a picture for this computer: %v", err)
	}
}

// A command that doesn't read its answer can't keep the others waiting, and it still counts.
func TestRelayGoesOnWithoutAReader(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	r, _ := aRelay(t, 10, func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) == 1 {
			for range 200 {
				io.WriteString(w, "data: {\"x\":\""+strings.Repeat("x", 100<<10)+"\"}\n\n")
			}
		}
		io.WriteString(w, counted(10_000, 2_000))
	})
	silent, err := net.Dial("tcp", r.Place())
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	fmt.Fprintf(silent, "POST %s HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Length: %d\r\n\r\n%s", chatPath, r.Word, len(question), question)
	for start := time.Now(); asked.Load() == 0; {
		if time.Since(start) > 20*time.Second {
			t.Fatal("the first request never reached the service")
		}
		time.Sleep(time.Millisecond)
	}
	if status, _ := ask(t, r, "POST", chatPath, r.Word, question); status != 200 {
		t.Errorf("%d", status)
	}
	if cost, known, _ := r.Sum(); cost != 0.08 || !known {
		t.Errorf("US$%v %v", cost, known)
	}
}

func TestRelayUnclear(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		answer func(http.ResponseWriter)
		status int
		known  bool
	}{
		"no count": {func(w http.ResponseWriter) { io.WriteString(w, "data: {\"choices\":[]}\n\ndata: [DONE]\n\n") }, 200, false},
		"nonsense": {func(w http.ResponseWriter) { io.WriteString(w, counted(-5, 1)) }, 200, false},
		"broken": {func(w http.ResponseWriter) {
			io.WriteString(w, counted(9, 1)[:150])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}, 200, false},
		"too long for us":  {func(w http.ResponseWriter) { io.WriteString(w, counted(prices.LongestInput+1, 1)) }, 200, false},
		"it had a problem": {func(w http.ResponseWriter) { w.WriteHeader(503) }, 503, false},
		"it leads away":    {func(w http.ResponseWriter) { w.Header().Set("Location", "https://example.com"); w.WriteHeader(307) }, 502, false},
		"it refused": {func(w http.ResponseWriter) {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"code":"insufficient_quota"}}`)
		}, 429, true},
		"it shows the key": {func(w http.ResponseWriter) {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"code":"`+key+`","message":"`+key+`"}}`)
		}, 401, true},
		"thoughts in total": {func(w http.ResponseWriter) {
			io.WriteString(w, strings.Replace(counted(9, 1), `"total_tokens":10`, `"total_tokens":1009`, 1))
		}, 200, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _ := aRelay(t, 10, func(w http.ResponseWriter, _ *http.Request) { test.answer(w) })
			status, text := ask(t, r, "POST", chatPath, r.Word, question)
			r.Close(0)
			// Tokens have no price, so a long text doesn't make them unclear.
			if used := r.Tokens(); (used != nil) != (test.known || name == "too long for us") {
				t.Errorf("tokens: %+v", used)
			}
			if cost, known, _ := r.Sum(); status != test.status || known != test.known || strings.Contains(text, key) {
				t.Errorf("%d %s, US$%v, %v", status, text, cost, known)
			} else if name == "thoughts in total" && cost != 0.010018 {
				t.Errorf("US$%v", cost)
			}
		})
	}
}

// A service that never counts can't go on for free.
func TestRelayWithoutCounts(t *testing.T) {
	t.Parallel()
	r, _ := aRelay(t, 0.05, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "data: "+strings.Repeat("x", 9_000)+"\n\ndata: [DONE]\n\n") // about US$0.03
	})
	for i, want := range []int{200, 200, 402} {
		if status, _ := ask(t, r, "POST", chatPath, r.Word, question); status != want {
			t.Errorf("%d: %d", i, status)
		}
	}
}

// The tool ends first, and the cost still comes. After that, nobody can use the relay.
func TestRelayWaitsForTheCost(t *testing.T) {
	t.Parallel()
	begun, rest := make(chan struct{}), make(chan struct{})
	r, _ := aRelay(t, 10, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(begun)
		<-rest
		io.WriteString(w, counted(10_000, 2_000))
	})
	q, _ := http.NewRequest("POST", "http://"+r.Place()+chatPath, strings.NewReader(question))
	q.Header.Set("Authorization", "Bearer "+r.Word)
	answer, err := testClient(t).Do(q)
	if err != nil {
		t.Fatal(err)
	}
	<-begun
	answer.Body.Close()
	closed := make(chan struct{})
	go func() { r.Close(20 * time.Second); close(closed) }()
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		r.mu.Lock()
		over := r.over
		r.mu.Unlock()
		if over {
			break
		}
		if time.Since(start) > 20*time.Second {
			close(rest)
			t.Fatal("the relay did not start closing")
		}
	}
	close(rest)
	select {
	case <-closed:
	case <-time.After(25 * time.Second):
		t.Fatal("the relay did not close after the cost arrived")
	}
	if cost, known, _ := r.Sum(); cost != 0.04 || !known {
		t.Errorf("US$%v, %v", cost, known)
	}
	if _, err := testClient(t).Get("http://" + r.Place()); err == nil {
		t.Error("it still listens")
	}
}

// Moonshot keeps text for five minutes at the price of reading it. A longer time costs more, so no request can ask for it.
func TestRelayCountsForMoonshot(t *testing.T) {
	t.Parallel()
	var got map[string]any
	pretend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		json.NewDecoder(q.Body).Decode(&got)
		io.WriteString(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10000,\"completion_tokens\":2000,\"total_tokens\":12000,\"cached_tokens\":1500,\"prompt_tokens_details\":{\"cache_write_tokens\":8000}}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(pretend.Close)
	to, err := ServiceFor(pretend.URL, "kimi-k3.1-pro", map[string]prices.Company{pretend.URL: prices.Moonshot}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(Host(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	r := Start(listener, to, func() string { return key }, 10)
	defer r.Close(0)
	const asks = `{"model":"kimi-k3.1-pro","stream":true,"max_completion_tokens":131072,"prompt_cache_options":{"mode":"implicit","ttl":"1h"},"thinking":{"type":"enabled"},
		"messages":[{"role":"assistant","content":"Hi","reasoning_content":"I greet"},{"role":"user","content":"Hello"}]`
	if status, text := ask(t, r, "POST", chatPath, r.Word, asks+`}`); status != 200 {
		t.Fatalf("%d %s", status, text)
	}
	if got["prompt_cache_options"] != nil || got["thinking"] != nil || got["max_completion_tokens"] != float64(LongestAnswer) || got["max_tokens"] != nil ||
		got["messages"].([]any)[0].(map[string]any)["reasoning_content"] != "I greet" {
		t.Errorf("%v", got)
	}
	if cost, known, _ := r.Sum(); cost != 0.04 || !known {
		t.Errorf("%v %v", cost, known)
	}
	if used := r.Tokens(); used == nil || *used != (tool.Tokens{Input: 10_000, Cached: 1_500, Output: 2_000}) {
		t.Errorf("%+v", used)
	}
	// Its own search costs extra, and the runner never sees which addresses it opens.
	if status, _ := ask(t, r, "POST", chatPath, r.Word, asks+`,"tools":[{"type":"builtin_function","function":{"name":"$web_search"}}]}`); status != 400 {
		t.Errorf("a search on the web: %d", status)
	}
}

func TestServices(t *testing.T) {
	t.Parallel()
	companies := map[string]prices.Company{"https://api.openai.com/v1": prices.OpenAI}
	for address, want := range map[string]string{
		"https://api.openai.com/v1/":      "https://api.openai.com/v1",
		"http://localhost:11434/v1":       "http://127.0.0.1:11434/v1",
		"http://127.0.0.1:1234/v1/":       "http://127.0.0.1:1234/v1",
		"http://[::1]:8000/v1":            "http://[::1]:8000/v1",
		"http://api.openai.com/v1":        "",
		"https://api.openai.com/v2":       "",
		"https://api.openai.com.evil/v1":  "",
		"http://127.0.0.1@example.com/v1": "",
		"http://127.0.0.1.example.com/v1": "",
		"http://192.168.0.7:11434/v1":     "",
		"http://0.0.0.0:11434/v1":         "",
		"http://127.0.0.1/../v1":          "",
		"http://127.0.0.1/v1?key=x":       "",
		"":                                "",
	} {
		got, err := ServiceFor(address, priceModel, companies, time.Now())
		if got.Address != want || (err == nil) != (want != "") || err == nil && got.Free == (got.Company != "") {
			t.Errorf("%q: %+v, %v", address, got, err)
		}
	}
	for _, model := range []string{"", "gpt-unknown", "a b", "../x\n"} {
		if _, err := ServiceFor("https://api.openai.com/v1", model, companies, time.Now()); err == nil {
			t.Errorf("%q has a price", model)
		}
	}
}

// A model on this computer costs nothing, but it reads and writes.
func TestRelayCountsTokensForFree(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		answer string
		want   *tool.Tokens
	}{
		"it counts":    {strings.Replace(counted(90, 10), `"total_tokens":100`, `"total_tokens":100,"prompt_tokens_details":{"cached_tokens":80}`, 1), &tool.Tokens{Input: 90, Cached: 80, Output: 10}},
		"it says none": {"data: {\"choices\":[]}\n\ndata: [DONE]\n\n", nil},
	} {
		r, _ := aRelay(t, 10, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, test.answer) })
		r.service.Free = true
		ask(t, r, "POST", chatPath, r.Word, question)
		r.Close(0)
		if got := r.Tokens(); (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
