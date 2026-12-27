package database

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PingLimit is how long we wait for the answer of a connection that is open already.
const PingLimit = 2 * time.Second

var errSilent = errors.New("the database didn't answer")

// Unavailable says that the database couldn't be reached, or that the connection to it broke. A query that
// the database refused is something else.
func Unavailable(err error) bool {
	if _, opening := errors.AsType[*pgconn.ConnectError](err); opening {
		return true
	}
	if problem, ok := errors.AsType[*pgconn.PgError](err); ok {
		// It lost a connection, or it is stopping or starting.
		return strings.HasPrefix(problem.Code, "08") || problem.Code == "57P01" || problem.Code == "57P02" || problem.Code == "57P03"
	}
	return errors.Is(err, errSilent) || Broke(err)
}

// Broke says that the connection ended during a query. So nobody knows whether a change was saved.
func Broke(err error) bool {
	if _, opening := errors.AsType[*pgconn.ConnectError](err); opening {
		return false
	}
	_, broken := errors.AsType[brokenError](err)
	return broken || errors.Is(err, pgconn.ErrConnClosed)
}

// brokenError marks what happened to a connection to the database. Without it, nobody could tell it from
// a lost connection to somebody else, such as a browser or an AI service.
type brokenError struct{ error }

func (e brokenError) Unwrap() error { return e.error }

type markedConn struct{ net.Conn }

func (c markedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	return n, mark(err)
}

func (c markedConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	return n, mark(err)
}

// mark leaves out the end of a time limit, because the library looks for that itself.
func mark(err error) error {
	if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		return err
	}
	return brokenError{err}
}

// outage knows whether the database can be reached. It says so in the log once when that changes, not for
// each request that fails meanwhile.
type outage struct {
	mu      sync.Mutex
	started bool // whether it was ever there. If not, Open says what is wrong
	down    bool
	heard   time.Time // when it answered last
}

// follow makes a pool survive a restart of its database.
func follow(config *pgxpool.Config) {
	o := new(outage)
	config.ConnConfig.Tracer = o
	dial := config.ConnConfig.DialFunc
	config.ConnConfig.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return markedConn{conn}, nil
	}
	// Every connection of the pool can be dead after a restart. So ask before anybody uses one, while it's
	// still safe to take another. That replaces the pool's own check, which has no limit.
	config.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
	config.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		began := time.Now()
		limited, cancel := context.WithTimeout(ctx, PingLimit)
		defer cancel()
		err := conn.Ping(limited)
		switch {
		case err == nil:
			o.answered()
			return true, nil
		case ctx.Err() != nil:
			return false, ctx.Err()
		case limited.Err() != nil:
			o.failed(errSilent, began)
			return false, errSilent
		}
		return false, nil // the pool takes another one
	}
}

// inLine is the time that somebody waits for a connection. Its end counts as a database that doesn't answer.
type inLine struct{ context.Context }

func (c inLine) Err() error {
	err := c.Context.Err()
	if errors.Is(err, context.DeadlineExceeded) {
		return errSilent
	}
	return err
}

type inLineKey struct{}

// beganKey is for the time when somebody started to wait for a connection, or to open one.
type beganKey struct{}

func begin(ctx context.Context) context.Context {
	return context.WithValue(ctx, beganKey{}, time.Now())
}

func began(ctx context.Context) time.Time {
	at, _ := ctx.Value(beganKey{}).(time.Time)
	return at
}

// TraceAcquireStart limits how long anybody waits for a connection. Only a few can be open at once, and a
// dead one keeps its place for a while. Without a limit, the last ones in line would wait for minutes.
func (o *outage) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	ctx = begin(ctx)
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < connectLimit {
		return ctx
	}
	limited, cancel := context.WithTimeout(ctx, connectLimit)
	return context.WithValue(inLine{limited}, inLineKey{}, cancel)
}

func (o *outage) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	if cancel, ok := ctx.Value(inLineKey{}).(context.CancelFunc); ok {
		cancel()
	}
	if errors.Is(data.Err, errSilent) {
		o.failed(data.Err, began(ctx))
	}
}

func (o *outage) answered() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.down {
		slog.Info("database available again")
	}
	o.started, o.down, o.heard = true, false, time.Now()
}

// failed is about an attempt that began at this time. One from an outage can give up only after the database is
// back. If somebody got an answer since it began, it says nothing about now.
func (o *outage) failed(err error, began time.Time) {
	if errors.Is(err, context.Canceled) {
		return // the server is stopping, or nobody waits any more
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.started && !o.down && !o.heard.After(began) {
		o.down = true
		slog.Error("database unavailable", "cause", causeOf(err))
	}
}

// Cause says why the database can't be reached. It has no details, so it may stand in the log.
type Cause string

// causeOf leaves out the details, because they name the address and the user.
func causeOf(err error) Cause {
	if problem, ok := errors.AsType[*pgconn.PgError](err); ok {
		return Cause("it refused the connection with the code " + problem.Code)
	}
	if system, ok := errors.AsType[syscall.Errno](err); ok {
		return Cause(system.Error())
	}
	if errors.Is(err, errSilent) || errors.Is(err, context.DeadlineExceeded) {
		return "it doesn't answer"
	}
	return "the connection broke"
}

func (o *outage) TraceConnectStart(ctx context.Context, _ pgx.TraceConnectStartData) context.Context {
	return begin(ctx)
}

func (o *outage) TraceConnectEnd(ctx context.Context, data pgx.TraceConnectEndData) {
	if data.Err != nil {
		o.failed(data.Err, began(ctx))
	} else {
		o.answered()
	}
}

// Queries aren't followed, but the library asks for these two.
func (o *outage) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}
func (o *outage) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
