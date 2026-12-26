package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync"
	"testing"
)

// Run the servers over pipes so the test needs no listening ports.
type pipeListener struct {
	conns chan net.Conn
	once  sync.Once
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func (l *pipeListener) Accept() (net.Conn, error) {
	conn, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return conn, nil
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.conns) })
	return nil
}

func pipeServer(handler http.Handler) *httptest.Server {
	s := &httptest.Server{Listener: &pipeListener{conns: make(chan net.Conn)}, Config: &http.Server{Handler: handler}}
	s.Start()
	return s
}

func TestOtherServersLeaveBrowserConnectionsOpen(t *testing.T) {
	t.Parallel()
	page := pipeServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer page.Close()
	client := (&browser{t: t}).another().client
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport == http.DefaultTransport {
		t.Fatal("browser needs its own transport")
	}
	transport.Proxy = nil
	transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		here, there := net.Pipe()
		page.Listener.(*pipeListener).conns <- there
		return here, nil
	}

	// Close another server just before the transport looks for an idle connection.
	for i := range 5 {
		trace := &httptrace.ClientTrace{
			GetConn: func(string) { pipeServer(nil).Close() },
			GotConn: func(info httptrace.GotConnInfo) {
				if i > 0 && !info.Reused {
					t.Error("closing another server lost the browser connection")
				}
			},
		}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(t.Context(), trace), "GET", page.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		reply, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		if reply.StatusCode != http.StatusNoContent {
			t.Fatal(reply.Status)
		}
	}
}

func TestBrowsersHavePrivateTransports(t *testing.T) {
	t.Parallel()
	first := (&browser{t: t}).another().client.Transport
	second := (&browser{t: t}).another().client.Transport
	if first == nil || first == http.DefaultTransport || first == second {
		t.Fatal("independent browsers share HTTP connections")
	}
}
