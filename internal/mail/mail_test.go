package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"

	"workbench/internal/config"
	"workbench/internal/mailtest"
)

const (
	password = "mail-server-password"
	text     = "Open this link:\n\nhttps://chat.example.com/reset-password#SECRETCODE\n"
)

func TestSendingWithEncryption(t *testing.T) {
	t.Parallel()
	certificate, roots := testCertificate(t)
	for name, tt := range map[string]struct {
		port      string
		fromStart bool
	}{
		"after asking for it (STARTTLS)": {"587", false},
		"with a leading zero":            {"0465", true},
		"from the start":                 {"465", true},
	} {
		t.Run(name, func(t *testing.T) {
			server := (&mailtest.Server{Certificate: certificate, FromStart: tt.fromStart, Password: password}).Start(t)
			mailer := elsewhere(server, tt.port, roots)
			if err := mailer.Send(soon(t), "ana@example.com", "Reset your password", text); err != nil {
				t.Fatal(err)
			}
			got := <-server.Mails()
			if got.From != "workbench@example.com" || got.To != "ana@example.com" || !got.Encrypted {
				t.Errorf("%+v", got)
			}
			message, err := mail.ReadMessage(strings.NewReader(got.Text))
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(message.Body)
			if strings.ReplaceAll(string(body), "\r\n", "\n") != text {
				t.Errorf("text %q", body)
			}
			for header, want := range map[string]string{
				"From": `"Workbench" <workbench@example.com>`, "To": "<ana@example.com>",
				"Subject": "Reset your password", "Content-Type": "text/plain; charset=utf-8",
			} {
				if message.Header.Get(header) != want {
					t.Errorf("%s: %q, want %q", header, message.Header.Get(header), want)
				}
			}
			if sent, err := message.Header.Date(); err != nil || time.Since(sent) > time.Minute {
				t.Errorf("date %v %v", sent, err)
			}
			if message.Header.Get("Message-ID") == "" {
				t.Error("no Message-ID, which spam filters expect")
			}
			if strings.Contains(server.Plain(), "AUTH") || strings.Contains(server.Plain(), "ana@") {
				t.Errorf("sent without encryption: %q", server.Plain())
			}
		})
	}
}

func TestNothingIsSentWithoutSafeEncryption(t *testing.T) {
	t.Parallel()
	certificate, roots := testCertificate(t)
	for name, tt := range map[string]struct {
		server *mailtest.Server
		port   string
		roots  *x509.CertPool
		want   string
	}{
		"the server has no encryption": {&mailtest.Server{}, "587", roots, "encryption"},
		"it breaks off encryption":     {&mailtest.Server{Certificate: certificate, Refuse: map[string]string{"STARTTLS": "454 not now"}}, "587", roots, "454"},
		"it may be someone else":       {&mailtest.Server{Certificate: certificate}, "587", x509.NewCertPool(), "certificate"},
		"someone else on port 465":     {&mailtest.Server{Certificate: certificate, FromStart: true}, "465", x509.NewCertPool(), "certificate"},
	} {
		t.Run(name, func(t *testing.T) {
			tt.server.Start(t)
			err := elsewhere(tt.server, tt.port, tt.roots).Send(soon(t), "ana@example.com", "Hi", text)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err=%v, want it to mention %q", err, tt.want)
			}
			if plain := tt.server.Plain(); strings.Contains(plain, "AUTH") || strings.Contains(plain, "MAIL") {
				t.Errorf("sent without encryption: %q", plain)
			}
			if errors.Is(err, ErrTemporary) != (tt.want == "454") {
				t.Errorf("wrong about trying again: %v", err)
			}
			if n := len(tt.server.Mails()); n != 0 {
				t.Errorf("%d emails arrived", n)
			}
		})
	}
}

func TestThisComputerNeedsNoEncryption(t *testing.T) {
	t.Parallel()
	server := (&mailtest.Server{Password: password}).Start(t)
	settings := config.Mail{Server: server.Address, User: "workbench", Password: password, From: "workbench@example.com"}
	for range 2 { // with a password, and without
		if err := New(settings).Send(soon(t), "ana@example.com", "Hi", text); err != nil {
			t.Fatal(err)
		}
		if got := <-server.Mails(); got.To != "ana@example.com" || got.Encrypted {
			t.Errorf("%+v", got)
		}
		settings.User, settings.Password = "", ""
	}
}

