package mailboxtest

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"

	"github.com/popcan-app/popcan/internal/mailbox"
)

type literal struct {
	*bytes.Reader
}

func (l literal) Size() int64 { return l.Reader.Size() }

// accepting closes ready at the first Accept, when the server has registered the listener and may be closed.
type accepting struct {
	net.Listener
	once  sync.Once
	ready chan struct{}
}

func (l *accepting) Accept() (net.Conn, error) {
	l.once.Do(func() { close(l.ready) })
	return l.Listener.Accept()
}

func IMAPServer(t *testing.T, user, pass string) (mailbox.Server, func(raw []byte)) {
	t.Helper()
	s, add := IMAPServerFolders(t, user, pass)
	return s, func(raw []byte) { add("INBOX", raw) }
}

func IMAPServerFolders(t *testing.T, user, pass string) (mailbox.Server, func(folder string, raw []byte)) {
	t.Helper()
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(user, pass)
	if err := u.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	if err := u.Create("Sent", &goimap.CreateOptions{SpecialUse: []goimap.MailboxAttr{goimap.MailboxAttrSent}}); err != nil {
		t.Fatal(err)
	}
	if err := u.Create("Spam", nil); err != nil {
		t.Fatal(err)
	}
	if err := u.Create("Work", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(u)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:         goimap.CapSet{goimap.CapIMAP4rev1: {}, goimap.CapIMAP4rev2: {}, goimap.CapSpecialUse: {}},
		InsecureAuth: true,
		Logger:       log.New(io.Discard, "", 0),
	})
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	al := &accepting{Listener: ln, ready: make(chan struct{})}
	go func() { _ = srv.Serve(al) }()
	t.Cleanup(func() { <-al.ready; _ = srv.Close() })
	s := mailbox.Server{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Security: mailbox.SecurityNone, Username: user, Password: pass}
	return s, func(folder string, raw []byte) {
		if _, err := u.Append(folder, literal{bytes.NewReader(raw)}, &goimap.AppendOptions{Time: time.Unix(1_800_000_000, 0)}); err != nil {
			t.Error(err)
		}
	}
}

type SMTP struct {
	mu   sync.Mutex
	got  [][]byte
	rcpt [][]string
	user string
	pass string
}

func (b *SMTP) Received() [][]byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([][]byte(nil), b.got...)
}

func (b *SMTP) Recipients() [][]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([][]string(nil), b.rcpt...)
}

type smtpSession struct {
	b      *SMTP
	authed bool
	rcpt   []string
}

func (b *SMTP) NewSession(*gosmtp.Conn) (gosmtp.Session, error) { return &smtpSession{b: b}, nil }

func (s *smtpSession) AuthMechanisms() []string { return []string{sasl.Plain} }

func (s *smtpSession) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, user, pass string) error {
		if user != s.b.user || pass != s.b.pass {
			return errors.New("bad credentials")
		}
		s.authed = true
		return nil
	}), nil
}

func (s *smtpSession) Mail(string, *gosmtp.MailOptions) error {
	if !s.authed {
		return &gosmtp.SMTPError{Code: 530, Message: "auth required"}
	}
	return nil
}

func (s *smtpSession) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	if to == "reject@example.com" {
		return &gosmtp.SMTPError{Code: 550, Message: "no such user"}
	}
	s.rcpt = append(s.rcpt, to)
	return nil
}

func (s *smtpSession) Data(r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.b.mu.Lock()
	s.b.got = append(s.b.got, b)
	s.b.rcpt = append(s.b.rcpt, s.rcpt)
	s.b.mu.Unlock()
	return nil
}

func (s *smtpSession) Reset()        { s.rcpt = nil }
func (s *smtpSession) Logout() error { return nil }

func SMTPServer(t *testing.T, user, pass string) (mailbox.Server, *SMTP) {
	t.Helper()
	b := &SMTP{user: user, pass: pass}
	srv := gosmtp.NewServer(b)
	srv.AllowInsecureAuth = true
	srv.Domain = "localhost"
	srv.ReadTimeout, srv.WriteTimeout = 5*time.Second, 5*time.Second
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return mailbox.Server{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Security: mailbox.SecurityNone, Username: user, Password: pass}, b
}
