package smtpin

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	gosmtp "github.com/emersion/go-smtp"
)

const (
	DefaultMaxBytes        = 8 << 20
	DefaultMaxRecipients   = 20
	DefaultMaxConns        = 32
	DefaultPerMinute       = 30
	DefaultGlobalPerMinute = 600
	maxAddress             = 254
	maxPeers               = 4096
)

var ErrRejected = errors.New("smtpin: message rejected")

type Sink interface {
	Accept(ctx context.Context, rcpt string) bool
	Deliver(ctx context.Context, from string, rcpts []string, raw []byte) error
}

type Options struct {
	Sink            Sink
	Domain          string
	MaxBytes        int64
	MaxRecipients   int
	MaxConns        int
	PerMinute       int
	GlobalPerMinute int
	Timeout         time.Duration
	Now             func() time.Time
	Log             *slog.Logger
}

type Listener struct {
	o      Options
	mu     sync.Mutex
	addr   string
	srv    *gosmtp.Server
	ln     net.Listener
	rateMu sync.Mutex
	window int64
	total  int
	counts map[netip.Prefix]int
}

func New(o Options) *Listener {
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.MaxRecipients <= 0 {
		o.MaxRecipients = DefaultMaxRecipients
	}
	if o.MaxConns <= 0 {
		o.MaxConns = DefaultMaxConns
	}
	if o.PerMinute <= 0 {
		o.PerMinute = DefaultPerMinute
	}
	if o.GlobalPerMinute <= 0 {
		o.GlobalPerMinute = DefaultGlobalPerMinute
	}
	if o.Timeout <= 0 {
		o.Timeout = time.Minute
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Domain == "" {
		o.Domain = "localhost"
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Listener{o: o, counts: map[netip.Prefix]int{}}
}

func CleanAddress(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > maxAddress || strings.Count(s, "@") != 1 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte("<>()[]\\,;:\"", c) >= 0 {
			return "", false
		}
	}
	at := strings.IndexByte(s, '@')
	if at == 0 || at == len(s)-1 || strings.Contains(s[at+1:], "..") || s[at+1] == '.' || s[len(s)-1] == '.' {
		return "", false
	}
	return s, true
}

func (l *Listener) Listen(addr string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if addr == l.addr && (addr == "" || l.srv != nil) {
		return nil
	}
	if l.srv != nil {
		_ = l.srv.Close()
		l.srv, l.ln, l.addr = nil, nil, ""
	}
	if addr == "" {
		return nil
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return err
	}
	srv := gosmtp.NewServer(gosmtp.BackendFunc(l.session))
	srv.Domain = l.o.Domain
	srv.MaxMessageBytes = l.o.MaxBytes
	srv.MaxRecipients = l.o.MaxRecipients
	srv.ReadTimeout, srv.WriteTimeout = l.o.Timeout, l.o.Timeout
	srv.ErrorLog = discard{}
	limited := &limitListener{Listener: ln, slots: make(chan struct{}, l.o.MaxConns)}
	go func() { _ = srv.Serve(limited) }()
	l.srv, l.ln, l.addr = srv, ln, addr
	l.o.Log.Info("smtp listener started")
	return nil
}

func (l *Listener) Addr() net.Addr {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ln == nil {
		return nil
	}
	return l.ln.Addr()
}

func (l *Listener) Close() error { return l.Listen("") }

type discard struct{}

func (discard) Printf(string, ...any) {}
func (discard) Println(...any)        {}

func (l *Listener) allow(peer netip.Addr) bool {
	l.rateMu.Lock()
	defer l.rateMu.Unlock()
	w := l.o.Now().Unix() / 60
	if w != l.window {
		clear(l.counts)
		l.total = 0
		l.window = w
	}
	key := peerKey(peer)
	n, known := l.counts[key]
	if l.total >= l.o.GlobalPerMinute || n >= l.o.PerMinute || (!known && len(l.counts) >= maxPeers) {
		return false
	}
	l.counts[key] = n + 1
	l.total++
	return true
}

func peerKey(a netip.Addr) netip.Prefix {
	bits := 32
	if a.Is6() {
		bits = 64
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return netip.Prefix{}
	}
	return p
}

func peerOf(c *gosmtp.Conn) netip.Addr {
	if c == nil || c.Conn() == nil {
		return netip.Addr{}
	}
	ap, err := netip.ParseAddrPort(c.Conn().RemoteAddr().String())
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap()
}

func (l *Listener) session(c *gosmtp.Conn) (gosmtp.Session, error) {
	return &session{l: l, peer: peerOf(c)}, nil
}

type session struct {
	l     *Listener
	peer  netip.Addr
	from  string
	rcpts []string
}

var (
	errRelay    = &gosmtp.SMTPError{Code: 550, EnhancedCode: gosmtp.EnhancedCode{5, 7, 1}, Message: "Relay not permitted"}
	errAddress  = &gosmtp.SMTPError{Code: 553, EnhancedCode: gosmtp.EnhancedCode{5, 1, 3}, Message: "Bad address"}
	errRate     = &gosmtp.SMTPError{Code: 421, EnhancedCode: gosmtp.EnhancedCode{4, 7, 0}, Message: "Too many messages, try later"}
	errNoRcpt   = &gosmtp.SMTPError{Code: 554, EnhancedCode: gosmtp.EnhancedCode{5, 5, 1}, Message: "No valid recipients"}
	errTooBig   = &gosmtp.SMTPError{Code: 552, EnhancedCode: gosmtp.EnhancedCode{5, 3, 4}, Message: "Message too big"}
	errRejected = &gosmtp.SMTPError{Code: 554, EnhancedCode: gosmtp.EnhancedCode{5, 6, 0}, Message: "Message rejected"}
	errLater    = &gosmtp.SMTPError{Code: 451, EnhancedCode: gosmtp.EnhancedCode{4, 3, 0}, Message: "Try again later"}
	errTooMany  = &gosmtp.SMTPError{Code: 452, EnhancedCode: gosmtp.EnhancedCode{4, 5, 3}, Message: "Too many recipients"}
)

func (s *session) Mail(from string, _ *gosmtp.MailOptions) error {
	if !s.l.allow(s.peer) {
		return errRate
	}
	if from == "" {
		s.from = ""
		return nil
	}
	clean, ok := CleanAddress(from)
	if !ok {
		return errAddress
	}
	s.from = clean
	return nil
}

func (s *session) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	clean, ok := CleanAddress(to)
	if !ok {
		return errAddress
	}
	if len(s.rcpts) >= s.l.o.MaxRecipients {
		return errTooMany
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if !s.l.o.Sink.Accept(ctx, clean) {
		return errRelay
	}
	if slices.Contains(s.rcpts, clean) {
		return nil
	}
	s.rcpts = append(s.rcpts, clean)
	return nil
}

func (s *session) Data(r io.Reader) error {
	if len(s.rcpts) == 0 {
		return errNoRcpt
	}
	raw, err := io.ReadAll(io.LimitReader(r, s.l.o.MaxBytes+1))
	if err != nil {
		var se *gosmtp.SMTPError
		if errors.As(err, &se) && se.Code == errTooBig.Code {
			return errTooBig
		}
		return errLater
	}
	if int64(len(raw)) > s.l.o.MaxBytes {
		return errTooBig
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.deliver(ctx, raw); err != nil {
		if errors.Is(err, ErrRejected) {
			return errRejected
		}
		return errLater
	}
	return nil
}

func (s *session) deliver(ctx context.Context, raw []byte) (err error) {
	defer func() {
		if recover() != nil {
			err = ErrRejected
		}
	}()
	if err := s.l.o.Sink.Deliver(ctx, s.from, s.rcpts, raw); err != nil {
		s.l.o.Log.Info("smtp message not stored", "recipients", len(s.rcpts), "bytes", len(raw), "permanent", errors.Is(err, ErrRejected))
		return err
	}
	return nil
}

func (s *session) Reset() {
	s.from = ""
	s.rcpts = nil
}

func (s *session) Logout() error { return nil }

type limitListener struct {
	net.Listener
	slots chan struct{}
}

func (l *limitListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.slots <- struct{}{}:
			return &slotConn{Conn: c, release: func() { <-l.slots }}, nil
		default:
			_ = c.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = c.Write([]byte("421 4.7.0 Too many connections\r\n"))
			_ = c.Close()
		}
	}
}

type slotConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *slotConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}
