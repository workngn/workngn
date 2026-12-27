package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/answers"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func TestRetiredRequestOffersReload(t *testing.T) {
	w := httptest.NewRecorder()
	server{}.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/retired", nil))
	if w.Code != 404 || w.Header().Get("Workbench-Reload") != "1" {
		t.Fatalf("retired request returned %d without a reload hint", w.Code)
	}
}

// Run the same server twice. A separate process lets the test cut power without
// running any of the server's deferred work.
func TestUpdateAtWork(t *testing.T) {
	if address := os.Getenv("WORKNGN_UPDATE_LISTEN"); address != "" {
		serveUpdate(t, address)
		return
	}
	for _, mode := range []string{"shutdown", "kill"} {
		t.Run(mode, func(t *testing.T) { updateAtWork(t, mode == "kill") })
	}
}

type updateMail struct{ release <-chan struct{} }

func (m updateMail) Send(ctx context.Context, to, subject, body string) error {
	fmt.Println("mail waiting")
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.release:
		fmt.Println("mail sent")
		return nil
	}
}

func serveUpdate(t *testing.T, address string) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	pool, err := database.Open(ctx, dbtest.Pooled(os.Getenv("WORKNGN_UPDATE_DB")))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.CheckVersion(ctx, pool); err != nil {
		t.Fatal(err)
	}
	folder, err := files.OpenFolder(os.Getenv("WORKNGN_UPDATE_FILES"))
	if err != nil {
		t.Fatal(err)
	}
	log := events.New(pool)
	LoadOwnState(log, pool)
	people := accounts.New(pool, false)
	defer people.StopMail()
	machines := computers.New(pool, log, people)
	queue := runs.New(pool, log, tickets.Rights{})
	settings := server{
		db: pool, events: log, accounts: people, workspaces: workspaces.New(pool, log), channels: channels.New(pool, log),
		messages: messages.New(pool, log), files: files.New(pool, folder, testSpace), projects: projects.New(pool, log),
		tickets: tickets.New(pool, log, queue), runs: queue, answers: answers.New(pool, log), computers: machines,
		agents: agents.New(pool, log, machines), beat: 25 * time.Second, silence: time.Minute, patience: 5 * time.Second,
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	first := strings.HasSuffix(address, ":0")
	if !first {
		close(release)
	}
	people.SetUpMail(updateMail{release}, "http://"+listener.Addr().String())
	routes := settings.handler()
	// Stop halfway through reading the upload, and after the other writes
	// have reached the database but before the clients get their replies.
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.Header.Get("Update-Checkpoint")
		if name == "" {
			routes.ServeHTTP(w, r)
			return
		}
		if name == "upload" {
			prefix := make([]byte, r.ContentLength/2)
			if _, err := io.ReadFull(r.Body, prefix); err != nil {
				fmt.Println("short upload")
				return
			}
			fmt.Println(name)
			<-release
			r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(prefix), r.Body))
			routes.ServeHTTP(w, r)
			return
		}
		reply := httptest.NewRecorder()
		routes.ServeHTTP(reply, r)
		if reply.Code/100 != 2 {
			fmt.Println(name, reply.Code)
		} else {
			fmt.Println(name)
		}
		<-release
		maps.Copy(w.Header(), reply.Header())
		w.WriteHeader(reply.Code)
		w.Write(reply.Body.Bytes())
	})}
	if first {
		srv.RegisterOnShutdown(func() { close(release) })
	}
	// Closing the control pipe cancels the same context as a termination signal.
	go func() {
		io.Copy(io.Discard, os.Stdin)
		stop()
	}()
	fmt.Println(listener.Addr())
	if err := ServeUntilStopped(ctx, listener, srv, log, 10*time.Second, people.Wait); err != nil {
		t.Fatal(err)
	}
}

type updateProcess struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	lines   chan string
	address string
}

