package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/aitest"
	"workbench/internal/api"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/runs"
	"workbench/internal/secrets"
)

func TestDatabaseRestartAtWork(t *testing.T) {
	// The longer one is longer than every limit, as a minute would be.
	for _, duration := range []time.Duration{time.Second, 12 * time.Second} {
		for _, mode := range []string{"cut", "hold"} {
			t.Run(mode+"/"+duration.String(), func(t *testing.T) { restartAtWork(t, mode, duration) })
		}
	}
}

func restartAtWork(t *testing.T, mode string, duration time.Duration) {
	address, err := url.Parse(dbtest.Ready(t, database.Migrate))
	if err != nil {
		t.Fatal("invalid test database address")
	}
	target := address.Host
	if address.Port() == "" {
		target = address.Hostname() + ":5432"
	}
	wire := newRelay(t, target)
	address.Host = strings.TrimPrefix(wire.address, "http://")
	var queue *runs.Service
	fake := (&aitest.Server{Key: goodAIKey}).Start(t)
	ana := newBrowserOn(t, address.String(), fake, secrets.NewKey(), false, 25*time.Second, func(s *server) {
		queue = s.runs
		LoadOwnState(s.events, s.db.(*pgxpool.Pool))
	})
	bo, acme, general := ana.andBoInAcme()
	messages := general + "/messages"
	laptop, other := bo.connected(acme), ana.connected(acme)
	agent := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := func(title string) string {
		return acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"`+title+`","status":"backlog"}`).Id
	}
	work, move := ticket("Login fails"), ticket("Write guide")
	bo.expect("PATCH", work, `{"agentId":"`+agent.Id+`"}`, 200, "")
	bo.expect("PATCH", work, `{"status":"todo"`+bo.yes(work)+`}`, 200, "")
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	runners := []*runnerConn{laptop.online(hello), other.online(hello)}
	claim := fmt.Sprintf(`{"question":{"start":1,"count":1},"claim":%q,"projects":[%q],"places":1}`, messageID(7), project)
	laptop.expect("POST", "/api/v1/runner/claims", claim, 200, `"open":true`)
	run := ana.runs(work)[0].Id
	path := "/api/v1/runner/runs/" + run
	laptop.expect("POST", path+"/confirm", "", 204, "")

	const health = "/api/v1/health"
	ana.expect("GET", health, "", 200, `"database":"ok"`)
	pages := []*livePage{ana.watch(acme, ""), ana.watch(acme, "")}
	var cursor int64
	for i, p := range pages {
		ready := p.next()
		if ready.Kind != api.Ready || i > 0 && ready.Number != cursor {
			t.Fatal("pages disagree before the outage")
		}
		cursor = ready.Number
	}
	// Discard the reply after the server saved the message. Both pages
	// still have the cursor from before the send.
	lost := newMessage(2, "Meet at the station")
	request, err := http.NewRequestWithContext(t.Context(), "POST", ana.address+messages, strings.NewReader(lost))
	if err != nil {
		t.Fatal(err)
	}
	reply, err := ana.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	reply.Body.Close()
	if reply.StatusCode != 201 {
		t.Fatal("message was never saved")
	}
	// Drain the sockets without advancing either page's saved cursor.
	for _, p := range pages {
		for {
			news := p.next()
			if news.Kind == api.MessageSent {
				break
			}
		}
	}
	// Let the follow-up reads finish before holding the next checkout.
	for until := time.Now().Add(time.Second); ana.pool.Stat().AcquiredConns() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("connections still busy before restart")
		}
	}
	log := &window{t: t}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	defer slog.SetDefault(before)

	if mode == "hold" {
		wire.freeze()
	} else {
		wire.leadTo("")
		wire.cut()
	}
	start := time.Now()
	// End held connections when Postgres restarts. Let the requests already
	// waiting for them finish before accepting fresh connections.
	released := make(chan struct{})
	timer := time.AfterFunc(duration, func() {
		if mode == "hold" {
			wire.leadTo("")
			wire.cut()
			wire.unfreeze()
		}
		close(released)
	})
	defer func() {
		if timer.Stop() && mode == "hold" {
			wire.unfreeze()
		}
	}()
	ana.log.CheckAll()
	const report = `{"lines":[{"number":1,"happenedAt":"2026-12-25T10:00:00Z","kind":"said","text":"Checking","file":"","added":0,"removed":0,"failed":false,"cut":false}]}`
	const ask = `{"question":{"start":1,"count":1},"runs":[],"claims":[]}`
	const change = `{"status":"todo"}`
	upload := *ana
	upload.header = ana.header.Clone()
	upload.header.Set("Workbench-File-Name", "plan.txt")
	requests := []updateRequest{
		{ana, "POST", messages, newMessage(1, "Still here"), "201 "},
		{bo, "PATCH", move, change, "200 "},
		{&upload, "POST", acme + "/files", "whole file", "201 "},
		{laptop.browser, "POST", path + "/log", report, "204 "},
		{other.browser, "POST", "/api/v1/runner/work", ask, "200 "},
	}
	var group sync.WaitGroup
	for _, req := range requests {
		client := *req.who.client
		client.Timeout = 15 * time.Second
		if req.who == laptop.browser || req.who == other.browser {
			client.Timeout = 10 * time.Second
		}
		req.who.client = &client
	}
	for _, req := range requests {
		group.Go(func() {
			got, err := req.who.try(req.method, req.path, req.body)
			if err != nil || strings.TrimSpace(got) != `503 {"code":"server_error","message":"`+databaseNotice+`"}` {
				t.Errorf("%s: expected a private retry notice, got status %.3s, error %v", req.path, got, err)
			}
		})
	}
	for _, runner := range runners {
		group.Go(func() {
			// The server asks for 5 seconds, then tries to save for 5 more that the computer is offline.
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			for {
				_, _, err := runner.Read(ctx)
				if err == nil {
					continue
				}
				if websocket.CloseStatus(err) != websocket.StatusInternalError || !strings.Contains(err.Error(), databaseNotice) {
					t.Errorf("runner missed the retry notice: %v", err)
				}
				return
			}
		})
	}
	for _, p := range pages {
		group.Go(func() {
			for {
				_, err := p.read()
				if err == nil {
					continue
				}
				if websocket.CloseStatus(err) != websocket.StatusTryAgainLater || !strings.Contains(err.Error(), databaseNotice) {
					t.Errorf("page did not get the retry notice: %v", err)
				}
				break
			}
		})
	}
	group.Go(func() {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		if err := ana.log.CleanUp(ctx); err == nil || ctx.Err() != nil {
			t.Error("hourly cleanup did not report the outage promptly")
		}
	})
	got, err := ana.try("GET", health, "")
	if err != nil || !strings.HasPrefix(got, "503 ") || !strings.Contains(got, `"database":"unavailable"`) || time.Since(start) > pingLimit+500*time.Millisecond {
		t.Error("health did not report the outage on time")
	}
	group.Wait()
	<-released
	wire.leadTo(target)
	ana.expect("GET", health, "", 200, `"database":"ok"`)
	if err := queue.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := ana.log.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	laptop.online(hello)
	other.online(hello)
	for _, req := range requests {
		got := req.who.read(req.method, req.path, req.body)
		if !strings.HasPrefix(got, req.status) {
			t.Fatalf("%s failed on first try: %.3s", req.path, got)
		}
		if req.who == &upload {
			file := decode[api.File](t, got)
			if ana.read("GET", acme+"/files/"+file.Id, "") != "200 whole file" {
				t.Error("incomplete upload")
			}
		}
	}
	ana.expect("POST", messages, lost, 201, "")
	for i := range pages {
		pages[i] = ana.watch(acme, fmt.Sprint(cursor))
		page := pages[i]
		ready := page.next()
		if ready.Kind != api.Ready || ready.Number != cursor || ready.Reload != nil {
			t.Fatal("page lost its place")
		}
	}
	ana.expect("POST", messages, newMessage(3, "Back"), 201, "")
	for _, page := range pages {
		last := cursor
		sawMove := false
		for _, want := range []int{2, 1, 3} {
			for {
				news := page.next()
				if news.Kind == api.OwnState {
					continue
				}
				if news.Number <= last {
					t.Fatal("duplicate or out-of-order change")
				}
				last = news.Number
				if news.Kind == api.TicketsChanged && want == 3 {
					sawMove = true
				}
				if news.Kind == api.MessageSent {
					if news.Message == nil || news.Message.Id != messageID(want) {
						t.Fatal("missing or repeated message")
					}
					break
				}
			}
		}
		if !sawMove {
			t.Error("page missed the ticket change")
		}
	}
	if got := ana.read("GET", messages, ""); strings.Count(got, "Meet at the station") != 1 {
		t.Error("lost or duplicated the saved message")
	}
	bo.expect("GET", move, "", 200, `"status":"todo"`)
	if list := ana.runs(work); len(list) != 1 || list[0].Id != run || list[0].State != "working" {
		t.Error("run was interrupted")
	}
	var lines, files int
	if err := ana.pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM run_log WHERE run_id=$1 AND text='Checking'), (SELECT count(*) FROM files)", run).Scan(&lines, &files); err != nil || lines != 1 || files != 1 {
		t.Errorf("lines %d, files %d, error %v", lines, files, err)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	// Two more things are true then, and may stand there: that a request waited and then got its answer, and that
	// a computer has no connection for a moment.
	all := regexp.MustCompile(`(?m)^.*msg="(slow request|computer offline)".*\n`).ReplaceAllString(log.text.String(), "")
	if strings.Count(all, "database unavailable") != 1 || strings.Count(all, "database available again") != 1 || strings.Count(all, "\n") != 2 {
		t.Errorf("expected only outage and recovery, got:\n%s", all)
	}
}
