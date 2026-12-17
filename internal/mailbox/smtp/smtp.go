package smtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"

	"github.com/popcan-app/popcan/internal/mailbox"
)

const maxRcpt = 50

type Options struct {
	TLSConfig *tls.Config
	Timeout   time.Duration
	HelloName string
}

type Sender struct {
	tls     *tls.Config
	timeout time.Duration
	hello   string
}

func New(o Options) *Sender {
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.HelloName == "" {
		o.HelloName = "localhost"
	}
	return &Sender{tls: o.TLSConfig, timeout: o.Timeout, hello: o.HelloName}
}

func (s *Sender) tlsFor(host string) *tls.Config {
	if s.tls != nil {
		c := s.tls.Clone()
		if c.ServerName == "" {
			c.ServerName = host
		}
		return c
	}
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

func validAddr(a string) bool {
	return a != "" && len(a) <= 320 && strings.Count(a, "@") == 1 && !strings.ContainsAny(a, "\r\n<> \t\x00")
}

func (s *Sender) Send(ctx context.Context, srv mailbox.Server, from string, to []string, raw []byte) error {
	if !srv.Valid() || !validAddr(from) || len(to) == 0 || len(to) > maxRcpt || len(raw) == 0 {
		return mailbox.ErrInvalid
	}
	for _, r := range to {
		if !validAddr(r) {
			return mailbox.ErrInvalid
		}
	}
	d := net.Dialer{Timeout: s.timeout}
	conn, err := d.DialContext(ctx, "tcp", srv.Addr())
	if err != nil {
		return mailbox.ErrConnect
	}
	deadline := time.Now().Add(4 * s.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	var c *gosmtp.Client
	switch srv.Security {
	case mailbox.SecurityTLS:
		tc := tls.Client(conn, s.tlsFor(srv.Host))
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return mailbox.ErrConnect
		}
		c = gosmtp.NewClient(tc)
	case mailbox.SecuritySTARTTLS:
		c, err = gosmtp.NewClientStartTLS(conn, s.tlsFor(srv.Host))
		if err != nil {
			_ = conn.Close()
			return mailbox.ErrConnect
		}
	default:
		c = gosmtp.NewClient(conn)
	}
	defer func() { _ = c.Close() }()
	if err := c.Hello(s.hello); err != nil {
		return mailbox.ErrConnect
	}
	if srv.Username != "" {
		if err := c.Auth(sasl.NewPlainClient("", srv.Username, srv.Password)); err != nil {
			return classify(err, mailbox.ErrAuth)
		}
	}
	if err := c.Mail(from, nil); err != nil {
		return classify(err, mailbox.ErrRejected)
	}
	for _, r := range to {
		if err := c.Rcpt(r, nil); err != nil {
			return classify(err, mailbox.ErrRejected)
		}
	}
	w, err := c.Data()
	if err != nil {
		return classify(err, mailbox.ErrRejected)
	}
	if _, err := w.Write(bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))); err != nil {
		return mailbox.ErrConnect
	}
	if err := w.Close(); err != nil {
		if err = classify(err, mailbox.ErrRejected); errors.Is(err, mailbox.ErrConnect) {
			return mailbox.ErrUnsure
		}
		return err
	}
	_ = c.Quit()
	return nil
}

func classify(err error, fallback error) error {
	if se, ok := errors.AsType[*gosmtp.SMTPError](err); ok {
		if se.Code == 535 || se.Code == 534 || se.Code == 530 {
			return mailbox.ErrAuth
		}
		return fallback
	}
	if errors.Is(fallback, mailbox.ErrAuth) {
		return mailbox.ErrAuth
	}
	return mailbox.ErrConnect
}
