package httpapi

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/ai"
	"workbench/internal/aitest"
	"workbench/internal/answers"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/connected"
	"workbench/internal/connectedtest"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/export"
	"workbench/internal/files"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/secrets"
	"workbench/internal/skills"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

const (
	anaDetails  = `{"name":"Ana","email":"ana@example.com","password":"correct horse battery"}`
	anaSignIn   = `{"email":"ana@example.com","password":"correct horse battery"}`
	wrongSignIn = `{"email":"ana@example.com","password":"wrong"}`
)

func TestAccountJourney(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	browser.expect("GET", "/api/v1/me", "", 401, `"no_account_yet"`)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, `"name":"Ana"`)
	browser.expect("GET", "/api/v1/me", "", 200, `"email":"ana@example.com"`)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 403, `"sign_up_closed"`)
	browser.expect("DELETE", "/api/v1/session", "", 204, "")
	browser.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	browser.expect("DELETE", "/api/v1/session", "", 204, "")
	browser.expect("POST", "/api/v1/session", wrongSignIn, 401, `"wrong_credentials"`)
	browser.expect("POST", "/api/v1/session", anaSignIn, 200, `"name":"Ana"`)
	browser.expect("GET", "/api/v1/me", "", 200, `"name":"Ana"`)
}

func TestSettingUpAServer(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	code, err := browser.people.RequireSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	with := func(code string) string {
		return strings.TrimSuffix(anaDetails, "}") + `,"setupCode":"` + code + `"}`
	}
	browser.expect("GET", "/api/v1/me", "", 401, `"setup_code_needed"`)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 403, `"wrong_setup_code"`)
	browser.expect("POST", "/api/v1/accounts", with("nope"), 403, `"wrong_setup_code"`)
	browser.expect("POST", "/api/v1/accounts", with(code), 201, `"name":"Ana"`)
	browser.expect("POST", "/api/v1/accounts", with(code), 403, `"sign_up_closed"`)
}

func TestSessionCookieIsProtected(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	reply := browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	cookies := reply.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("%d cookies", len(cookies))
	}
	c := cookies[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 30*24*60*60 || c.Secure {
		t.Errorf("%+v", c)
	}
	browser.header.Set("X-Forwarded-Proto", "https") // a proxy in front says the visitor uses HTTPS
	if c := browser.expect("POST", "/api/v1/session", anaSignIn, 200, "").Cookies()[0]; !c.Secure {
		t.Error("over HTTPS the cookie must never be sent without it")
	}
}

func TestUsingASessionRenewsTheCookie(t *testing.T) {
	t.Parallel()
	browser, pool := newBrowser(t)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	if n := len(browser.expect("GET", "/api/v1/me", "", 200, "").Cookies()); n != 0 {
		t.Errorf("a fresh session sent %d cookies", n)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE sessions SET last_used_at = now() - interval '2 days'"); err != nil {
		t.Fatal(err)
	}
	if n := len(browser.expect("GET", "/api/v1/me", "", 200, "").Cookies()); n != 1 {
		t.Errorf("a session used again sent %d cookies, want 1", n)
	}
}

func TestOtherWebsitesCannotUseTheSession(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	browser.header.Set("Sec-Fetch-Site", "cross-site") // browsers add this by themselves
	browser.expect("DELETE", "/api/v1/session", "", 403, "")
	browser.header.Del("Sec-Fetch-Site")
	browser.expect("GET", "/api/v1/me", "", 200, "")
}

func TestReadJSONUpToTrailingData(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, tail string
		valid      bool
	}{
		{"second value", " {}", false},
		{"loose text", " extra", false},
		{"white space", " \t\r\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}"+tc.tail))
			w := httptest.NewRecorder()
			if ok := readJSONUpTo(w, r, bodyLimit, &struct{}{}); ok != tc.valid {
				t.Fatalf("readJSONUpTo returned %t, want %t", ok, tc.valid)
			}
			if !tc.valid && (w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_request"`)) {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Body)
			}
		})
	}
}

