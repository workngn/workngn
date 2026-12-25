package ai

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/aitest"
	"workbench/internal/secrets"
)

const key = "sk-recognizable-0123456789"

// toFake returns a client that may reach the fake service, and the service as each company.
func toFake(fake *aitest.Server) (client, map[Company]connected) {
	ask := client{local: []netip.AddrPort{fake.Address}, limit: 5 * time.Second}
	services := map[Company]connected{}
	for company, path := range map[Company]string{Anthropic: "", OpenAI: "/v1", Google: "", Compatible: "/v1"} {
		services[company] = connected{company, fake.URL() + path, secrets.NewText(key)}
	}
	return ask, services
}

// try asks a model the tiny question.
func try(t *testing.T, ask client, service connected, model string) Problem {
	t.Helper()
	address, body, err := service.question(model, "", testQuestion, testLength)
	if err != nil {
		t.Fatal(err)
	}
	problem, _ := ask.test(t.Context(), service, address, body)
	return problem
}

func TestEachCompanyIsAskedInItsOwnFormat(t *testing.T) {
	t.Parallel()
	for company, want := range map[Company]struct{ list, ask, header, value, body string }{
		Anthropic: {"/v1/models?limit=1000", "/v1/messages", "X-Api-Key", key,
			`{"model":"small","max_tokens":1000,"messages":[{"role":"user","content":"Reply with the word OK."}]}`},
		OpenAI: {"/v1/models", "/v1/chat/completions", "Authorization", "Bearer " + key,
			`{"model":"small","max_completion_tokens":1000,"store":false,"messages":[{"role":"user","content":"Reply with the word OK."}]}`},
		Google: {"/v1beta/models?pageSize=1000", "/v1/interactions", "X-Goog-Api-Key", key,
			`{"model":"small","input":"Reply with the word OK.","store":false,"generation_config":{"max_output_tokens":1000}}`},
		Compatible: {"/v1/models", "/v1/chat/completions", "Authorization", "Bearer " + key,
			`{"model":"small","max_tokens":1000,"messages":[{"role":"user","content":"Reply with the word OK."}]}`},
	} {
		t.Run(string(company), func(t *testing.T) {
			fake := (&aitest.Server{Key: key, Models: []string{"small", "big", "small", "<b>any text</b>", "with-" + key}}).Start(t)
			ask, services := toFake(fake)
			models, problem := ask.models(t.Context(), services[company])
			if problem != Works || !reflect.DeepEqual(models, []string{"big", "small"}) {
				t.Fatalf("%v %q", models, problem)
			}
			if problem := try(t, ask, services[company], "small"); problem != Works {
				t.Fatal(problem)
			}
			if problem := try(t, ask, services[company], "gone"); problem != NoModel {
				t.Errorf("a model that doesn't exist: %q", problem)
			}
			seen := fake.Requests()
			if seen[0].Method+seen[0].Path != "GET"+want.list || seen[1].Method+seen[1].Path != "POST"+want.ask {
				t.Errorf("%s %s, %s %s", seen[0].Method, seen[0].Path, seen[1].Method, seen[1].Path)
			}
			for _, request := range seen {
				if request.Header.Get(want.header) != want.value || strings.Contains(request.Path+request.Body, key) {
					t.Errorf("%+v", request)
				}
			}
			var got, wanted any
			json.Unmarshal([]byte(seen[1].Body), &got)
			json.Unmarshal([]byte(want.body), &wanted)
			if !reflect.DeepEqual(got, wanted) {
				t.Errorf("body %s", seen[1].Body)
			}

			service := services[company]
			service.key = secrets.NewText("wrong-key-123")
			if _, problem := ask.models(t.Context(), service); problem != KeyRefused {
				t.Errorf("a wrong key: %q", problem)
			}
			if problem := try(t, ask, service, "small"); problem != KeyRefused {
				t.Errorf("a wrong key: %q", problem)
			}
		})
	}
}

func TestAServiceWithoutAKey(t *testing.T) {
	t.Parallel()
	fake := (&aitest.Server{}).Start(t)
	ask, services := toFake(fake)
	service := services[Compatible]
	service.key = secrets.NewText("")
	if _, problem := ask.models(t.Context(), service); problem != Works {
		t.Fatal(problem)
	}
	if _, sent := fake.Requests()[0].Header["Authorization"]; sent {
		t.Error("it sent an empty key")
	}
}

