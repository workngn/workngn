package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/multitracer"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/ai"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/workspaces"
)

// A returning member opens #general by address. Ready asks the page to refresh
// lists, including any still loading. Messages only need the channel list.
func mondayStart(owner bool, ask func(string) error) error {
	for _, path := range []string{"/me", "/workspaces"} {
		if err := ask(path); err != nil {
			return err
		}
	}
	ready := make(chan struct{})
	var group sync.WaitGroup
	var once sync.Once
	var first error
	run := func(f func() error) {
		group.Go(func() {
			if err := f(); err != nil {
				once.Do(func() { first = err })
			}
		})
	}
	lists := []string{"/channels", "/direct-messages", "/ai/summaries", "/ai/drafts", "/projects", "/members"}
	if owner {
		lists = append(lists, "/ai/notice")
	}
	for _, path := range lists {
		run(func() error {
			if err := ask(path); err != nil {
				return err
			}
			if path == "/channels" {
				run(func() error {
					select {
					case <-ready:
						return ask("/messages")
					default:
					}
					if err := ask("/messages"); err != nil {
						return err
					}
					<-ready
					return ask("/messages")
				})
			}
			<-ready
			return ask(path)
		})
	}
	run(func() error {
		defer close(ready)
		return ask("/live")
	})
	run(func() error { <-ready; return ask("/workspaces") })
	group.Wait()
	return first
}

type mondayPage struct {
	id, cookie, base, general string
	queries                   atomic.Int64
	conn                      *websocket.Conn
	number                    int64
}

func (p *mondayPage) request(ctx context.Context, path, body string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	address := p.base + path
	if path == "/me" || path == "/workspaces" {
		root, _, _ := strings.Cut(p.base, "/workspaces/")
		address = root + path
	}
	if path == "/messages" {
		address = p.base + "/channels/" + p.general + path
	}
	method, status := "GET", 200
	if body != "" {
		method, status = "POST", 201
	}
	req, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", p.cookie)
	if path != "/me" {
		req.Header.Set(accountHeader, p.id)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != status {
		return fmt.Errorf("%s %s: %d", method, path, res.StatusCode)
	}
	var data json.RawMessage
	if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
		return err
	}
	if path == "/channels" && !strings.Contains(string(data), p.general) {
		return fmt.Errorf("missing #general")
	}
	return nil
}

type mondayUpdate struct {
	api.LiveUpdate
	State *api.PersonState `json:"state"`
}

func (p *mondayPage) read(ctx context.Context) (mondayUpdate, error) {
	var update mondayUpdate
	_, data, err := p.conn.Read(ctx)
	if err == nil {
		err = json.Unmarshal(data, &update)
	}
	return update, err
}

func (p *mondayPage) connect(ctx context.Context, again bool) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	url := p.base + "/live?account=" + p.id
	if again {
		url += fmt.Sprintf("&after=%d", p.number)
	}
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {p.cookie}}})
	if err != nil {
		return err
	}
	p.conn = conn
	ready, err := p.read(ctx)
	if err != nil {
		return err
	}
	reload := ready.Reload != nil && *ready.Reload
	if ready.Kind != api.Ready || reload == again || again && ready.Number != p.number {
		return fmt.Errorf("wrong ready at %d", ready.Number)
	}
	p.number = ready.Number
	return nil
}

// The sender gets the message too, but no new unread mark or inbox item.
func (p *mondayPage) receive(ctx context.Context, message int, sender, reconnect bool) error {
	wantText := message != 0
	wantState := !sender || message == 0 || reconnect
	for wantText || wantState {
		u, err := p.read(ctx)
		if err != nil {
			return err
		}
		switch u.Kind {
		case api.MessageSent:
			if !wantText || u.Number != p.number+1 || u.Message == nil || u.Message.Id != messageID(message) || u.Message.Text != "Good morning <@channel>" {
				return fmt.Errorf("wrong message at %d", u.Number)
			}
			p.number = u.Number
			wantText = false
		case api.OwnState:
			state := u.State
			if state == nil || u.Number != p.number {
				return fmt.Errorf("wrong state at %d", u.Number)
			}
			if message == 0 || sender {
				if state.Inbox.Open != 0 || len(state.Unread) != 0 {
					return fmt.Errorf("unexpected unread message")
				}
			} else {
				if state.Inbox.Open != message || len(state.Unread) != 1 {
					return fmt.Errorf("got %d inbox items and %d unread places", state.Inbox.Open, len(state.Unread))
				}
				place := state.Unread[0]
				newest := p.number
				if wantText {
					newest++
				}
				if place.ChannelId != p.general || place.Newest != newest || place.Mention == nil || *place.Mention != newest {
					return fmt.Errorf("missing mention %d", newest)
				}
			}
			wantState = false
		default:
			return fmt.Errorf("unexpected %s", u.Kind)
		}
	}
	return nil
}