func TestUnreadableRequests(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	for name, body := range map[string]string{
		"empty":          "",
		"not JSON":       "hello",
		"unknown field":  `{"name":"Ana","email":"ana@example.com","password":"correct horse battery","role":"owner"}`,
		"too large":      `{"name":"` + strings.Repeat("a", 100_000) + `"}`,
		"short password": `{"name":"Ana","email":"ana@example.com","password":"short"}`,
	} {
		t.Run(name, func(t *testing.T) {
			browser.expect("POST", "/api/v1/accounts", body, 400, `"invalid_request"`)
		})
	}
}

func TestTooManyAttemptsSaysHowLongToWait(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	for range 5 {
		browser.expect("POST", "/api/v1/session", wrongSignIn, 401, "")
	}
	reply := browser.expect("POST", "/api/v1/session", wrongSignIn, 429, `"too_many_attempts"`)
	if seconds, err := strconv.Atoi(reply.Header.Get("Retry-After")); err != nil || seconds < 1 || seconds > 30 {
		t.Fatalf("Retry-After %q", reply.Header.Get("Retry-After"))
	}
}

func TestDatabaseProblemsStayPrivate(t *testing.T) {
	browser, pool := newBrowser(t)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	log := captureLog(t)
	pool.Close()
	reply := browser.expect("GET", "/api/v1/me", "", 500, `{"code":"server_error","message":"The server had a problem. Try again."}`)
	browser.expect("POST", "/api/v1/session", wrongSignIn, 500, `{"code":"server_error","message":"The server had a problem. Your change may not be saved. Check it, then try again."}`)
	if reply.Header.Get("Content-Type") != "application/json" || !strings.Contains(log.String(), "request failed") {
		t.Fatalf("log=%q", log)
	}
	if strings.Contains(log.String(), "correct horse") {
		t.Fatal("the log shows a password")
	}
}

// browser keeps cookies between requests, like a real one.
type browser struct {
	t       *testing.T
	client  *http.Client
	address string
	header  http.Header
	pool    *pgxpool.Pool
	log     *events.Log
	people  *accounts.Service
	files   *files.Service
	ai      *ai.Services
	fake    *aitest.Server // plays every AI company, and a compatible service
	tools   *connected.Service
	tool    *connectedtest.Tool // the pretend tool that owners can connect
}

// Closing any httptest server also closes idle connections on the default transport.
func testClient(t *testing.T, jar http.CookieJar) *http.Client {
	client := privateClient(t, jar)
	client.Transport = contractTransport{client.Transport, t}
	return client
}

func privateClient(t *testing.T, jar http.CookieJar) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Jar: jar}
}

func newBrowser(t *testing.T) (*browser, *pgxpool.Pool) {
	t.Helper()
	b := newBrowserWith(t, false)
	return b, b.pool
}

// newBrowserWith starts a server on an empty database. openSignUp lets everyone sign up.
func newBrowserWith(t *testing.T, openSignUp bool) *browser {
	t.Helper()
	return newBrowserWithBeat(t, openSignUp, time.Second)
}

// newBrowserWithBeat also says how often the server looks at each live connection by itself.
func newBrowserWithBeat(t *testing.T, openSignUp bool, beat time.Duration, change ...func(*server)) *browser {
	t.Helper()
	fake := (&aitest.Server{Key: goodAIKey}).Start(t)
	return newBrowserOn(t, dbtest.Ready(t, database.Migrate), fake, secrets.NewKey(), openSignUp, beat, change...)
}