func TestWhatWentWrong(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		status int
		body   string
		want   Problem
	}{
		"key":                      {401, `{"error":{"message":"` + key + `"}}`, KeyRefused},
		"Google's key":             {400, `{"error":{"details":[{"reason":"API_KEY_INVALID"}]}}`, KeyRefused},
		"no money at Anthropic":    {402, `{}`, NoMoney},
		"limit at Anthropic":       {429, `{"error":{"type":"rate_limit_error","details":{"error_code":"enforced_spend_limit_reached"}}}`, NoMoney},
		"no money at OpenAI":       {429, `{"error":{"code":"credit_balance_exhausted"}}`, NoMoney},
		"limit at OpenAI":          {429, `{"error":{"code":"project_spend_limit_exceeded"}}`, NoMoney},
		"too much at once":         {429, `{"error":{"code":"slow_down"}}`, Busy},
		"overloaded":               {503, ``, Busy},
		"overloaded at Anthropic":  {529, `{}`, Busy},
		"not allowed":              {403, `{}`, NotPermitted},
		"no such model":            {404, `{"error":{"code":"model_not_found"}}`, NoModel},
		"no AI service":            {404, `<h1>Not found</h1>`, Unclear},
		"no text model":            {400, `{"error":{"message":"not a chat model"}}`, NotAccepted},
		"broken":                   {500, `{}`, Failing},
		"slow":                     {504, `{}`, TooSlow},
		"slow at Anthropic":        {500, `{"error":{"type":"timeout_error"}}`, TooSlow},
		"another web page":         {200, `<h1>Hello</h1>`, Unclear},
		"another answer":           {200, `{"hello":"there"}`, Unclear},
		"the message isn't a code": {400, `{"error":{"message":"credit_balance_exhausted"}}`, NotAccepted},
		"a list as an answer":      {200, `[1]`, Unclear},
	} {
		t.Run(name, func(t *testing.T) {
			fake := (&aitest.Server{Reply: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}}).Start(t)
			ask, services := toFake(fake)
			for company, service := range services {
				_, listing := ask.models(t.Context(), service)
				if got := try(t, ask, service, "small"); got != tt.want || listing != tt.want {
					t.Errorf("%s: %q, and %q for the list, want %q", company, got, listing, tt.want)
				}
			}
			if asked := len(fake.Requests()); asked != 2*len(services) {
				t.Errorf("%d requests, so it tried again", asked)
			}
		})
	}
	seen := map[string]bool{}
	for _, problem := range []Problem{KeyRefused, NotPermitted, NoModel, NoMoney, Busy, Failing, NotAccepted, Unreachable, BrokenOff, TooSlow, Unclear} {
		words := problem.Words("Anthropic")
		if words == "" || seen[words] {
			t.Errorf("%s has no words of its own: %q", problem, words)
		}
		seen[words] = true
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	other := (&aitest.Server{}).Start(t)
	for _, status := range []int{301, 302, 303, 307, 308} {
		fake := (&aitest.Server{Reply: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL()+r.URL.Path, status)
		}}).Start(t)
		ask, services := toFake(fake)
		ask.local = append(ask.local, other.Address) // even to an allowed one
		if _, problem := ask.models(t.Context(), services[Compatible]); problem != Unclear {
			t.Errorf("%d: %q", status, problem)
		}
		if problem := try(t, ask, services[Compatible], "small"); problem != Unclear {
			t.Errorf("%d: %q", status, problem)
		}
	}
	if len(other.Requests()) != 0 {
		t.Error("the other server was asked")
	}
}