// Every request has its own counter, including each long-lived socket.
// Keep the production pool's acquisition deadlines and connection checks.
type mondayQueries struct{}

func (mondayQueries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if n, ok := ctx.Value(mondayQueries{}).(*atomic.Int64); ok && !strings.HasPrefix(q.SQL, "begin") && q.SQL != "commit" {
		n.Add(1)
	}
	return ctx
}
func (mondayQueries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func mondayServer(t *testing.T, db *pgxpool.Pool, pages []mondayPage) (*events.Log, *httptest.Server) {
	log := events.New(db)
	LoadOwnState(log, db)
	s := server{
		db: db, events: log, beat: time.Minute,
		accounts: accounts.New(db, false), workspaces: workspaces.New(db, log),
		channels: channels.New(db, log), messages: messages.New(db, log),
		projects: projects.New(db, log), agents: agents.New(db, log, nil),
		ai: ai.New(db, log, ai.Settings{}),
	}
	t.Cleanup(s.accounts.StopMail)
	t.Cleanup(s.ai.Stop)
	live := map[string]*atomic.Int64{}
	for i := range pages {
		live[pages[i].id] = &pages[i].queries
	}
	handler := s.handler()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		n := new(atomic.Int64)
		if strings.HasSuffix(path, "/live") {
			n = live[r.URL.Query().Get("account")]
			n.Store(0)
		}
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), mondayQueries{}, n)))
		if strings.HasSuffix(path, "/live") {
			return
		}
		want := int64(3) // session, workspace access, one list
		switch {
		case path == "/api/v1/me" || path == "/api/v1/workspaces":
			want = 2
		case strings.HasSuffix(path, "/ai/notice"):
			want = 6
		case r.Method == "POST":
			want = 15
		case strings.HasSuffix(path, "/messages"):
			want = 4
		}
		if got := n.Load(); got > want {
			t.Errorf("%s %s: %d queries, want at most %d", r.Method, path, got, want)
		}
	}))
	t.Cleanup(host.Close)
	t.Cleanup(log.Stop)
	return log, host
}

