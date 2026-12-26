package connected

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"workbench/internal/mcp"

	"workbench/internal/addresses"
	"workbench/internal/secrets"
)

// The protocol is MCP over HTTP, see https://modelcontextprotocol.io/specification. Its version of today has
// no greeting: each request says everything about itself. Older servers want one first, and can give us a
// session. We ask in the new way, and go back to the old one if the tool doesn't know it.
const (
	askLimit    = 30 * time.Second // for everything that one check asks
	failPause   = 2 * time.Second  // how long a failure to reach a tool takes at least
	answerLimit = 2 << 20          // bytes, for all answers of one check
	mostPages   = 20               // of a list of actions
)

// client asks tools. No key leaves the server in another way.
type client struct {
	local     []netip.AddrPort
	limit     time.Duration
	pause     time.Duration
	callLimit time.Duration  // only a test sets it
	resolver  *net.Resolver  // only a test sets it
	roots     *x509.CertPool // only a test sets it
}

// target is a tool with everything needed to ask it.
type target struct {
	address, header string
	key             secrets.Text // empty if it needs none
	hide            secrets.Text // another secret that no answer may show. It isn't sent
}

// talk is what one check says to a tool.
type talk struct {
	client
	to      target
	left    int64 // bytes that we still read
	number  int
	version string
	session string
	sent    atomic.Bool // whether anything of the last question left
	extra   http.Header // for the next question only

	challenge []string       // what the tool said when it refused us
	reached   netip.AddrPort // where its address led
}

func (c client) talkTo(to target) *talk {
	return &talk{client: c, to: to, left: answerLimit, version: mcp.Newest}
}

// local says whether the tool is at an address inside that the administrator allows. Only then may the service that
// signs people in for it be at one too. Otherwise a stranger's tool could send us to another tool in there.
func (t *talk) local() bool { return slices.Contains(t.client.local, t.reached) }

// list asks a tool for its actions. A Problem holds nothing that the tool said. older says that the tool only
// speaks an older version. A call must know that before, because it can't be tried in both.
func (c client) list(ctx context.Context, to target) (all []mcp.RawAction, older bool, problem Problem) {
	return c.talkTo(to).list(ctx)
}

func (t *talk) list(ctx context.Context) (all []mcp.RawAction, older bool, problem Problem) {
	ctx, cancel := context.WithTimeout(ctx, t.limit)
	defer cancel()
	first, status, problem := t.ask(ctx, "tools/list", map[string]any{})
	if problem != Works {
		return nil, older, problem
	}
	if t.wantsGreeting(first, status) {
		older = true
		if problem := t.greet(ctx); problem != Works {
			return nil, older, problem
		}
		defer t.leave()
		if first, status, problem = t.ask(ctx, "tools/list", map[string]any{}); problem != Works {
			return nil, older, problem
		}
	}
	for page := 1; ; page++ {
		if status != http.StatusOK || first.Error != nil || first.Result == nil {
			if first.Error != nil && first.Error.Code == mcp.NoMethod {
				return nil, older, NoActions
			}
			return nil, older, Unclear
		}
		var got struct {
			Type  string           `json:"resultType"`
			Tools *[]mcp.RawAction `json:"tools"`
			Next  string           `json:"nextCursor"`
		}
		if json.Unmarshal(first.Result, &got) != nil || got.Tools == nil || got.Type != "" && got.Type != "complete" {
			return nil, older, Unclear
		}
		all = append(all, *got.Tools...)
		if got.Next == "" {
			break
		}
		if page == mostPages || len(all) > 10*mcp.MostActions {
			return nil, older, TooMuch
		}
		if first, status, problem = t.ask(ctx, "tools/list", map[string]any{"cursor": got.Next}); problem != Works {
			return nil, older, problem
		}
	}
	if len(all) == 0 {
		return nil, older, NoActions
	}
	return all, older, Works
}

// wantsGreeting says whether an answer to our first question comes from a server of the older kind.
func (t *talk) wantsGreeting(got mcp.Message, status int) bool {
	if got.Error == nil {
		return status != http.StatusOK
	}
	switch code := got.Error.Code; {
	case code == mcp.Unsupported:
		var knows struct {
			Supported []string `json:"supported"`
		}
		_ = json.Unmarshal(got.Error.Data, &knows) // without a list, it knows no version that we do
		return slices.ContainsFunc(knows.Supported, func(one string) bool { return slices.Contains(mcp.Older, one) })
	case code == mcp.NoMethod && status == http.StatusNotFound:
		return false
	default:
		return code > -32020 || code < -32099 // the ones between are only in the newest version
	}
}

// greet begins a conversation with an older server.
func (t *talk) greet(ctx context.Context) Problem {
	t.version = "" // the header comes only after both agree on a version
	got, status, problem := t.ask(ctx, "initialize", map[string]any{
		"protocolVersion": mcp.Older[0], "capabilities": map[string]any{}, "clientInfo": mcp.Us(),
	})
	if problem != Works {
		return problem
	}
	var agreed struct {
		Version string `json:"protocolVersion"`
	}
	if status != http.StatusOK || got.Result == nil || json.Unmarshal(got.Result, &agreed) != nil || !slices.Contains(mcp.Older, agreed.Version) {
		return Unclear
	}
	t.version = agreed.Version
	_, _, problem = t.ask(ctx, "notifications/initialized", nil)
	return problem
}

// leave tells an older server that we don't need the session any more. It isn't important, so it's quick.
func (t *talk) leave() {
	if t.session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if reply, err := t.send(ctx, http.MethodDelete, "", nil); err == nil {
		reply.Body.Close()
	}
}

