package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
)

type postBox struct {
	t   *testing.T
	a   *App
	id  string
	add func([]byte)
}

func newPostBox(t *testing.T, a *App, smtp *mail.MailServerConfig) *postBox {
	t.Helper()
	srv, add := mailboxtest.IMAPServer(t, "alex", "secret")
	acc, err := a.Surfaces.Mail.Create(t.Context(), mail.MailAccountInput{
		Name: "Me", Address: "me@example.com", Agents: new(true), Password: "secret", SMTP: smtp,
		IMAP: &mail.MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &postBox{t: t, a: a, id: acc.ID, add: add}
}

func sendsBy(srv mailbox.Server) *mail.MailServerConfig {
	return &mail.MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"}
}

func sendsNowhere() *mail.MailServerConfig {
	return &mail.MailServerConfig{Host: "smtp.invalid", Port: 465, Security: "tls", Username: "alex"}
}

func (b *postBox) deliver(letters ...string) {
	b.t.Helper()
	for _, raw := range letters {
		b.add([]byte(raw))
	}
	if n, err := b.a.Surfaces.Mail.SyncNow(b.t.Context(), b.id); err != nil || n != len(letters) {
		b.t.Fatalf("%d of %d letters came: %v", n, len(letters), err)
	}
}