func TestMondayAtNine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	original, err := database.Open(ctx, dbtest.Pooled(dbtest.Ready(t, database.Migrate)))
	check(err)
	cfg := original.Config()
	original.Close()
	cfg.ConnConfig.Tracer = multitracer.New(cfg.ConnConfig.Tracer, mondayQueries{})
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	check(err)
	t.Cleanup(db.Close)
	if cfg.MaxConns != 5 {
		t.Fatalf("wanted five connections, got %d", cfg.MaxConns)
	}

	// Start with existing sessions. Signing in is a separate, rate-limited operation.
	pages := make([]mondayPage, 60)
	ids := make([]string, len(pages))
	for i := range pages {
		name := fmt.Sprintf("member%02d", i)
		code := rand.Text()
		hash := sha256.Sum256([]byte(code))
		check(db.QueryRow(ctx, `
			WITH person AS (
				INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id
			)
			INSERT INTO sessions (code_hash, user_id) SELECT $2, id FROM person RETURNING user_id::text`, name, hash[:]).Scan(&ids[i]))
		pages[i].id = ids[i]
		pages[i].cookie = cookieName(code) + "=" + code
	}
	log, host := mondayServer(t, db, pages)
	space, err := workspaces.New(db, log).Create(ctx, ids[0], "Company")
	check(err)
	var general string
	check(db.QueryRow(ctx, "SELECT id::text FROM channels WHERE workspace_id=$1 AND name='general'", space.ID).Scan(&general))
	_, err = db.Exec(ctx, `
		WITH joined AS (
			INSERT INTO members (workspace_id, user_id, role) SELECT $1, unnest($2::uuid[]), 'member' RETURNING user_id
		)
		INSERT INTO channel_members (workspace_id, channel_id, user_id) SELECT $1, $3, user_id FROM joined`, space.ID, ids[1:], general)
	check(err)
	setAddress := func() {
		for i := range pages {
			pages[i].base = host.URL + "/api/v1/workspaces/" + space.ID
			pages[i].general = general
		}
	}
	setAddress()
	defer func() {
		for i := range pages {
			if c := pages[i].conn; c != nil {
				c.CloseNow()
			}
		}
	}()
	all := func(action func(int, *mondayPage) error) {
		t.Helper()
		var group sync.WaitGroup
		for i := range pages {
			group.Go(func() {
				p := &pages[i]
				if err := action(i, p); err != nil {
					t.Errorf("page %d: %v", i, err)
				}
			})
		}
		group.Wait()
		if t.Failed() {
			t.FailNow()
		}
	}
	all(func(i int, p *mondayPage) error {
		if err := mondayStart(i == 0, func(path string) error {
			if path == "/live" {
				return p.connect(ctx, false)
			}
			return p.request(ctx, path, "")
		}); err != nil {
			return err
		}
		if err := p.receive(ctx, 0, false, false); err != nil {
			return err
		}
		// Session and membership, last number, empty catch-up with access, own state with access.
		if n := p.queries.Load(); n > 12 {
			return fmt.Errorf("live startup: %d queries, want at most 12", n)
		}
		return nil
	})
	if n := db.Stat().AcquiredConns(); n != 0 {
		t.Fatalf("idle pages hold %d connections", n)
	}
	// The same query budgets apply with many channels and all sixty pages online.
	_, err = db.Exec(ctx, `INSERT INTO channels (workspace_id, name)
		SELECT $1, 'room-' || i FROM generate_series(1, 50) i`, space.ID)
	check(err)
	check(pages[0].request(ctx, "/channels", ""))

	// Let one recipient's first read expire. The retry must use real unread and inbox data.
	states := events.New(db)
	defer states.Stop()
	LoadOwnState(states, db)
	var expired atomic.Bool
	log.LoadStateWith(func(ctx context.Context, w, id string) (any, error) {
		if id == ids[1] && expired.CompareAndSwap(false, true) {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		states.LoadPlaces() <- struct{}{}
		return states.State(ctx, w, id)
	})
	send := func(n int) { check(pages[0].request(ctx, "/messages", newMessage(n, "Good morning <@channel>"))) }
	send(1)
	all(func(i int, p *mondayPage) error { return p.receive(ctx, 1, i == 0, false) })
	if !expired.Load() {
		t.Fatal("never exercised the retry")
	}

	stop := func() {
		log.Stop()
		all(func(i int, p *mondayPage) error {
			for {
				u, err := p.read(ctx)
				if websocket.CloseStatus(err) == websocket.StatusGoingAway {
					return nil
				}
				// Both an unread mark and a mention may signal the same state.
				if err != nil || u.Kind != api.OwnState {
					return fmt.Errorf("expected server stop, got %s (%v)", u.Kind, err)
				}
			}
		})
		check(log.Wait(ctx))
		host.Close()
	}
	stop()
	log, host = mondayServer(t, db, pages)
	setAddress()
	send(2) // saved while everyone is away
	all(func(i int, p *mondayPage) error {
		// Sample the full 1001 retry window of live.ts deterministically.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second + 2*time.Second*time.Duration(i)/60):
		}
		if err := p.connect(ctx, true); err != nil {
			return err
		}
		return p.receive(ctx, 2, i == 0, true)
	})
	stop()
	for i := range pages {
		if n := pages[i].queries.Load(); n > 19 {
			t.Errorf("page %d: replay used %d queries, want at most 19", i, n)
		}
	}
}
