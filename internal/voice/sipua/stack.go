package sipua

import (
	"crypto/tls"
	"net"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

const maxConns = 64

func init() {
	sip.SetDefaultLogger(quiet)
}

type stack struct {
	ua      *sipgo.UserAgent
	srv     *sipgo.Server
	cli     *sipgo.Client
	mu      sync.Mutex
	closers []func() error
}

func newStack(tlsConf *tls.Config, opts ...sipgo.ClientOption) (*stack, error) {
	parser := sip.NewParser()
	parser.MaxMessageLength = maxMessage
	uaOpts := []sipgo.UserAgentOption{
		sipgo.WithUserAgent(userAgent),
		sipgo.WithUserAgentParser(parser),
		sipgo.WithUserAgentTransactionLayerOptions(
			sip.WithTransactionLayerLogger(quiet),
			sip.WithTransactionLayerUnhandledResponseHandler(func(*sip.Response) {}),
		),
		sipgo.WithUserAgentTransportLayerOptions(sip.WithTransportLayerLogger(quiet)),
	}
	if tlsConf != nil {
		uaOpts = append(uaOpts, sipgo.WithUserAgenTLSConfig(tlsConf))
	}
	ua, err := sipgo.NewUA(uaOpts...)
	if err != nil {
		return nil, err
	}
	srv, err := sipgo.NewServer(ua, sipgo.WithServerLogger(quiet))
	if err != nil {
		_ = ua.Close()
		return nil, err
	}
	cli, err := sipgo.NewClient(ua, append([]sipgo.ClientOption{sipgo.WithClientLogger(quiet), sipgo.WithClientNAT()}, opts...)...)
	if err != nil {
		_ = ua.Close()
		return nil, err
	}
	return &stack{ua: ua, srv: srv, cli: cli}, nil
}

func (s *stack) handle(methods map[sip.RequestMethod]sipgo.RequestHandler, guard func(sipgo.RequestHandler) sipgo.RequestHandler) {
	for m, h := range methods {
		s.srv.OnRequest(m, guard(h))
	}
	s.srv.OnNoRoute(guard(func(req *sip.Request, tx sip.ServerTransaction) {
		if !req.IsAck() {
			reply(tx, req, sip.StatusMethodNotAllowed, "Method Not Allowed", sip.NewHeader("Allow", allowMethods))
		}
	}))
}

func (s *stack) serveUDP(c net.PacketConn) {
	s.onClose(c.Close)
	go func() { _ = s.srv.ServeUDP(c) }()
	pool := s.ua.TransportLayer().Pool("udp")
	addr := c.LocalAddr().String()
	for range 200 {
		if conn := pool.Get(addr); conn != nil {
			_, _ = conn.TryClose()
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (s *stack) serveTCP(l net.Listener, conf *tls.Config) {
	l = &limitListener{Listener: l, slots: make(chan struct{}, maxConns)}
	s.onClose(l.Close)
	if conf != nil {
		go func() { _ = s.srv.ServeTLS(tls.NewListener(l, conf)) }()
		return
	}
	go func() { _ = s.srv.ServeTCP(l) }()
}

func (s *stack) onClose(f func() error) {
	s.mu.Lock()
	s.closers = append(s.closers, f)
	s.mu.Unlock()
}

func (s *stack) close() {
	s.mu.Lock()
	closers := s.closers
	s.closers = nil
	s.mu.Unlock()
	for _, f := range closers {
		_ = f()
	}
	_ = s.ua.Close()
}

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
			return &limitConn{Conn: c, release: func() { <-l.slots }}, nil
		default:
			_ = c.Close()
		}
	}
}

type limitConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}
