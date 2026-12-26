package accounts

import (
	"io"
	"log/slog"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"

	"workbench/internal/config"
	smtp "workbench/internal/mail"
	"workbench/internal/mailtest"
)

func mailService(t *testing.T, server *mailtest.Server, name string) *Service {
	s := New(nil, false)
	t.Cleanup(s.StopMail)
	s.mailPauses = nil
	s.mailWait = time.Second
	settings := config.Mail{From: name + " <sender@example.com>", Server: server.Start(t).Address}
	s.SetUpMail(smtp.New(settings), "https://"+strings.Repeat("team.", 12)+"example.com")
	return s
}

func TestAccountMailAsReceived(t *testing.T) {
	to := strings.Repeat("a", 64) + "@b" + strings.Repeat(strings.Repeat("b", 58)+".", 3) + "example.com"
	if len(to) != 254 {
		t.Fatal("wrong address length")
	}
	ids := map[string]bool{}
	for _, name := range []string{"فريق أحمد", "東京 太郎", "Café 🚀"} {
		server := new(mailtest.Server)
		s := mailService(t, server, name)
		const code = "example"
		if err := s.sendReset(t.Context(), Account{Name: name, Email: to}, code); err != nil {
			t.Fatal(err)
		}
		if err := s.sendEmailLink(t.Context(), to, code); err != nil {
			t.Fatal(err)
		}
		s.mailOldAddress(to)
		if len(server.Mails()) != 3 {
			t.Fatal("expected three emails")
		}
		for _, want := range []struct {
			subject string
			words   []string
		}{
			{"Reset your Workngn password", []string{"asked to reset", "choose a new password", "within 1 hour", "works once", "ignore this email", ResetLink(s.publicURL, code)}},
			{"Confirm your new Workngn email address", []string{"asked to use", "old email address", "Use the new address", "within 1 hour", "works once", "ignore this email", EmailLink(s.publicURL, code)}},
			{"Your Workngn email address was changed", []string{"email address changed", "no longer sign in", "nothing to do", "If you didn't", "runs this server at once"}},
		} {
			got := <-server.Mails()
			msg, err := mail.ReadMessage(strings.NewReader(got.Text))
			if err != nil {
				t.Fatal(err)
			}
			h := msg.Header
			from, err := h.AddressList("From")
			if err != nil || len(from) != 1 || from[0].Name != name || from[0].Address != got.From || got.From != "sender@example.com" {
				t.Error("wrong sender")
			}
			recipients, err := h.AddressList("To")
			if err != nil || len(recipients) != 1 || recipients[0].Address != to || got.To != to || h.Get("Bcc") != "" || h.Get("Cc") != "" {
				t.Error("wrong recipients")
			}
			subject, err := new(mime.WordDecoder).DecodeHeader(h.Get("Subject"))
			if err != nil || subject != want.subject {
				t.Error("wrong subject")
			}
			date, err := h.Date()
			if err != nil || time.Since(date) > time.Minute || date.After(time.Now()) {
				t.Error("wrong date")
			}
			id := h.Get("Message-ID")
			if !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@example.com>") || ids[id] {
				t.Error("invalid or repeated message ID")
			}
			ids[id] = true
			kind, params, err := mime.ParseMediaType(h.Get("Content-Type"))
			if err != nil || kind != "text/plain" || params["charset"] != "utf-8" || h.Get("MIME-Version") != "1.0" || h.Get("Content-Transfer-Encoding") != "7bit" {
				t.Fatal("expected plain UTF-8 text with a seven-bit body")
			}
			body, err := io.ReadAll(msg.Body)
			if err != nil {
				t.Fatal(err)
			}
			for _, word := range append(want.words, s.publicURL) {
				if strings.HasPrefix(word, "https://") {
					word = "\n" + word + "\n"
				}
				if !strings.Contains(string(body), word) {
					t.Errorf("missing instructions or broken URL in %s", want.subject)
				}
			}
		}
	}
}

func TestDeliveryLog(t *testing.T) {
	const address = "reader@example.com"
	const link = "https://example.com/private"
	for _, tc := range []struct {
		server *mailtest.Server
		want   string
	}{
		{&mailtest.Server{Refuse: map[string]string{"MAIL": "421 " + address + " " + link}}, "MAIL_FROM: it refused with code 421"},
		{&mailtest.Server{Refuse: map[string]string{"RCPT": "550 " + address + " " + link}}, "the receiver's address: it refused with code 550"},
		{&mailtest.Server{Refuse: map[string]string{"text": "552 " + address}}, "too large"},
		{&mailtest.Server{SilentText: true}, "the text: it didn't answer in time"},
		{&mailtest.Server{DropInText: true}, "the connection broke off"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			var log strings.Builder
			old := slog.Default()
			defer slog.SetDefault(old)
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			s := mailService(t, tc.server, "Team")
			s.publicURL = link
			s.mailOldAddress(address)
			if !strings.Contains(log.String(), tc.want) || strings.Contains(log.String(), "reader") || strings.Contains(log.String(), "https") || strings.Contains(log.String(), "private") {
				t.Error("missing reason or private data in log")
			}
		})
	}
}
