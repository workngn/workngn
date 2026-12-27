package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"workbench/internal/api"
	"workbench/internal/files"
	"workbench/internal/page"
)

// Speed up the clock for heartbeats and connection limits together.
type testProxy struct {
	habit    string
	scale    time.Duration
	starting atomic.Bool
	repeats  atomic.Int32
}

const publicHost = "team.example.com"

// Limit the connection itself, so the limit also holds after an upgrade.
type timedConnection struct {
	net.Conn
	busy, closed atomic.Bool
}

func (p *testProxy) limit(stream net.Conn) *timedConnection {
	c := &timedConnection{Conn: stream}
	if p.habit == "quiet" {
		go c.closeAfterQuiet(time.Second / p.scale)
	} else {
		time.AfterFunc(5*time.Minute/p.scale, func() { stream.Close() })
	}
	return c
}

// closeAfterQuiet counts sixty seconds one by one instead of setting one timer. If the computer stands still for a
// moment, the server can't send either, and that must not count as a quiet minute.
func (c *timedConnection) closeAfterQuiet(second time.Duration) {
	for quiet := 0; quiet < 60 && !c.closed.Load(); quiet++ {
		time.Sleep(second)
		if c.busy.Swap(false) {
			quiet = 0
		}
	}
	c.Conn.Close()
}

func (c *timedConnection) Read(buf []byte) (int, error) {
	n, err := c.Conn.Read(buf)
	if n > 0 {
		c.busy.Store(true)
	}
	return n, err
}

func (c *timedConnection) Write(buf []byte) (int, error) {
	n, err := c.Conn.Write(buf)
	if n > 0 {
		c.busy.Store(true)
	}
	return n, err
}

func (c *timedConnection) Close() error {
	c.closed.Store(true)
	return c.Conn.Close()
}

// onlyUpgrades sends requests that stay open through the limits. The others are over long before a real minute,
// but not always before one of this fast clock.
type onlyUpgrades struct{ limited http.RoundTripper }

func (o onlyUpgrades) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Upgrade") == "" {
		return http.DefaultTransport.RoundTrip(r)
	}
	return o.limited.RoundTrip(r)
}

func (p *testProxy) answer(r *http.Response) error {
	if r.StatusCode == http.StatusSwitchingProtocols {
		return nil
	}
	pack := p.habit == "gzip" && r.Request.Method == "GET" && r.StatusCode == 200
	if p.habit != "buffer answers" && !pack {
		return nil
	}
	defer r.Body.Close()
	var body bytes.Buffer
	if pack {
		out := gzip.NewWriter(&body)
		if _, err := io.Copy(out, r.Body); err != nil {
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		r.Header.Add("Content-Encoding", "gzip")
	} else if _, err := body.ReadFrom(r.Body); err != nil {
		return err
	}
	r.Body = io.NopCloser(&body)
	r.ContentLength = int64(body.Len())
	r.Header.Set("Content-Length", fmt.Sprint(body.Len()))
	return nil
}

// Like a browser, undo each advertised encoding. Go's default transport
// only undoes a single gzip layer.
type unpackProxy struct{ http.RoundTripper }

func (u unpackProxy) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "GET" || r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" {
		return u.RoundTripper.RoundTrip(r)
	}
	r = r.Clone(r.Context())
	r.Header.Set("Accept-Encoding", "gzip")
	res, err := u.RoundTripper.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	layers := res.Header.Values("Content-Encoding")
	if r.URL.Path == "/" && len(layers) != 2 {
		return nil, fmt.Errorf("page was packed %d times", len(layers))
	}
	var reader io.Reader = res.Body
	for _, layer := range layers {
		if layer != "gzip" {
			return nil, fmt.Errorf("unexpected encoding %q", layer)
		}
		in, err := gzip.NewReader(reader)
		if err != nil {
			return nil, err
		}
		defer in.Close()
		reader = in
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	res.Body = io.NopCloser(bytes.NewReader(data))
	res.Header.Del("Content-Encoding")
	res.Header.Del("Content-Length")
	res.ContentLength = int64(len(data))
	return res, nil
}

// Behind a proxy, a person's client also gets answers of the proxy itself. So here only the proxy compares what our server
// says with its API description.
func (b *browser) uncompared() {
	b.client.Transport = b.client.Transport.(contractTransport).RoundTripper
}

