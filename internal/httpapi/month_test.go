//go:build darwin || linux

package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/api"
)

type brokenMailbox struct{ attempts atomic.Int32 }

func (m *brokenMailbox) Send(context.Context, string, string, string) error {
	m.attempts.Add(1)
	return errors.New("mail refused")
}

type idleServer struct {
	sockets, files, goroutines int
	total, borrowed            int32
}

// onlyLess says that nothing is more than in before, and that the pool is the same and at rest.
func (s idleServer) onlyLess(before idleServer) bool {
	return s.sockets <= before.sockets && s.files <= before.files && s.goroutines <= before.goroutines &&
		s.total == before.total && s.borrowed == 0
}

func idleCounts(t *testing.T, pool *pgxpool.Pool, limit int) idleServer {
	t.Helper()
	stat := pool.Stat()
	got := idleServer{goroutines: runtime.NumGoroutine(), total: stat.TotalConns(), borrowed: stat.AcquiredConns()}
	for fd := 0; fd < limit; fd++ {
		var info syscall.Stat_t
		err := syscall.Fstat(fd, &info)
		if err == syscall.EBADF {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode&syscall.S_IFMT == syscall.S_IFSOCK {
			got.sockets++
		} else {
			got.files++
		}
	}
	return got
}

// Run alone because the descriptor table and the goroutine count belong to the process.
func TestOneServerForAMonth(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Second)
	defer stop()
	ana, bo, acme, general := twoInAcmeWith(t, time.Minute, func(s *server) {
		s.silence = 150 * time.Millisecond
	})
	LoadOwnState(ana.log, ana.pool)
	ana.client.Timeout = 5 * time.Second
	bo.client.Timeout = 5 * time.Second
	machine := ana.connected(acme)
	machine.client.CloseIdleConnections()
	mailbox := new(brokenMailbox)
	ana.people.SetUpMail(mailbox, ana.address)
	defer ana.people.StopMail()
	defer ana.ai.Stop()
	defer ana.tools.Stop()
	attachment := ana.upload(acme, "large.bin", strings.Repeat("x", 4<<20))
	ana.expect("POST", general+"/messages", messageWith(1, "Please check", attachment.Id), 201, "")
	thread := general + "/messages/" + messageID(1)
	bo.expect("POST", thread+"/replies", newMessage(2, "I'll check"), 201, "")
	ana.turnOnSummaries(acme, ana.connectAI(acme, "openai").Id)
	agreement := ana.agreed(thread)
	tools := acme + "/connected-tools"
	tool := ana.askTool("POST", tools, newTool(ana, "Issues"), "201")
	// Cancel the page's request only once it reaches the silent service.
	arrived := make(chan struct{}, 1)
	silent := func(_ http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		case <-ctx.Done():
			return
		}
		select {
		case <-r.Context().Done():
		case <-ctx.Done():
		}
	}
	ana.fake.Reply, ana.tool.Reply = silent, silent
	abandon := func(path, body string) {
		t.Helper()
		asking, cancel := context.WithCancel(ctx)
		defer cancel()
		req, err := http.NewRequestWithContext(asking, "POST", ana.address+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		result := make(chan error, 1)
		go func() {
			reply, err := ana.client.Do(req)
			if err == nil {
				reply.Body.Close()
			}
			result <- err
		}()
		select {
		case <-arrived:
			cancel()
		case err := <-result:
			t.Fatalf("%s did not reach the silent service: %v", path, err)
		case <-ctx.Done():
			t.Fatal(path, ctx.Err())
		}
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: %v", path, err)
		}
	}

	// Let the pool reach its normal maximum before comparing open sockets.
	func() {
		for range ana.pool.Config().MaxConns {
			conn, err := ana.pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Release()
		}
	}()
	bo.client.CloseIdleConnections()
	ana.client.CloseIdleConnections()
	// Earlier tests leave their files folder open until Go clears it away. That mustn't happen in the middle of the month.
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	// Short checks after each operation locate leaks. Scan the full table on both comparison days.
	const short = 1024
	baseline := idleCounts(t, ana.pool, short)
	var first idleServer
	for day := 1; day <= 31; day++ {
		check := func(where string) {
			t.Helper()
			ana.client.CloseIdleConnections()
			var last idleServer
			var since time.Time // got hasn't changed
			for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
				got := idleCounts(t, ana.pool, short)
				if got == baseline && got.borrowed == 0 {
					return
				}
				if got != last {
					last, since = got, time.Now()
				}
				// Less than before is no leak: something of an earlier test has ended only now. From here on, count without it.
				if got.onlyLess(baseline) && time.Since(since) > 300*time.Millisecond {
					first.sockets -= baseline.sockets - got.sockets
					first.files -= baseline.files - got.files
					first.goroutines -= baseline.goroutines - got.goroutines
					baseline = got
					return
				}
				if time.Since(start) > 2*time.Second || ctx.Err() != nil {
					t.Fatalf("day %d after %s: %+v, want %+v", day, where, got, baseline)
				}
			}
		}
		page := ana.watch(acme, "")
		if page.next().Kind != api.Ready || page.next().Kind != api.OwnState {
			t.Fatal("WatchWorkspace did not send ready and the person's state")
		}
		if day%2 == 0 {
			page.conn.CloseNow()
		} else {
			page.conn.Close(websocket.StatusNormalClosure, "")
		}
		check("WatchWorkspace")
		runner := machine.online(hello)
		if _, err := runner.read(); err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("serveRunner kept a sleeping computer online")
		}
		runner.CloseNow()
		check("serveRunner")
		if ana.computers(acme)[0].Status != api.ComputerStatusOffline {
			t.Fatal("computers.Connection.Close left the computer online")
		}

		// Wait until the upload has reserved its row before breaking the body.
		breakUpload(t, ana, acme)
		check("UploadFile")
		if ana.text("SELECT count(*)::text FROM files WHERE name='unfinished.bin'") != "0" {
			t.Fatal("UploadFile left a reservation")
		}
		reply, err := ana.client.Get(ana.address + acme + "/export")
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.CopyN(io.Discard, reply.Body, 1<<20)
		reply.Body.Close()
		if err != nil || reply.StatusCode != 200 {
			t.Fatalf("ExportWorkspace: %s %v", reply.Status, err)
		}
		check("ExportWorkspace")

		ana.exec("UPDATE sign_in_attempts SET last_attempt=now()-interval '1 day'")
		if err := ana.people.CleanUp(ctx); err != nil {
			t.Fatal(err)
		}
		ana.expect("POST", "/api/v1/password-resets", askForAna, 202, "")
		if err := ana.people.Wait(ctx); err != nil || mailbox.attempts.Load() != int32(day) {
			t.Fatalf("newestReset day %d: %v, %d deliveries", day, err, mailbox.attempts.Load())
		}
		check("accounts.newestReset")
		abandon(thread+"/summary", agreement)
		check("ai.Services.send")
		abandon(tools+"/"+tool.Id+"/check", "")
		check("connected.Service.Check")
		if day == 1 || day == 31 {
			got := idleCounts(t, ana.pool, int(min(limit.Cur, 1<<20)))
			if day == 1 {
				first = got
			} else if got != first {
				t.Fatalf("after 31 days: %+v, first day: %+v", got, first)
			}
		}
	}
	// A list in memory shows in none of these numbers. Nobody is connected any more, so nobody may still wait for changes.
	ana.log.Stop()
	ending, done := context.WithTimeout(ctx, 2*time.Second)
	defer done()
	if err := ana.log.Wait(ending); err != nil {
		t.Fatalf("after 31 days somebody still waits for changes. Is a done of events.Subscribe or SubscribeState missing? %v", err)
	}
}

func breakUpload(t *testing.T, ana *browser, acme string) {
	t.Helper()
	reader, writer := io.Pipe()
	defer writer.Close()
	request := httpRequest(t, ana, acme, 8192, reader)
	request.Body = reader // let the transport close the pipe if the request fails early
	request.Header.Set("Workbench-File-Name", "unfinished.bin")
	sent := make(chan error, 1)
	go func() {
		reply, err := ana.client.Do(request)
		if err == nil {
			reply.Body.Close()
		}
		sent <- err
	}()
	if _, err := io.WriteString(writer, strings.Repeat("x", 4096)); err != nil {
		t.Fatal(err)
	}
	ana.waitUntil("SELECT EXISTS (SELECT FROM files WHERE name='unfinished.bin')")
	writer.Close()
	if err := <-sent; err == nil {
		t.Fatal("UploadFile accepted a short body")
	}
}
