package runner

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"

	"github.com/coder/websocket"

	"workbench/internal/api"
	"workbench/internal/visible"
)

// refusal is a clear no from the server. Any other error means that we don't know what happened.
type refusal struct {
	code api.ProblemCode
	text string
}

func (r refusal) Error() string { return r.text }

func refusedWith(err error, code api.ProblemCode) bool {
	var r refusal
	return errors.As(err, &r) && r.code == code
}

// server sends this computer's requests.
type server struct {
	address string
	key     Key
	client  *http.Client
}

// The usual rules for proxies and the system's certificates count, for requests and the live connection alike.
// A proxy that refuses would otherwise reach us only as a text of its own.
var runnerTransport = func() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, reply *http.Response) error {
		switch reply.StatusCode {
		case http.StatusOK:
			return nil
		case http.StatusProxyAuthRequired:
			return proxyLogin
		default:
			return networkAdvice("the proxy refused the connection. Ask your network administrator to allow this server")
		}
	}
	return tr
}()

func (r *Runner) serverAt(address string, key Key) server {
	transport := r.transport
	if transport == nil {
		transport = runnerTransport
	}
	return server{address, key, &http.Client{
		Transport: transport,
		Timeout:   r.limit, // for everything, also a slow answer
		// Following a redirect could hand the key to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (s server) start(ctx context.Context, computer api.NewPairing) (code api.NewCode, err error) {
	err = s.ask(ctx, "POST", "/api/v1/runner/pairing", computer, http.StatusCreated, &code)
	if err == nil && (code.Code == "" || code.SecondsLeft <= 0) {
		err = errNotWorkbench
	}
	return code, err
}

// person returns nil until someone has entered the code.
func (s server) person(ctx context.Context) (*api.PairingPerson, error) {
	var question api.PairingQuestion
	err := s.ask(ctx, "GET", "/api/v1/runner/pairing", nil, http.StatusOK, &question)
	return question.Asked, err
}

func (s server) yes(ctx context.Context) (connected api.ConnectedComputer, err error) {
	err = s.ask(ctx, "POST", "/api/v1/runner/pairing/answer", api.PairingAnswer{Connect: true}, http.StatusOK, &connected)
	return connected, err
}

func (s server) no(ctx context.Context) error {
	return s.ask(ctx, "POST", "/api/v1/runner/pairing/answer", api.PairingAnswer{Connect: false}, http.StatusNoContent, nil)
}

const answerLimit = 1 << 20 // bytes. A long thread for an agent needs up to about a third of it

var errUnreachable = errors.New("can't reach the server. Check the address and your network connection")

// networkAdvice is one of our own sentences about what is in the way. The errors of the system and the answers
// of a proxy are never shown, because an address there can hold the proxy's password. The app shows up to 200
// characters.
type networkAdvice string

func (a networkAdvice) Error() string { return string(a) }

const (
	proxyLogin networkAdvice = "the proxy requires a name and password. Check the proxy settings with your network administrator"
	proxyGone  networkAdvice = "can't reach the proxy that this computer is set to use. Check HTTPS_PROXY and HTTP_PROXY, your network and your VPN"
	untrusted  networkAdvice = "this computer doesn't trust the server's certificate. Check the address and this computer's date. In a company, ask its network administrator whether this computer needs the company's certificate"
	signIn     networkAdvice = "this web page doesn't look like a Workngn reply. Open a browser to sign in to the network or check the server address"
	slowReply  networkAdvice = "the server took too long to answer. Check your network or VPN and try again"
)

// unreachable leaves out the request and its inner names.
func unreachable(err error) error {
	var certificate *tls.CertificateVerificationError
	var advice networkAdvice
	var dns *net.DNSError
	var failure net.Error
	var step *net.OpError
	switch {
	case errors.As(err, &advice):
		return advice
	case errors.As(err, &certificate):
		return untrusted
	case errors.As(err, &step) && step.Op == "proxyconnect":
		return proxyGone
	case errors.As(err, &dns) && dns.IsNotFound:
		return networkAdvice("this computer can't find the server name. Check the address and whether you need a VPN")
	case errors.As(err, &failure) && failure.Timeout():
		return slowReply
	}
	return errUnreachable
}

var errNotWorkbench = errors.New("this doesn't look like a Workngn server. Check the address")

// ask sends one request. It fails unless the server answers with the status that we want.
func (s server) ask(ctx context.Context, method, path string, body any, want int, into any) error {
	return s.askUpTo(ctx, answerLimit, method, path, body, want, into)
}

// askUpTo is ask for an answer that can be longer than usual.
func (s server) askUpTo(ctx context.Context, limit int64, method, path string, body any, want int, into any) error {
	var content bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&content).Encode(body); err != nil {
			return err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, s.address+path, &content)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+s.key.reveal())
	request.Header.Set("Content-Type", "application/json")
	reply, err := s.client.Do(request)
	if err != nil {
		return unreachable(err)
	}
	defer reply.Body.Close()
	if reply.StatusCode == http.StatusProxyAuthRequired {
		return proxyLogin
	}
	text, err := io.ReadAll(io.LimitReader(reply.Body, limit))
	if err != nil {
		if unreachable(err) == slowReply {
			return slowReply
		}
		return errors.New("can't read the server's answer. Check your network connection and try again")
	}
	if reply.StatusCode == want {
		if webPage(text) {
			return signIn
		}
		if into != nil && json.Unmarshal(text, into) != nil {
			return errNotWorkbench
		}
		return nil
	}
	return refused(reply.StatusCode, text)
}

// connect opens the connection that keeps this computer online.
func (s server) connect(ctx context.Context) (*websocket.Conn, error) {
	conn, reply, err := websocket.Dial(ctx, s.address+"/api/v1/runner/live", &websocket.DialOptions{
		HTTPClient: s.client,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + s.key.reveal()}},
	})
	if err == nil {
		return conn, nil
	}
	if reply == nil || reply.Body == nil {
		return nil, unreachable(err)
	}
	text, _ := io.ReadAll(io.LimitReader(reply.Body, answerLimit)) // half of it can't be read below
	reason := refused(reply.StatusCode, text)
	if (reason == errNotWorkbench || reason == signIn) && (reply.StatusCode == http.StatusForbidden || reply.StatusCode == http.StatusUpgradeRequired) {
		return nil, networkAdvice("the network blocked the live connection. Ask your network administrator to allow WebSocket connections to this server")
	}
	return nil, reason
}

// webPage says if an answer is a page for people, such as the one where a hotel's network asks them to sign in.
func webPage(text []byte) bool {
	return http.DetectContentType(bytes.TrimSpace(text)) == "text/html; charset=utf-8"
}

var errMoved = networkAdvice("check the new address with the server owner. If it changed, stop the runner with Ctrl+C and disconnect the computer in Workngn, then run " + ProgramName() + " disconnect and " + ProgramName() + " connect <new address>")

// refused turns an answer that we didn't want into an error.
func refused(status int, text []byte) error {
	if status == http.StatusProxyAuthRequired {
		return proxyLogin
	}
	if status == http.StatusMisdirectedRequest {
		return errMoved
	}
	if status >= 300 && status < 400 {
		return networkAdvice("the server sends us to another address. Open a browser to sign in to the network or check the server address")
	}
	if webPage(text) {
		return signIn
	}
	var problem api.Problem
	if json.Unmarshal(text, &problem) != nil || !problem.Code.Valid() {
		return errNotWorkbench
	}
	if problem.Code == api.ServerError {
		return errors.New("the server has a problem. Try again later")
	}
	return refusal{problem.Code, visible.Text(problem.Message)}
}