// The name leads somewhere else each time. Only the address of the real connection counts.
func TestANameThatLeadsInside(t *testing.T) {
	t.Parallel()
	fake := (&aitest.Server{}).Start(t)
	_, port, _ := net.SplitHostPort(fake.Address.String())
	var leadsTo atomic.Value
	ask := client{local: []netip.AddrPort{fake.Address}, limit: 5 * time.Second, resolver: nameServer(t, &leadsTo)}
	service := connected{Compatible, "http://models.example.com:" + port + "/v1", secrets.NewText(key)}

	leadsTo.Store("127.0.0.1")
	if _, problem := ask.models(t.Context(), service); problem != Works {
		t.Fatalf("the listed address: %q", problem)
	}
	before := len(fake.Requests())
	for _, inside := range []string{"127.0.0.2", "169.254.169.254", "10.0.0.1", "::1", "::ffff:127.0.0.2", "fd00:ec2::254"} {
		leadsTo.Store(inside)
		if _, problem := ask.models(t.Context(), service); problem != Unreachable {
			t.Errorf("%s: %q", inside, problem)
		}
	}
	// The fake listens there, but the administrator didn't list it. Encryption doesn't help either.
	ask.local = nil
	leadsTo.Store("127.0.0.1")
	for _, scheme := range []string{"http", "https"} {
		service.base = scheme + "://models.example.com:" + port + "/v1"
		if problem := try(t, ask, service, "small"); problem != Unreachable {
			t.Errorf("%s: %q", scheme, problem)
		}
	}
	if len(fake.Requests()) != before {
		t.Error("a request arrived inside")
	}
}

// These are written in ways that some programs read as 127.0.0.1.
func TestNumbersThatLeadInside(t *testing.T) {
	t.Parallel()
	fake := (&aitest.Server{}).Start(t)
	_, port, _ := net.SplitHostPort(fake.Address.String())
	var leadsTo atomic.Value
	leadsTo.Store("127.0.0.1") // for the ones that Go takes for a name
	ask := client{limit: 5 * time.Second, resolver: nameServer(t, &leadsTo)}
	for _, host := range []string{"127.0.0.1", "localhost", "2130706433", "0x7f000001", "0177.0.0.1", "127.1", "0", "[::1]", "[::ffff:127.0.0.1]"} {
		problem := try(t, ask, connected{Compatible, "https://" + host + ":" + port, secrets.NewText(key)}, "small")
		if problem != Unreachable {
			t.Errorf("%s: %q", host, problem)
		}
	}
	if len(fake.Requests()) != 0 {
		t.Error("a request arrived inside")
	}
}

// The last look comes when the service is reached, also through encryption, and before it gets a
// single byte of the question.
func TestTheLastLookBeforeAQuestion(t *testing.T) {
	t.Parallel()
	for _, allow := range []bool{true, false} {
		var arrived, looked atomic.Int32
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			arrived.Add(1)
			io.WriteString(w, `{"choices":[{}]}`)
		}))
		var shaken atomic.Bool
		server.TLS = &tls.Config{VerifyConnection: func(tls.ConnectionState) error { shaken.Store(true); return nil }}
		server.StartTLS()
		t.Cleanup(server.Close)
		roots := x509.NewCertPool()
		roots.AddCert(server.Certificate())
		ask := client{local: []netip.AddrPort{netip.MustParseAddrPort(server.Listener.Addr().String())}, limit: 5 * time.Second, pause: time.Hour, roots: roots}
		ask.last = func(context.Context) error {
			looked.Add(1)
			// The client may be done with the encryption a moment before the server is. If it looked too
			// early, the server would never be, because it waits for this look.
			for end := time.Now().Add(2 * time.Second); !shaken.Load() && time.Now().Before(end); {
				time.Sleep(time.Millisecond)
			}
			if !shaken.Load() || arrived.Load() != 0 {
				t.Error("it looked at the wrong moment")
			}
			if allow {
				return nil
			}
			return errors.New("no longer")
		}
		problem, used := ask.test(t.Context(), connected{company: Compatible}, server.URL, []byte("{}"))
		want, requests := Works, int32(1)
		if !allow {
			want, requests = withheld, 0
		}
		if problem != want || used.known == allow || looked.Load() != 1 || arrived.Load() != requests {
			t.Errorf("allowed %v: %q, %+v, looked %d times, %d requests", allow, problem, used, looked.Load(), arrived.Load())
		}
	}
}

func TestAProxyIsNotUsed(t *testing.T) {
	transport := client{}.connection(true, new(atomic.Bool)).Transport.(*http.Transport)
	if transport.Proxy != nil {
		t.Error("the check would see the proxy's address, not the service's")
	}
}