func startUpdate(t *testing.T, db, folder, address string) *updateProcess {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestUpdateAtWork$")
	cmd.Env = append(os.Environ(), "WORKNGN_UPDATE_LISTEN="+address, "WORKNGN_UPDATE_DB="+db, "WORKNGN_UPDATE_FILES="+folder)
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	p := &updateProcess{cmd: cmd, input: input, lines: make(chan string, 32)}
	go func() {
		defer close(p.lines)
		scanner := bufio.NewScanner(output)
		for scanner.Scan() {
			p.lines <- scanner.Text()
		}
	}()
	p.address = p.next(t)
	if !strings.HasPrefix(p.address, "127.0.0.1:") {
		t.Fatal("server did not start", p.address)
	}
	return p
}

func (p *updateProcess) next(t *testing.T) string {
	t.Helper()
	select {
	case line, ok := <-p.lines:
		if ok {
			return line
		}
		t.Fatal("server ended early")
	case <-time.After(15 * time.Second):
		t.Fatal("server did not reach the next checkpoint")
	}
	return ""
}

func (p *updateProcess) stop(t *testing.T, kill bool) int {
	t.Helper()
	if kill {
		if err := p.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
	}
	p.input.Close()
	sent := 0
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				if err := p.cmd.Wait(); (err != nil) != kill {
					t.Fatalf("stop (kill %t): %v", kill, err)
				}
				return sent
			}
			if line == "mail sent" {
				sent++
			} else if line != "PASS" && line != "mail waiting" {
				t.Errorf("unexpected server output: %s", line)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("server did not stop")
		}
	}
}

