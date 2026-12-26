package ai

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/aitest"
	"workbench/internal/secrets"
)

// A service knows the key, so a bad one could show it to us as the name of a model.
func TestNoPartOfTheKeyIsAModel(t *testing.T) {
	t.Parallel()
	hidden := []string{
		key, key[:len(key)-1], key[1:], strings.ToUpper(key), "model-" + key[5:13], "x" + strings.ToUpper(key[5:11]),
		strings.ReplaceAll(key, "-", "."), strings.Join(strings.Split(key, ""), "."),
	}
	fake := (&aitest.Server{Models: append(hidden, "small", "sk-other", "recall-2025", "gpt-0123")}).Start(t)
	ask, services := toFake(fake)
	for company, service := range services {
		models, problem := ask.models(t.Context(), service)
		if want := []string{"gpt-0123", "recall-2025", "sk-other", "small"}; problem != Works || !reflect.DeepEqual(models, want) {
			t.Errorf("%s: %v %q", company, models, problem)
		}
	}
	for _, tt := range []struct {
		name, key string
		want      bool
	}{
		{"any-model", "", false}, {"xylophone", "x", false}, // too short to be a secret, and it would hide everything
		{"the-abcd1", "abcd1", true}, {"the-abcd", "abcd1", false},
	} {
		if got := repeatsKey(secrets.NewText(tt.key), secretPiece)(tt.name); got != tt.want {
			t.Errorf("%q with the key %q: %v", tt.name, tt.key, got)
		}
	}
}

// Whoever types names here must not find out which ones exist inside the server's network.
func TestANameInsideLooksLikeAMissingOne(t *testing.T) {
	t.Parallel()
	const pause = 300 * time.Millisecond
	var leadsTo atomic.Value
	ask := client{limit: 5 * time.Second, pause: pause, resolver: nameServer(t, &leadsTo)}
	for _, address := range []string{"", "10.0.0.1", "fd00::1", "127.0.0.1"} { // the first one doesn't exist
		leadsTo.Store(address)
		start := time.Now()
		_, problem := ask.models(t.Context(), connected{Compatible, "https://inside.example.com/v1", secrets.NewText(key)})
		// A busy computer may answer late. But trying to reach the address would take up to the limit.
		if took := time.Since(start); problem != Unreachable || took < pause || took > pause+2*time.Second {
			t.Errorf("%q: %q after %v", address, problem, took)
		}
	}
}

