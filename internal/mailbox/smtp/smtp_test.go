package smtp_test

import (
	"bytes"
	"errors"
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
