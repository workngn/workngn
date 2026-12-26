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
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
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
	used     tool.Tokens
	missed   bool   // a request broke or came without a count, so nobody knows all tokens
	over     bool   // no request goes out any more
	problem  string // why the last request got no answer, for people. Empty if it got one
}

// LongestAnswer is in tokens. Commands of the agent are held to it too.
const LongestAnswer = 20_000

type table = map[string]any

const (
	mostAsked = 32 << 20                // bytes of one request, with its pictures
	mostText  = 8 * prices.LongestInput // bytes of it without them. Code has 3 or 4 for each token
)

// format is how a company wants to be asked, and how it answers. Without one, it's the one of OpenAI, which most
// companies and programs understand.
type format interface {
	// word returns what stands where the key would be.
	word(http.Header) string
	// here says if this is the only address that we have.
	here(*url.URL) bool
	// request checks a request and writes it anew. The service that comes back has the price for exactly this one.
	request(to Service, body []byte) (Service, []byte, error)
	// ask gives a request its address and its key.
	ask(to Service, came, goes *http.Request, key string)
	count() counter
	// no returns the reason why the company refused, without anything secret.
	no(status int, body io.Reader, key string) (code, message string)
	// refusal is how this company would write that.
	refusal(code, message string) any
}

// counter reads the pieces of one answer.
type counter interface {
	piece(data []byte) (ended bool)
	// cost is nil if the answer didn't say what it used. sure is false if the price could be another one.
	cost(to Service) (cost *prices.Money, sure bool)
	// tokens is right only if there is a cost.
	tokens() tool.Tokens
}

func (s Service) format() format {
	if s.Company == prices.Anthropic {
		return claude{}
	}
	return chat{}
}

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

// Problem says why the last request got no answer, and what helps. It's empty if there was one.
func (r *Relay) Problem() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.problem
}

func (r *Relay) setProblem(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.problem = text
}

// Tokens is what all requests used, or nil if one didn't say it. A model on this computer counts too.
func (r *Relay) Tokens() *tool.Tokens {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.missed {
		return nil
	}
	used := r.used
	return &used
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
	format := r.service.format()
	if subtle.ConstantTimeCompare([]byte(format.word(q.Header)), []byte(r.Word)) != 1 {
		r.refuse(w, http.StatusUnauthorized, "wrong_word")
		return
	}
	if q.Method != http.MethodPost || !format.here(q.URL) {
		r.service.tell("refused the address %s", tool.Short(q.URL.Path))
		r.refuse(w, http.StatusNotFound, "not_here")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, q.Body, mostAsked))
	if err != nil {
		r.refuse(w, http.StatusRequestEntityTooLarge, "too_long")
		return
	}
	to, body, err := format.request(r.service, body)
	if err != nil {
		r.service.tell("refused a request: %s", err)
		r.refuseAsked(w, err.Error())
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
	over, left := r.over, max(0, r.limit-r.spent-r.guessed)
	r.mu.Unlock()
	if over || r.IsFull() {
		r.refuse(w, http.StatusPaymentRequired, "cost_limit")
		return
	}
	// The text of one request and its answer may pass the limit, because their length has an end. Pictures may not.
	if to.Pictures > left {
		r.service.tell("refused a request: its pictures could pass the cost limit")
		r.refuseAsked(w, fmt.Sprintf("its pictures can cost up to US%s, and only US%s of this run's cost limit is left. Start the agent again with fewer pictures or a higher limit", to.Pictures.Up(), left.Down()))
		return
	}
	r.pass(w, q, to, body)
}