func TestOnlyTheStartOfAnErrorIsRead(t *testing.T) {
	t.Parallel()
	for size, want := range map[int]Problem{60 << 10: NoMoney, 70 << 10: NotAccepted} {
		fake := (&aitest.Server{Reply: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"more":%q,"code":"insufficient_quota"}`, strings.Repeat("x", size))
		}}).Start(t)
		ask, services := toFake(fake)
		if problem := try(t, ask, services[OpenAI], "small"); problem != want {
			t.Errorf("%d bytes: %q, want %q", size, problem, want)
		}
	}
}

func TestAHugeHeaderIsRefused(t *testing.T) {
	t.Parallel()
	for size, want := range map[int]Problem{10 << 10: Works, 100 << 10: Unreachable} {
		fake := (&aitest.Server{Reply: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("More", strings.Repeat("x", size))
			io.WriteString(w, `{"choices":[{}]}`)
		}}).Start(t)
		ask, services := toFake(fake)
		if problem := try(t, ask, services[OpenAI], "small"); problem != want {
			t.Errorf("%d bytes: %q, want %q", size, problem, want)
		}
	}
}

func TestAQuestionMayTakeTwoMinutes(t *testing.T) {
	if limit := New(nil, nil, Settings{}).client.limit; limit != 2*time.Minute { // the page waits a little longer
		t.Error(limit)
	}
}

// Go's own code logs what a server says before it was asked. A bad service knows the key by then.
func TestAServiceThatSpeaksFirstIsNotLogged(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	certificate := httptest.NewUnstartedServer(nil)
	certificate.StartTLS() // only for its certificate
	defer certificate.Close()
	roots := x509.NewCertPool()
	roots.AddCert(certificate.Certificate())
	for scheme, listen := range map[string]func() (net.Listener, error){
		"http":  func() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") },
		"https": func() (net.Listener, error) { return tls.Listen("tcp", "127.0.0.1:0", certificate.TLS) },
	} {
		listener, err := listen()
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				io.WriteString(conn, "HTTP/1.1 200 "+key+"\r\n\r\n")
				conn.Close()
			}
		}()
		address := listener.Addr().String()
		ask := client{local: []netip.AddrPort{netip.MustParseAddrPort(address)}, limit: 5 * time.Second, roots: roots}
		// The connection hears nothing before we asked, however long it waits.
		transport := ask.connection(scheme == "https", new(atomic.Bool)).Transport.(*http.Transport)
		connect := map[string]func(context.Context, string, string) (net.Conn, error){"http": transport.DialContext, "https": transport.DialTLSContext}[scheme]
		conn, err := connect(t.Context(), "tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		heard := make(chan string, 1)
		go func() {
			text := make([]byte, 12)
			io.ReadFull(conn, text)
			heard <- string(text)
		}()
		select {
		case text := <-heard:
			t.Errorf("%s: it heard %q before asking", scheme, text)
		case <-time.After(100 * time.Millisecond): // The peer must hear nothing until it sends its request.
			io.WriteString(conn, "GET / HTTP/1.1\r\n\r\n")
			if text := <-heard; text != "HTTP/1.1 200" {
				t.Errorf("%s: it heard %q", scheme, text)
			}
		}
		conn.Close()
		for range 200 {
			ask.models(t.Context(), connected{Compatible, scheme + "://" + address, secrets.NewText(key)})
		}
		if text := logged.String(); text != "" {
			t.Errorf("%s: %d bytes were logged: %.200s", scheme, len(text), text)
		}
		logged.Reset()
	}
}

func TestACertificateMustBelongToTheName(t *testing.T) {
	t.Parallel()
	fake := &aitest.Server{Models: []string{"small"}}
	secure := httptest.NewUnstartedServer(fake)
	secure.Config.ErrorLog = log.New(io.Discard, "", 0)
	secure.StartTLS()
	defer secure.Close()
	roots := x509.NewCertPool()
	roots.AddCert(secure.Certificate()) // for example.com and 127.0.0.1
	var leadsTo atomic.Value
	leadsTo.Store("127.0.0.1")
	address := netip.MustParseAddrPort(secure.Listener.Addr().String())
	ask := client{local: []netip.AddrPort{address}, limit: 5 * time.Second, roots: roots, resolver: nameServer(t, &leadsTo)}
	for host, want := range map[string]Problem{"127.0.0.1": Works, "example.com": Works, "other.test": Unreachable} {
		service := connected{Compatible, fmt.Sprintf("https://%s:%d", host, address.Port()), secrets.NewText(key)}
		if _, problem := ask.models(t.Context(), service); problem != want {
			t.Errorf("%s: %q, want %q", host, problem, want)
		}
	}
}

// Four of them at once must not fill the server's memory, so only real names are kept.
func TestAListOfAMillionModelsStaysSmall(t *testing.T) {
	for entry, want := range map[string]int{`{}`: 0, `{"id":""}`: 0, `{"id":"x"}`: 5 * mostModels} {
		var list modelList
		if err := json.Unmarshal([]byte("["+strings.Repeat(entry+",", 200_000)+entry+"]"), &list); err != nil {
			t.Fatal(err)
		}
		if len(list) != want || cap(list) > 2*want {
			t.Errorf("%s: %d names, and place for %d", entry, len(list), cap(list))
		}
	}
	for _, body := range []string{`{"data":null}`, `{"data":7}`, `{"data":{"id":"small"}}`, `{"data":["small"]}`} {
		fake := (&aitest.Server{Reply: func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) }}).Start(t)
		ask, services := toFake(fake)
		if models, problem := ask.models(t.Context(), services[OpenAI]); problem != Unclear {
			t.Errorf("%s: %v %q", body, models, problem)
		}
	}
}