// newBrowserOn starts a server on a database that exists. key opens the AI keys in it.
func newBrowserOn(t *testing.T, address string, fake *aitest.Server, key secrets.Text, openSignUp bool, beat time.Duration, change ...func(*server)) *browser {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log, people := events.New(pool), accounts.New(pool, openSignUp)
	services := fakeServices(pool, log, fake, key)
	tool := (&connectedtest.Tool{Key: toolSecret}).Start(t)
	tools := connected.New(pool, log, secrets.NewBox(key), []netip.AddrPort{tool.Address})
	machines := computers.New(pool, log, people)
	uploads := newFiles(t, pool)
	queue := runs.New(pool, log, tickets.Rights{})
	settings := server{
		db: pool, accounts: people, workspaces: workspaces.New(pool, log),
		channels: channels.New(pool, log), messages: messages.New(pool, log), files: uploads, exports: export.New(pool, uploads), projects: projects.New(pool, log),
		tickets: tickets.New(pool, log, queue), runs: queue, answers: answers.New(pool, log), ai: services, connected: tools, events: log,
		computers: machines, agents: withSecrets(agents.New(pool, log, machines)), skills: skills.New(pool, log),
		version: "test", beat: beat, silence: time.Minute, patience: 5 * time.Second,
	}
	for _, change := range change {
		change(&settings)
	}
	started := httptest.NewServer(settings.handler())
	tools.SetUpSignIn(started.URL)
	t.Cleanup(started.Close)
	t.Cleanup(log.Stop) // runs first, because closing the server waits for open connections
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, client: testClient(t, jar), address: started.URL, header: http.Header{}, pool: pool, log: log, people: people, files: uploads, ai: services, fake: fake, tools: tools, tool: tool}
}

