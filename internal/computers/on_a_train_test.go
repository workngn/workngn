package computers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/members"
)

// Pretend only the writes and locks used by the train. Count every recorded event.
type trainLog struct {
	pgx.Tx
	mu     sync.Mutex
	seen   time.Time
	events int
	writes int
	fail   bool
	block  func()
}

func (l *trainLog) Save(ctx context.Context, _ string, change func(pgx.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if l.block != nil {
		l.block()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail {
		return errors.New("save failed")
	}
	return change(l)
}

func (l *trainLog) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	l.writes++
	l.seen = time.Now()
	for _, arg := range args {
		if at, ok := arg.(time.Time); ok {
			l.seen = at
		}
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (l *trainLog) QueryRow(context.Context, string, ...any) pgx.Row { return l }

func (l *trainLog) Scan(dest ...any) error {
	switch out := dest[0].(type) {
	case *members.Role:
		*out = members.Owner
	case *bool:
		*out = true
	case *int64:
		l.events++
		*out = int64(l.events)
	default:
		return fmt.Errorf("unexpected result %T", out)
	}
	return nil
}

func trainService(l *trainLog) *Service {
	return &Service{log: l, open: map[string]*Connection{}}
}

func board(t *testing.T, s *Service, id string) *Connection {
	t.Helper()
	c, err := s.GoOnline(t.Context(), Known{ID: id}, laptop)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTrainTakeovers(t *testing.T) {
	l := new(trainLog)
	s := trainService(l)
	c := board(t, s, "Bo")
	for range 3 {
		older := c
		c = board(t, s, "Bo")
		select {
		case <-older.TakenOver():
		default:
			t.Fatal("old connection still active")
		}
		if err := older.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !s.IsOpen("Bo") || l.events != 1 {
			t.Errorf("online = %v, events = %d, want true and 1", s.IsOpen("Bo"), l.events)
		}
	}
}

func TestTrainLateClose(t *testing.T) {
	l := new(trainLog)
	s := trainService(l)
	first := board(t, s, "Bo")
	second := board(t, s, "Bo")
	if err := second.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	writes, events := l.writes, l.events
	for _, c := range []*Connection{first, second} {
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if s.IsOpen("Bo") || l.writes != writes || l.events != events {
			t.Error("late close changed last seen or sent another update")
		}
	}
}

func TestTrainTenBreaks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := new(trainLog)
		s := trainService(l)
		var all []*Connection
		for i := range 10 {
			all = append(all, board(t, s, fmt.Sprint(i)))
		}
		started := make(chan struct{}, len(all))
		release := make(chan struct{})
		l.block = func() {
			started <- struct{}{}
			<-release
		}
		var done sync.WaitGroup
		for _, c := range all {
			done.Go(func() {
				if err := c.Close(t.Context()); err != nil {
					t.Error(err)
				}
			})
		}
		synctest.Wait()
		if len(started) != len(all) {
			t.Errorf("only %d offline saves started", len(started))
		}
		for _, c := range all {
			if s.IsOpen(c.ID) {
				t.Error("still online", c.ID)
			}
		}
		close(release)
		done.Wait()
		if l.events != 20 {
			t.Error(l.events)
		}
	})
}

func TestTrainRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := new(trainLog)
		s := trainService(l)
		old := board(t, s, "Bo")
		l.fail = true
		if old.Close(t.Context()) == nil || s.IsOpen("Bo") {
			t.Fatal("failed save left computer online")
		}
		l.fail = false
		time.Sleep(time.Hour)
		events := l.events
		now := board(t, s, "Bo")
		if l.events != events+1 {
			t.Error("nobody hears that it's back")
		}
		if err := now.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		before := l.writes
		if err := old.Close(t.Context()); err != nil || l.writes != before {
			t.Error("retry changed last seen", err)
		}
	})
}

func TestTrainLidClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := new(trainLog)
		s := trainService(l)
		for _, how := range []string{"goodbye", "socket error", "silence"} {
			c := board(t, s, "Bo")
			if !s.IsOpen("Bo") {
				t.Fatal("not online")
			}
			// Pretend the read loop in serveRunner. Both a goodbye and a
			// socket error end the read immediately. A silent socket times out.
			l.fail = true
			closed := make(chan error, 1)
			go func() {
				if how == "silence" {
					time.Sleep(time.Minute)
				}
				closed <- c.Close(t.Context())
			}()
			if how == "silence" {
				time.Sleep(59 * time.Second)
				if !s.IsOpen("Bo") {
					t.Fatal("offline before the read timed out")
				}
			}
			if <-closed == nil || s.IsOpen("Bo") {
				t.Fatal("still online after", how)
			}
			lost := time.Now()
			time.Sleep(time.Hour)
			l.fail = false
			if err := c.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			if s.IsOpen("Bo") || !l.seen.Equal(lost) {
				t.Errorf("%s: last seen %v, want %v", how, l.seen, lost)
			}
		}
	})
}

// Exercise the persisted answers with the same lookups as the runner's HTTP requests.
func TestOnATrainWithDatabase(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	key, code := w.start(t)
	w.mustClaim(t, w.bo, code)
	if err := <-w.accept(t, key); err != nil {
		t.Fatal(err)
	}
	find := func() Known {
		t.Helper()
		k, err := w.service.Find(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	online := func() *Connection {
		t.Helper()
		c, err := w.service.GoOnline(ctx, find(), laptop)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	check := func(open, disconnected bool) time.Time {
		t.Helper()
		list := w.list(t)
		if len(list) != 1 || list[0].Online != open || list[0].Disconnected != disconnected {
			t.Fatalf("want online=%t disconnected=%t, got %+v", open, disconnected, list)
		}
		return list[0].LastSeenAt
	}
	check(false, false)
	first := online()
	check(true, false)
	second := online()
	check(true, false)
	if err := first.Close(ctx); err != nil {
		t.Fatal(err)
	}
	check(true, false)
	w.exec(t, "UPDATE computers SET last_seen_at=now()-interval '1 hour'")
	if err := second.Close(ctx); err != nil {
		t.Fatal(err)
	}
	seen := check(false, false)
	if time.Since(seen) > time.Minute {
		t.Errorf("last seen after closing: %v", seen)
	}
	third := online()
	w.exec(t, "UPDATE computers SET last_seen_at=now()-interval '1 hour'")
	if err := third.Seen(ctx); err != nil {
		t.Fatal(err)
	}
	seen = check(true, false)
	if time.Since(seen) > time.Minute {
		t.Errorf("last beat: %v", seen)
	}
	// The process disappears without closing the socket.
	w.service = &Service{db: w.pool, log: w.log, open: map[string]*Connection{}}
	if got := check(false, false); !got.Equal(seen) {
		t.Fatalf("restart changed %v to %v", seen, got)
	}
	returning := find()
	if err := w.service.Disconnect(ctx, w.acme, w.bo.ID, returning.ID); err != nil {
		t.Fatal(err)
	}
	check(false, true)
	c, err := w.service.GoOnline(ctx, returning, laptop)
	if !errors.Is(err, ErrDisconnected) {
		t.Fatal("came back after disconnect", err)
	}
	if c != nil {
		if err := c.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	check(false, true)
}