func updateAtWork(t *testing.T, kill bool) {
	db := dbtest.Ready(t, database.Migrate)
	folder := t.TempDir()
	before := startUpdate(t, db, folder, "127.0.0.1:0")
	pool, err := database.Open(t.Context(), dbtest.Pooled(db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ana := (&browser{t: t, address: "http://" + before.address, pool: pool}).another()
	bo, acme, general := ana.andBoInAcme()
	messages := general + "/messages"
	laptop := bo.connected(acme)
	agent := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	tickets := acme + "/projects/" + project
	work := acme + "/tickets/" + ana.createTicket(tickets, `{"id":"`+newID()+`","title":"Login fails","status":"backlog"}`).Id
	ticket := acme + "/tickets/" + ana.createTicket(tickets, `{"id":"`+newID()+`","title":"Write guide"}`).Id
	bo.expect("PATCH", work, `{"agentId":"`+agent.Id+`"}`, 200, "")
	bo.expect("PATCH", work, `{"status":"todo"`+bo.yes(work)+`}`, 200, "")
	laptop.expect("PUT", runnerFolders, strings.Replace(folderList(approvalOne, project, "app"), `"name"`, `"answers":true,"name"`, 1), 200, "")
	runner := laptop.online(hello)
	claim := fmt.Sprintf(`{"question":{"start":1,"count":1},"claim":%q,"projects":[%q],"places":1}`, messageID(7), project)
	laptop.expect("POST", "/api/v1/runner/claims", claim, 200, `"open":true`)
	run := ana.runs(work)[0].Id
	path := "/api/v1/runner/runs/" + run
	laptop.expect("POST", path+"/confirm", "", 204, "")
	question := fmt.Sprintf(`{"id":%q,"text":"<@agent:%s> Where?","ask":{"agentId":%q,"projectId":%q,"computerId":%q}}`, messageID(1), agent.Id, agent.Id, project, laptop.id)
	bo.expect("POST", messages, question, 201, `"state":"waiting"`)
	pages := make([]*livePage, 50)
	cursors := make([]int64, len(pages))
	for i := range pages {
		pages[i] = ana.watch(acme, "")
		ready := pages[i].next()
		if ready.Kind != api.Ready {
			t.Fatal("page not ready")
		}
		cursors[i] = ready.Number
	}
	const report = `{"lines":[{"number":1,"happenedAt":"2026-12-25T10:00:00Z","kind":"said","text":"Checking","file":"","added":0,"removed":0,"failed":false,"cut":false}]}`
	const edit = `{"description":"Steps","descriptionVersion":1}`
	message := newMessage(2, "Still here")
	pending := map[string]updateRequest{
		"message": {ana, "POST", messages, message, "201 "},
		"ticket":  {bo, "PATCH", ticket, edit, "200 "},
		"upload":  {ana, "POST", acme + "/files", "the whole file", "201 "},
		"report":  {laptop.browser, "POST", path + "/log", report, "204 "},
		"email":   {ana, "POST", "/api/v1/password-resets", askForAna, "202 "},
	}
	started, sent := stopDuringRequests(t, before, kill, pending, pages, runner)
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	after := startUpdate(t, db, folder, before.address)
	ctx, cancel := context.WithDeadline(t.Context(), started.Add(30*time.Second))
	defer cancel()
	returns := reconnectPages(ctx, ana, acme, cursors)
	back := laptop.online(hello)
	if machines := bo.computers(acme); len(machines) != 1 || machines[0].Id != laptop.id || machines[0].Status != api.ComputerStatusOnline {
		t.Fatal("computer did not come back")
	}
	laptop.expect("POST", "/api/v1/runner/work", `{"question":{"start":1,"count":2},"runs":["`+run+`"],"claims":[]}`, 200, `"stop":[]`)
	if kill {
		// Neither request got a reply. The upload had not reached storage,
		// and a new reset request replaces the unsent link.
		ana.upload(acme, "plan.txt", pending["upload"].body)
		ana.expect("POST", "/api/v1/password-resets", askForAna, 202, "")
	}
	// Verify the original commits before replaying the uncertain requests.
	ana.expect("GET", messages, "", 200, "Still here")
	bo.expect("GET", ticket, "", 200, `"descriptionVersion":2`)
	var lines int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM run_log WHERE run_id=$1 AND number=1 AND text='Checking'", run).Scan(&lines); err != nil || lines != 1 {
		t.Fatalf("original report count %d: %v", lines, err)
	}
	ana.expect("POST", messages, message, 201, "Still here")
	laptop.expect("POST", path+"/log", report, 204, "")
	bo.expect("PATCH", ticket, edit, 200, `"descriptionVersion":2`)
	changed := decode[api.Ticket](t, ana.read("GET", ticket, ""))
	if changed.Description == nil || *changed.Description != "Steps" || changed.DescriptionVersion != 2 || changed.Version != 2 {
		t.Error("ticket did not change exactly once")
	}
	var id string
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*),min(id::text) FROM files").Scan(&count, &id); err != nil || count != 1 {
		t.Fatalf("upload count %d: %v", count, err)
	}
	if got := ana.read("GET", acme+"/files/"+id, ""); got != "200 the whole file" {
		t.Fatal("incomplete file")
	}
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM run_log WHERE run_id=$1 AND text='Checking'", run).Scan(&count); err != nil || count != 1 {
		t.Fatalf("report count %d: %v", count, err)
	}
	if runs := ana.runs(work); len(runs) != 1 || runs[0].Id != run || runs[0].State != "working" {
		t.Fatal("run did not continue")
	}
	take := fmt.Sprintf(`{"projects":[%q]}`, project)
	const answers = "/api/v1/runner/answers/"
	taken := decode[api.TakenQuestion](t, laptop.read("POST", answers+"take", take))
	if taken.Answer == nil || len(taken.Answer.Thread) != 1 || taken.Answer.Thread[0].Text != "@Claude Where?" {
		t.Fatal("lost the waiting question")
	}
	for range 2 {
		laptop.expect("POST", answers+taken.Answer.Id+"/end", `{"state":"answered","reason":"","text":"In login.go","cut":false,"branch":"main","commit":"3f2a91c","cost":0.05,"costKnown":true,"seconds":9}`, 204, "")
	}
	laptop.expect("POST", answers+"take", take, 200, "{}")
	if strings.Count(ana.read("GET", messages+"/"+messageID(1)+"/replies", ""), `"text":"In login.go"`) != 1 {
		t.Fatal("expected one answer")
	}

	// A page that still has the old form sends only id and text. Its message
	// also marks the end of the events every returning page must receive.
	ana.expect("POST", messages, newMessage(3, "Back again"), 201, "Back again")
	history := ana.read("GET", messages, "")
	for _, text := range []string{"Still here", "Back again"} {
		if strings.Count(history, `"text":"`+text+`"`) != 1 {
			t.Fatal("wrong message count", text)
		}
	}
	var connected []*websocket.Conn
	for range pages {
		select {
		case result := <-returns:
			if result.err != nil {
				t.Fatal(result.err)
			}
			connected = append(connected, result.conn)
		case <-ctx.Done():
			t.Fatal("return took over 30 seconds")
		}
	}
	for _, conn := range connected {
		conn.CloseNow()
	}
	back.CloseNow()
	if ana.expect("GET", acme+"/retired", "", 404, noAddress).Header.Get("Workbench-Reload") != "1" {
		t.Error("missing reload hint")
	}
	ana.expect("DELETE", "/api/v1/session", "", 204, "")
	ana.expect("GET", "/api/v1/me", "", 401, "not_signed_in")
	afterMail := after.stop(t, false)
	if sent+afterMail != 1 {
		t.Fatalf("%d emails delivered", sent+afterMail)
	}
}