func TestSlowHugeAndBrokenServices(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	defer close(release)
	slow := (&aitest.Server{Reply: func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}}).Start(t)
	ask, services := toFake(slow)
	ask.limit = 100 * time.Millisecond
	if problem := try(t, ask, services[OpenAI], "small"); problem != TooSlow {
		t.Errorf("slow: %q", problem)
	}

	huge := (&aitest.Server{Reply: func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"data":[{"id":"small"}],"more":"`)
		piece := strings.Repeat("x", 1<<20)
		for range 6 {
			io.WriteString(w, piece)
		}
		io.WriteString(w, `"}`)
	}}).Start(t)
	ask, services = toFake(huge)
	if _, problem := ask.models(t.Context(), services[OpenAI]); problem != Unclear {
		t.Errorf("huge: %q", problem)
	}

	half := (&aitest.Server{Reply: func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		io.WriteString(w, `{"choices":[{"message"`)
	}}).Start(t)
	ask, services = toFake(half)
	if problem := try(t, ask, services[OpenAI], "small"); problem != BrokenOff {
		t.Errorf("half an answer: %q", problem)
	}

	gone := httptest.NewServer(nil)
	address := netip.MustParseAddrPort(gone.Listener.Addr().String())
	gone.Close()
	ask = client{local: []netip.AddrPort{address}, limit: 5 * time.Second}
	if problem := try(t, ask, connected{Compatible, gone.URL, secrets.NewText(key)}, "small"); problem != Unreachable {
		t.Errorf("gone: %q", problem)
	}

	secure := httptest.NewUnstartedServer(slow)
	secure.Config.ErrorLog = log.New(io.Discard, "", 0)
	secure.StartTLS() // with a certificate that nobody trusts
	defer secure.Close()
	ask = client{local: []netip.AddrPort{netip.MustParseAddrPort(secure.Listener.Addr().String())}, limit: 5 * time.Second}
	if problem := try(t, ask, connected{Compatible, secure.URL, secrets.NewText(key)}, "small"); problem != Unreachable {
		t.Errorf("certificate: %q", problem)
	}
}

// nameServer answers every question about a name with the address in leadsTo. If that is empty,
// it says that the name doesn't exist.
func nameServer(t *testing.T, leadsTo *atomic.Value) *net.Resolver {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		question := make([]byte, 512)
		for {
			size, from, err := conn.ReadFrom(question)
			if err != nil {
				return
			}
			end := 12 // the name starts after the head, as parts with their length in front
			for question[end] != 0 {
				end += int(question[end]) + 1
			}
			end += 5 // the last 0, the kind and the class
			if end > size {
				continue
			}
			answer := append([]byte{}, question[:end]...)
			copy(answer[2:12], []byte{0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}) // a good answer with one question
			address, err := netip.ParseAddr(leadsTo.Load().(string))
			if err != nil {
				answer[3] |= 3 // no such name
			}
			kind := binary.BigEndian.Uint16(question[end-4:])
			if (kind == 1 && address.Is4()) || (kind == 28 && address.Is6()) {
				answer[7] = 1 // and one address
				answer = append(answer, 0xc0, 12, byte(kind>>8), byte(kind), 0, 1, 0, 0, 0, 0, 0, byte(address.BitLen()/8))
				answer = append(answer, address.AsSlice()...)
			}
			conn.WriteTo(answer, from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp", conn.LocalAddr().String())
	}}
}

func TestAnAnswerThatWasCutOff(t *testing.T) {
	t.Parallel()
	for company, reply := range map[Company]string{
		Anthropic:  `{"type":"message","stop_reason":"max_tokens","content":[{"type":"text","text":"Ha"}]}`,
		OpenAI:     `{"choices":[{"finish_reason":"length","message":{"content":"Ha"}}]}`,
		Compatible: `{"choices":[{"finish_reason":"length","message":{"content":"Ha"}}]}`,
		Google:     `{"status":"incomplete","steps":[{"type":"model_output","content":[{"type":"text","text":"Ha"}]}]}`,
	} {
		fake := (&aitest.Server{Reply: func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, reply) }}).Start(t)
		ask, services := toFake(fake)
		address, body, err := services[company].question("small", "", "Hello", 5)
		if err != nil {
			t.Fatal(err)
		}
		if text, problem, _ := ask.ask(t.Context(), services[company], address, body); text != "Ha" || problem != CutOff {
			t.Errorf("%s: %q, %q", company, text, problem)
		}
		if problem := try(t, ask, services[company], "small"); problem != Works { // it did answer
			t.Errorf("a test of %s: %q", company, problem)
		}
	}
}