func (p *testProxy) handler(t *testing.T, target *url.URL) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = p.answer
	proxy.Transport = http.DefaultTransport
	if p.habit == "quiet" || p.habit == "five minutes" {
		proxy.Transport = onlyUpgrades{&http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			var dialer net.Dialer
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return p.limit(conn), nil
		}}}
	}
	proxy.Transport = contractTransport{proxy.Transport, t}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse := func(status int) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(status)
			io.WriteString(w, "<h1>Proxy</h1>")
		}
		if p.starting.Load() {
			refuse(503)
			return
		}
		if p.habit == "no upgrades" && r.Header.Get("Upgrade") != "" {
			refuse(403)
			return
		}
		if p.habit == "1 MB" && r.ContentLength > 1<<20 {
			io.Copy(io.Discard, r.Body)
			refuse(413)
			return
		}
		r.Host = publicHost
		if p.habit == "add port" {
			r.Host += ":443"
		}
		create := r.Method == "POST" && (strings.HasSuffix(r.URL.Path, "/messages") || strings.HasSuffix(r.URL.Path, "/tickets"))
		change := r.Method == "PATCH" && strings.Contains(r.URL.Path, "/tickets/")
		replay := p.habit == "replay" && (create || change)
		if replay || p.habit == "buffer requests" && r.ContentLength > 0 {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read request", 400)
				return
			}
			if replay && (create || bytes.Contains(body, []byte(`"start"`))) {
				first := r.Clone(r.Context())
				first.Body = io.NopCloser(bytes.NewReader(body))
				first.Header.Set("Accept-Encoding", "identity")
				res, err := proxyFirstAnswer(target, first)
				if err != nil {
					http.Error(w, err.Error(), 502)
					return
				}
				res.Body.Close() // cut the answer after the headers
				if res.StatusCode/100 != 2 {
					http.Error(w, "first request failed", 502)
					return
				}
				p.repeats.Add(1)
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		proxy.ServeHTTP(w, r)
	})
}

func proxyFirstAnswer(target *url.URL, r *http.Request) (*http.Response, error) {
	r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
	r.RequestURI = ""
	return http.DefaultTransport.RoundTrip(r)
}

// Check the two limits without a listener or database. A quiet connection
// expires after one minute, a busy one survives until the hard limit.
func TestProxyLimits(t *testing.T) {
	for _, habit := range []string{"quiet", "five minutes"} {
		t.Run(habit, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				proxy := testProxy{habit: habit, scale: 1}
				server, client := net.Pipe()
				defer server.Close()
				conn := proxy.limit(client)
				defer conn.Close()
				for range 11 {
					time.Sleep(liveBeat)
					go server.Write([]byte{1})
					if _, err := io.ReadFull(conn, make([]byte, 1)); err != nil {
						t.Fatal(err)
					}
				}
				if habit == "quiet" {
					time.Sleep(time.Minute)
				} else {
					time.Sleep(5*time.Minute - 11*liveBeat)
				}
				synctest.Wait()
				if _, err := server.Write([]byte{2}); err == nil {
					t.Fatal("tunnel still open")
				}
			})
		})
	}
}

