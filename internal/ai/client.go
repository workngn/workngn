package ai

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"workbench/internal/addresses"
)

const (
	askLimit  = 2 * time.Minute // for one request, from the first byte to the last
	failPause = 2 * time.Second // how long a failure to reach one takes at least

	// In bytes. Reading an answer takes many times its size in memory.
	listLimit  = 2 << 20 // some lists of models are long
	replyLimit = 256 << 10
	errorLimit = 64 << 10
)

// client sends requests to AI services. No text and no key leaves the server in another way.
type client struct {
	local    []netip.AddrPort
	limit    time.Duration
	pause    time.Duration
	resolver *net.Resolver  // finds the address of a name. A test replaces it
	roots    *x509.CertPool // who may sign certificates. Only a test sets it

	// last is called when a service is reached, right before the question goes out. Reaching it can
	// take 10 seconds. With an error, nothing is sent, and the Problem is withheld.
	last func(ctx context.Context) error
}

// withheld means that our own last look stopped a question. It's never stored or shown.
const withheld Problem = "withheld"

type withheldError struct{ error }

// send makes one request and returns the body of the answer. Anything but a good one also becomes a
// Problem, which holds nothing that the service said. Then the body is only for counting what it
// cost, and must not be shown or logged. It never tries again, because each try may cost money.
// free says that this one can't have cost anything: nothing was sent, or it was clearly refused.
func (c client) send(ctx context.Context, method, address string, header http.Header, body []byte, most int64) (answer []byte, problem Problem, free bool) {
	var content io.Reader
	if body != nil {
		content = bytes.NewReader(body)
		header.Set("Content-Type", "application/json")
	}
	ctx, cancel := context.WithTimeout(ctx, c.limit)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, address, content)
	if err != nil {
		return nil, Unclear, true
	}
	request.Header = header
	pause := time.After(c.pause)
	var sent atomic.Bool
	reply, err := c.connection(request.URL.Scheme == "https", &sent).Do(request)
	if err != nil {
		if errors.As(err, new(withheldError)) {
			return nil, withheld, true
		}
		problem := problemFromError(err)
		if problem == Unreachable {
			// Otherwise the time would tell a name that leads inside from one that doesn't exist.
			select {
			case <-pause:
			case <-ctx.Done():
			}
		}
		return nil, problem, !sent.Load()
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		most = errorLimit
	}
	answer, err = io.ReadAll(io.LimitReader(reply.Body, most)) // cut off, it isn't JSON any more
	if err != nil {
		if problem = problemFromError(err); problem == Unreachable { // it was reached, and had begun to answer
			problem = BrokenOff
		}
		return nil, problem, false
	}
	if reply.StatusCode != http.StatusOK {
		return answer, problemFromStatus(reply.StatusCode, answer), refused(reply.StatusCode, answer)
	}
	return answer, Works, false
}

// refused returns whether an answer clearly says that no model has worked for us. With any other
// status, or with anything in the answer that we don't expect in a refusal, one may have, and then
// the company can charge for it.
func refused(status int, answer []byte) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusNotFound,
		http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity, http.StatusTooManyRequests, 529: // Anthropic: overloaded
	default:
		return false
	}
	if len(answer) >= errorLimit { // too long to read to the end
		return false
	}
	answer = bytes.TrimSpace(answer)
	if len(answer) == 0 {
		return true
	}
	if start := bytes.ToLower(answer[:min(len(answer), 20)]); bytes.HasPrefix(start, []byte("<!doctype html")) || bytes.HasPrefix(start, []byte("<html")) {
		return !slices.ContainsFunc(answerParts, func(part string) bool { return bytes.Contains(answer, []byte(`"`+part+`"`)) })
	}
	var refusal map[string]any
	if json.Unmarshal(answer, &refusal) != nil || refusal == nil { // a list, a stream, or cut off
		return false
	}
	says := len(refusal) == 0
	for _, name := range []string{"error", "errors", "message", "detail"} {
		says = says || hasWords(refusal[name])
	}
	return says && !hasAnswer(refusal)
}

// hasWords returns whether a text, a list or an object has something in it. An answer from a model
// can come with an error that is false or empty.
func hasWords(value any) bool {
	switch value := value.(type) {
	case string:
		return strings.TrimSpace(value) != ""
	case []any:
		return len(value) > 0
	case map[string]any:
		return len(value) > 0
	}
	return false
}

// answerParts are the names of what a company sends when a model has worked.
var answerParts = []string{"usage", "usageMetadata", "choices", "content", "steps", "output", "candidates"}

// hasAnswer looks for them at any depth, and for every name that speaks of usage or tokens.
func hasAnswer(value any) bool {
	switch value := value.(type) {
	case []any:
		return slices.ContainsFunc(value, hasAnswer)
	case map[string]any:
		for name, inner := range value {
			known := slices.ContainsFunc(answerParts, func(part string) bool { return strings.EqualFold(part, name) })
			name = strings.ToLower(name)
			if known || strings.Contains(name, "usage") || strings.Contains(name, "token") || hasAnswer(inner) {
				return true
			}
		}
	}
	return false
}

// connection returns a client for one request. It sets sent as soon as part of it leaves.
func (c client) connection(encrypted bool, sent *atomic.Bool) *http.Client {
	to := addresses.Connection{Encrypted: encrypted, Local: c.local, Resolver: c.resolver, Roots: c.roots, Sent: sent}
	if c.last != nil {
		to.Last = func(ctx context.Context) error {
			if err := c.last(ctx); err != nil {
				return withheldError{err}
			}
			return nil
		}
	}
	return to.Client()
}

// problemFromError gives a name that leads inside our network the same problem as a missing one.
func problemFromError(err error) Problem {
	if errors.Is(err, context.DeadlineExceeded) {
		return TooSlow
	}
	return Unreachable
}
