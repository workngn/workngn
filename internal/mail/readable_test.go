package mail

import (
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"

	"workbench/internal/config"
	"workbench/internal/mailtest"
)

func TestReadableHeadersAndLongLink(t *testing.T) {
	server := new(mailtest.Server)
	m := New(config.Mail{Server: server.Start(t).Address, From: "فريق 東京 🚀 <team@example.com>"})
	const to = "reader@example.com"
	const workspace = "Café فريق 東京 🚀"
	link := "https://example.com/" + strings.Repeat("a", 1100)
	body := workspace + "\n" + link + "\n"
	if err := m.Send(soon(t), to, workspace, body); err != nil {
		t.Fatal(err)
	}
	got := <-server.Mails()
	msg, err := mail.ReadMessage(strings.NewReader(got.Text))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != workspace {
		t.Error("lost the workspace name")
	}
	for _, line := range strings.Split(got.Text, "\n") {
		if len(line) > 998 || strings.ContainsFunc(line, func(r rune) bool { return r > 127 }) {
			t.Error("message needs an eight-bit or overlong line")
			break
		}
	}
	if msg.Header.Get("Content-Transfer-Encoding") != "quoted-printable" {
		t.Error("missing transfer encoding")
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil || strings.ReplaceAll(string(decoded), "\r\n", "\n") != body {
		t.Error("lost the text or split the link")
	}
	for _, sep := range []string{"\r", "\n", "\r\n"} {
		if err := m.Send(soon(t), to, "Team"+sep+"Bcc: other@example.com", body); err == nil {
			t.Error("accepted a header in a name")
		}
	}
	if err := m.Send(soon(t), to+"\r\nRCPT TO:<other@example.com>", workspace, body); err == nil {
		t.Error("accepted a second recipient")
	}
	if len(server.Mails()) != 0 || strings.Count(server.Plain(), "RCPT TO:") != 1 || got.To != to {
		t.Error("unexpected delivery")
	}
}
