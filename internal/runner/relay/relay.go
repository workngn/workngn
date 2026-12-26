// Package relay stands between a coding tool and an AI service, so that the tool never has the key.
package relay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/tool"
)

// Relay stands between a coding tool and the AI service, only while one run works. The tool gets its address and a
// random word instead of the key. So no command of the agent ever has the key, and we count what each request
// costs. OpenCode itself says that only after a turn, and not always.
type Relay struct {
	service Service
	key     func() string // nil for a model on this computer
	limit   prices.Money
	Word    string // the coding tool shows it instead of a key

	listener net.Listener
	server   *http.Server
	client   *http.Client
	working  context.Context // ends with the run
	stop     context.CancelFunc
	turn     chan struct{} // one request at a time. Otherwise several could pass the limit together
	Full     chan struct{} // closed when the limit is reached
	Broken   chan struct{} // closed when it stops listening before anybody has closed it

	mu       sync.Mutex
	spent    prices.Money
	guessed  prices.Money // for requests without a count. Only for the limit, and never shown
	unclear  bool         // a request broke, came without a count, or was longer than our prices hold
	answered bool         // the model said something
	over     bool         // no request goes out any more
}

// LongestAnswer is in tokens. Commands of the agent are held to it too.
const LongestAnswer = 20_000

type table = map[string]any

const (
	mostAsked = 32 << 20                // bytes of one request, with its pictures
	mostText  = 8 * prices.LongestInput // bytes of it without them. Code has 3 or 4 for each token

	chatPath = "/v1/chat/completions"
)

// patience is for somebody who doesn't read the answer, because the others wait for their turn. Tests make it short.
var patience = 10 * time.Second

// Host is where the relay listens. On Linux, the sandbox has its own local network, and only its proxy leads
// out. Programs don't use a proxy for 127.0.0.1, so there it's another address that is just as local.
func Host() string {
	if runtime.GOOS == "linux" {
		return "127.0.0.2"
	}
	return "127.0.0.1"
}

// Start takes requests from this listener, and closes it.
func Start(listener net.Listener, to Service, key func() string, budget float64) *Relay {
	r := &Relay{
		service: to, key: key, limit: prices.Money(budget * float64(prices.Dollar)), Word: rand.Text() + rand.Text(),
		listener: listener, turn: make(chan struct{}, 1), Full: make(chan struct{}), Broken: make(chan struct{}),
		client: &http.Client{
			// Without a proxy, and it never follows to another address, because that one would get the key.
			Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 30 * time.Second, DisableCompression: true, ForceAttemptHTTP2: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	r.working, r.stop = context.WithCancel(context.Background())
	r.server = &http.Server{Handler: r, ReadHeaderTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10}
	go func() { // it tries again by itself after problems that can pass
		if err := r.server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			close(r.Broken)
		}
	}()
	return r
}

// Address is what the coding tool gets, and Place is the same as the sandbox needs it.
func (r *Relay) Address() string { return "http://" + r.Place() + "/v1" }
func (r *Relay) Place() string   { return r.listener.Addr().String() }

// Close ends the relay. A request that still runs gets so much time to name its cost. The coding tool may have
// gone already, and the service counts all the same.
func (r *Relay) Close(wait time.Duration) {
	r.mu.Lock()
	r.over = true
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if wait > 0 {
		r.server.Shutdown(ctx)
	}
	r.stop()
	r.server.Close()
	r.turn <- struct{}{} // after the last request, and it stays taken
	r.client.CloseIdleConnections()
}

// Sum is what all requests cost, in US$. It's known only if every one named its tokens.
func (r *Relay) Sum() (cost float64, known, answered bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return float64(r.spent) / float64(prices.Dollar), !r.unclear, r.answered
}

func (r *Relay) IsFull() bool   { return isClosed(r.Full) }
func (r *Relay) IsBroken() bool { return isClosed(r.Broken) }

func isClosed(this chan struct{}) bool {
	select {
	case <-this:
		return true
	default:
		return false
	}
}

func (r *Relay) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	if subtle.ConstantTimeCompare([]byte(q.Header.Get("Authorization")), []byte("Bearer "+r.Word)) != 1 {
		refuse(w, http.StatusUnauthorized, "wrong_word")
		return
	}
	if q.Method != http.MethodPost || q.URL.Path != chatPath || q.URL.RawQuery != "" {
		refuse(w, http.StatusNotFound, "not_here")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, q.Body, mostAsked))
	if err != nil {
		refuse(w, http.StatusRequestEntityTooLarge, "too_long")
		return
	}
	if body, err = r.service.request(body); err != nil {
		answerNo(w, http.StatusBadRequest, "not_allowed", "The runner refused this request: "+err.Error())
		return
	}
	select {
	case r.turn <- struct{}{}:
		defer func() { <-r.turn }()
	case <-q.Context().Done():
		return
	case <-r.working.Done():
		return
	}
	r.mu.Lock()
	over := r.over
	r.mu.Unlock()
	if over || r.IsFull() {
		refuse(w, http.StatusPaymentRequired, "cost_limit")
		return
	}
	r.pass(w, body)
}

