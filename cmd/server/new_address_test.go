package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/accounts"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/mailtest"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func TestChangeAddressLater(t *testing.T) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const old = "http://192.168.1.20:8080"
	const now = "https://chat.example.com"
	settings := map[string]string{"DATABASE_URL": dbtest.Ready(t, database.Migrate), "PUBLIC_URL": old, "OPEN_SIGN_UP": "true", "FILES_FOLDER": t.TempDir()}
	first, stop := startServer(t, settings)
	db, err := database.Open(ctx, settings["DATABASE_URL"])
	check(err)
	defer db.Close()
	id := func() string {
		var value string
		check(db.QueryRow(ctx, "SELECT uuidv7()::text").Scan(&value))
		return value
	}
	people := accounts.New(db, true)
	defer people.StopMail()
	password := rand.Text()
	user, session, err := people.SignUp(ctx, "Ana", "ana@example.com", password)
	check(err)
	log := events.New(db)
	spaces := workspaces.New(db, log)
	space, err := spaces.Create(ctx, user.ID, "Acme")
	check(err)
	w, u := space.ID, user.ID
	_, code, err := spaces.Invite(ctx, space, u, "Welcome")
	check(err)
	invitation := old + "/join#" + code
	room, err := channels.New(db, log).CreatePrivate(ctx, w, u, "plans")
	check(err)
	chat := messages.New(db, log)
	target, err := chat.Send(ctx, w, room.ID, u, id(), "Read the plan")
	check(err)
	link := old + "/w/" + w + "/c/" + room.ID + "?message=" + target.ID
	folder, err := files.OpenFolder(settings["FILES_FOLDER"])
	check(err)
	upload, err := files.New(db, folder, 1<<20).Upload(ctx, w, u, "plan.txt", 4, strings.NewReader("plan"))
	check(err)
	_, err = chat.Send(ctx, w, room.ID, u, id(), link, upload.ID)
	check(err)
	project, err := projects.New(db, log).Create(ctx, w, u, id(), "Application", "APP", room.ID)
	check(err)
	board := tickets.New(db, log, runs.New(db, log, tickets.Rights{}))
	ticket, err := board.Create(ctx, w, u, project.ID, id(), "Review", link, tickets.Todo)
	check(err)
	machines := computers.New(db, log, people)
	key := rand.Text()
	hash := computers.HashKey(key)
	pairing, err := machines.Start(ctx, hash, computers.Details{Name: "Laptop", System: "macOS", Version: "dev"}, "127.0.0.1")
	check(err)
	_, err = machines.Claim(ctx, session, w, u, pairing)
	check(err)
	_, err = machines.Accept(ctx, hash)
	check(err)
	online := func(address string, client *http.Client) {
		t.Helper()
		limit, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		conn, _, err := websocket.Dial(limit, address+"/api/v1/runner/live", &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"Authorization": {"Bearer " + key}}})
		check(err)
		defer conn.CloseNow()
		check(conn.Write(limit, websocket.MessageText, []byte(`{"kind":"hello","protocol":1,"computer":{"name":"Laptop","system":"macOS","version":"dev"}}`)))
		_, message, err := conn.Read(limit)
		check(err)
		if !strings.Contains(string(message), `"welcome"`) {
			t.Fatal("runner did not come online")
		}
	}
	online(first, visitor)
	if stop() != 0 {
		t.Fatal("old server did not stop")
	}

	smtp := (&mailtest.Server{}).Start(t)
	settings["PUBLIC_URL"], settings["PREVIOUS_PUBLIC_URL"] = now, old
	settings["MAIL_SERVER"], settings["MAIL_FROM"] = smtp.Address, "team@example.com"
	settings["TRUSTED_PROXIES"] = "127.0.0.1"
	second, stop := startServer(t, settings)
	defer func() {
		if stop() != 0 {
			t.Error("new server did not stop")
		}
	}()
	req, err := http.NewRequestWithContext(ctx, "GET", second+"/join", nil)
	check(err)
	req.Host = "192.168.1.20:8080"
	reply, err := visitor.Do(req)
	check(err)
	body, err := io.ReadAll(reply.Body)
	reply.Body.Close()
	check(err)
	if reply.StatusCode != 421 || !strings.Contains(string(body), now) {
		t.Error("old address did not explain the move")
	}
	backend, err := url.Parse(second)
	check(err)
	forward := httputil.NewSingleHostReverseProxy(backend)
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		r.Host = "chat.example.com"
		r.Header.Set("X-Forwarded-Proto", "https")
		forward.ServeHTTP(out, r)
	}))
	defer proxy.Close()
	client := proxy.Client()
	online(proxy.URL, client)
	var cookies []*http.Cookie
	ask := func(path string, data any, status int, want string) {
		t.Helper()
		method := "GET"
		var content io.Reader
		if data != nil {
			method = "POST"
			b, err := json.Marshal(data)
			check(err)
			content = strings.NewReader(string(b))
		}
		req, err := http.NewRequestWithContext(ctx, method, proxy.URL+"/api/v1"+path, content)
		check(err)
		if data != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		if len(cookies) > 0 {
			req.Header.Set("Workbench-Account", u)
		}
		res, err := client.Do(req)
		check(err)
		defer res.Body.Close()
		text, err := io.ReadAll(res.Body)
		check(err)
		if res.StatusCode != status || !strings.Contains(string(text), want) {
			t.Fatalf("%s: unexpected response (status %d)", path, res.StatusCode)
		}
		if path == "/session" {
			cookies = res.Cookies()
			if len(cookies) == 0 || !cookies[0].Secure {
				t.Fatal("missing secure session")
			}
		}
	}
	_, fragment, _ := strings.Cut(invitation, "#")
	ask("/invitations/look-up", map[string]string{"code": fragment}, 200, "Acme")
	ask("/session", map[string]string{"email": "ana@example.com", "password": password}, 200, u)
	base := "/workspaces/" + w
	ask(base+"/channels/"+room.ID+"/messages", nil, 200, link)
	ask(base+"/tickets/"+ticket.ID, nil, 200, link)
	ask(base+"/files/"+upload.ID, nil, 200, "plan")
	ask(base+"/linked", map[string][]string{"messages": {target.ID}, "tickets": {}}, 200, target.ID)
	ask("/password-resets", map[string]string{"email": "ana@example.com"}, 202, "")
	select {
	case mail := <-smtp.Mails():
		if !strings.Contains(mail.Text, now+"/reset-password#") || strings.Contains(mail.Text, old) {
			t.Error("wrong reset address")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no password email")
	}
}