func TestBehindProxy(t *testing.T) {
	for _, habit := range []string{"quiet", "five minutes", "buffer answers", "buffer requests", "1 MB", "no upgrades", "add port", "drop port", "gzip", "replay", "starting"} {
		t.Run(habit, func(t *testing.T) {
			t.Parallel()
			p := &testProxy{habit: habit, scale: 1500}
			switch habit {
			case "quiet":
				// Its minute has to be long enough for a slow computer to miss no sign of life.
				p.scale = 60
			case "five minutes":
				p.scale = 300
			}
			var apiServer http.Handler
			ana, bo, workspace, channel := twoInAcmeWith(t, liveBeat/p.scale, func(s *server) { apiServer = s.handler() })
			index := "<title>Workngn</title>" + strings.Repeat(" ", 2048)
			site, err := page.Handler(fstest.MapFS{"index.html": {Data: []byte(index)}}, apiServer)
			if err != nil {
				t.Fatal(err)
			}
			address := "https://" + publicHost
			if habit == "drop port" {
				address += ":443" // proxy forwards the bare name
			}
			site, err = page.OnlyAt(address, site)
			if err != nil {
				t.Fatal(err)
			}
			origin := httptest.NewServer(site)
			t.Cleanup(origin.Close)
			target, err := url.Parse(origin.URL)
			if err != nil {
				t.Fatal(err)
			}
			front := httptest.NewServer(p.handler(t, target))
			t.Cleanup(front.Close)
			ana.address, bo.address = front.URL, front.URL
			ana.uncompared()
			bo.uncompared()
			if habit == "gzip" {
				ana.client.Transport = unpackProxy{ana.client.Transport}
				bo.client.Transport = unpackProxy{bo.client.Transport}
			}
			if habit == "starting" {
				p.starting.Store(true)
				ana.expect("GET", "/", "", 503, "<h1>Proxy")
				ana.expect("GET", "/api/v1/health", "", 503, "<h1>Proxy")
				p.starting.Store(false)
			}
			ana.expect("GET", "/", "", 200, index)
			ana.expect("GET", "/api/v1/health", "", 200, `"database":"ok"`)
			p.news(t, ana, bo, workspace, channel)
			p.transfer(t, ana, workspace)
			if !strings.Contains(ana.export(workspace)["channels/general.json"], "Through the proxy") {
				t.Fatal("message missing from export")
			}
			p.work(t, ana, workspace, channel)
			if habit == "replay" && p.repeats.Load() != 3 {
				t.Fatal("didn't repeat all three writes")
			}
		})
	}
}

