// Package appmail takes the mail of apps on the server.
package appmail

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"

	"github.com/popcan-app/popcan/internal/appin"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	requestTime = 30 * time.Second
	keepTime    = 20 * time.Second
	// maxLine is above what the protocol allows, since some programs write the HTML of a whole mail in one line.
	maxLine = 1 << 20
	// maxHeld is how much mail of one app is read at a time, over all its connections.
	maxHeld = 2 * mailparse.MaxRaw
)

// Server answers what apps send to spec.MailPort. Its line says which app that is.
type Server struct {
	*appin.Line
	to     appposts.Taker
	log    *slog.Logger
	server *gosmtp.Server
	held   held
	ctx    context.Context //nolint:containedctx // the library hands none to a session
	stop   context.CancelFunc
}

func New(to appposts.Taker, log *slog.Logger) *Server {
	s := &Server{Line: appin.NewLine(spec.WayMail), to: to, log: log}
	s.ctx, s.stop = context.WithCancel(context.Background())
	s.server = gosmtp.NewServer(gosmtp.BackendFunc(func(c *gosmtp.Conn) (gosmtp.Session, error) {
		return &session{s: s, app: appin.App(c.Conn())}, nil
	}))
	s.server.Domain = spec.PopcanHost
	s.server.MaxRecipients = appposts.MaxRecipients
	s.server.MaxMessageBytes = mailparse.MaxRaw
	s.server.MaxLineLength = maxLine
	s.server.AllowInsecureAuth = true
	s.server.EnableSMTPUTF8 = true
	s.server.ReadTimeout = requestTime
	s.server.WriteTimeout = requestTime
	s.server.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelDebug)
	go func() { _ = s.server.Serve(s.Line) }()
	return s
}

func (s *Server) Close() error {
	s.stop()
	err := s.server.Close()
	if errors.Is(err, gosmtp.ErrServerClosed) {
		err = nil
	}
	return errors.Join(err, s.Line.Close())
}

func answer(code, kind, detail int, words string) *gosmtp.SMTPError {
	return &gosmtp.SMTPError{Code: code, EnhancedCode: gosmtp.EnhancedCode{code / 100, kind, detail}, Message: words}
}

var (
	errAddress = answer(553, 1, 3, "This is no mail address")
	errMail    = answer(554, 6, 0, "This is no mail")
	errPart    = answer(451, 4, 2, "The mail did not come whole")
	errBusy    = answer(452, 3, 2, "Too much mail at once, try again later")
	errFull    = answer(452, 3, 1, "The disk is nearly full")
	errKept    = answer(451, 3, 0, "Not kept, try again later")
)

// session is asked by one connection, but a mail sent in chunks is read beside it.
type session struct {
	s   *Server
	app string

	mu sync.Mutex
	to []string
}

func (*session) AuthMechanisms() []string { return []string{sasl.Plain, sasl.Login} }

func (*session) Auth(mechanism string) (sasl.Server, error) {
	switch mechanism {
	case sasl.Plain:
		return &anyone{""}, nil
	case sasl.Login:
		return &anyone{"Username:", "Password:"}, nil
	}
	return nil, gosmtp.ErrAuthUnknownMechanism
}

// anyone is a sign-in that asks its questions and lets everybody in. The socket has said who it is.
type anyone []string

func (a *anyone) Next(response []byte) ([]byte, bool, error) {
	if response != nil && len(*a) > 0 {
		*a = (*a)[1:]
	}
	if len(*a) == 0 {
		return nil, true, nil
	}
	return []byte((*a)[0]), false, nil
}

func (*session) Mail(string, *gosmtp.MailOptions) error { return nil }

func (c *session) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	if (appposts.Post{App: c.app, Kind: appposts.Mail, To: []string{to}}).Check() != nil {
		return errAddress
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.ContainsFunc(c.to, func(s string) bool { return strings.EqualFold(s, to) }) {
		c.to = append(c.to, to)
	}
	return nil
}

func (c *session) recipients() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.to)
}

func (c *session) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.to = nil
}

func (*session) Logout() error { return nil }

func read(app string, to []string, raw []byte) (appposts.Post, error) {
	m, err := mailparse.ParseShown(raw)
	if err != nil {
		return appposts.Post{}, err
	}
	anchors := make([]msgscan.Anchor, 0, len(m.Links))
	for _, l := range m.Links {
		anchors = append(anchors, msgscan.Anchor(l))
	}
	p := appposts.Post{App: app, Kind: appposts.Mail, To: to, Title: appin.Title(m.Subject), Text: appin.Text(m.Text)}
	p.Links = appin.Links(anchors, p.Text)
	return p, nil
}
