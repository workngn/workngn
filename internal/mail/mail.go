// Package mail sends emails through a mail server, with nothing but Go's own library.
package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"syscall"
	"time"
	"unicode"

	"workbench/internal/config"
)

// encryptedPort is the only port where encryption starts with the first byte.
// Everywhere else, the connection starts without it and we ask for it (STARTTLS).
const encryptedPort = "465"

var errNoEncryption = errors.New("it doesn't offer encryption, so nothing was sent")

// ErrTemporary marks problems that may be gone after a while.
var ErrTemporary = errors.New("this may work later")

// Refusal keeps the step and the numeric SMTP reply, never the server's text.
type Refusal struct {
	part string
	code int
	err  error
}

func (r *Refusal) Part() string  { return r.part }
func (r *Refusal) Code() int     { return r.code }
func (r *Refusal) Error() string { return r.err.Error() }
func (r *Refusal) Unwrap() error { return r.err }

func deliveryError(part string, raw, explained error) error {
	if refused, ok := errors.AsType[*textproto.Error](raw); ok {
		return &Refusal{part, refused.Code, explained}
	}
	return explained
}

// Mailer sends emails. Create it with New.
type Mailer struct {
	settings config.Mail
	// Tests change these, to reach a fake server.
	dial  func(ctx context.Context, network, address string) (net.Conn, error)
	roots *x509.CertPool // whose certificates we trust. nil means the ones this computer trusts
}

func New(settings config.Mail) *Mailer {
	return &Mailer{settings: settings, dial: (&net.Dialer{}).DialContext}
}

// Send hands one email to the mail server. ctx limits how long that may take.
func (m *Mailer) Send(ctx context.Context, to, subject, text string) error {
	if strings.ContainsAny(to+subject, "\r\n") {
		return errors.New("a line break in the address or the subject could add lines to the head of the email")
	}
	from, err := mail.ParseAddress(m.settings.From)
	if err != nil {
		return errors.New("the sender's address isn't valid")
	}
	host, port, err := net.SplitHostPort(m.settings.Server)
	if err != nil {
		return errors.New("the mail server's address isn't valid")
	}
	conn, err := m.dial(ctx, "tcp", m.settings.Server)
	if err != nil {
		return fmt.Errorf("can't reach the mail server. Check the name and the port in MAIL_SERVER: %w (%w)", err, ErrTemporary)
	}
	defer conn.Close()
	// When ctx ends, everything that waits for the server fails at once.
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	defer stop()

	client, err := m.connect(conn, host, port)
	if err != nil {
		return fmt.Errorf("connect to the mail server: %w", explain(err))
	}
	if m.settings.User != "" {
		// PlainAuth refuses to send the password without encryption, except to this computer.
		if err := client.Auth(smtp.PlainAuth("", m.settings.User, m.settings.Password, host)); err != nil {
			// Never try a refused password again, whatever the reason. It could lock the mail account.
			if refused := (*textproto.Error)(nil); errors.As(err, &refused) {
				return deliveryError("sign-in", err, fmt.Errorf("sign in to the mail server: it refused with code %d. Check MAIL_USER and MAIL_PASSWORD", refused.Code))
			}
			return fmt.Errorf("sign in to the mail server: %w", explain(err))
		}
	}
	if part, err := deliver(client, from.Address, to, message(from, to, subject, text)); err != nil {
		return deliveryError(part, err, fmt.Errorf("hand over an email, %s: %w", part, explain(err)))
	}
	client.Text.Cmd("QUIT") // the server has the email already, so its answer doesn't matter
	return nil
}

// connect greets the server and makes sure that the connection is encrypted.
func (m *Mailer) connect(conn net.Conn, host, port string) (*smtp.Client, error) {
	safe := &tls.Config{ServerName: host, RootCAs: m.roots}
	if strings.TrimLeft(port, "0") == encryptedPort {
		return smtp.NewClient(tls.Client(conn, safe), host)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil || thisComputer(host) {
		return client, err
	}
	offered, _ := client.Extension("STARTTLS")
	if !offered {
		return nil, errNoEncryption
	}
	return client, client.StartTLS(safe)
}

// deliver also says which part the server got last. The same code can mean the sender or the receiver.
func deliver(client *smtp.Client, from, to, message string) (part string, err error) {
	if err := client.Mail(from); err != nil {
		return "the sender in MAIL_FROM", err
	}
	if err := client.Rcpt(to); err != nil {
		return "the receiver's address", err
	}
	part = "the text"
	writer, err := client.Data()
	if err != nil {
		return part, err
	}
	if _, err := writer.Write([]byte(message)); err != nil {
		return part, err
	}
	return part, writer.Close() // here the server says whether it accepts the email
}

func message(from *mail.Address, to, subject, text string) string {
	_, domain, _ := strings.Cut(from.Address, "@")
	encoding := "7bit"
	// A link stays readable in the source too. Only other letters and very long lines need an encoding,
	// because some servers refuse them or cut them.
	for line := range strings.SplitSeq(text, "\n") {
		if len(line) > 998 || strings.ContainsFunc(line, func(r rune) bool { return r > unicode.MaxASCII }) {
			var encoded strings.Builder
			writer := quotedprintable.NewWriter(&encoded)
			io.WriteString(writer, text)
			writer.Close()
			text, encoding = encoded.String(), "quoted-printable"
			break
		}
	}
	return strings.Join([]string{
		"From: " + from.String(),
		"To: " + (&mail.Address{Address: to}).String(),
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"Message-ID: <" + rand.Text() + "@" + domain + ">",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: " + encoding,
		"",
		text,
	}, "\n") // the client turns these into the line ends that email needs
}

// thisComputer lists the same names as PlainAuth.
func thisComputer(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// explain says whether a problem is temporary: no answer in time, a lost connection, or a refusal
// with a code from 400 to 499. It keeps the code of a refusal, but not its words. Servers may
// repeat what we sent, and that includes the password and the secret code in a link.
func explain(err error) error {
	var refused *textproto.Error
	var unclear textproto.ProtocolError
	var network net.Error
	switch {
	case errors.As(err, &refused) && refused.Code == 552:
		return errors.New("it refused with code 552, so the email is too large or the mailbox is full")
	case errors.As(err, &refused) && refused.Code/100 == 4:
		return fmt.Errorf("it refused with code %d (%w)", refused.Code, ErrTemporary)
	case errors.As(err, &refused):
		return fmt.Errorf("it refused with code %d", refused.Code)
	case errors.As(err, &unclear):
		return errors.New("its answer can't be understood")
	case errors.As(err, &network) && network.Timeout():
		return fmt.Errorf("it didn't answer in time. Check the name and the port in MAIL_SERVER (%w)", ErrTemporary)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return fmt.Errorf("the connection broke off (%w)", ErrTemporary)
	}
	return err
}