type pageReturn struct {
	conn *websocket.Conn
	err  error
}

func checkReplay(page *livePage, cursor int64) error {
	ready, err := page.read()
	if err != nil {
		return err
	}
	if ready.Kind != api.Ready || ready.Number != cursor || ready.Reload != nil {
		return fmt.Errorf("page lost its place at %d", cursor)
	}
	seen := 0
	for {
		update, err := page.read()
		if err != nil {
			return err
		}
		if update.Kind != api.MessageSent || update.Message == nil {
			continue
		}
		switch update.Message.Id {
		case messageID(2):
			seen++
		case messageID(3):
			if seen != 1 {
				return fmt.Errorf("page got the message %d times", seen)
			}
			return nil
		}
	}
}

type updateRequest struct {
	who                        *browser
	method, path, body, status string
}

func stopDuringRequests(t *testing.T, before *updateProcess, kill bool, pending map[string]updateRequest, pages []*livePage, runner *runnerConn) (time.Time, int) {
	t.Helper()
	done := make(chan error, len(pending))
	for name, r := range pending {
		go func() {
			b := *r.who
			b.header = b.header.Clone()
			b.header.Set("Update-Checkpoint", name)
			if name == "upload" {
				b.header.Set("Workbench-File-Name", "plan.txt")
			}
			got, err := b.try(r.method, r.path, r.body)
			if kill && err != nil || !kill && err == nil && strings.HasPrefix(got, r.status) {
				done <- nil
				return
			}
			done <- fmt.Errorf("%s: unexpected reply, error %v", name, err)
		}()
	}
	waiting := map[string]bool{"mail waiting": true}
	for name := range pending {
		waiting[name] = true
	}
	for len(waiting) > 0 {
		line := before.next(t)
		if !waiting[line] {
			t.Fatalf("unexpected checkpoint %q", line)
		}
		delete(waiting, line)
	}
	// Read the close frames while Shutdown waits for the sockets to leave.
	disconnected := make(chan error, len(pages)+1)
	for _, page := range pages {
		go func() {
			code, _ := page.untilClosed()
			if !kill && code != websocket.StatusGoingAway {
				disconnected <- fmt.Errorf("page close %d", code)
				return
			}
			disconnected <- nil
		}()
	}
	go func() {
		for {
			if _, err := runner.read(); err != nil {
				if !kill && websocket.CloseStatus(err) != websocket.StatusGoingAway {
					disconnected <- err
					return
				}
				disconnected <- nil
				return
			}
		}
	}()
	started := time.Now()
	sent := before.stop(t, kill)
	for range pending {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	for range len(pages) + 1 {
		if err := <-disconnected; err != nil {
			t.Fatal(err)
		}
	}
	return started, sent
}

// All pages ask at once here, which is worse than what the real ones do. live.test.ts shows how those wait.
func reconnectPages(ctx context.Context, ana *browser, acme string, cursors []int64) <-chan pageReturn {
	returns := make(chan pageReturn, len(cursors))
	for _, cursor := range cursors {
		go func() {
			conn, _, err := websocket.Dial(ctx, ana.address+acme+"/live?after="+strconv.FormatInt(cursor, 10), &websocket.DialOptions{HTTPClient: ana.client})
			if err == nil {
				page := &livePage{ana.t, conn}
				context.AfterFunc(ctx, func() { conn.CloseNow() })
				err = checkReplay(page, cursor)
			}
			returns <- pageReturn{conn, err}
		}()
	}
	return returns
}