func (p *testProxy) transfer(t *testing.T, b *browser, workspace string) {
	content := strings.Repeat("0123456789abcdef", files.SizeLimit/16)
	if p.habit == "1 MB" {
		req := httpRequest(t, b, workspace, int64(len(content)), strings.NewReader(content))
		req.Header.Set("Workbench-File-Name", "large.txt")
		res, err := b.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 413 || string(body) != "<h1>Proxy</h1>" {
			t.Fatal("missing proxy refusal", err)
		}
		content = content[:1<<20]
	}
	file := b.upload(workspace, "data.txt", content)
	path := workspace + "/files/" + file.Id
	res, err := b.client.Get(b.address + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	digest := sha256.New()
	n, err := io.Copy(digest, res.Body)
	want := sha256.Sum256([]byte(content))
	if err != nil || res.StatusCode != 200 || n != int64(len(content)) || !bytes.Equal(digest.Sum(nil), want[:]) {
		t.Fatal("download changed")
	}
	b.header.Set("Range", "bytes=12345-12399")
	defer b.header.Del("Range")
	if b.read("GET", path, "") != "206 "+content[12345:12400] {
		t.Fatal("wrong range")
	}
}

// liveConnection.run sends a ping and Alive every liveBeat. Read through
// the proxy for a full hour, asking for changes since the last number after
// each forced close. Send during the first gap to check catch-up too. Five
// minutes are enough for "quiet", which counts anew after each sign of life.
func (p *testProxy) news(t *testing.T, ana, bo *browser, workspace, channel string) {
	bo.header.Set("Origin", "https://"+publicHost)
	path := channel + "/messages"
	send := func() { ana.expect("POST", path, newMessage(1, "Through the proxy"), 201, "") }
	if p.habit == "no upgrades" || p.habit == "add port" {
		// Adding :443 leaves the page reachable but changes Host relative to Origin.
		send()
		// The browser caps its retry delay at ten seconds. Keep refusing for
		// the whole hour, even though ordinary requests still work.
		for start := time.Now(); time.Since(start) < time.Hour/p.scale; time.Sleep(10 * time.Second / p.scale) {
			conn, res, err := bo.dial(workspace, "")
			if err == nil {
				conn.CloseNow()
				t.Fatal("expected a refused upgrade")
			}
			if res == nil || res.StatusCode != 403 {
				t.Fatal("wrong refusal", err)
			}
		}
	} else {
		stream := bo.watch(workspace, "")
		ready := stream.next()
		if ready.Kind != api.Ready {
			t.Fatal(ready.Kind)
		}
		last := ready.Number
		if p.habit != "five minutes" {
			send()
		}
		cuts, beats, seen := 0, 0, 0
		span := time.Hour
		if p.habit == "quiet" {
			span = 5 * time.Minute
		}
		start := time.Now()
		for time.Since(start) < span/p.scale {
			update, err := stream.read()
			if err != nil {
				if p.habit != "five minutes" {
					t.Fatal(err)
				}
				cuts++
				if cuts == 1 {
					send()
				}
				stream = bo.watch(workspace, fmt.Sprint(last))
				next := stream.next()
				if next.Kind != api.Ready || next.Number != last || next.Reload != nil {
					t.Fatal("lost position")
				}
				continue
			}
			switch update.Kind {
			case api.Alive:
				beats++
			case api.MessageSent:
				if describe(update) != "message_sent 1 Through the proxy" || update.Number <= last {
					t.Fatal("wrong news")
				}
				seen++
			}
			last = update.Number
		}
		stream.conn.CloseNow()
		if beats == 0 || seen != 1 || p.habit == "five minutes" && cuts < 2 {
			t.Fatalf("%d signs of life, %d messages, %d cuts", beats, seen, cuts)
		}
	}
	if got := strings.Count(bo.read("GET", path, ""), `"text":"Through the proxy"`); got != 1 {
		t.Fatalf("%d messages", got)
	}
}

func (p *testProxy) work(t *testing.T, b *browser, workspace, channel string) {
	laptop := b.connected(workspace)
	laptop.uncompared()
	agent := b.newAgent(workspace, "Claude", laptop.id)
	project := b.createProject(workspace, "APP", strings.TrimPrefix(channel, workspace+"/channels/"))
	home := workspace + "/projects/" + project
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	ticket := workspace + "/tickets/" + b.createTicket(home, `{"id":"`+newID()+`","title":"Check proxy","status":"backlog"}`).Id
	if list := decode[api.TicketList](t, b.read("GET", home+"/tickets", "")); len(list.Tickets) != 1 {
		t.Fatal("duplicate ticket")
	}
	b.expect("PATCH", ticket, `{"agentId":"`+agent.Id+`"}`, 200, "")
	start := `{"status":"todo"` + b.yes(ticket) + `}`
	var conn *runnerConn
	if p.habit == "no upgrades" {
		open, res, err := laptop.dialRunner()
		if err == nil {
			open.CloseNow()
			t.Fatal("runner upgrade passed")
		}
		if res == nil || res.StatusCode != 403 {
			t.Fatal("wrong runner refusal", err)
		}
	} else {
		conn = laptop.online(hello)
		// serveRunner sends Beat, and the runner answers with its own sign of life.
		for range 3 {
			if conn.next().Kind != api.Beat {
				t.Fatal("runner didn't hear a beat")
			}
			conn.write(`{"kind":"beat"}`)
		}
		if p.habit == "five minutes" {
			for opened := time.Now(); ; {
				if _, err := conn.read(); err != nil {
					break
				}
				if time.Since(opened) > 2*time.Second {
					t.Fatal("runner stayed connected")
				}
			}
			conn = laptop.online(hello)
		}
	}
	laptop.expect("POST", "/api/v1/runner/work", `{"question":{"start":1,"count":1},"runs":[],"claims":[]}`, 200, `"waiting":false`)
	reply := b.read("PATCH", ticket, start)
	if !strings.HasPrefix(reply, "200 ") && !(p.habit == "replay" && strings.HasPrefix(reply, "409 ")) {
		t.Fatalf("start: %.100s", reply)
	}
	runs := b.runs(ticket)
	if len(runs) != 1 {
		t.Fatalf("%d runs", len(runs))
	}
	if conn != nil {
		for start := time.Now(); ; {
			got := conn.next()
			if got.Kind == api.Work {
				break
			}
			if got.Kind != api.Beat || time.Since(start) > time.Second {
				t.Fatal("no work signal")
			}
		}
		conn.CloseNow()
	}
	claim := `{"question":{"start":1,"count":2},"claim":"` + newID() + `","projects":["` + project + `"],"places":1}`
	laptop.expect("POST", "/api/v1/runner/claims", claim, 200, runs[0].Id)
	laptop.expect("POST", "/api/v1/runner/runs/"+runs[0].Id+"/confirm", "", 204, "")
	report := `{"question":{"start":1,"count":3},"runs":["` + runs[0].Id + `"],"claims":[]}`
	laptop.expect("POST", "/api/v1/runner/work", report, 200, `"stop":[]`)
	if list := b.runs(ticket); len(list) != 1 || list[0].State != "working" {
		t.Fatal("run wasn't reported")
	}
}