// ask sends one message, and never a second time. A notification has no params and gets no answer. The
// message that comes back is empty if the tool sent something else.
func (t *talk) ask(ctx context.Context, method string, params map[string]any) (got mcp.Message, status int, problem Problem) {
	defer func() {
		switch problem {
		case TooSlow:
			slog.Warn("tool timed out")
		case Unreachable:
			if !errors.Is(ctx.Err(), context.Canceled) {
				slog.Warn("tool unreachable")
			}
		}
	}()
	body := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		t.number++
		if t.version == mcp.Newest {
			params["_meta"] = mcp.Meta()
		}
		body["id"], body["params"] = t.number, params
	}
	text, err := json.Marshal(body)
	if err != nil {
		return mcp.Message{}, 0, Unclear
	}
	pause := time.After(t.pause)
	reply, err := t.send(ctx, http.MethodPost, method, text)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return mcp.Message{}, 0, TooSlow
		}
		// Otherwise the time would tell a name that leads inside from one that doesn't exist.
		select {
		case <-pause:
		case <-ctx.Done():
		}
		return mcp.Message{}, 0, Unreachable
	}
	defer reply.Body.Close()
	switch status := reply.StatusCode; {
	case status == http.StatusUnauthorized:
		t.challenge = reply.Header.Values("WWW-Authenticate")
		return mcp.Message{}, status, KeyRefused
	case status == http.StatusForbidden:
		return mcp.Message{}, status, NotPermitted
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable:
		return mcp.Message{}, status, Busy
	case status >= 500:
		return mcp.Message{}, status, Failing
	case status >= 300 && status < 400: // it would take the key to another address
		return mcp.Message{}, status, Moved
	}
	if session := reply.Header.Get("Mcp-Session-Id"); method == "initialize" && session != "" {
		if len(session) > 1000 || strings.ContainsFunc(session, func(letter rune) bool { return letter <= ' ' || letter > '~' }) {
			return mcp.Message{}, reply.StatusCode, Unclear
		}
		t.session = session
	}
	if params == nil {
		return mcp.Message{}, reply.StatusCode, Works
	}
	got, err = t.read(reply)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return mcp.Message{}, reply.StatusCode, TooSlow
	case err != nil && t.left <= 0:
		return mcp.Message{}, reply.StatusCode, TooMuch
	case err != nil && reply.StatusCode == http.StatusOK:
		return mcp.Message{}, reply.StatusCode, Unclear
	}
	return got, reply.StatusCode, Works
}

func (t *talk) send(ctx context.Context, how, method string, body []byte) (*http.Response, error) {
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(got httptrace.GotConnInfo) {
		if at, err := netip.ParseAddrPort(got.Conn.RemoteAddr().String()); err == nil {
			t.reached = netip.AddrPortFrom(at.Addr().Unmap(), at.Port())
		}
	}})
	request, err := http.NewRequestWithContext(ctx, how, t.to.address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	header := request.Header
	header.Set("User-Agent", "Workngn")
	if body != nil {
		header.Set("Content-Type", "application/json")
		header.Set("Accept", "application/json, text/event-stream")
	}
	if t.version != "" {
		header.Set("Mcp-Protocol-Version", t.version)
	}
	if t.version == mcp.Newest {
		header.Set("Mcp-Method", method)
	}
	if t.session != "" {
		header.Set("Mcp-Session-Id", t.session)
	}
	for name, values := range t.extra {
		header[name] = values
	}
	t.extra = nil
	if key := t.to.key.Reveal(); key != "" {
		if t.to.header == "" {
			header.Set("Authorization", "Bearer "+key)
		} else {
			header.Set(t.to.header, key)
		}
	}
	t.sent.Store(false)
	to := addresses.Connection{
		Encrypted: request.URL.Scheme == "https", Local: t.client.local, Sent: &t.sent, Resolver: t.resolver, Roots: t.roots,
	}
	return to.Client().Do(request)
}

// read finds the answer to our last question. It comes alone, or in a stream with other messages before it.
func (t *talk) read(reply *http.Response) (mcp.Message, error) {
	from := &io.LimitedReader{R: reply.Body, N: t.left}
	defer func() { t.left = from.N }()
	kind, _, _ := mime.ParseMediaType(reply.Header.Get("Content-Type"))
	if kind != "text/event-stream" {
		text, err := io.ReadAll(from)
		if err != nil {
			return mcp.Message{}, err
		}
		return t.ours(text)
	}
	lines, data := bufio.NewReader(from), []byte(nil)
	for {
		line, err := lines.ReadBytes('\n')
		line = bytes.TrimRight(line, "\r\n")
		if value, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			data = append(append(data, bytes.TrimPrefix(value, []byte(" "))...), '\n')
		}
		if len(line) == 0 || err != nil { // the end of one message
			if got, wrong := t.ours(data); wrong == nil {
				return got, nil
			}
			data = nil
		}
		if err != nil {
			return mcp.Message{}, err // also at the end, because our answer never came
		}
	}
}

var errNotOurs = errors.New("this isn't the answer to our question")

func (t *talk) ours(text []byte) (got mcp.Message, err error) {
	if err := json.Unmarshal(text, &got); err != nil {
		return mcp.Message{}, err
	}
	var number int
	if got.Error != nil && (len(got.ID) == 0 || string(got.ID) == "null") {
		return got, nil // it couldn't even read which question it was
	}
	if json.Unmarshal(got.ID, &number) != nil || number != t.number || (got.Result == nil) == (got.Error == nil) || string(got.Result) == "null" {
		return mcp.Message{}, errNotOurs
	}
	return got, nil
}