// Only these reach the service. Others could cost more than our prices say, such as a faster answer or a
// search on the web, or choose something that nobody sees. For messages and tools, see content.go.
var fields = []string{"parallel_tool_calls", "temperature", "top_p",
	"frequency_penalty", "presence_penalty", "seed", "stop", "reasoning_effort", "verbosity", "response_format", "prompt_cache_key"}

// answerLimits are the two names for the longest answer.
var answerLimits = []string{"max_tokens", "max_completion_tokens"}

// textIn adds up the texts of a request, without the pictures.
func textIn(value any) (length int) {
	switch value := value.(type) {
	case string:
		return len(value)
	case json.RawMessage:
		return len(value)
	case []any:
		for _, one := range value {
			length += textIn(one)
		}
	case []table:
		for _, one := range value {
			length += textIn(one)
		}
	case map[string]any:
		for name, one := range value {
			if name != "image_url" {
				length += textIn(one)
			}
		}
	}
	return length
}

// request writes a request anew, with nothing but what we know.
func (s Service) request(body []byte) ([]byte, error) {
	var asked map[string]json.RawMessage
	if err := json.Unmarshal(body, &asked); err != nil {
		return nil, err
	}
	var model string
	var stream bool
	json.Unmarshal(asked["model"], &model)
	json.Unmarshal(asked["stream"], &stream)
	if model != s.Model || !stream {
		return nil, errors.New("another model, or an answer in one piece")
	}
	send := map[string]any{"model": s.Model, "stream": true, "stream_options": map[string]bool{"include_usage": true}}
	for _, name := range fields {
		if value, ok := asked[name]; ok {
			send[name] = value
		}
	}
	var err error
	if send["messages"], err = messages(asked["messages"]); err != nil {
		return nil, err
	}
	if asked["tools"] != nil {
		if send["tools"], err = tools(asked["tools"]); err != nil {
			return nil, err
		}
	}
	if asked["tool_choice"] != nil {
		if send["tool_choice"], err = choice(asked["tool_choice"]); err != nil {
			return nil, err
		}
	}
	if s.Free {
		for _, name := range answerLimits {
			if value, ok := asked[name]; ok {
				send[name] = value
			}
		}
		return json.Marshal(send)
	}
	// One request can pass the cost limit, so it can't be as long as it likes. Commands can ask too, not only the coding tool.
	if textIn(send) > mostText {
		return nil, errors.New("too much text")
	}
	most := int64(LongestAnswer)
	for _, name := range answerLimits {
		if value, ok := asked[name]; ok {
			var wish int64
			if json.Unmarshal(value, &wish) != nil || wish < 1 {
				return nil, errors.New("this isn't a number of tokens")
			}
			most = min(most, wish)
		}
	}
	switch s.Company {
	case prices.OpenAI:
		send["service_tier"] = "default"     // the one that our prices are for
		send["max_completion_tokens"] = most // its newer models refuse the other name
	case prices.Moonshot:
		send["max_completion_tokens"] = most
	default:
		send["max_tokens"] = most
	}
	return json.Marshal(send)
}