// expect sends a request and checks the status and part of the reply.
func (b *browser) expect(method, path, body string, status int, part string) *http.Response {
	b.t.Helper()
	request, err := http.NewRequestWithContext(b.t.Context(), method, b.address+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	request.Header = b.header.Clone()
	request.Header.Set("Content-Type", "application/json")
	reply, err := b.client.Do(request)
	if err != nil {
		b.t.Fatal(err)
	}
	defer reply.Body.Close()
	got, _ := io.ReadAll(reply.Body)
	if reply.StatusCode != status || !strings.Contains(string(got), part) {
		b.t.Fatalf("%s %s: %d %s, want %d with %s", method, path, reply.StatusCode, got, status, part)
	}
	return reply
}

// Someone else can sign in in another tab. The first tab still shows the person before, so what it sends
// must not count as written by the new one. Its requests say whose page they come from.
// A new server opens on "Create an account". A stranger learns only that nobody has one yet.
func TestAnEmptyServerSaysSo(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	browser.expect("GET", "/api/v1/me", "", 401, `{"code":"no_account_yet","message":"Nobody has an account here yet."}`)
	browser.expect("DELETE", "/api/v1/session", "", 204, "")
	browser.expect("GET", "/api/v1/workspaces", "", 401, `"not_signed_in"`)
	browser.expect("POST", "/api/v1/accounts", `{"name":"Ana","email":"ana@example.com","password":"a few random words"}`, 201, "")
	browser.expect("DELETE", "/api/v1/session", "", 204, "")
	browser.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
}

func TestRequestsFromTheLastPersonsPageAreRefused(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	message := general + "/messages/" + messageID(1)
	ana.expect("POST", general+"/messages", newMessage(1, "mine"), 201, "mine")

	people := ana.members(acme)
	ana.header.Set("Workbench-Account", people["Bo"].Id) // Bo's page, but the browser belongs to Ana now
	for _, try := range [][3]string{
		{"POST", general + "/messages", newMessage(2, "x")},
		{"POST", message + "/replies", newMessage(2, "x")},
		{"PATCH", message, `{"text":"x"}`},
		{"DELETE", message, ""},
		{"PUT", message + "/following", ""},
		{"GET", general + "/messages", ""},
		{"GET", "/api/v1/me", ""},
	} {
		ana.expect(try[0], try[1], try[2], 401, `"not_signed_in"`)
	}
	ana.header.Set("Workbench-Account", people["Ana"].Id)
	ana.expect("GET", general+"/messages", "", 200, `"text":"mine"`)
	ana.expect("DELETE", message, "", 204, "")
}

// Every request that needs someone signed in is refused, whatever it asks for. The list comes from the
// description of the API, so a new request is tried here without anyone adding it.
func TestEveryRequestFromTheLastPersonsPageIsRefused(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	people := ana.members(acme)
	open := map[string]bool{ // these work without signing in
		"GET /api/v1/health": true, "POST /api/v1/accounts": true, "POST /api/v1/session": true, "POST /api/v1/one-time-sign-in": true,
		"POST /api/v1/password-resets": true, "POST /api/v1/password-resets/use": true,
		"POST /api/v1/invitations/look-up":     true,
		"GET /api/v1/tool-sign-in/client.json": true, "GET /api/v1/tool-sign-in/callback": true, // a page, not JSON. It has a test of its own
		// These are for computers, which have a key of their own.
		"POST /api/v1/runner/pairing": true, "GET /api/v1/runner/pairing": true,
		"POST /api/v1/runner/pairing/answer": true, "GET /api/v1/runner/live": true,
		"POST /api/v1/runner/work": true, "POST /api/v1/runner/claims": true,
		"POST /api/v1/runner/runs/{runId}/confirm": true, "POST /api/v1/runner/runs/{runId}/skills/{skillId}": true, "POST /api/v1/runner/runs/{runId}/secrets/{secretName}": true, "POST /api/v1/runner/runs/{runId}/tools/{toolId}": true, "POST /api/v1/runner/runs/{runId}/calls": true, "POST /api/v1/runner/runs/{runId}/allowed-call": true, "POST /api/v1/runner/runs/{runId}/ended-call": true, "POST /api/v1/runner/runs/{runId}/heard": true, "POST /api/v1/runner/runs/{runId}/project": true, "POST /api/v1/runner/runs/{runId}/end": true, "POST /api/v1/runner/runs/{runId}/pause": true, "POST /api/v1/runner/runs/{runId}/log": true, "POST /api/v1/runner/runs/{runId}/workspace-requests": true, "POST /api/v1/runner/runs/{runId}/changes": true,
		"GET /api/v1/runner/projects": true, "GET /api/v1/runner/projects/{prefix}": true, "PUT /api/v1/runner/folders": true, "PUT /api/v1/runner/tools": true, "PUT /api/v1/runner/programs": true,
		"POST /api/v1/runner/copies": true, "POST /api/v1/runner/answers/take": true, "POST /api/v1/runner/answers/{answerId}/end": true,
	}
	description, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fill := strings.NewReplacer(
		"/api/v1/workspaces/{workspaceId}/channels/{channelId}", general, "/api/v1/workspaces/{workspaceId}", acme,
		"{personId}", people["Ana"].Id, "{messageId}", messageID(1), "{invitationId}", "1", "{computerId}", "1", "{agentId}", "1", "{skillId}", "1", "{number}", "1", "{pairingId}", "1", "{projectId}", "1", "{labelId}", "1", "{ticketId}", "1", "{kind}", "blocks", "{otherId}", "1", "{emoji}", thumbsUp)
	path, tried := "", 0
	ana.header.Set("Workbench-Account", people["Bo"].Id) // Bo's page, but the browser belongs to Ana now
	for _, line := range strings.Split(string(description), "\n") {
		if strings.HasPrefix(line, "  /api/") {
			path = strings.TrimSuffix(strings.TrimSpace(line), ":")
		}
		method, isMethod := strings.CutSuffix(strings.TrimPrefix(line, "    "), ":")
		if !isMethod || !slices.Contains([]string{"get", "post", "put", "patch", "delete"}, method) {
			continue
		}
		method = strings.ToUpper(method)
		if open[method+" "+path] {
			continue
		}
		tried++
		ana.expect(method, fill.Replace(path), "", 401, `"not_signed_in"`)
	}
	if tried < 20 {
		t.Fatalf("only %d requests were tried", tried)
	}
	ana.header.Del("Workbench-Account")
	ana.expect("GET", "/api/v1/me", "", 200, "Ana") // and she is still signed in
}

func TestSigningOutOnlyEndsYourOwnSession(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	people := ana.members(acme)
	ana.header.Set("Workbench-Account", people["Ana"].Id)
	ana.expect("DELETE", "/api/v1/session", "", 204, "")
	ana.expect("DELETE", "/api/v1/session", "", 204, "") // nobody is signed in any more, and that's fine
	ana.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
}

// Every open page asks the database when it gets a signal. So a stranger must not be able to cause one.
func TestStrangersDoNotDisturbOpenPages(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	signals, done := ana.log.Subscribe(acme[strings.LastIndex(acme, "/")+1:])
	defer done()
	signalled := func() bool {
		select {
		case <-signals:
			return true
		default:
			return false
		}
	}
	stranger := *ana
	stranger.client = testClient(t, nil)
	stranger.header = http.Header{"Cookie": {"workbench_session=made-up; workbench_session_2=made-up-too"}}
	stranger.expect("DELETE", "/api/v1/session", "", 204, "")
	if signalled() {
		t.Error("signing out with made-up cookies disturbed the open pages")
	}
	stranger.expect("POST", "/api/v1/password-resets/use", `{"code":"made-up","password":"a new long password"}`, 404, `"reset_link_ended"`)
	if signalled() {
		t.Error("a made-up reset link disturbed the open pages")
	}
	ana.expect("DELETE", "/api/v1/session", "", 204, "")
	if !signalled() {
		t.Error("open pages didn't hear that a session ended")
	}
}

// send does the same as expect, but the browser doesn't hear the answer yet. late brings it.
func (b *browser) send(method, path, body string, status int) (late func()) {
	b.t.Helper()
	address, _ := url.Parse(b.address)
	request, err := http.NewRequestWithContext(b.t.Context(), method, b.address+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	for _, cookie := range b.client.Jar.Cookies(address) {
		request.AddCookie(cookie)
	}
	reply, err := testClient(b.t, nil).Do(request)
	if err != nil {
		b.t.Fatal(err)
	}
	reply.Body.Close()
	if reply.StatusCode != status {
		b.t.Fatalf("%s %s: %d, want %d", method, path, reply.StatusCode, status)
	}
	return func() { b.client.Jar.SetCookies(address, reply.Cookies()) }
}

// An answer to the last person's page can arrive after someone else signed in. It changes the cookies of the
// whole browser, so it must not touch the new person's.
func TestLateAnswersLeaveTheNextPersonSignedIn(t *testing.T) {
	t.Parallel()
	const boSignIn = `{"email":"bo@example.com","password":"correct horse battery"}`
	const old = "UPDATE sessions SET last_used_at = now() - interval '2 days'"
	for name, first := range map[string]func(ana *browser) (late func()){
		"signing out": func(ana *browser) func() { return ana.send("DELETE", "/api/v1/session", "", 204) },
		"the daily renewal": func(ana *browser) func() {
			if _, err := ana.pool.Exec(t.Context(), old); err != nil {
				t.Fatal(err)
			}
			late := ana.send("GET", "/api/v1/me", "", 200)
			ana.expect("DELETE", "/api/v1/session", "", 204, "")
			return late
		},
		"the daily renewal, without signing out": func(ana *browser) func() {
			if _, err := ana.pool.Exec(t.Context(), old); err != nil {
				t.Fatal(err)
			}
			return ana.send("GET", "/api/v1/me", "", 200)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ana, _, _, _ := twoInAcme(t)
			late := first(ana)
			ana.expect("POST", "/api/v1/session", boSignIn, 200, "Bo")
			late()
			ana.expect("GET", "/api/v1/me", "", 200, "Bo")
			ana.expect("DELETE", "/api/v1/session", "", 204, "")
			late()
			ana.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
		})
	}
}

// If two people sign in at the same moment, neither request knows of the other. The browser is then one person's.
func TestOneBrowserIsOnePersons(t *testing.T) {
	t.Parallel()
	ana, _, _, _ := twoInAcme(t)
	ana.expect("DELETE", "/api/v1/session", "", 204, "")
	late := ana.send("POST", "/api/v1/session", anaSignIn, 200)
	ana.expect("POST", "/api/v1/session", `{"email":"bo@example.com","password":"correct horse battery"}`, 200, "Bo")
	late()
	for range 3 {
		ana.expect("GET", "/api/v1/me", "", 200, "Bo") // the last one to sign in
	}
	ana.expect("DELETE", "/api/v1/session", "", 204, "")
	ana.expect("GET", "/api/v1/me", "", 401, "") // Ana doesn't come back from behind
}

// A browser that was signed in before cookies had a name of their own stays signed in.
func TestTheOldCookieStillWorks(t *testing.T) {
	t.Parallel()
	ana, _, _, _ := twoInAcme(t)
	address, _ := url.Parse(ana.address)
	code := ana.client.Jar.Cookies(address)[0].Value
	ana.client.Jar, _ = cookiejar.New(nil)
	ana.client.Jar.SetCookies(address, []*http.Cookie{{Name: "workbench_session", Value: code, Path: "/"}})
	ana.expect("GET", "/api/v1/me", "", 200, "Ana")
	ana.expect("DELETE", "/api/v1/session", "", 204, "")
	if left := ana.client.Jar.Cookies(address); len(left) != 0 {
		t.Fatalf("cookies left: %v", left)
	}
}

func TestSigningInEndsTheSessionBefore(t *testing.T) {
	t.Parallel()
	const carla = `{"name":"Carla","email":"carla@example.com","password":"correct horse battery"}`
	sessions := func(b *browser) (names string) {
		t.Helper()
		err := b.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(name, ' ' ORDER BY name), '')
			FROM sessions JOIN users ON users.id = user_id`).Scan(&names)
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	b := newBrowserWithBeat(t, true, time.Hour) // only a signal can close the live connection in time
	b.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	b.expect("POST", "/api/v1/workspaces", `{"name":"Acme"}`, 201, "")
	var acme string
	if err := b.pool.QueryRow(t.Context(), "SELECT id::text FROM workspaces").Scan(&acme); err != nil {
		t.Fatal(err)
	}
	page := b.watch("/api/v1/workspaces/"+acme, "")
	page.next()

	b.expect("POST", "/api/v1/session", wrongSignIn, 401, `"wrong_credentials"`)
	b.expect("POST", "/api/v1/accounts", anaDetails, 409, `"email_taken"`)
	if got := sessions(b); got != "Ana" {
		t.Fatalf("after a refused sign-in: %q, want Ana", got)
	}
	b.expect("POST", "/api/v1/accounts", carla, 201, "Carla")
	if got := sessions(b); got != "Carla" {
		t.Fatalf("after signing up over Ana: %q, want Carla", got)
	}
	if code, _ := page.untilClosed(); code != closeSignedOut {
		t.Fatalf("Ana's live connection ended with %d, want %d", code, closeSignedOut)
	}
	b.expect("POST", "/api/v1/session", anaSignIn, 200, "Ana")
	if got := sessions(b); got != "Ana" {
		t.Fatalf("after signing in over Carla: %q, want Ana", got)
	}

	page = b.watch("/api/v1/workspaces/"+acme, "")
	page.next()
	b.expect("DELETE", "/api/v1/session", "", 204, "")
	if code, _ := page.untilClosed(); code != closeSignedOut {
		t.Fatalf("after signing out, the live connection ended with %d, want %d", code, closeSignedOut)
	}
}