// Mail servers may repeat what they were sent. That must not end up in our log.
func TestProblemsDoNotShowSecrets(t *testing.T) {
	t.Parallel()
	certificate, roots := testCertificate(t)
	for name, tt := range map[string]struct {
		server *mailtest.Server
		want   string
	}{
		"wrong password":   {&mailtest.Server{Password: "another"}, "535"},
		"text refused":     {&mailtest.Server{Refuse: map[string]string{"text": "554 spam:"}}, "554"},
		"nonsense":         {&mailtest.Server{Refuse: map[string]string{"AUTH": "what is " + password}}, "understood"},
		"receiver refused": {&mailtest.Server{Refuse: map[string]string{"RCPT": "550 no ana@example.com"}}, "550"},
	} {
		t.Run(name, func(t *testing.T) {
			tt.server.Certificate = certificate
			tt.server.Start(t)
			err := elsewhere(tt.server, "587", roots).Send(soon(t), "ana@example.com", "Hi", text)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err=%v, want it to mention %q", err, tt.want)
			}
			encoded := base64.StdEncoding.EncodeToString([]byte("\x00workbench\x00" + password))
			for _, secret := range []string{password, encoded, "SECRETCODE", "ana@"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("%q shows %q", err, secret)
				}
			}
		})
	}
}

// The email has arrived by then, so waiting for a goodbye would only hold up the next one.
func TestAServerThatNeverSaysGoodbye(t *testing.T) {
	t.Parallel()
	server := (&mailtest.Server{SilentQuit: true}).Start(t)
	ctx := soon(t)
	if err := New(config.Mail{Server: server.Address, From: "a@example.com"}).Send(ctx, "ana@example.com", "Hi", text); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Error("it waited until its time was up")
	}
}

func TestASilentServerIsGivenUp(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0") // it never says anything
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- New(config.Mail{Server: listener.Addr().String(), From: "a@example.com"}).Send(ctx, "ana@example.com", "Hi", text)
	}()
	select {
	case err := <-result:
		if !errors.Is(err, ErrTemporary) || !strings.Contains(err.Error(), "MAIL_SERVER") {
			t.Errorf("err=%v, want ErrTemporary and the setting", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it waits forever")
	}
}

func TestWhatIsWorthTryingAgain(t *testing.T) {
	t.Parallel()
	certificate, roots := testCertificate(t)
	refuse := func(command, answer string) *mailtest.Server {
		return &mailtest.Server{Refuse: map[string]string{command: answer}}
	}
	for name, tt := range map[string]struct {
		server *mailtest.Server
		want   bool
	}{
		"it hangs up at once":           {&mailtest.Server{Down: 1}, true},
		"it hangs up after the text":    {&mailtest.Server{DropAfter: 1}, true},
		"it is busy":                    {refuse("MAIL", "421 busy"), true},
		"receiver refused for now":      {refuse("RCPT", "450 later"), true},
		"text refused for now":          {refuse("text", "451 later"), true},
		"receiver refused":              {refuse("RCPT", "550 never"), false},
		"text refused":                  {refuse("text", "554 never"), false},
		"wrong password":                {&mailtest.Server{Password: "another"}, false},
		"sign-in refused, whatever why": {refuse("AUTH", "454 later"), false},
		"nonsense":                      {refuse("MAIL", "what"), false},
	} {
		t.Run(name, func(t *testing.T) {
			tt.server.Certificate = certificate
			tt.server.Start(t)
			err := elsewhere(tt.server, "587", roots).Send(soon(t), "ana@example.com", "Hi", text)
			if err == nil || errors.Is(err, ErrTemporary) != tt.want {
				t.Errorf("err=%v, want temporary: %v", err, tt.want)
			}
		})
	}
	t.Run("nobody listens", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		listener.Close()
		err = New(config.Mail{Server: listener.Addr().String(), From: "a@example.com"}).Send(soon(t), "ana@example.com", "Hi", text)
		if !errors.Is(err, ErrTemporary) || !strings.Contains(err.Error(), "MAIL_SERVER") {
			t.Errorf("err=%v, want ErrTemporary and the setting", err)
		}
	})
}

// elsewhere returns a Mailer that believes the fake is on another computer, example.com.
func elsewhere(server *mailtest.Server, port string, roots *x509.CertPool) *Mailer {
	mailer := New(config.Mail{Server: "example.com:" + port, User: "workbench", Password: password, From: "Workbench <workbench@example.com>"})
	mailer.roots = roots
	mailer.dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Address)
	}
	return mailer
}

// testCertificate borrows the one Go's own test server uses for example.com.
func testCertificate(t *testing.T) (*tls.Certificate, *x509.CertPool) {
	t.Helper()
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	return &server.TLS.Certificates[0], roots
}

// soon ends after 5 seconds, so a test fails instead of waiting forever.
func soon(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestPaddedPortStartsWithTLS(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	server.SetReadDeadline(time.Now().Add(time.Second))
	go func() {
		defer client.Close()
		new(Mailer).connect(client, "example.com", "0465")
	}()
	var first [1]byte
	if _, err := io.ReadFull(server, first[:]); err != nil || first[0] != 22 {
		t.Fatal("expected a TLS handshake before the SMTP greeting")
	}
}
