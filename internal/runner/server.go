package runner

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"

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

func (r *Runner) serverAt(address string, key Key) server {
	return server{address, key, &http.Client{
		Transport: r.transport,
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

// unreachable leaves out the request and its inner names. A certificate is named, because the network is fine then.
func unreachable(err error) error {
	var certificate *tls.CertificateVerificationError
	if errors.As(err, &certificate) {
		return errors.New("this computer doesn't trust the server's certificate. Check the address and this computer's date, or ask the person who runs the server")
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
	text, err := io.ReadAll(io.LimitReader(reply.Body, limit))
	if err != nil {
		return errors.New("can't read the server's answer. Check your network connection and try again")
	}
	if reply.StatusCode == want {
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
	return nil, refused(reply.StatusCode, text)
}

// refused turns an answer that we didn't want into an error.
func refused(status int, text []byte) error {
	if status >= 300 && status < 400 {
		return errors.New("the server sends us to another address. Use the address that your browser shows")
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
