package addresses

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"
)

const dialLimit = 10 * time.Second // to reach a server

// Connection is how our server reaches an address that a person chose. A key may go along.
type Connection struct {
	Encrypted bool
	Local     []netip.AddrPort // as in Allowed
	Sent      *atomic.Bool     // set as soon as a part of the request leaves

	// Last is called when the other server is reached, right before the request goes out. With an error,
	// nothing is sent. It may be nil.
	Last func(ctx context.Context) error

	Resolver *net.Resolver  // finds the address of a name. A test replaces it
	Roots    *x509.CertPool // who may sign certificates. Only a test sets it
}

// Client is for one request.
func (c Connection) Client() *http.Client {
	dialer := &net.Dialer{
		Timeout:  dialLimit,
		Resolver: c.Resolver,
		// Go calls this with the address it is about to connect to, after looking up the name. So
		// it doesn't matter where the name led before.
		Control: func(_, address string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(address)
			if err != nil || !Allowed(target, c.Encrypted, c.Local) {
				return ErrUnsafe
			}
			return nil
		},
	}
	secure := &tls.Dialer{NetDialer: dialer, Config: &tls.Config{RootCAs: c.Roots}}
	return &http.Client{
		Transport: &http.Transport{ // without Proxy, because the check would then see the proxy's address
			DialContext:            silent(dialer.DialContext, c.Sent, c.Last),
			DialTLSContext:         silent(secure.DialContext, c.Sent, c.Last),
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
		},
		// Never follow a redirect. It would take the key along to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type dial func(ctx context.Context, network, address string) (net.Conn, error)

// silent makes connections that hear nothing until we asked something. Go's own code writes what
// comes earlier to the log, and a service could put the key there.
func silent(connect dial, sent *atomic.Bool, last func(context.Context) error) dial {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := connect(ctx, network, address)
		if err != nil {
			return nil, err
		}
		if last != nil {
			if err := last(ctx); err != nil {
				conn.Close()
				return nil, err
			}
		}
		speaking, speak := context.WithCancel(context.Background())
		return &silentConn{conn, speaking, speak, sent}, nil
	}
}

type silentConn struct {
	net.Conn
	speaking context.Context // ends with the first thing we send, or when the connection closes
	speak    context.CancelFunc
	sent     *atomic.Bool
}

func (c *silentConn) Read(into []byte) (int, error) {
	<-c.speaking.Done()
	return c.Conn.Read(into)
}

func (c *silentConn) Write(text []byte) (int, error) {
	c.sent.Store(true)
	c.speak()
	return c.Conn.Write(text)
}

func (c *silentConn) Close() error {
	c.speak()
	return c.Conn.Close()
}
