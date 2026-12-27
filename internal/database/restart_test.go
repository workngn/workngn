package database

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/dbtest"
)

// The connection ends while the database works on a query. A lost connection to somebody else isn't that.
func TestConnectionBreaksDuringAQuery(t *testing.T) {
	pool, err := Open(t.Context(), dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	raw := conn.Conn().PgConn().Conn().(markedConn).Conn.(*net.TCPConn)
	time.AfterFunc(100*time.Millisecond, func() { raw.CloseRead() })
	if _, err := conn.Exec(t.Context(), "SELECT pg_sleep(1)"); !Unavailable(err) || !Broke(err) {
		t.Errorf("during the query: %v", err)
	}
	if _, err := conn.Exec(t.Context(), "SELECT 1"); !Unavailable(err) {
		t.Errorf("afterwards: %v", err)
	}
	for _, other := range []error{io.EOF, io.ErrUnexpectedEOF, &net.OpError{Op: "dial", Net: "tcp", Err: io.EOF}} {
		if Unavailable(other) {
			t.Errorf("%v isn't about the database", other)
		}
	}
}

// An attempt from the time of the outage gives up when the database is there again. The log must not say
// that it's gone.
func TestLateFailureAfterTheReturn(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	o := new(outage)
	open := func() context.Context { return o.TraceConnectStart(t.Context(), pgx.TraceConnectStartData{}) }
	end := func(ctx context.Context, err error) { o.TraceConnectEnd(ctx, pgx.TraceConnectEndData{Err: err}) }
	wait := func() context.Context { return o.TraceAcquireStart(t.Context(), nil, pgxpool.TraceAcquireStartData{}) }
	stop := func(ctx context.Context) {
		o.TraceAcquireEnd(ctx, nil, pgxpool.TraceAcquireEndData{Err: errSilent})
	}
	end(open(), nil)
	time.Sleep(time.Millisecond) // some clocks are coarse
	first, late, inLine := open(), open(), wait()
	end(first, context.DeadlineExceeded)
	time.Sleep(time.Millisecond)
	end(open(), nil)
	end(late, context.DeadlineExceeded)
	stop(inLine)
	if got := log.String(); strings.Count(got, "\n") != 2 || !strings.HasSuffix(got, "msg=\"database available again\"\n") {
		t.Errorf("the log says %s", got)
	}

	// The next outage still counts.
	log.Reset()
	time.Sleep(time.Millisecond)
	stop(wait())
	if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "database unavailable") {
		t.Errorf("after the next outage, the log says %s", got)
	}
}

// Speak only enough Postgres for the pool to open connections and ping them.
func TestPoolAfterRestart(t *testing.T) {
	config, err := pgxpool.ParseConfig("postgres://localhost/test?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 3
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	var silent atomic.Bool
	peers := make(chan net.Conn, 100)
	done := make(chan struct{})
	config.ConnConfig.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		client, peer := net.Pipe()
		peers <- peer
		go func() {
			defer peer.Close()
			db := pgproto3.NewBackend(peer, peer)
			if _, err := db.ReceiveStartupMessage(); err != nil {
				return
			}
			if silent.Load() {
				<-done
				return
			}
			db.Send(&pgproto3.AuthenticationOk{})
			for {
				db.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
				if db.Flush() != nil {
					return
				}
				if _, err := db.Receive(); err != nil {
					return
				}
				if silent.Load() {
					<-done
					return
				}
			}
		}()
		return client, nil
	}
	pool, err := openPool(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	defer close(done)
	var held []*pgxpool.Conn
	for range 3 {
		c, err := pool.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release() // safe after an earlier release, too
		held = append(held, c)
	}
	for _, c := range held {
		c.Release()
		(<-peers).Close()
	}
	for range held {
		if err := pool.Ping(t.Context()); err != nil {
			t.Errorf("first request after restart: %v", err)
		}
	}
	if log.Len() > 0 {
		t.Errorf("nobody noticed anything, but the log says %s", &log)
	}

	// Many more than there are places. The last one in line hears it in time, too.
	silent.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), connectLimit+time.Second)
	defer cancel()
	var line sync.WaitGroup
	for range 30 {
		line.Go(func() {
			if err := pool.Ping(ctx); !Unavailable(err) || ctx.Err() != nil {
				t.Errorf("waited too long: %v", err)
			}
		})
	}
	line.Wait()
	silent.Store(false)
	for len(peers) > 0 {
		(<-peers).Close() // the restart ends what hangs
	}
	if err := pool.Ping(t.Context()); err != nil {
		t.Errorf("first request after the silence: %v", err)
	}
	if got := log.String(); strings.Count(got, "\n") != 2 || !strings.Contains(got, `level=ERROR msg="database unavailable" cause="it doesn't answer"`) || !strings.Contains(got, "available again") {
		t.Errorf("the log says %s", got)
	}
}
