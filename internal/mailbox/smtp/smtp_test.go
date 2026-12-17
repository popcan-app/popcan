package smtp_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
)

func TestConformance(t *testing.T) {
	mailboxtest.RunSender(t, func(t *testing.T) mailboxtest.SenderEnv {
		s, b := mailboxtest.SMTPServer(t, "alex", "secret")
		return mailboxtest.SenderEnv{Sender: smtp.New(smtp.Options{Timeout: 5 * time.Second}), Server: s, Received: b.Received, Rejected: "reject@example.com"}
	})
}

func TestBareNewlinesBecomeCRLF(t *testing.T) {
	s, b := mailboxtest.SMTPServer(t, "alex", "secret")
	if err := smtp.New(smtp.Options{}).Send(t.Context(), s, "a@example.com", []string{"b@example.com"}, []byte("Subject: x\n\nline1\nline2\n")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b.Received()[0], []byte("line1\r\nline2")) {
		t.Fatalf("%q", b.Received()[0])
	}
}

func TestInvalid(t *testing.T) {
	s, _ := mailboxtest.SMTPServer(t, "alex", "secret")
	snd := smtp.New(smtp.Options{})
	many := make([]string, 51)
	for i := range many {
		many[i] = "b@example.com"
	}
	for name, to := range map[string][]string{"none": nil, "many": many, "bad": {"no-at"}} {
		if err := snd.Send(t.Context(), s, "a@example.com", to, []byte("x")); !errors.Is(err, mailbox.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAConnectionLostAfterTheMessageIsUnsure(t *testing.T) {
	for name, tc := range map[string]struct {
		cutAt  string
		unsure bool
	}{"before the message": {"RCPT", false}, "after the message": {".", true}} {
		t.Run(name, func(t *testing.T) {
			l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			go func() {
				c, err := l.Accept()
				if err != nil {
					return
				}
				defer func() { _ = c.Close() }()
				_, _ = io.WriteString(c, "220 test\r\n")
				r := bufio.NewScanner(c)
				for r.Scan() {
					line := r.Text()
					if strings.HasPrefix(line, tc.cutAt) {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
						_, _ = io.WriteString(c, "250 ok\r\n")
					case line == "DATA":
						_, _ = io.WriteString(c, "354 go\r\n")
					}
				}
			}()
			srv := mailbox.Server{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Security: mailbox.SecurityNone}
			err = smtp.New(smtp.Options{Timeout: 5 * time.Second}).Send(t.Context(), srv, "a@example.com", []string{"b@example.com"}, []byte("Subject: x\r\n\r\nhi\r\n"))
			if !errors.Is(err, mailbox.ErrConnect) || errors.Is(err, mailbox.ErrUnsure) != tc.unsure {
				t.Fatal(err)
			}
		})
	}
}