// pass sends one request on, and its answer back. It reads the answer to its end even if the coding tool has gone,
// because the cost comes last.
func (r *Relay) pass(w http.ResponseWriter, body []byte) {
	var connected atomic.Bool
	ctx := httptrace.WithClientTrace(r.working, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, r.service.Address+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		refuse(w, http.StatusBadGateway, "no_connection")
		return
	}
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Accept", "text/event-stream")
	if r.key != nil {
		q.Header.Set("Authorization", "Bearer "+r.key())
	}
	answer, err := r.client.Do(q)
	if err != nil {
		if connected.Load() { // otherwise nobody got the request
			r.uncounted(len(body), 0)
		}
		refuse(w, http.StatusBadGateway, "no_connection")
		return
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		status := answer.StatusCode
		if status < 400 || status >= 500 { // nobody pays for a request that was refused
			r.uncounted(len(body), 0)
		}
		if status < 400 {
			status = http.StatusBadGateway
		}
		refuse(w, status, codeOf(answer.Body))
		return
	}
	r.mu.Lock()
	r.answered = true
	r.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flush := http.NewResponseController(w)
	flush.Flush() // the coding tool sees that the model works
	reads := true
	write := func(piece []byte) { // whoever stops reading gets no more, and we go on counting
		if reads {
			flush.SetWriteDeadline(time.Now().Add(patience))
			_, err := w.Write(piece)
			reads = err == nil && (len(piece) > 1 || flush.Flush() == nil)
		}
	}
	var used prices.Tokens
	length, counted, ended := 0, false, false
	lines := bufio.NewReaderSize(answer.Body, 64<<10)
	for !ended {
		line, tooLong, err := tool.ReadLine(lines)
		if err != nil || tooLong {
			ended = err == io.EOF
			break
		}
		length += len(line)
		write(append(line, '\n'))
		if len(line) == 0 {
			continue
		}
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		if data = bytes.TrimSpace(data); string(data) == "[DONE]" {
			write([]byte("\n"))
			ended = true
		} else if tokens, ok := usage(data); ok {
			used, counted = tokens, true // some services count after each piece, and the last one holds
		}
	}
	if reads {
		flush.Flush()
	}
	if !ended || !counted {
		r.uncounted(len(body), length)
		return
	}
	r.count(used)
}

const mostTokens = 100_000_000 // more than any model can read or write at once

// usage finds the number of tokens in a piece of the answer. Most pieces have none.
func usage(data []byte) (prices.Tokens, bool) {
	var piece struct {
		Usage *struct {
			In      *int64 `json:"prompt_tokens"`
			Out     *int64 `json:"completion_tokens"`
			All     int64  `json:"total_tokens"`
			Details struct {
				Remembered int64 `json:"cache_write_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &piece) != nil || piece.Usage == nil || piece.Usage.In == nil || piece.Usage.Out == nil {
		return prices.Tokens{}, false
	}
	u := piece.Usage
	// Some services leave what the model thought out of its answer, and have it only in the total.
	used := prices.Tokens{Input: *u.In, Output: max(*u.Out, u.All-*u.In), Remembered: u.Details.Remembered}
	if used.Input < 1 || *u.Out < 0 || used.Remembered < 0 || used.Remembered > used.Input || max(used.Input, used.Output) > mostTokens {
		return prices.Tokens{}, false
	}
	return used, true
}

func (r *Relay) count(used prices.Tokens) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.service.Free {
		return
	}
	if r.service.Company == prices.Moonshot {
		used.Remembered = 0 // it keeps text for five minutes at the price of reading. Longer costs more, and nobody can ask for it here
	}
	r.unclear = r.unclear || used.Input > prices.LongestInput
	r.spent += r.service.Price.Cost(used)
	r.look()
}

// uncounted is for a request that may have cost something, and nobody says how much. So that such requests
// can't go on forever, they count for the limit by their length.
func (r *Relay) uncounted(asked, answered int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.service.Free {
		return
	}
	r.unclear = true
	r.guessed += r.service.Price.Cost(prices.Tokens{Input: int64(asked)/3 + 1, Output: int64(answered) / 3})
	r.look()
}

func (r *Relay) look() {
	if r.spent+r.guessed >= r.limit && !r.IsFull() {
		close(r.Full)
	}
}

var codeName = regexp.MustCompile(`^[a-z][a-z_]{1,60}$`)

// codeOf reads only the word for a problem. The rest of the text can hold a part of the key.
func codeOf(body io.Reader) string {
	var said struct {
		Error struct {
			Code any    `json:"code"` // a word or a number
			Type string `json:"type"`
		} `json:"error"`
	}
	json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&said)
	for _, word := range []any{said.Error.Code, said.Error.Type} {
		if text, _ := word.(string); codeName.MatchString(text) {
			return text
		}
	}
	return "refused"
}

func refuse(w http.ResponseWriter, status int, code string) {
	answerNo(w, status, code, "The AI service said no: "+strings.ReplaceAll(code, "_", " "))
}

func answerNo(w http.ResponseWriter, status int, code, message string) {
	text, _ := json.Marshal(table{"error": table{"message": message, "type": "workbench", "code": code}})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(text)
}