// pass sends one request on, and its answer back. It reads the answer to its end even if the coding tool has gone,
// because the cost comes last.
func (r *Relay) pass(w http.ResponseWriter, came *http.Request, to Service, body []byte) {
	format, key := to.format(), ""
	if r.key != nil {
		key = r.key()
	}
	var connected atomic.Bool
	ctx := httptrace.WithClientTrace(r.working, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, to.Address, bytes.NewReader(body))
	if err != nil {
		r.refuse(w, http.StatusBadGateway, "no_connection")
		return
	}
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Accept", "text/event-stream")
	format.ask(to, came, q, key)
	answer, err := r.client.Do(q)
	if err != nil {
		if connected.Load() { // otherwise nobody got the request
			r.uncounted(to, len(body), 0)
		}
		r.setProblem("The runner couldn't reach the AI service. Check the internet connection of the agent's computer, then start the agent again.")
		r.refuse(w, http.StatusBadGateway, "no_connection")
		return
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		status := answer.StatusCode
		if status < 400 || status >= 500 { // nobody pays for a request that was refused
			r.uncounted(to, len(body), 0)
		}
		if status < 400 {
			status = http.StatusBadGateway
		}
		if to.Company == prices.Anthropic { // Claude Code follows them
			for _, name := range []string{"Retry-After", "X-Should-Retry"} {
				if value := answer.Header.Get(name); plainValue.MatchString(value) {
					w.Header().Set(name, value)
				}
			}
		}
		if status == http.StatusUnauthorized {
			r.setProblem("The AI service didn't accept the API key on the agent's computer. Save another one there, then start the agent again.")
		} else {
			r.setProblem("") // the coding tool says it itself
		}
		code, message := format.no(answer.StatusCode, answer.Body, key)
		to.tell("the AI service refused a request to %s with %d %s", tool.Short(to.Model), answer.StatusCode, tool.Short(code))
		r.answerNo(w, status, code, message)
		return
	}
	r.mu.Lock()
	r.answered, r.problem = true, ""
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
	counter := format.count()
	length, ended := 0, false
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
		if ended = counter.piece(bytes.TrimSpace(data)); ended {
			write([]byte("\n"))
		}
	}
	if reads {
		flush.Flush()
	}
	cost, sure := counter.cost(to)
	if !ended || cost == nil {
		to.tell("a request to %s ended without its cost", tool.Short(to.Model))
		r.uncounted(to, len(body), length)
		return
	}
	to.tell("a request to %s cost US$%.4f", tool.Short(to.Model), float64(*cost)/float64(prices.Dollar))
	r.count(*cost, sure, counter.tokens())
}

var plainValue = regexp.MustCompile(`^([0-9]{1,6}|true|false)$`)

func (r *Relay) count(cost prices.Money, sure bool, used tool.Tokens) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.used.Add(used)
	if r.service.Free {
		return
	}
	r.unclear = r.unclear || !sure
	r.spent += cost
	r.look()
}

// uncounted is for a request that may have cost something, and nobody says how much. So that such requests
// can't go on forever, they count for the limit by their length.
func (r *Relay) uncounted(to Service, asked, answered int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.missed = true
	if r.service.Free {
		return
	}
	r.unclear = true
	r.guessed += to.Pictures + to.Price.Cost(prices.Tokens{Input: int64(asked)/3 + 1, Output: int64(answered) / 3})
	r.look()
}

func (r *Relay) look() {
	if r.spent+r.guessed >= r.limit && !r.IsFull() {
		close(r.Full)
	}
}

func saidNo(code string) string {
	return "The AI service said no: " + strings.ReplaceAll(code, "_", " ")
}

// refuseAsked refuses a request for what is in it. Why has a second sentence if people can do something about it.
func (r *Relay) refuseAsked(w http.ResponseWriter, why string) {
	message := "The runner refused this request: " + why
	if strings.Contains(why, ". ") {
		r.setProblem(message + ".")
	} else {
		r.setProblem(message + ". Update Workngn on the agent's computer, then start the agent again.")
	}
	r.answerNo(w, http.StatusBadRequest, "not_allowed", message)
}

func (r *Relay) refuse(w http.ResponseWriter, status int, code string) {
	r.answerNo(w, status, code, saidNo(code))
}

func (r *Relay) answerNo(w http.ResponseWriter, status int, code, message string) {
	text, _ := json.Marshal(r.service.format().refusal(code, message))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(text)
}
