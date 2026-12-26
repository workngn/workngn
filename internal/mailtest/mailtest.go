// Package mailtest is a small fake mail server for tests. It keeps emails and never passes them on.
package mailtest

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
)

// Server is the fake. Set the fields before Start.
type Server struct {
	Certificate *tls.Certificate  // offers encryption with this certificate
	FromStart   bool              // encrypts from the first byte, as on port 465
	Password    string            // refuses every other password, if set
	SilentText  bool              // never answers the text
	DropInText  bool              // hangs up after the first line of the text
	SilentQuit  bool              // never answers QUIT
	Down        int               // hangs up on this many visitors before it works
	DropAfter   int               // keeps this many emails, but hangs up instead of saying so
	Refuse      map[string]string // the answer to a command, such as "RCPT": "550 No"

	Address string
	mu      sync.Mutex
	visits  int
	plain   strings.Builder
	mails   chan Mail
}

// Mail is an email that arrived.
type Mail struct {
	From, To  string
	Text      string // everything, with its headers
	Encrypted bool
}

// Start listens on a free port of this computer until the test ends.
func (s *Server) Start(t *testing.T) *Server {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Address, s.mails = listener.Addr().String(), make(chan Mail, 100)
	var open sync.WaitGroup
	open.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			open.Go(func() {
				defer conn.Close()
				s.talk(conn)
			})
		}
	})
	t.Cleanup(func() {
		listener.Close()
		open.Wait()
	})
	return s
}

// Mails are the emails that arrived.
func (s *Server) Mails() <-chan Mail { return s.mails }

// Plain is everything that visitors sent without encryption.
func (s *Server) Plain() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plain.String()
}

// Visits says how often someone connected.
func (s *Server) Visits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.visits
}

func (s *Server) talk(conn net.Conn) {
	s.mu.Lock()
	s.visits++
	visit := s.visits
	s.mu.Unlock()
	if visit <= s.Down {
		return
	}
	encrypted := false
	encrypt := func() {
		conn = tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{*s.Certificate}})
		encrypted = true
	}
	if s.FromStart {
		encrypt()
	}
	lines := textproto.NewReader(bufio.NewReader(conn))
	say := func(text string) { io.WriteString(conn, text+"\r\n") }
	say("220 fake")
	var mail Mail
	for {
		line, err := lines.ReadLine()
		if err != nil {
			return
		}
		if !encrypted {
			s.mu.Lock()
			fmt.Fprintln(&s.plain, line)
			s.mu.Unlock()
		}
		command, rest, _ := strings.Cut(line, " ")
		if answer := s.Refuse[command]; answer != "" {
			say(answer)
			continue
		}
		switch command {
		case "EHLO":
			say("250-fake") // the first line is only a greeting
			if s.Certificate != nil && !encrypted {
				say("250-STARTTLS")
			}
			say("250 AUTH PLAIN")
		case "STARTTLS":
			say("220 go on")
			encrypt()
			lines = textproto.NewReader(bufio.NewReader(conn))
		case "AUTH":
			sent, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "PLAIN "))
			if s.Password != "" && !strings.HasSuffix(string(sent), "\x00"+s.Password) {
				say("535 wrong: " + rest) // some servers repeat what they got
				continue
			}
			say("235 welcome")
		case "MAIL":
			mail = Mail{From: between(rest), Encrypted: encrypted}
			say("250 ok")
		case "RCPT":
			mail.To = between(rest)
			say("250 ok")
		case "DATA":
			say("354 go on")
			if s.DropInText {
				lines.ReadLine()
				return
			}
			text, err := lines.ReadDotBytes()
			if err != nil {
				return
			}
			mail.Text = string(text)
			if s.SilentText {
				lines.ReadLine() // returns when the visitor leaves
				return
			}
			if answer := s.Refuse["text"]; answer != "" {
				say(answer + " " + mail.Text[max(0, strings.LastIndex(mail.Text, "https")):])
				continue
			}
			s.mails <- mail
			if visit <= s.Down+s.DropAfter {
				return
			}
			say("250 ok")
		case "QUIT":
			if s.SilentQuit {
				lines.ReadLine() // returns when the visitor leaves
				return
			}
			say("221 bye")
			return
		default:
			say("502 unknown")
		}
	}
}

func between(text string) string {
	_, text, _ = strings.Cut(text, "<")
	text, _, _ = strings.Cut(text, ">")
	return text
}
